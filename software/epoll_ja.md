# epoll と単一スレッド非同期実行の仕組み（C で学ぶ HTTP GET 同時実行）

> **⏱️ 所要時間**: 約 45 分
> **🎯 レベル**: Intermediate
> **💻 環境**: Linux（Ubuntu 22.04/24.04、WSL2、または Linux コンテナ）、`gcc` / `clang`、Go 1.23+

この教材では、Linux の `epoll` を使って **「3 本の HTTP GET リクエストを、たった 1 本の OS スレッド（`Threads: 1`）で同時に処理する」** 最小の C プログラムを通して、次の 3 点を徹底的に理解します。

1. なぜ `async` I/O は待ち時間にスレッドを消費しないのか
2. `fd` がシグナルされたとき、OS はどうやってスレッドを起こし、続きを実行するのか
3. その間、1 本のスレッドの中はどうなっているのか

> **💡 用語集**: この教材で登場する専門用語は [用語集](../infra/glossary_ja.md) も参照してください。

## ゴール

`epoll` を使った単一スレッド非同期 I/O の仕組みを、カーネルの待機キューから C 言語の `ev.data.ptr`（ヒープ上の状態機械ポインタ）の再開まで一気通貫で説明でき、手元でコンパイル・実行・`strace` 観測できるようになります。

```mermaid
sequenceDiagram
    participant App as C アプリ (Threads: 1)
    participant EP as カーネル eventpoll (rbr / rdllist / wq)
    participant Sock as カーネル Socket (sk_receive_queue + wait_queue)
    participant Srv as Go テストサーバー (/fake1/N)

    App->>Sock: connect(fd) with O_NONBLOCK -> EINPROGRESS
    App->>EP: epoll_ctl(ADD, fd, EPOLLOUT, ev.data.ptr=req)
    EP->>Sock: ep_poll_callback を Sock の wait_queue に登録
    Note over App: req はヒープ上の struct HttpReq（スレッド不要）

    App->>EP: epoll_wait(epfd) -> rdllist 空なら 1 スレッドで sleep (CPU 0%)
    Srv-->>Sock: N 秒スリープ後に HTTP 応答を送信
    Sock->>EP: sk_data_ready() -> ep_poll_callback 発火
    EP->>EP: epitem を rdllist へ追加
    EP-->>App: eventpoll.wq を wake_up() (TASK_RUNNING へ復帰)

    EP-->>App: events[i].data.ptr (= req) を返却
    App->>App: req->state を見て step_req(req) で続きを実行
    App->>Sock: recv(fd) -> EAGAIN なら req->recv_buf を残して return
```

**この教材で理解すること:**

1. **待ち時間にスレッドを消費しない理由**: `O_NONBLOCK` により `connect()` や `recv()` は待たずに即座に戻る。待機中のリクエストは OS スレッド（数 MB のスタック）ではなく、ヒープ上の小さな `struct HttpReq` として保持される。
2. **OS による起床と継続実行**: ソケットの `wait_queue` に仕込まれた `ep_poll_callback` が `rdllist` と `eventpoll.wq` を起こし、`epoll_wait()` が登録時のポインタ `ev.data.ptr` をそのまま返すことで、ユーザー空間が続き（`step_req`）を実行する。
3. **1 本のスレッドの中身**: 1 本のスレッドが `epoll_wait()` と短い状態遷移関数 `step_req()` を交互に回すだけで、3 秒かかる `/fake1/3` を待っている間に `/fake1/1`（1 秒）と `/fake1/2`（2 秒）を先に完了させる。

---

## 前提条件

- [ ] Linux 環境（`<sys/epoll.h>` を使用するため、Ubuntu / WSL2 / Linux コンテナ等）
- [ ] `gcc` または `clang`、`make`
- [ ] Go 1.23+（テスト用ローカル HTTP サーバー `server/` の起動に使用）

この教材のコードは [`software/assets/epoll/`](assets/epoll/) にあります。

```bash
cd software/assets/epoll
ls -la
# 期待される結果:
# Makefile  README.md  epoll_http.c  server/
```

---

## 仕組みの深掘り：なぜ 1 スレッドで複数 HTTP GET が回るのか

### 1. ブロッキング I/O がスレッドを消費する理由と、async が消費しない理由

#### ブロッキング I/O の場合

