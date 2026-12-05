# How epoll and Single-Threaded Async Execution Work (Concurrent HTTP GETs in C)

> **⏱️ Estimated Time**: Approx. 45 minutes
> **🎯 Level**: Intermediate
> **💻 Environment**: Linux (Ubuntu 22.04/24.04, WSL2, or a Linux container), `gcc` or `clang`, Go 1.23+

This workshop uses a minimal C program that executes **three concurrent HTTP GET requests on a single OS thread (`Threads: 1`)** with Linux `epoll` to explain three core questions:

1. Why `async` I/O consumes no per-connection OS threads while waiting
2. How the OS wakes up a sleeping thread when an `fd` is signaled and executes the continuation
3. What actually happens inside that single thread

> **💡 Glossary**: See the [Glossary](../infra/glossary_en.md) for general technical terms referenced across workshops.

## Goal

Understand the complete path of single-threaded `epoll` async I/O—from kernel wait queues to resuming a heap-allocated state machine via `ev.data.ptr` in C—and observe it by compiling, running, and `strace`-ing the code.

```mermaid
sequenceDiagram
    participant App as C App (Threads: 1)
    participant EP as Kernel eventpoll (rbr / rdllist / wq)
    participant Sock as Kernel Socket (sk_receive_queue + wait_queue)
    participant Srv as Go Test Server (/fake1/N)

    App->>Sock: connect(fd) with O_NONBLOCK -> EINPROGRESS
    App->>EP: epoll_ctl(ADD, fd, EPOLLOUT, ev.data.ptr=req)
    EP->>Sock: Attach ep_poll_callback to Sock wait_queue
    Note over App: req is a heap struct HttpReq (no thread needed)

    App->>EP: epoll_wait(epfd) -> rdllist empty, sleep on 1 thread (0% CPU)
    Srv-->>Sock: Sleep N seconds, then send HTTP response
    Sock->>EP: sk_data_ready() -> invoke ep_poll_callback
    EP->>EP: Append epitem to rdllist
    EP-->>App: wake_up() eventpoll.wq (back to TASK_RUNNING)

    EP-->>App: Return events[i].data.ptr (= req)
    App->>App: Inspect req->state and run step_req(req)
    App->>Sock: recv(fd) -> on EAGAIN keep req->recv_buf and return
```

**What you will understand:**

1. **Why waiting consumes no threads**: With `O_NONBLOCK`, `connect()` and `recv()` return immediately instead of sleeping. Each waiting request sits in a small heap struct (`struct HttpReq`) rather than a sleeping OS thread with a multi-megabyte stack.
2. **How the OS wakes and resumes continuations**: `ep_poll_callback` attached to the socket's `wait_queue` populates `rdllist` and wakes `eventpoll.wq`. Then `epoll_wait()` returns the `ev.data.ptr` pointer you registered, letting user space resume `step_req`.
3. **Inside the single thread**: One thread alternates between `epoll_wait()` and short `step_req()` calls, completing `/fake1/1` (1s) and `/fake1/2` (2s) while `/fake1/3` (3s) is still sleeping on the server.

---

## Prerequisites

- [ ] Linux environment (`<sys/epoll.h>` is Linux-specific; Ubuntu, WSL2, or a Linux container)
- [ ] `gcc` or `clang`, and `make`
- [ ] Go 1.23+ (used to run the local test HTTP server `server/`)

The code for this workshop lives in [`software/assets/epoll/`](assets/epoll/).

```bash
cd software/assets/epoll
ls -la
# Expected output:
# Makefile  README.md  epoll_http.c  server/
```

---

## Deep Dive: How 1 Thread Runs Concurrent HTTP GETs with epoll

### 1. Why Blocking I/O Consumes Threads While Async Does Not

#### Blocking I/O

When a thread calls blocking `connect()` or `recv()` and the peer has not responded yet, the kernel transitions that thread to `TASK_INTERRUPTIBLE` (sleeping), appends it to the socket's wait queue, and calls `schedule()` to switch to another thread.

Because **in-flight progress ("where in the HTTP exchange am I?") lives on the OS thread's call stack**, running 3 concurrent HTTP GETs requires 3 sleeping threads (and 10,000 concurrent requests would tie up 10,000 threads and gigabytes of stack memory).

#### Non-Blocking Async I/O (`O_NONBLOCK` + `epoll`)

