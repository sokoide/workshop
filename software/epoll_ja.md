# epoll で学ぶ非同期 I/O（C の HTTP クライアント）

> **⏱️ 所要時間**: 約 45 分
> **🎯 レベル**: 中級
> **💻 環境**: Linux、`gcc` または `clang`、Go 1.23+、curl

この教材では、1 本の OS スレッドで 3 件の HTTP リクエストを同時に待つ C プログラムを読みます。目的は HTTP クライアントを作ることではなく、次の 2 つを 1 本の線として理解することです。

1. アプリケーション側で `epoll` と非ブロッキングソケットを使い、保存した状態から処理を再開する仕組み
2. OS とハードウェア側で NIC・ドライバー・割り込み・TCP/IP スタック・システムコールがどう連携してアプリへデータを届けるか

## 目的

- `O_NONBLOCK` を設定すると、ソケット操作が待ち続けずに戻る理由を説明できる。
- `epoll_create1` / `epoll_ctl` / `epoll_wait` の役割と、`event.data.ptr` でリクエスト状態を特定する流れを追える。
- 一度に全部送受信できない場合に、進捗を保存して次のイベントを待つ状態遷移を理解できる。
- ネットワークから届いたパケットが、NIC・Network Driver・割り込み（IRQ / NAPI）・TCP/IP プロトコルスタックを経て、`epoll_wait()` と `recv()` でアプリへ届くまでのメモリの動きとシステムコールの関係を説明できる。

## 準備と実行

サンプルの配置先は [`software/assets/epoll/`](assets/epoll/) です。素の `epoll` の実習には Linux が必要です。後半の任意実習で使う Libevent は macOS でも動きます。Windows の I/O Completion Ports（IOCP）は続編で扱います。ソケットの準備を受けて `recv()` を呼ぶ形と、先に発行した読み取りの完了を受け取る形は区別してください。 続編の [epoll・kqueue・IOCP 実習](async_io_ja.md) では、同じフレームをこの 2 通りの通知で読み比べます。

```bash
cd software/assets/epoll
make test
make run
# 期待される結果:
# /fake1/1: ok path=/fake1/1 slept=1s
# /fake1/2: ok path=/fake1/2 slept=2s
# /fake1/3: ok path=/fake1/3 slept=3s
```

`make run` はテスト用 Go サーバー（[`server/main.go`](assets/epoll/server/main.go)）を起動して C クライアントをビルド・実行します。C クライアントは `/fake1/3`、`/fake1/1`、`/fake1/2` の順にリクエストを開始しますが、負荷の低い環境では通常、応答はサーバーの待機時間が短い `/fake1/1` → `/fake1/2` → `/fake1/3` の順に表示されます。

## まず1本のリクエストを追う

| 段階   | 何が起きるか                                                 | アプリが次にすること                                                                              |
| ------ | ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------- |
| 接続中 | 接続がすぐ終わらず、`connect()` が `EINPROGRESS` を返す      | 書き込み可能の通知を待つ。通知後に `SO_ERROR` を調べ、接続の成否を確認する                        |
| 送信中 | `send()` が要求の一部だけを受け付けることがある              | 送信済みバイト数を覚え、残りを送る                                                                |
| 受信中 | `epoll_wait()` が読み取り可能の通知を返す                    | `recv()` を呼ぶ。`received_bytes` の位置に追記する。`EAGAIN` なら受信済みのバイトを残して再度待つ |
| 終了   | `recv()` が 0 を返し、相手側がストリームを閉じたことがわかる | 蓄積したバイトからヘッダーと本文の境界を探し、本文を表示してソケットを閉じる                      |

このクライアントは **HTTP を逐次解析していません**。応答全体を貯め、EOF になって初めて `\r\n\r\n` を探します。EOF を応答の終端とみなせるのは、接続を閉じる条件に限定したこの実習だからです。ソケットエラーのときは 1 件だけ復旧するのではなく、デモ全体を終了します。

**予想してから実行:** 1 秒目に 1 本が読み取り可能になったとき、残り 2 本の応答はもう揃っているでしょうか。`epoll_wait()` が返すのは応答本文ではなくイベントです。準備通知は、要求したサイズの読み取りや HTTP 応答全体の完了を保証しません。

## 全体の流れ

### なぜ 1 スレッドで同時に待てるのか

通常のブロッキング I/O で 3 本の HTTP リクエストを順番に実行すると、サーバー待機時間の合計（3 秒 + 1 秒 + 2 秒 = 約 6 秒）がかかります。各リクエストの待ち時間中、スレッドが `recv()` の中で眠り続けてしまうためです。