通常のブロッキングソケットで `connect()` や `recv()` を呼ぶと、相手からの応答が届くまでカーネルは呼び出しスレッドを `TASK_INTERRUPTIBLE`（スリープ状態）にしてソケットの待機キューへ繋ぎ、`schedule()` で別スレッドへ切り替えます。

**「HTTP の応答待ちのあいだの途中経過（どこまで送受信したか）」を OS スレッドのコールスタックに預けている**ため、3 本の HTTP GET を同時に進めるには 3 本のスレッド（1 万本なら 1 万本のスレッドと数 GB のスタック）を眠らせたまま維持する必要があります。

#### 非同期 I/O（`O_NONBLOCK` + `epoll`）の場合

`fcntl(fd, F_SETFL, O_NONBLOCK)` を付けた `fd` では、カーネルはスレッドを眠らせません。

- `connect()` がすぐ完了しないとき → 即座に `-1`（`errno = EINPROGRESS`）を返す。
- `recv()` 時に受信バッファが空のとき → 即座に `-1`（`errno = EAGAIN` / `EWOULDBLOCK`）を返す。

途中経過（`state`, `send_off`, `recv_buf`）は **ヒープ上の `struct HttpReq`** に置き、`EAGAIN` が出たら関数から `return` してスレッドを手放します。そのため待機中のリクエストごとに OS スレッドを 1 本も消費しません。

| カーネル内構造体 (`eventpoll`) | データ構造               | 役割                                             | 計算量                     |
| :----------------------------- | :----------------------- | :----------------------------------------------- | :------------------------- |
| `rbr`                          | 赤黒木（Red-Black Tree） | 監視対象 `fd`（`epitem`）の登録・変更・削除      | $O(\log N)$                |
| `rdllist`                      | 双方向連結リスト         | イベントが発火した `epitem` だけを並べる         | $O(1)$（1 イベントあたり） |
| `wq`                           | 待機キュー               | `epoll_wait()` で眠っている 1 本のスレッドを保持 | 起床対象のみ通知           |

---

### 2. fd がシグナルされたとき、OS はどうやってスレッドを起こすのか

1. **登録（`epoll_ctl(ADD)`）**: カーネルは `eventpoll.rbr` に `epitem` を追加すると同時に、対象ソケットの `wait_queue` にコールバック関数 **`ep_poll_callback`** を登録します。このとき `ev.data.ptr = req`（ヒープ上の構造体ポインタ）も `epitem` に保存されます。
2. **待機（`epoll_wait()`）**: 1 本のスレッドが `epoll_wait()` を呼ぶと、`rdllist` が空ならスレッドを `eventpoll.wq` に繋いで `TASK_INTERRUPTIBLE` へ移し、`schedule()` を呼びます（CPU 使用率 0%）。
3. **シグナル到着〜起床**: サーバーから TCP パケットが届くと、NIC 割り込み → NAPI softirq → ソケットの `sk_receive_queue` へデータ追加 → `sk_data_ready()` がソケットの `wait_queue` 経由で **`ep_poll_callback`** を呼びます。
4. **配列追加とスレッド起床**: `ep_poll_callback` は該当 `epitem` を `eventpoll.rdllist` に追加し、`eventpoll.wq` を `wake_up()` して眠っていた 1 本のスレッドを `TASK_RUNNING` へ戻します。
5. **ユーザー空間への返却**: 再開した `epoll_wait()` は `rdllist` にある準備完了イベントだけを `events[]` にコピーして戻します。

**ここで重要なのは、カーネルは C の関数名も「続き」の意味も一切知らないという点です。** カーネルは登録時に渡された `ev.data.ptr` をそのまま返してくるだけです。ユーザー空間のループは次の 2 行で「続き」を再開します。

```c
struct HttpReq *req = (struct HttpReq *)events[i].data.ptr;
step_req(epfd, req, events[i].events, &active, &t0);
```

---

### 3. 1 本のスレッドの中で「続き」が実行される仕組み

C の `epoll_http.c` では、プロセス全体で **OS スレッドが文字通り 1 本（`Threads: 1`）** しか存在しません。その中で 3 本の HTTP GET（`/fake1/3`、`/fake1/1`、`/fake1/2`）がどうやって同時進行するかを追います。