With `fcntl(fd, F_SETFL, O_NONBLOCK)`, the kernel never puts the calling thread to sleep:

- When `connect()` cannot finish immediately -> it returns `-1` with `errno = EINPROGRESS`.
- When `recv()` sees an empty receive buffer -> it returns `-1` with `errno = EAGAIN` (or `EWOULDBLOCK`).

Progress (`state`, `send_off`, `recv_buf`) lives in a **heap-allocated `struct HttpReq`**, and the handler simply `return`s on `EAGAIN`, releasing the thread. Waiting requests consume zero per-request OS threads.

| Kernel Structure (`eventpoll`) | Data Structure     | Role                                                     | Complexity             |
| :----------------------------- | :----------------- | :------------------------------------------------------- | :--------------------- |
| `rbr`                          | Red-Black Tree     | Stores monitored `fd` entries (`epitem`) for add/mod/del | $O(\log N)$            |
| `rdllist`                      | Doubly-Linked List | Holds only the `epitem` entries that are ready           | $O(1)$ per ready event |
| `wq`                           | Wait Queue         | Holds the single thread sleeping inside `epoll_wait()`   | Wakes only waiters     |

---

### 2. How the OS Wakes Up the Thread When an fd Is Signaled

1. **Registration (`epoll_ctl(ADD)`)**: The kernel inserts an `epitem` into `eventpoll.rbr` and attaches **`ep_poll_callback`** to the target socket's `wait_queue`. Your `ev.data.ptr = req` pointer is stored on that `epitem`.
2. **Sleeping (`epoll_wait()`)**: The single thread calls `epoll_wait()`. When `rdllist` is empty, the kernel adds this thread to `eventpoll.wq`, sets its state to `TASK_INTERRUPTIBLE`, and calls `schedule()` (0% CPU usage).
3. **Packet Arrival & Callback**: When TCP data arrives from the server, a NIC interrupt -> NAPI softirq -> `sk_receive_queue` append -> `sk_data_ready()` invokes **`ep_poll_callback`** via the socket's `wait_queue`.
4. **Queueing & Wakeup**: `ep_poll_callback` appends the `epitem` to `eventpoll.rdllist` and calls `wake_up()` on `eventpoll.wq`, moving the sleeping thread back to `TASK_RUNNING`.
5. **Returning to User Space**: `epoll_wait()` copies only the ready items from `rdllist` into `events[]` and returns.

**Crucially, the Linux kernel knows nothing about C functions or continuations.** It simply hands back the `ev.data.ptr` pointer you provided earlier. User space resumes the continuation in two lines:

```c
struct HttpReq *req = (struct HttpReq *)events[i].data.ptr;
step_req(epfd, req, events[i].events, &active, &t0);
```

---

### 3. How One Thread Executes Continuations Across Tasks

In `epoll_http.c`, the entire process literally has **one OS thread (`Threads: 1`)**. Here is how three HTTP GET requests (`/fake1/3`, `/fake1/1`, `/fake1/2`) make concurrent progress inside it:

```text
[Call stack of the 1 OS thread]
main()
  └─ while (active > 0):
       ├─ epoll_wait(epfd, events, 3, -1)   <-- Sleeps until any socket is ready
       └─ for (i = 0; i < n; i++):
            └─ step_req(events[i].data.ptr) <-- Always returns in microseconds
                 ├─ ST_CONNECTING: check SO_ERROR -> ST_WRITING
                 ├─ ST_WRITING:    send GET -> switch to EPOLLIN -> return
                 └─ ST_READING:    recv() -> on EAGAIN, return immediately
```

The Go test server `server/main.go` handles `/fake1/<seconds>` by calling `time.Sleep()` for that duration and returning `200 OK`. On the C side:

1. `main()` starts `/fake1/3`, `/fake1/1`, and `/fake1/2` with `O_NONBLOCK`, sends each `GET` request, switches all three fds to `EPOLLIN`, unwinds its call stack, and sleeps inside `epoll_wait()` (1 thread, 0% CPU).
2. After ~1s, the server replies to `/fake1/1`. The OS wakes `epoll_wait()`, and the single thread pulls `/fake1/1`'s `HttpReq*` from `events[0].data.ptr` and completes it.
3. Similarly, `/fake1/2` wakes and finishes around ~2s, and `/fake1/3` wakes and finishes around ~3s (if a response arrives in chunks, `handle_read()` saves partial bytes in `req->recv_buf` and yields on `EAGAIN`).