```text
ブロッキング（1 スレッド直列）: 約 6 秒
  /fake1/3 [送信 -> 3秒待機 -> 受信]
                                    /fake1/1 [送信 -> 1秒待機 -> 受信]
                                                                      /fake1/2 [送信 -> 2秒待機 -> 受信]

epoll による非同期（1 スレッド並行）: 約 3 秒
  t=0s: 3 件とも接続開始と EPOLLOUT 登録を終え、epoll_wait() へ
        -> 接続完了で epoll_wait() が返る -> send() し、EPOLLIN へ切り替えて再び epoll_wait() へ
  t=1s: /fake1/1 の応答到着 -> epoll_wait() が戻る -> recv() して完了
  t=2s: /fake1/2 の応答到着 -> epoll_wait() が戻る -> recv() して完了
  t=3s: /fake1/3 の応答到着 -> epoll_wait() が戻る -> recv() して完了
```

`main()` は要求ごとに `struct Request` を用意し、次の処理と送受信の進捗を保存します。イベントが返るたびに、その状態から処理を再開します。

```text
main
  ├─ epoll_create1: イベント集合（監視用の入れ物）を作る
  ├─ start_request × 3: ソケットを作り、接続と書き込み可能イベントを登録
  └─ while (active > 0)
       ├─ epoll_wait: ソケットが準備できるまで待ち、busy loop でポーリングしない
       └─ handle_event: 返ってきた data.ptr を使って、そのソケットの状態を進める
```

## C コードを読む順序

コードは [`epoll_http.c`](assets/epoll/epoll_http.c) です。上から順に読むのではなく、まず `epoll` の 3 つのシステムコールを押さえ、次にコード内の 5 つの部品を順に追うと制御の流れが見えます。

### 3 つのシステムコール

| 呼び出し           | このクライアントでの役割                                                                                  |
| ------------------ | --------------------------------------------------------------------------------------------------------- |
| `epoll_create1(0)` | 監視用の fd を作る。以後の 2 つの呼び出しに渡す。                                                         |
| `epoll_ctl()`      | ソケットを追加（ADD）し、待つ条件を送信可能から受信可能へ変更（MOD）し、完了したら登録を解除（DEL）する。 |
| `epoll_wait()`     | 準備できたソケットのイベントを配列に受け取り、その件数を返す。                                            |

### コードの流れ（1〜5）

#### 1. `struct Request` と状態

```c
enum RequestState { CONNECTING, WRITING, READING, DONE };
```

状態は「イベントが来たとき、次に何をするか」を表します。

- `CONNECTING`: `connect()` の完了を確認する。
- `WRITING`: HTTP リクエストを送る。
- `READING`: 応答を読む。
- `DONE`: このリクエストは終了した。

`sent_bytes` と `received_bytes` は途中まで進んだ位置です。`send()` や `recv()` が一部だけ処理して戻っても、次回は同じ位置から続けられます。

#### 2. `start_request()` — ソケットを登録する

1. `main()` の配列から、対象の `Request` のアドレスを受け取ります。
2. `socket()` で TCP ソケットを作ります。
3. `fcntl()` で `O_NONBLOCK` を付けます。これ以降の `connect()`、`send()`、`recv()` は、今すぐ進められない場合にスレッドを眠らせず、すぐ戻ります。
4. `connect()` が `-1` と `EINPROGRESS` を返したら、TCP 接続処理中として `CONNECTING` を保存します。これは非ブロッキング接続で通常あり得る結果です。
5. `epoll_ctl(..., EPOLL_CTL_ADD, ...)` でソケットを監視対象にします。最初は書き込み可能イベント `EPOLLOUT` を待ち、`event.data.ptr` に対応する `Request *` を入れます。

`data.ptr` はカーネルが C の関数を自動再開する仕組みではありません。カーネルがソケットと一緒に預かっておいたポインタを `epoll_wait()` でそのまま返すため、アプリケーション自身が「どのリクエストの状態を進めるか」を選べます。

#### 3. `main()` — イベントを待つ

`epoll_wait(epoll_fd, events, REQUEST_COUNT, -1)` の最後の `-1` はタイムアウトなしを表します。返ってきた件数だけ `events[]` を調べ、各イベントを `handle_event()` に渡します。

ここでの `while (active > 0)` は「完了していないリクエストがある間、待機と処理を繰り返す」という意味です。`EINTR` はシグナルによる中断なので、待機をやり直します。