```text
[1本の OS スレッドのコールスタック]
main()
  └─ while (active > 0):
       ├─ epoll_wait(epfd, events, 3, -1)   <-- どれか1つでも届くまで sleep
       └─ for (i = 0; i < n; i++):
            └─ step_req(events[i].data.ptr) <-- 数マイクロ秒で必ず return する
                 ├─ ST_CONNECTING: SO_ERROR 確認 -> ST_WRITING
                 ├─ ST_WRITING:    GET 送信 -> EPOLLIN へ変更 -> return
                 └─ ST_READING:    recv() -> EAGAIN ならそのまま return
```

Go のテストサーバー `server/main.go` は `/fake1/<seconds>` へのリクエストを受け取ると、指定秒数だけ `time.Sleep()` してから `200 OK` を返します。そのため C 側では次の順序で進みます。

1. `main()` が `/fake1/3`・`/fake1/1`・`/fake1/2` の 3 本すべてを `O_NONBLOCK` で開始し、それぞれ `GET` を送信して `EPOLLIN` 待ちに切り替え、関数を抜けて `epoll_wait()` で眠る（スレッドは 1 本、CPU 0%）。
2. 約 1 秒後、サーバーが `/fake1/1` の応答を返すと、OS が `epoll_wait()` を起こす。1 本のスレッドが `events[0].data.ptr` から `/fake1/1` の `HttpReq` を取り出して応答を読み切り完了する。
3. 同様に、約 2 秒後に `/fake1/2`、約 3 秒後に `/fake1/3` で再び OS に起こされて完了する（もし途中で分割到着して `EAGAIN` が返れば、`req->recv_buf` に途中データを残したまま `return` して次のイベントへ進む）。

直列に 1 本ずつ待てば `3 + 1 + 2 = 6 秒` かかりますが、1 本の OS スレッドで合計 **約 3 秒** で全件完了します。

---

### 4. Go ランタイム（`netpoller`）や `async/await` との対応

Rust の `async/await`、Node.js（libuv）、Go の `netpoller` も、OS との境界でやっていることはこの C コードと同じです。

| 役割               | この教材の C コード (`epoll_http.c`)                   | Go ランタイム (`netpoller` + G-P-M)                                      |
| :----------------- | :----------------------------------------------------- | :----------------------------------------------------------------------- |
| 多重化 syscall     | `epoll_create1` / `epoll_ctl` / `epoll_wait`           | `runtime/netpoll_epoll.go` が内部で自動実行                              |
| 待機中の状態保存先 | ヒープ上の `struct HttpReq` (`state`, `recv_buf`)      | ヒープ上の Goroutine `G`（最小 2KB スタック＋実行位置 PC）               |
| 継続の引き当て     | `events[i].data.ptr` から `HttpReq*` を直接取得        | `epoll_event.data` 経由で `pollDesc` → `goready(gp)`                     |
| `EAGAIN` 時の中断  | `handle_read()` から `return` して `epoll_wait` へ戻る | `internal/poll` が `gopark()` を呼び `G` を外して OS スレッド `M` を解放 |

実際、今回のテスト用サーバー `server/main.go` 側では Go の `net/http` が接続ごとに Goroutine を立てて `time.Sleep` していますが、その裏側でも Go ランタイムが `epoll` を使って同じ非同期待機を行っています。

---

## ステップ

### STEP 1: ソースコードの全体像を確認する

`software/assets/epoll` に移動し、`epoll_http.c` と `server/main.go` を確認します。

```bash
cd software/assets/epoll
wc -l epoll_http.c server/main.go
# 期待される結果:
#   258 epoll_http.c
#    44 server/main.go
#   302 total
```

`epoll_http.c` の中心は `start_get()`、`handle_write()`、`handle_read()`、`step_req()` と `main()` の `while (active > 0)` ループだけです。サーバー側も `server/main.go` の `fakeHandler()` が `/fake1/<seconds>` をパースして `time.Sleep()` するだけの簡潔な構成です。

```bash
make test
# 期待される結果:
# cd server && go test -race -v ./...
# === RUN   TestFakeHandler
# --- PASS: TestFakeHandler (0.01s)
# PASS
# ok  	github.com/sokoide/workshop/software/assets/epoll/server	...
```

#### ✅ Checkpoint

- [ ] `start_get()` が `O_NONBLOCK` 設定・`connect()`・`ev.data.ptr = req` 登録を行っていることを確認した
- [ ] `server/main.go` の `fakeHandler` が `/fake1/<seconds>` で指定秒数スリープして応答を返すことを確認した
- [ ] 確認問題: `epoll_http.c` で `ev.data.ptr = req` ではなく固定のローカル変数 `&req` のアドレスを渡すと何が起きるか？（ヒント・解答例: `start_get()` を抜けた時点で無効なスタックアドレスを指すダングリングポインタになり、`epoll_wait()` 後の `step_req()` が未定義動作になる）

