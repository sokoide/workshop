# epoll で学ぶ非同期 I/O（C の HTTP クライアント）

> **所要時間**: 約 45 分
> **レベル**: 中級
> **環境**: Linux、`gcc` または `clang`、Go 1.23+

この教材では、1 本の OS スレッドで 3 件の HTTP リクエストを同時に待つ C プログラムを読みます。目的は HTTP クライアントを作ることではなく、`epoll` のイベントが届くたびに、保存しておいた処理状態から再開する流れを理解することです。

## 学ぶこと

- `O_NONBLOCK` を設定すると、ソケット操作が待ち続けずに戻る。
- `epoll_ctl` でソケットと通知対象のイベントを登録する。
- `epoll_wait` が準備できたソケットを返し、`event.data.ptr` で対応するリクエスト状態を特定する。
- 一度に全部送受信できない場合に、進捗を保存して次のイベントを待つ。

## 準備と実行

サンプルの配置先は [`software/assets/epoll/`](assets/epoll/) です。この教材では Linux の `epoll` のみを扱うため、Linux 環境が必要です。macOS の `kqueue`、Windows の I/O Completion Ports（IOCP）は、各 OS で非同期 I/O を扱うための同等の仕組みですが、この教材では扱いません。

```bash
cd software/assets/epoll
make test
make run
```

`make run` はテスト用 Go サーバーを起動して C クライアントをビルド・実行します。3 件の応答本文が `/fake1/1`、`/fake1/2`、`/fake1/3` の順に表示されます。サーバーは各パスの数字と同じ秒数だけ待ってから応答します。

## まず全体の流れ

```text
main
  ├─ epoll_create1: イベント集合を作る
  ├─ start_request × 3: ソケットを作り、接続と書き込み可能イベントを登録
  └─ while (active > 0)
       ├─ epoll_wait: いずれかのソケットが準備できるまで待つ
       └─ handle_event: そのソケットのリクエスト状態を進める
```

待ち時間中に C の関数呼び出しを保持しているわけではありません。`struct Request` に「次に何をするか」と送受信の進捗を保存し、イベントが返ったときにその構造体を使って続きから処理します。

## C コードを読む順序

コードは [`epoll_http.c`](assets/epoll/epoll_http.c) です。上から読むより、次の順に追うと制御の流れが見えます。

### epoll の 3 つのシステムコール

このサンプルでは、`epoll_create1()` で監視用のインスタンスを作り、`epoll_ctl()` でソケットを登録・変更・削除し、`epoll_wait()` で準備できたソケットを待ちます。この 3 つが epoll を使う基本の流れです。

#### `epoll_create1()` — 監視インスタンスを作る

```c
int epoll_fd = epoll_create1(0);
```

- `epoll_create1()` は、監視対象のファイル記述子と関心のあるイベントを管理する epoll インスタンスを作ります。
- 引数 `0` は追加フラグを指定しないという意味です。`EPOLL_CLOEXEC` を指定すると、このファイル記述子が `exec` 後のプログラムへ引き継がれないようにできます。このサンプルは `exec` を行わないため `0` を使っています。
- 成功すると epoll インスタンスを指すファイル記述子を返します。以後、この値を `epoll_fd` として `epoll_ctl()` と `epoll_wait()` に渡します。
- 失敗時は `-1` を返し、`errno` に理由を設定します。

これはソケットを作る呼び出しではありません。複数のソケットを登録して監視するための「入れ物」を作ります。

#### `epoll_ctl()` — 監視対象とイベントを設定する

```c
epoll_ctl(epoll_fd, EPOLL_CTL_ADD, request->fd, &event);
```

引数を左から見ると、次の意味です。

1. `epoll_fd`: どの epoll インスタンスを変更するか。
2. `EPOLL_CTL_ADD`: 新しいファイル記述子を監視対象に追加する操作。
3. `request->fd`: 監視するソケット。
4. `&event`: どんな状態を通知してほしいかと、通知時に返す値。

この例の `event` は `event.events = EPOLLOUT`（書き込み可能になったら通知）と `event.data.ptr = request`（対応する `Request` のアドレスを返す）を設定しています。接続完了後にリクエストを送り終えると、`EPOLL_CTL_MOD` で `EPOLLIN`（読み込み可能）の通知へ切り替えます。処理完了時は `EPOLL_CTL_DEL` で監視から外します。`DEL` では第4引数に `NULL` を渡しています。