#### 4. `handle_event()` — 状態に応じて進める

- `event.data.ptr` から `Request *` を取り出します。
- `CONNECTING` なら `getsockopt(..., SO_ERROR, ...)` で接続結果を確認します。非ブロッキング `connect()` が失敗したときもソケットは書き込み可能通知になり得るため、書き込み可能になったことだけでは接続成功とは限りません。
- `WRITING` なら `send()` を繰り返します。部分送信では `sent_bytes` を進めます。`EAGAIN` / `EWOULDBLOCK` なら送信バッファがいっぱいなので、現在の状態を保ったまま戻り、次の通知を待ちます。
- リクエストを送り終えたら `EPOLL_CTL_MOD` で監視を `EPOLLIN`（読み込み可能）へ切り替え、いったん戻ります。
- `READING` なら `recv()` を繰り返し、カーネルの受信キューから受け取った分を `request->response` に追加します。`EAGAIN` / `EWOULDBLOCK` なら今は読み取れるデータがないので、保持済みデータを残して戻ります。サーバーが接続を閉じて `recv()` が `0` を返したら応答完了です。

`EINTR` はシステムコールがシグナルで中断された場合、`EAGAIN` / `EWOULDBLOCK` は非ブロッキングソケットで今は処理できるデータや空きがない場合です。どちらも意味が異なるため、コードでは別々に処理しています。

#### 5. 後片付け

応答完了時に `EPOLL_CTL_DEL` で監視を解除し、`close()` でソケットを閉じます。最後に `main()` が`epoll_fd` を閉じます。

## 動作を観察する

`make run` で 1 秒・2 秒・3 秒の順に応答が表示されることを確認します。要求を順番にブロッキング実行すれば合計約 6 秒かかります。この例では 3 件を先に開始して応答を並行して待つため、全体は約 3 秒です。

Linux では `strace` でシステムコールの順序も確認できます。サーバーを別ターミナルで起動した後にクライアントを実行します。

```bash
# ターミナル 1（リポジトリルートから実行）
cd software/assets/epoll/server
go run . 127.0.0.1:18080
```

```bash
# ターミナル 2（リポジトリルートから実行）
cd software/assets/epoll
make build
strace -e trace=epoll_create1,epoll_ctl,epoll_wait,epoll_pwait,connect,getsockopt,sendto,recvfrom ./epoll_http
# 出力例（環境により send/recv の表記や順序の一部は変わります）:
# epoll_create1(0)                        = 3
# connect(4, ...)                         = -1 EINPROGRESS (Operation now in progress)
# epoll_ctl(3, EPOLL_CTL_ADD, 4, {events=EPOLLOUT, ...}) = 0
# ...
# epoll_wait(3, [{events=EPOLLIN, ...}], 3, -1) = 1
# recvfrom(5, "HTTP/1.1 200 OK\r\n...", ...) = ...
```

`strace` では、大きく次の 3 フェーズを追ってみてください。

1. `connect()` の `EINPROGRESS` と `epoll_ctl(..., EPOLL_CTL_ADD, ..., EPOLLOUT)` が 3 ソケット分連続する。
2. `epoll_wait()` が返り、`sendto()` で HTTP リクエストを送り、`epoll_ctl(..., EPOLL_CTL_MOD, ..., EPOLLIN)` へ切り替える。
3. `epoll_wait()` で応答を待ち、起きた順に `recvfrom()` でデータを読み（まだ続きがあれば `EAGAIN` で次の `epoll_wait()` へ戻り）、`recvfrom()` が `0` を返したら `EPOLL_CTL_DEL` で終了する。

Linux arm64 では libc が `epoll_wait()` をシステムコール `epoll_pwait` で実装する場合があるため、両方を指定しています。同じ fd で、書き込み可能の通知と最初の送信の間に `getsockopt(..., SO_ERROR, [0], ...)` があることを確認します。次の `make run` や `make compare` も同じポートでサーバーを起動するので、先にターミナル 1 のサーバーを Ctrl-C で停止します。

## Libevent：同じイベントループのコードで OS の待ち方を切り替える