---

### STEP 2: ビルドして 3 本の HTTP GET を 1 スレッドで同時実行する

`make run` を実行します。内部で Go サーバー（`127.0.0.1:18080`）を起動し、`epoll_http` をコンパイルして `/fake1/3`・`/fake1/1`・`/fake1/2` へ同時に HTTP GET を投げます。

```bash
make run
# 期待される結果（時刻・wakeups・ポインタアドレスは環境により異なります）:
# Process Threads:	1
# [start]  /fake1/3       fd=4 ptr=0x... (EINPROGRESS -> wait EPOLLOUT)
# [start]  /fake1/1       fd=5 ptr=0x... (EINPROGRESS -> wait EPOLLOUT)
# [start]  /fake1/2       fd=6 ptr=0x... (EINPROGRESS -> wait EPOLLOUT)
# [   0ms] /fake1/3       sent GET -> switched to EPOLLIN (yield to loop)
# [   0ms] /fake1/1       sent GET -> switched to EPOLLIN (yield to loop)
# [   0ms] /fake1/2       sent GET -> switched to EPOLLIN (yield to loop)
# [1002ms] /fake1/1       DONE (wakeups=2, yields=0) body=ok path=/fake1/1 slept=1s
# [2002ms] /fake1/2       DONE (wakeups=2, yields=0) body=ok path=/fake1/2 slept=2s
# [3002ms] /fake1/3       DONE (wakeups=2, yields=0) body=ok path=/fake1/3 slept=3s
# Total elapsed: 3002ms (all 3 requests completed on 1 OS thread)
```

出力から次の事実が確認できます。

1. `Process Threads: 1`: OS スレッドはプロセス全体で本当に 1 本だけ。
2. `[0ms]` で 3 本すべて `GET` 送信を終えて `EPOLLIN` 待ち（`epoll_wait` でスリープ）に入る。
3. `/fake1/3` が完了を待っているあいだに、同じ 1 本のスレッドが **`/fake1/1` (1s) → `/fake1/2` (2s) → `/fake1/3` (3s)** の順に起こされて処理し、総経過時間は `3 + 1 + 2 = 6s` ではなく **約 3 秒** になる。

#### ✅ Checkpoint

- [ ] `Process Threads: 1` が出力されたことを確認した
- [ ] `/fake1/1` → `/fake1/2` → `/fake1/3` の順に完了し、合計時間が約 3 秒（6 秒ではない）であることを確認した
- [ ] 確認問題: もし 3 本をブロッキングソケットで 1 スレッドのまま順番に実行した場合、合計時間と完了順序はどうなるか？（ヒント・解答例: `/fake1/3` が終わるまで `/fake1/1` を開始できないため、`3 -> 1 -> 2` の順で合計約 6 秒かかる）

---

### STEP 3: `strace` でカーネル境界の `epoll` システムコールを観測する

実際にカーネルへどのシステムコールが飛んでいるか、`strace` で確認します。ターミナルを 2 つに分けると見やすくなります。

ターミナル 1（Go テストサーバー起動）:

```bash
cd software/assets/epoll/server
go run . 127.0.0.1:18080
# 期待される結果:
# 2026/... listening on http://127.0.0.1:18080
```

ターミナル 2（`strace` 付きで `epoll_http` を実行）:

```bash
cd software/assets/epoll
strace -e trace=epoll_create1,epoll_ctl,epoll_wait,epoll_pwait,connect,recvfrom ./epoll_http
# 期待される結果（抜粋）:
# epoll_create1(EPOLL_CLOEXEC)            = 3
# connect(4, ..., 16)                     = -1 EINPROGRESS (Operation now in progress)
# epoll_ctl(3, EPOLL_CTL_ADD, 4, {events=EPOLLOUT, data={u32=..., u64=...}}) = 0
# ...
# epoll_wait(3, [{events=EPOLLOUT, ...}], 3, -1) = 3
# epoll_ctl(3, EPOLL_CTL_MOD, 4, {events=EPOLLIN, ...}) = 0
# ...
# epoll_wait(3, [{events=EPOLLIN, ...}], 3, -1) = 1
# recvfrom(5, "HTTP/1.1 200 OK\r\n...", 4095, 0, NULL, NULL) = ...
# recvfrom(5, "", 3959, 0, NULL, NULL)    = 0
```