成功時は `0`、失敗時は `-1` を返します。このサンプルでは失敗したら `perror()` で理由を表示して終了します。

#### `epoll_wait()` — 準備できたイベントを待つ

```c
int count = epoll_wait(epoll_fd, events, REQUEST_COUNT, -1);
```

1. `epoll_fd`: 待つ epoll インスタンス。
2. `events`: 通知されたイベントを書き込む配列。
3. `REQUEST_COUNT`: 配列に格納できる最大イベント数。
4. `-1`: タイムアウトなし。イベントが来るまで待つ。

イベントがあれば、その個数を返します。`events[0]` から `events[count - 1]` までを処理します。各要素の `events[i].events` は準備できた状態（例: `EPOLLIN`）、`events[i].data.ptr` は登録時に設定した `Request *` です。これにより、準備できたソケットとアプリケーション側の状態を結び付けます。

エラー時は `-1` を返します。シグナルで中断された `EINTR` なら待機をやり直し、それ以外はエラーとして扱います。

### 1. `struct Request` と状態

```c
enum RequestState { CONNECTING, WRITING, READING, DONE };
```

状態は「イベントが来たとき、次に何をするか」を表します。

- `CONNECTING`: `connect()` の完了を確認する。
- `WRITING`: HTTP リクエストを送る。
- `READING`: 応答を読む。
- `DONE`: このリクエストは終了した。

`sent_bytes` と `received_bytes` は途中まで進んだ位置です。`send()` や `recv()` が一部だけ処理して戻っても、次回は同じ位置から続けられます。

### 2. `start_request()` — ソケットを登録する

1. `calloc()` で `Request` を作ります。イベント待ちの間も必要な情報を残すためです。
2. `socket()` で TCP ソケットを作ります。
3. `fcntl()` で `O_NONBLOCK` を付けます。これ以降の `connect()`、`send()`、`recv()` は、今すぐ進められない場合に待ち続けず戻ります。
4. `connect()` が `-1` と `EINPROGRESS` を返したら、接続処理中として `CONNECTING` を保存します。これは非ブロッキング接続で通常あり得る結果です。
5. `epoll_ctl(..., EPOLL_CTL_ADD, ...)` でソケットを監視対象にします。最初は書き込み可能イベント `EPOLLOUT` を待ち、`event.data.ptr` に対応する `Request *` を入れます。

`data.ptr` はカーネルが C の処理を再開する仕組みではありません。`epoll_wait()` が同じ値を返すので、アプリケーションがどのリクエストの状態を進めるかを選べます。

### 3. `main()` — イベントを待つ

`epoll_wait(epoll_fd, events, REQUEST_COUNT, -1)` の最後の `-1` はタイムアウトなしを表します。返ってきた件数だけ `events[]` を調べ、各イベントを `handle_event()` に渡します。

ここでの `while (active > 0)` は「完了していないリクエストがある間、待機と処理を繰り返す」という意味です。`EINTR` はシグナルによる中断なので、待機をやり直します。

### 4. `handle_event()` — 状態に応じて進める

- `event.data.ptr` から `Request *` を取り出します。
- `CONNECTING` なら `getsockopt(..., SO_ERROR, ...)` で接続結果を確認します。書き込み可能になったことだけでは接続成功とは限りません。
- `WRITING` なら `send()` を繰り返します。部分送信では `sent_bytes` を進めます。`EAGAIN` / `EWOULDBLOCK` なら現在の状態を保ったまま戻り、次の通知を待ちます。
- リクエストを送り終えたら `EPOLL_CTL_MOD` で監視を `EPOLLIN`（読み込み可能）へ切り替え、いったん戻ります。
- `READING` なら `recv()` を繰り返し、受け取った分を `response` に追加します。`EAGAIN` なら保持済みデータを残して戻ります。サーバーが接続を閉じて `recv()` が 0 を返したら応答完了です。

`EINTR` はシステムコールがシグナルで中断された場合、`EAGAIN` / `EWOULDBLOCK` は非ブロッキングソケットで今は処理できるデータがない場合です。どちらも意味が異なるため、コードでは別々に処理しています。

### 5. 後片付け