Sequential blocking requests would take `3 + 1 + 2 = 6s`; on 1 OS thread with `epoll`, all three finish in **~3 seconds**.

---

### 4. Mapping to Go's Runtime (`netpoller`) and `async/await`

Rust `async/await`, Node.js (libuv), and Go's `netpoller` all perform the exact same OS-level dance underneath:

| Role                   | C Code in This Workshop (`epoll_http.c`)      | Go Runtime (`netpoller` + G-P-M)                        |
| :--------------------- | :-------------------------------------------- | :------------------------------------------------------ |
| Multiplexing Syscalls  | `epoll_create1` / `epoll_ctl` / `epoll_wait`  | Managed internally by `runtime/netpoll_epoll.go`        |
| Waiting State Storage  | Heap `struct HttpReq` (`state`, `recv_buf`)   | Heap-backed Goroutine `G` (2 KB initial stack + PC)     |
| Resolving Continuation | Cast `events[i].data.ptr` back to `HttpReq*`  | `epoll_event.data` -> `pollDesc` -> `goready(gp)`       |
| Yielding on `EAGAIN`   | `return` from `handle_read()` to `epoll_wait` | `internal/poll` calls `gopark()`, freeing OS thread `M` |

In fact, the Go test server `server/main.go` uses `net/http` (one goroutine per request calling `time.Sleep`), which relies on Go's `netpoller` (`epoll`) underneath as well.

---

## Steps

### STEP 1: Inspect the Source Files

Move to `software/assets/epoll` and check the size of `epoll_http.c` and `server/main.go`.

```bash
cd software/assets/epoll
wc -l epoll_http.c server/main.go
# Expected output:
#   258 epoll_http.c
#    44 server/main.go
#   302 total
```

`epoll_http.c` consists of just `start_get()`, `handle_write()`, `handle_read()`, `step_req()`, and the `while (active > 0)` loop in `main()`. The server is equally small: `fakeHandler()` parses `/fake1/<seconds>` and calls `time.Sleep()`.

```bash
make test
# Expected output:
# cd server && go test -race -v ./...
# === RUN   TestFakeHandler
# --- PASS: TestFakeHandler (0.01s)
# PASS
# ok  	github.com/sokoide/workshop/software/assets/epoll/server	...
```

#### ✅ Checkpoint

- [ ] Verified `start_get()` configures `O_NONBLOCK`, calls `connect()`, and sets `ev.data.ptr = req`
- [ ] Verified `fakeHandler` in `server/main.go` sleeps for the requested `/fake1/<seconds>` and returns `200 OK`
- [ ] Check question: What happens if you assign a stack-local `&req` address to `ev.data.ptr` inside `start_get()`? (Hint/sample answer: Once `start_get()` returns, that stack pointer becomes dangling, leading to undefined behavior when `epoll_wait()` returns it to `step_req()`)

---

### STEP 2: Build and Run 3 Concurrent HTTP GETs on 1 Thread

Run `make run`. It starts the Go server on `127.0.0.1:18080`, builds `epoll_http`, and sends concurrent GET requests to `/fake1/3`, `/fake1/1`, and `/fake1/2`.

```bash
make run
# Expected output (timings, wakeups, and pointer addresses vary by environment):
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

Observe three key facts in the output:

1. `Process Threads: 1`: Literally one OS thread exists in the entire process.
2. At `[0ms]`, all three requests finish sending `GET` and switch to `EPOLLIN` (sleeping in `epoll_wait`).
3. While `/fake1/3` is still waiting on the server, the same single thread wakes up for **`/fake1/1` (1s) -> `/fake1/2` (2s) -> `/fake1/3` (3s)**, finishing everything in ~3s instead of `3 + 1 + 2 = 6s`.

#### ✅ Checkpoint

- [ ] Observed `Process Threads: 1`
- [ ] Confirmed `/fake1/1` -> `/fake1/2` -> `/fake1/3` completion order and ~3s total elapsed time (not ~6s)
- [ ] Check question: How long would the three requests take and in what order would they finish if run sequentially with blocking sockets on 1 thread? (Hint/sample answer: `3 -> 1 -> 2` taking ~6s total, because `/fake1/1` cannot start until `/fake1/3` completes)

---

### STEP 3: Trace Kernel `epoll` Syscalls with `strace`

Use two terminals to inspect the raw syscalls crossing the kernel boundary.

Terminal 1 (start the Go test server):

```bash
cd software/assets/epoll/server
go run . 127.0.0.1:18080
# Expected output:
# 2026/... listening on http://127.0.0.1:18080
```

Terminal 2 (trace `epoll_http`):

```bash
cd software/assets/epoll
strace -e trace=epoll_create1,epoll_ctl,epoll_wait,epoll_pwait,connect,recvfrom ./epoll_http
# Expected output (excerpt):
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