**`epoll` は Linux カーネルの API、Libevent はユーザー空間の C ライブラリです。** アプリ側のコールバックを変えずに、Linux では内部で epoll、macOS では kqueue を使えます。[バックエンド選択の公式解説](https://libevent.org/libevent-book/Ref2_eventbase.html)を参照してください。

Libevent を使う主な利点は 2 つです。

1. **非同期 I/O を簡単にする。** I/O やタイマーを待ち、対応するコールバックを呼ぶ処理を任せられます。`bufferevent` を使えば、読み書きのバッファ管理も任せられます。
2. **移植性を高める。** OS ごとにイベントループを書き直さず、同じ API を使えます。

読み取り可能の通知が I/O 完了の通知に変わるわけではありません。この例でも通知を受けてから、コールバック内で `recv()` を呼びます。

| この教材の素の epoll                         | Libevent での対応                                                                                                                                                    |
| -------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| epoll を作り、待機と振り分けを自分で書く     | `event_base` を作り、`event_base_dispatch()` でループを動かす                                                                                                        |
| `EPOLLIN` と `data.ptr` を登録する           | `event_new()` で `EV_READ` を指定し、接続の状態をコールバック引数に渡し、`event_add()` で登録する                                                                    |
| 返ったイベントを見て `handle_event()` を呼ぶ | Libevent がループを動かすスレッドでコールバックを呼ぶ。`EV_PERSIST` なら呼び出し後も登録が残る                                                                       |
| 受信済みのバイト数を保持し、EOF を処理する   | 低レベル API では引き続きアプリの仕事。上位 API の `bufferevent` はバッファ付き I/O を提供するが、プロトコルの解析や送信待ちデータ全体の上限制御までは自動で行わない |

[実行できる C コード](assets/epoll/libevent_readiness.c)では、同じプロセス内の `socketpair()` を使うので、HTTP サーバー、TCP ポート、Go、sleep は不要です。受信側が `he` を読み終えてから、送信側が `llo` を送って閉じます。待ち方を切り替えたとき、最後に見えるメッセージは変わるか予想してください。

Libevent 2.1 以上の開発用ファイルと `pkg-config` が必要です（Debian/Ubuntu は `libevent-dev` と `pkg-config`、Homebrew は `libevent` と `pkgconf`）。リポジトリのルートから実行します。

```bash
make -C software/assets/epoll libevent-demo
# 期待される結果（ビルド行を除く）:
# backend: epoll     # 通常は Linux で epoll、macOS で kqueue
# received first fragment: he
# EOF: hello

# Linux のみ：この実行だけ epoll を無効にして比較
EVENT_NOEPOLL=1 make -C software/assets/epoll libevent-demo
# 期待される結果: 別のバックエンド（例: poll）でも、続く 2 行は同じ
```

`event_base_get_method()` は実際に選ばれたバックエンドを返します。どれが選べるかはビルドと実行環境で変わります。比較するのは受信したデータで、コールバックの回数ではありません。読み取り可能でも、メッセージの一部や EOF しか返らないことがあります。また、コールバック内で長く計算したり待ったりすると、同じループの処理が止まります。バッファリングと読み取りの水位制御については、[bufferevent の公式解説](https://libevent.org/libevent-book/Ref6_bufferevent.html)を参照してください。

## この例の範囲と注意点

- 例は `127.0.0.1` の平文 HTTP に限定しています。DNS、TLS、HTTP ヘッダーの完全な解析は扱いません。
- 応答本文の終端は `Connection: close` による接続終了（`recv()` が `0` を返すこと）で判断します。HTTP の一般的なクライアント実装では、ヘッダーや `Content-Length`、`Transfer-Encoding` などに従った解析が必要です。
- デフォルトの Level-Triggered で動作します。Edge-Triggered（`EPOLLET`）では、今すぐ処理できる未読データや送信予定データを残したまま次の通知を待たないでください。`EAGAIN`、EOF・エラー、またはその操作の完了まで進めます。
- ここで扱うのは readiness（準備完了）通知です。`epoll` 自体がデータを読み込んだり、C の処理を自動再開したりするわけではありません。

## ネットワーク受信から `recv()` まで

ここからは視点を下げて、**「そもそもネットワークから届いたデータは、どうやって自分の `request->response` 配列にたどり着くのか」** を追います。

アプリケーションエンジニアにとってここが分かりにくい最大の理由は、普段書いているコード（ユーザー空間）とは別のルールで動く **「カーネル空間」と「割り込み」の世界** をデータが通り抜けるからです。最初に大事な前提を 2 つ押さえます。

- **メモリの壁（ユーザー空間とカーネル空間）**: C の `request->response` は、このプロセス専用の**ユーザー空間**にあります。一方、NIC やドライバーや TCP/IP スタックが扱うのは OS が管理する**カーネル空間**です。ハードウェアや割り込み処理は、どのアプリのどの配列へ書き込めばよいかを知りません。
- **ループバック通信の補足**: 今回のサンプルは `127.0.0.1`（ループバック `lo`）を使うため、実際には物理 NIC や DMA、ハードウェア割り込みは使われず、カーネル内の送信処理から直接ループバック経由で受信処理へ渡ります。以下では、外部サーバーと通信するときに辿る一般的な Linux の受信経路として説明します。

```text
[物理ネットワーク]
  Ethernet フレームが NIC に到着
        │
        ▼ (1) DMA: CPU を介さずホストメモリへ直接転送
[カーネル空間: RX バッファ]  ── 生フレーム: [Eth | IP | TCP | HTTP 応答]
        │
        ▼ NIC が CPU へ「届いた」と通知（ハードウェア割り込み: Hard IRQ）
[ドライバーの IRQ ハンドラー]
        │ 状態確認・NIC 割り込みの一時停止・NAPI の登録をして即座に戻る
        ▼ (2) 後続の安全なタイミングでまとめて回収（NAPI poll: 通常は softirq）
[TCP/IP プロトコルスタック]
        │ Ethernet -> IP -> TCP の順にヘッダを検査・除去し、
        │ 4 つ組でソケットを特定、シーケンス番号で順序を整える
        ▼
[カーネル空間: 対象 TCP socket の受信キュー]  ── HTTP 応答データを保持する skb 等がここに溜まる
        │
        ▼ (3) 受信キューにデータが置かれ、登録済み epoll へ通知（wait queue / callback）
[カーネル空間: epoll の ready リスト]  ── interest list 上の該当項目（data.ptr を保持）が ready になる
        │
        ▼ epoll_wait() で寝ていたスレッドを起こし、イベント情報と登録済み data.ptr を返す
────────┼───────────────────────────────────────── 境界: カーネル空間 / ユーザー空間 ──
        ▼ (4) 起きたアプリが自分でデータを引き取る syscall
[アプリ: recv(fd, request->response + offset, ...)]
        │ カーネルの socket 受信キュー -> ユーザー空間の request->response へコピー
        ▼
[ユーザー空間: struct Request.response]  ── ここで初めて C の配列に HTTP 応答が入る
```

図は上から下へ読むと、次の三つの仕事に分かれます。

1. **フレームを受け取る。** ドライバーが RX descriptor ring に空きバッファを登録します。物理 NIC はそこへ DMA でフレームを書き込み、割り込みで到着を知らせます。割り込みハンドラーは NAPI の処理を予約して戻ります。後続の NAPI poll がまとめて回収するので、割り込みのたびに TCP の処理まで行う必要がありません。
2. **接続を特定する。** TCP は送信元・宛先の IP アドレスとポート番号の組で接続を特定し、シーケンス番号に従ってバイト列を組み立てます。アプリが使う fd はプロセス内の番号で、パケットには含まれません。
3. **アプリが応答を読む。** ソケットから読み出せるようになると、カーネルは登録済みのソケットを ready リストに載せます。`epoll_wait()` はイベントと登録時の `data.ptr` を返し、アプリはそのポインタから対象の `Request` を特定します。`recv()` を呼ぶと、受信キューのバイト列がその要求の `response` 配列にコピーされます。すでに読み出せる場合、`epoll_wait()` は眠らずに戻ります。

### ✅ 理解の確認

読み終えたら、次の 3 点を見ずに自分の言葉で説明できるか確認してください。

- [ ] `epoll_wait()` が返った直後、受信した HTTP 応答のデータはどのメモリにあり、どのシステムコールを呼ぶと `request->response` に移るか。
- [ ] Hard IRQ ハンドラー内で TCP/IP 処理まで全部やらず、NAPI（softirq）と 2 段階に分ける理由は何か。
- [ ] 1 本の OS スレッドで 3 件同時に待てるのは、`struct Request` と `O_NONBLOCK` と `epoll_wait()` がそれぞれ何を担当しているからか。

## 10,000 スレッドと 1 スレッド + epoll を比べる

同じ localhost のテストサーバーへ要求を送り、ブロッキング I/O と `epoll` の待ち方を比べます。以下は `COUNT=10000` で行うシミュレーションの条件です。現在の既定値は `COUNT=1000` で、10,000 件の条件を再現する場合はコマンドに `COUNT=10000` を指定します。次の 2 プログラムを順に 1 回ずつ実行します。

| プログラム      | 何をするか                                                                                                                           |
| :-------------- | :----------------------------------------------------------------------------------------------------------------------------------- |
| `pthread_http`  | 要求ごとに 1 スレッドを使う。各スレッドはブロッキング socket で接続・送受信する（合計 10,000 スレッド。main thread も 1 件を担当）。 |
| `epoll_compare` | 1 スレッドが 10,000 個のノンブロッキング socket を `epoll_wait()` で監視し、準備できた接続だけを進める。                             |

各要求に対してサーバーは 5 秒待ってから応答します。各方式の実行時間にはこの待ち時間に準備・処理の時間が加わります。2 方式を順に実行する `make compare` は通常 10 秒強です。どちらも HTTP status と、このテストサーバーが返す本文を検査します。`COUNT` は要求数・接続数（pthread 版ではスレッド数）を変えますが、5 秒の待ち時間は変えません。少ない値は資源の少ない環境向けで、実行時間は大きく短縮しません。各方式を 1 回ずつ pthread → epoll の順で実行するため、測定値を比べるときはコマンドを複数回実行してください。

表示される値はクライアントプロセスの計測値で、Go サーバーやマシン全体の CPU・メモリ量は含みません。

- `elapsed`: クライアント初期化後から全応答の確認までの実時間。接続やスレッドの準備時間も含みます。
- `cpu_user` / `cpu_system`: クライアントプロセス内の全スレッドで使った user / system CPU 秒。
- `cpu_avg`: `(cpu_user + cpu_system) ÷ elapsed × 100`。CPU 1 コアを 100% とする平均で、複数コアを使うと 100% を超える場合があります。
- `peak_rss`: クライアントプロセスの最大常駐メモリ。`peak_vmsize`: Linux `/proc` の `VmPeak` による最大仮想メモリ。

これは待ち時間の長い localhost デモで、結果は環境により変わります。実サービスで `epoll` が常に速いことや、CPU 処理性能の優劣を示すものではありません。pthread 版もこの例では主に待機しており、CPU 処理を複数コアで並列化する効果は測りません。実行には Linux、GCC、Go、curl が必要で、TCP port `18080` を空けてください。

```bash
# software/assets/epoll で実行
make compare COUNT=10000
```

10,000 件ではスレッドや fd の上限に達する環境があります。その場合は数を減らして試せます。

```bash
make compare COUNT=100
```

## 片付け

ビルド生成物を削除します。

```bash
# software/assets/epoll で実行
make clean
# 期待される結果:
# rm -f epoll_http pthread_http epoll_compare server/fake_server libevent_readiness
```

## まとめ

1. `O_NONBLOCK` により、`connect()`・`send()`・`recv()` は進められないときにスレッドを止めずすぐ戻る。
2. `epoll_ctl()` で socket と `data.ptr`（`Request *`）をカーネルの監視対象に登録し、`epoll_wait()` で準備できた socket だけを受け取る。
3. アプリは `struct Request` に保存した状態とオフセットから処理を再開し、`EAGAIN` なら進捗を残して次の通知を待つ。
4. 物理 NIC を通る場合、受信パケットは NIC（DMA）→ カーネル RX バッファ → Hard IRQ → NAPI（softirq）→ TCP/IP スタック → カーネル socket 受信キューの順に運ばれ、この段階ではまだアプリの配列には入らない。この localhost 例は物理 NIC を通らない。
5. epoll はカーネル受信キューにデータが置かれた通知（readiness）だけをアプリへ返し、実際のユーザー空間バッファへの取り出しは `recv()` システムコールが行う。
6. 10,000 接続の比較は、待ち時間の多いこの例でクライアント側の CPU・メモリ使用量を見るもの。一般的な速度や CPU 重い処理の優劣は示さない。

## 参考資料

- [epoll(7)](https://man7.org/linux/man-pages/man7/epoll.7.html)
- [epoll_ctl(2)](https://man7.org/linux/man-pages/man2/epoll_ctl.2.html)
- [epoll_wait(2)](https://man7.org/linux/man-pages/man2/epoll_wait.2.html)
- [connect(2)](https://man7.org/linux/man-pages/man2/connect.2.html)
- [recv(2)](https://man7.org/linux/man-pages/man2/recv.2.html)
- [Linux Kernel Documentation: NAPI](https://docs.kernel.org/networking/napi.html)
- [Linux Kernel Documentation: Scaling in the Linux Networking Stack](https://docs.kernel.org/networking/scaling.html)