応答完了時に `EPOLL_CTL_DEL` で監視を解除し、ソケットを閉じます。最後に `main()` が各 `Request` と epoll インスタンスを解放します。

## 動作を観察する

`make run` で 1 秒・2 秒・3 秒の順に応答が表示されることを確認します。要求を順番にブロッキング実行すれば合計約 6 秒かかります。この例では 3 件を先に開始して応答を並行して待つため、全体は約 3 秒です。

Linux では `strace` でシステムコールも確認できます。サーバーを別ターミナルで起動した後に実行します。

```bash
cd software/assets/epoll/server
go run . 127.0.0.1:18080
```

```bash
cd software/assets/epoll
make build
strace -e trace=epoll_create1,epoll_ctl,epoll_wait,connect,sendto,recvfrom ./epoll_http
```

`connect()` の `EINPROGRESS`、`EPOLL_CTL_ADD`、`epoll_wait()`、送受信、`EPOLL_CTL_MOD` の順を探してください。`strace` の表示名や `send`/`recv` の syscall 名は環境によって異なります。

## この例の範囲と注意点

- 例は `127.0.0.1` の平文 HTTP に限定しています。DNS、TLS、HTTP ヘッダーの完全な解析は扱いません。
- 応答本文の終端は `Connection: close` による接続終了で判断します。HTTP の一般的なクライアント実装では、ヘッダーや `Content-Length` などに従った解析が必要です。
- デフォルトの Level-Triggered で動作します。Edge-Triggered を使う場合は、準備完了通知のたびに `EAGAIN` まで読み書きする設計が必要です。
- ここで扱うのは readiness 通知です。`epoll` 自体がデータを読み込んだり、C の処理を自動再開したりするわけではありません。

## ネットワーク受信から `recv()` まで

ここでは、外部から届いたTCPデータがNICからアプリケーションのバッファへ渡るまでを、Linuxで一般的な受信経路に沿って説明します。実際の順序や担当CPUは、NIC・ドライバー・カーネル設定によって変わります。特に、割り込みハンドラーがTCP/IP処理をすべて行うわけではありません。

```text
ネットワーク上のパケット
  ↓
NIC が受信し、DMA でホストメモリ上の RX バッファへ書く
  ↓ RX descriptor の完了を通知
ハードウェア割り込み（IRQ）
  ↓ ドライバーは状態確認・割り込み抑制・NAPI のスケジュールを行う
NAPI poll（通常は softirq。設定により専用カーネルスレッドの場合もある）
  ↓ RX descriptor とパケットを処理し、ネットワークスタックへ渡す
Ethernet → IP → TCP
  ↓ IP/TCP の検査、接続との照合、TCP 順序制御・再構成
対象 TCP socket の受信キュー（カーネルメモリ）
  ↓ socket の読み込み可能状態を通知
epoll の登録済みイベントが ready になり、epoll_wait() の待機スレッドを起こす
  ↓ epoll_wait() はイベント情報だけをユーザー空間へ返す
recv(fd, app_buffer, ...)
  ↓ recv() syscall が socket の受信データをユーザー空間の app_buffer へ渡す
アプリケーションが受信したバイト列を読む
```

### 1. NIC と Network Driver

NIC（Network Interface Card）は Ethernet フレームを受信すると、通常は DMA（Direct Memory Access）でフレームのデータをホストメモリ上の受信バッファへ書き込みます。受信キューの descriptor は、バッファの場所や長さ、処理完了などをNICとドライバーの間で伝えるための情報です。つまり、受信データの最初の書き込み先はアプリケーションの配列ではなく、カーネルが管理する受信バッファです。

Network Driver はそのNIC固有の受信キューや descriptor を扱います。受信完了を知ると、ドライバーは割り込みで通知を受け、デバイスの状態を確認します。高負荷時にパケットごとの割り込みで処理が過剰にならないよう、Linuxの一般的なドライバーはNAPIをスケジュールし、受信処理をまとめて進めます。

### 2. Interrupt と NAPI / softirq

NICのIRQ（ハードウェア割り込み）は、CPUに「受信キューに処理対象がある」と知らせる通知です。IRQハンドラーは通常、デバイスの状態を確認して割り込みを抑制または確認し、NAPI処理をスケジュールして早く戻ります。大量のパケットをハードIRQの中で一つずつTCP/IP処理する設計ではありません。