ターミナル 1 の Go サーバーを `Ctrl+C` で止めてください。

#### ✅ Checkpoint

- [ ] `connect` が `-1 EINPROGRESS` で即座に戻っていることを確認した
- [ ] 3 本分の `EPOLLIN` 切り替え後に `epoll_wait(..., -1)` でスリープし、1 秒ごとに 1 件ずつ返ってくることを確認した

---

## まとめとトレードオフ

1. **Level-Triggered (LT) と Edge-Triggered (ET)**:
   - `epoll_http.c` はデフォルトの LT モードを使っています。もし `EPOLLET` を付ける場合は、1 回の起床で必ず `EAGAIN` が出るまで `recv()` / `send()` をループで回し切る必要があります（今回は `while` / `for (;;)` で `EAGAIN` まで回しているため ET でも動く構造になっています）。
2. **`getaddrinfo()` と TLS の注意点**:
   - この教材では `127.0.0.1` の平文 HTTP に絞りました。実務の C コードでドメイン名解決を行う場合、標準の `getaddrinfo()` は **同期ブロッキング** なので 1 スレッドイベントループを止めます（`c-ares` や別スレッドオフロードが必要）。TLS も OpenSSL の `SSL_ERROR_WANT_READ` / `WANT_WRITE` 状態遷移が加わります。
3. **`close(fd)` の前に `EPOLL_CTL_DEL` を呼ぶ理由**:
   - `epoll` は `fd` 番号ではなくカーネル内の `struct file` を監視します。`dup()` 等で同じファイル記述を参照する別 `fd` が残っている場合、`close(fd)` だけでは `epoll` から外れません。`finish_req()` のように `EPOLL_CTL_DEL` の後に `close(fd)` するのが安全です。

---

## 学んだこと

- ブロッキング I/O が待機中に OS スレッドとスタックを占有するのに対し、`O_NONBLOCK` + ヒープ上の `struct HttpReq` では待機中のスレッド消費が 0 になること
- `epoll_ctl(ADD)` がソケットの `wait_queue` に `ep_poll_callback` を登録し、データ到着時に `rdllist` 追加と `eventpoll.wq` 起床を行うカーネル内部の仕組み
- カーネルが返す `events[i].data.ptr` を使ってユーザー空間がヒープ上の状態機械ポインタを取り戻し、`step_req()` で続きを実行する仕組み
- たった 1 本の OS スレッド（`Threads: 1`）でも `/fake1/3`・`/fake1/1`・`/fake1/2` を同時に待機して約 3 秒で完了できること

---

## トラブルシューティング

| 症状                                            | 原因                                                                         | 対処                                                                                        |
| :---------------------------------------------- | :--------------------------------------------------------------------------- | :------------------------------------------------------------------------------------------ |
| `sys/epoll.h: No such file or directory` が出る | macOS 等の非 Linux 環境でビルドしている                                      | `epoll` は Linux 専用システムコールのため、Linux ホスト・WSL2・Linux コンテナ内でビルドする |
| `connect: Connection refused` が出る            | Go サーバーが起動していない、またはポート `18080` が別プロセスと競合している | `make run` を使うか、ポート `18080` が空いているか確認する                                  |
| 合計時間が 6 秒（3 + 1 + 2）かかってしまう      | `O_NONBLOCK` が外れており `recv()` でスレッドが寝ている                      | `fcntl(fd, F_SETFL, flags \| O_NONBLOCK)` が失敗していないか確認する                        |

---

## 片付け

ビルド生成物（`epoll_http` と `server/fake_server`）を削除します。

```bash
cd software/assets/epoll
make clean
# 期待される結果:
# rm -f epoll_http server/fake_server
```

---

## 参考文献

- [Linux Programmer's Manual: epoll(7)](https://man7.org/linux/man-pages/man7/epoll.7.html)
- [Linux Programmer's Manual: epoll_ctl(2)](https://man7.org/linux/man-pages/man2/epoll_ctl.2.html)
- [Linux Programmer's Manual: epoll_wait(2)](https://man7.org/linux/man-pages/man2/epoll_wait.2.html)
- [Linux Programmer's Manual: connect(2) — EINPROGRESS](https://man7.org/linux/man-pages/man2/connect.2.html)