Stop the Go server in Terminal 1 with `Ctrl+C`.

#### ✅ Checkpoint

- [ ] Observed `connect` returning `-1 EINPROGRESS` immediately
- [ ] Observed `epoll_wait(..., -1)` sleeping after switching all three sockets to `EPOLLIN`, then waking once per second as responses arrive

---

## Trade-offs and Edge Cases

1. **Level-Triggered (LT) vs Edge-Triggered (ET)**:
   - `epoll_http.c` uses default LT mode. If you add `EPOLLET`, each wakeup must drain `recv()` / `send()` all the way until `EAGAIN` (this example already loops until `EAGAIN`, which is ET-safe).
2. **`getaddrinfo()` and TLS Caveats**:
   - This workshop targets `127.0.0.1` over plain HTTP. Standard glibc `getaddrinfo()` is **synchronous/blocking** and would stall the single-threaded event loop (real C apps use `c-ares` or worker threads), and TLS adds OpenSSL's `SSL_ERROR_WANT_READ` / `WANT_WRITE` state machine.
3. **Call `EPOLL_CTL_DEL` Before `close(fd)`**:
   - Linux `epoll` monitors the underlying kernel `struct file`, not the integer `fd`. If another descriptor duplicated via `dup()`/`fork()` still references that `struct file`, `close(fd)` alone does not remove it from `epoll`. Calling `EPOLL_CTL_DEL` first—as `finish_req()` does—avoids stale events.

---

## What you learned

- Why blocking I/O ties up an OS thread and stack per waiting request, while `O_NONBLOCK` + heap-allocated `struct HttpReq` consumes zero threads while waiting
- How `epoll_ctl(ADD)` attaches `ep_poll_callback` to the socket's wait queue, and how arriving packets populate `rdllist` and wake `eventpoll.wq`
- How `epoll_wait()` returns `events[i].data.ptr` so user space can resume the exact heap state machine (`step_req()`)
- How a single OS thread (`Threads: 1`) completes `/fake1/3`, `/fake1/1`, and `/fake1/2` concurrently in ~3s instead of ~6s

---

## Troubleshooting

| Symptom                                      | Cause                                                             | Fix                                                                                  |
| :------------------------------------------- | :---------------------------------------------------------------- | :----------------------------------------------------------------------------------- |
| `sys/epoll.h: No such file or directory`     | Building on macOS or another non-Linux OS                         | `epoll` is Linux-only; build and run inside a Linux host, WSL2, or a Linux container |
| `connect: Connection refused`                | Go server is not running or port `18080` is busy                  | Use `make run` or verify port `18080` is free                                        |
| Requests take ~6s (`3 + 1 + 2`) sequentially | `O_NONBLOCK` is not enabled, causing `recv()` to block the thread | Check that `fcntl(fd, F_SETFL, flags \| O_NONBLOCK)` succeeded                       |

---

## Cleanup

Remove the compiled `epoll_http` and `server/fake_server` binaries:

```bash
cd software/assets/epoll
make clean
# Expected output:
# rm -f epoll_http server/fake_server
```

---

## References

- [Linux Programmer's Manual: epoll(7)](https://man7.org/linux/man-pages/man7/epoll.7.html)
- [Linux Programmer's Manual: epoll_ctl(2)](https://man7.org/linux/man-pages/man2/epoll_ctl.2.html)
- [Linux Programmer's Manual: epoll_wait(2)](https://man7.org/linux/man-pages/man2/epoll_wait.2.html)
- [Linux Programmer's Manual: connect(2) — EINPROGRESS](https://man7.org/linux/man-pages/man2/connect.2.html)