スケジュールされたNAPIのpoll処理がRX descriptorを調べ、受信バッファをパケットとしてネットワークスタックへ渡します。通常はsoftirq（ソフトウェア割り込み）コンテキストで実行されますが、threaded NAPIの設定ではカーネルスレッドで動く場合があります。NICの割り込み集約やbusy pollingなどもあり、「パケット1個につきIRQが必ず1回発生する」とは限りません。

### 3. TCP/IP Protocol Stack と socket の受信キュー

TCP/IP protocol stack は、リンク層から渡されたパケットを各層の規則に従って処理するカーネル内のコードです。概略として、Ethernet処理の後にIP層が宛先やIPパケットを確認し、TCP層がポートと接続を照合します。TCPはシーケンス番号を使って順序を整え、再送されたデータや分割されたデータを処理して、アプリケーションへ順序どおりのバイト列を提供します。

対象のTCP socketが特定されると、受信データはそのsocketに対応するカーネル内の受信キューへ蓄積されます。キューが保持するのはアプリケーションの `response` 配列ではなく、カーネルが管理するパケット／socket用バッファです。受信キューに読めるデータができると、socketは読み込み可能になります。

### 4. `epoll_wait()` が起きてから `recv()` するまで

`epoll_ctl()` でsocketを登録すると、カーネルはそのsocketの読み込み可能状態をepollへ伝えられるようにします。socketが読み込み可能になるとepollのready eventが記録され、`epoll_wait()` で眠っていたスレッドが起床します。実装上はwait queueやコールバックを通じて準備状態が伝わりますが、ドライバーがアプリの `recv()` を呼び出すわけではありません。

`epoll_wait()` は「このfdは今読み込み可能」というイベント情報を返します。受信本文そのものは返しません。サンプルでは `events[i].data.ptr` から `Request *` を特定し、その後 `handle_event()` が `recv(request->fd, request->response + request->received_bytes, ...)` を呼びます。

`recv()` はユーザー空間から発行するシステムコールです。カーネルはsocketの受信キューから取得できるバイトを、呼び出し側が指定したユーザー空間バッファへコピーし、コピーしたバイト数を戻り値として返します。一度に全データが揃うとは限らないので、サンプルは `received_bytes` を更新し、`EAGAIN` なら途中までのデータを保ったまま次の `EPOLLIN` を待ちます。

### 5. Syscall とハードウェア割り込みの関係

Syscallとハードウェア割り込みは別の入口です。`epoll_wait()` と `recv()` はアプリケーションがカーネルへ依頼するときの入口（システムコール）です。NICのIRQはデバイスがCPUへ非同期に知らせる入口です。IRQハンドラーが受信処理を進め、socketが読み込み可能になった結果として `epoll_wait()` が戻り、その後アプリが `recv()` を呼んでデータを受け取る、という関係です。

なお、パケットがすでに受信キューにある場合は、`epoll_wait()` は眠らずにすぐイベントを返すことがあります。また、NAPI busy pollingなど割り込みを使わずに受信処理を進める構成もあります。ここでの図は一般的なIRQ駆動の経路を示す概略です。

## まとめ

1. `O_NONBLOCK` はソケット操作が待ち続けないようにします。
2. `epoll_ctl` は監視したい fd とイベントを登録します。
3. `epoll_wait` は準備できた fd と `data.ptr` を返します。
4. アプリケーションは保存済み状態に従って処理を進め、まだ進められなければ戻って次の通知を待ちます。

## 参考資料

- [epoll(7)](https://man7.org/linux/man-pages/man7/epoll.7.html)
- [epoll_ctl(2)](https://man7.org/linux/man-pages/man2/epoll_ctl.2.html)
- [epoll_wait(2)](https://man7.org/linux/man-pages/man2/epoll_wait.2.html)
- [connect(2)](https://man7.org/linux/man-pages/man2/connect.2.html)
- [Linux Kernel Documentation: NAPI](https://docs.kernel.org/networking/napi.html)
- [Linux Kernel Documentation: Scaling in the Linux Networking Stack](https://docs.kernel.org/networking/scaling.html)
- [recv(2)](https://man7.org/linux/man-pages/man2/recv.2.html)
