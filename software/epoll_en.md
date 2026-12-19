# Learning Asynchronous I/O with epoll (C HTTP Client)

> **⏱️ Time**: About 45 minutes
> **🎯 Level**: Intermediate
> **💻 Environment**: Linux, `gcc` or `clang`, Go 1.23+, and curl

This workshop walks through a C program that waits for three HTTP requests at the same time on one OS thread. The goal is not to build a general HTTP client. It is to connect two layers into one clear story:

1. How the application uses `epoll` and nonblocking sockets to resume work from saved state.
2. How the OS and hardware—NIC, driver, interrupts, TCP/IP stack, and system calls—cooperate to deliver incoming network bytes to the application.

## Goal

- Explain why `O_NONBLOCK` makes socket operations return immediately instead of sleeping.
- Trace `epoll_create1`, `epoll_ctl`, and `epoll_wait`, and see how `event.data.ptr` maps a ready socket back to its request state.
- Save progress and wait for the next event when `send()` or `recv()` cannot finish in one call.
- Explain how a packet travels from the NIC through the Network Driver, interrupts (IRQ / NAPI), and the TCP/IP protocol stack into kernel memory, and how `epoll_wait()` and `recv()` hand that data to user space.

## Setup and Run

The sample lives in [`software/assets/epoll/`](assets/epoll/). The raw `epoll` labs require Linux. The optional Libevent example below also runs on macOS. For Windows I/O Completion Ports (IOCP), use the linked follow-up. Keep the two models distinct: a socket can become readable before the application issues `recv()`, or the application can issue a read first and receive a completion later. The [epoll, kqueue, and IOCP follow-up](async_io_en.md) uses the same frame to compare these two notification models.

```bash
cd software/assets/epoll
make test
make run
# Expected output:
# /fake1/1: ok path=/fake1/1 slept=1s
# /fake1/2: ok path=/fake1/2 slept=2s
# /fake1/3: ok path=/fake1/3 slept=3s
```

`make run` starts the Go test server ([`server/main.go`](assets/epoll/server/main.go)) and builds and runs the C client. Although the client starts requests in the order `/fake1/3`, `/fake1/1`, `/fake1/2`, on a lightly loaded host the responses typically print in `/fake1/1` -> `/fake1/2` -> `/fake1/3` order because the server sleeps for the number of seconds in each path.

## Trace One Request First

| Stage      | What happens                                                                      | What the application does next                                                                        |
| ---------- | --------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| Connecting | If the connection is not immediate, nonblocking `connect()` returns `EINPROGRESS` | Wait for writability, then check `SO_ERROR` to determine whether the connection succeeded             |
| Sending    | `send()` may accept only part of the request                                      | Remember the number of bytes sent and send the remainder                                              |
| Receiving  | `epoll_wait()` reports readability                                                | Call `recv()`. Append to the buffer at `received_bytes`. On `EAGAIN`, keep those bytes and wait again |
| Finishing  | `recv()` returns 0: the peer closed this stream                                   | Find the header/body separator in the accumulated bytes, print the body and close this socket         |

There is **no incremental HTTP parser** here. The client buffers the entire response and looks for `\r\n\r\n` only at EOF. EOF ends the response in this controlled close-delimited exercise, not every HTTP exchange; a socket error aborts the demo rather than recovering one request.

**Predict before running:** When the first socket becomes readable at one second, are the other two responses already complete? `epoll_wait()` returns events, not the response body. Readiness does not guarantee a read of the requested size or a complete HTTP response.

## Whole Flow

### Why One Thread Can Wait for Three Requests at Once

With blocking I/O executed sequentially, three requests take the sum of all server waits (`3s + 1s + 2s ≈ 6s`), because the single thread sleeps inside `recv()` for each request in turn.

```text
Blocking (1 thread, sequential): ~6s
  /fake1/3 [send -> wait 3s -> recv]
                                    /fake1/1 [send -> wait 1s -> recv]
                                                                      /fake1/2 [send -> wait 2s -> recv]

Async with epoll (1 thread, concurrent): ~3s
  t=0s: all 3 start connect() and register EPOLLOUT, then call epoll_wait()
        -> when writable, epoll_wait() returns -> send(), switch to EPOLLIN, call epoll_wait() again
  t=1s: /fake1/1 reply arrives -> epoll_wait() returns -> recv() finishes
  t=2s: /fake1/2 reply arrives -> epoll_wait() returns -> recv() finishes
  t=3s: /fake1/3 reply arrives -> epoll_wait() returns -> recv() finishes
```

`main()` keeps one `struct Request` per request. Each entry stores the next action and the byte offsets, so an event can resume the request where it stopped.

```text
main
  ├─ epoll_create1: create the event collection (monitoring container)
  ├─ start_request × 3: create sockets, start connect(), register writable events
  └─ while (active > 0)
       ├─ epoll_wait: wait for a ready socket instead of busy-polling
       └─ handle_event: use the returned data.ptr to advance that socket's state
```

## Reading the C Code

The code is [`epoll_http.c`](assets/epoll/epoll_http.c). Rather than reading top to bottom, learn the three `epoll` system calls first, then walk through the five parts of the program in order.

### Three epoll system calls

| Call               | Role in this client                                                                                                       |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------- |
| `epoll_create1(0)` | Creates the monitoring fd passed to the other two calls.                                                                  |
| `epoll_ctl()`      | Adds a socket (ADD), switches interest from writable to readable (MOD), and removes the registration on completion (DEL). |
| `epoll_wait()`     | Fills an array with events for ready sockets and returns the number of entries.                                           |

### Program Flow (1–5)

#### 1. `struct Request` and Its States

```c
enum RequestState { CONNECTING, WRITING, READING, DONE };
```

The state tells `handle_event()` what to do next when an event fires:

- `CONNECTING`: verify whether the nonblocking `connect()` succeeded.
- `WRITING`: send the HTTP request bytes.
- `READING`: read the HTTP response bytes.
- `DONE`: this request is finished.

`sent_bytes` and `received_bytes` record byte offsets. Even if `send()` or `recv()` handles only part of the data, the next event resumes from the saved offset.

#### 2. `start_request()` — Register a Socket

1. Take the address of the corresponding `Request` in the array owned by `main()`.
2. `socket()` creates a TCP socket.
3. `fcntl()` sets `O_NONBLOCK`. From this point on, `connect()`, `send()`, and `recv()` return immediately instead of putting the thread to sleep when they cannot proceed right away.
4. If `connect()` returns `-1` with `errno == EINPROGRESS`, the TCP handshake is underway in the background, so the code records `CONNECTING`. This is normal for nonblocking `connect()`.
5. `epoll_ctl(..., EPOLL_CTL_ADD, ...)` registers the socket to watch for `EPOLLOUT` (writable) and stores `request` in `event.data.ptr`.

`data.ptr` does not cause the kernel to jump back into C code on its own. The kernel simply holds onto the pointer alongside the socket and hands it back via `epoll_wait()` so the application can decide which `Request` to advance.

#### 3. `main()` — Wait for Events

The final `-1` in `epoll_wait(epoll_fd, events, REQUEST_COUNT, -1)` disables the timeout. The loop inspects the `count` entries written into `events[]` and forwards each one to `handle_event()`.

`while (active > 0)` means “keep waiting and advancing requests while any remain unfinished.” `EINTR` means a signal interrupted the wait, so the loop waits again.

#### 4. `handle_event()` — Advance the State

- Extract `Request *` from `event.data.ptr`.
- In `CONNECTING`, inspect the connection outcome with `getsockopt(..., SO_ERROR, ...)`. A nonblocking `connect()` can also make a socket writable on failure, so writability alone does not prove success.
- In `WRITING`, loop over `send()`. Advance `sent_bytes` on partial writes. On `EAGAIN` / `EWOULDBLOCK`, the kernel send buffer is full, so return and wait for the next writable event.
- Once the full request is sent, use `EPOLL_CTL_MOD` to switch interest to `EPOLLIN` (readable) and return.
- In `READING`, loop over `recv()`, appending bytes from the kernel receive queue into `request->response`. On `EAGAIN` / `EWOULDBLOCK`, no more bytes are currently available, so return with the partial data preserved. When the server closes the connection, `recv()` returns `0` and the response is complete.

`EINTR` means a signal interrupted a system call; `EAGAIN` / `EWOULDBLOCK` means a nonblocking socket currently has no data or buffer space available. They have different causes, so the code handles them separately.

#### 5. Cleanup

When a response finishes, `close_request()` removes the socket with `EPOLL_CTL_DEL` and closes it. After all requests finish, `main()` closes `epoll_fd`.

## Observe the Behavior

Run `make run` and confirm that responses appear in the 1-second, 2-second, and 3-second order. Sequential blocking execution would take about 6 seconds; starting all three first and waiting together finishes in about 3 seconds.

On Linux, you can trace the exact system calls with `strace`. Start the Go server in one terminal, then run the client under `strace` in another.

```bash
# Terminal 1 (from the repository root)
cd software/assets/epoll/server
go run . 127.0.0.1:18080
```

```bash
# Terminal 2 (from the repository root)
cd software/assets/epoll
make build
strace -e trace=epoll_create1,epoll_ctl,epoll_wait,epoll_pwait,connect,getsockopt,sendto,recvfrom ./epoll_http
# Example output (syscall names and exact ordering vary by environment):
# epoll_create1(0)                        = 3
# connect(4, ...)                         = -1 EINPROGRESS (Operation now in progress)
# epoll_ctl(3, EPOLL_CTL_ADD, 4, {events=EPOLLOUT, ...}) = 0
# ...
# epoll_wait(3, [{events=EPOLLIN, ...}], 3, -1) = 1
# recvfrom(5, "HTTP/1.1 200 OK\r\n...", ...) = ...
```

Follow the trace in three phases:

1. Three back-to-back `connect()` (`EINPROGRESS`) and `epoll_ctl(..., EPOLL_CTL_ADD, ..., EPOLLOUT)` calls.
2. `epoll_wait()` returning, `sendto()` writing each HTTP request, and `epoll_ctl(..., EPOLL_CTL_MOD, ..., EPOLLIN)` switching to read interest.
3. `epoll_wait()` sleeping until replies arrive, `recvfrom()` draining bytes (returning to `epoll_wait()` on `EAGAIN` if incomplete), and `epoll_ctl(..., EPOLL_CTL_DEL, ...)` once `recvfrom()` returns `0`.

On Linux arm64, libc may implement `epoll_wait()` with the `epoll_pwait` system call; both names are included in the trace. Look for `getsockopt(..., SO_ERROR, [0], ...)` after the writable notification and before the first send on that fd. Stop the foreground server in terminal 1 with Ctrl-C before any later `make run` or `make compare`; those targets start their own server on the same port.

## Libevent: Keep the Event Loop, Swap the OS Backend

**`epoll` is a Linux kernel API; Libevent is a C library in user space.** Libevent can use epoll internally on Linux or kqueue on macOS without changing the application callback. See [backend selection in the Libevent manual](https://libevent.org/libevent-book/Ref2_eventbase.html).

This gives you two practical benefits:

1. **Simpler asynchronous I/O.** Libevent waits for I/O and timers and dispatches callbacks. With the optional `bufferevent` API it can also manage input and output buffers.
2. **More portable code.** You use the same API on different operating systems instead of writing a separate event loop for each OS.

It does not turn readiness into completion. In this demo, the callback still calls `recv()` after a readiness notification.

| Raw epoll in this workshop                           | Libevent equivalent                                                                                                                                                                           |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Create an epoll instance and write the dispatch loop | Create an `event_base` and call `event_base_dispatch()`                                                                                                                                       |
| Register `EPOLLIN` and keep a `data.ptr`             | Create an `EV_READ` event with `event_new()`, pass the state as the callback argument, then register it with `event_add()`                                                                    |
| Inspect returned events and call `handle_event()`    | Libevent runs the registered callback on the event-loop thread. `EV_PERSIST` keeps the registration active after a callback                                                                   |
| Save the bytes already read and handle EOF           | With the low-level API, this is still your code's job. `bufferevent` is an optional higher-level API for buffered I/O; it does not parse your protocol or automatically cap all queued output |

Read [the complete C example](assets/epoll/libevent_readiness.c). It uses a local `socketpair()`, no HTTP server, TCP port, Go, or sleeps. After the reader has accumulated `he`, the callback lets the writer send `llo` and close. Predict whether changing the backend changes the final message.

Install Libevent 2.1+ development files and `pkg-config` if needed (Debian/Ubuntu: packages `libevent-dev` and `pkg-config`; Homebrew: `libevent` and `pkgconf`). From the repository root:

```bash
make -C software/assets/epoll libevent-demo
# Expected output (after any build lines):
# backend: epoll     # on Linux by default, or kqueue on macOS
# received first fragment: he
# EOF: hello

# Linux only: disable epoll for this invocation and compare
EVENT_NOEPOLL=1 make -C software/assets/epoll libevent-demo
# Expected: another available backend (e.g. poll), but the same two data lines
```

`event_base_get_method()` reports the backend actually selected; the available methods depend on the build and environment. Compare the data lines, not the number of callbacks. A readable stream may yield only part of a message or EOF. A slow or blocking callback also delays other callbacks on the same loop. For automatic buffering and read watermarks, see [Libevent's bufferevent guide](https://libevent.org/libevent-book/Ref6_bufferevent.html).

## Scope and Limitations

- The example is limited to plain HTTP on `127.0.0.1`. It does not cover DNS, TLS, or full HTTP header parsing.
- End of response is detected via `Connection: close` (`recv()` returning `0`). A general HTTP client must parse headers and handle `Content-Length`, `Transfer-Encoding`, and persistent connections.
- It uses the default Level-Triggered mode. With edge-triggered notifications (`EPOLLET`), do not wait for another edge while you still have unread bytes or unsent application data you could process now. Keep going until `EAGAIN`, EOF/error, or the operation completes.
- `epoll` provides readiness notifications only; it does not read data or automatically resume C functions.

## From Network Reception to `recv()`

Now let us drop down a level and trace **how bytes arriving from the network actually end up inside `request->response`**.

For many software engineers, this part feels mysterious because data crosses into **kernel space and interrupt context**, which follow different rules from ordinary user-space code. Keep two key facts in mind before walking the path:

- **The memory boundary (user space vs. kernel space)**: Your C array `request->response` lives in this process's **user space**. The NIC, driver, and TCP/IP stack operate in **kernel space**. Hardware and interrupt handlers do not know which application array to write into.
- **Note on loopback**: Because this sample connects to `127.0.0.1` (the `lo` interface), packets stay inside the kernel and bypass a physical NIC, DMA, and hardware IRQs. The walkthrough below describes the standard Linux receive path used when talking to an external host over a physical NIC.

```text
[Physical Network]
  Ethernet frame arrives at the NIC
        │
        ▼ (1) DMA: NIC writes directly to host RAM without CPU involvement
[Kernel Space: RX Buffer]  ── Raw frame: [Eth | IP | TCP | HTTP response]
        │
        ▼ NIC notifies a CPU that packets arrived (Hardware Interrupt: Hard IRQ)
[Driver IRQ Handler]
        │ Checks status, masks further NIC IRQs, schedules NAPI, returns quickly
        ▼ (2) Kernel processes queued frames in batches (NAPI poll: usually softirq)
[TCP/IP Protocol Stack]
        │ Validates & strips Ethernet -> IP -> TCP headers,
        │ matches socket by 4-tuple, reorders by TCP sequence number
        ▼
[Kernel Space: Target TCP Socket Receive Queue]  ── Kernel buffers (e.g. skb) holding HTTP bytes accumulate here
        │
        ▼ (3) Data in receive queue triggers registered epoll callback (wait queue)
[Kernel Space: epoll Ready List]  ── Marks matching interest-list item (holding data.ptr) as ready
        │
        ▼ Wakes thread sleeping in epoll_wait() and returns event metadata + saved data.ptr
────────┼───────────────────────────────────── Boundary: Kernel Space / User Space ──
        ▼ (4) Woken application explicitly pulls bytes via syscall
[App: recv(fd, request->response + offset, ...)]
        │ Copies bytes from kernel socket receive queue into user-space array
        ▼
[User Space: struct Request.response]  ── Bytes finally reach your C array
```

Read the diagram from top to bottom in three stages.

1. **Receive the frame.** The driver registers empty buffers in the RX descriptor ring. The physical NIC writes a frame into a buffer using DMA and signals its arrival with an interrupt. The interrupt handler schedules NAPI and returns. A later NAPI poll collects frames in batches, keeping TCP processing out of the interrupt handler.
2. **Identify the connection.** TCP uses the source and destination IP addresses and ports to identify the connection, then uses sequence numbers to assemble the byte stream. The application's fd is local to the process and does not travel in the packet.
3. **Read the reply.** When the socket becomes readable, the kernel places its registered entry on the ready list. `epoll_wait()` returns the event and its saved `data.ptr`, which identifies the application's `Request`. Calling `recv()` copies bytes from the socket receive queue into that request's `response` array. If the socket is already ready, `epoll_wait()` returns immediately.

### ✅ Checkpoint

Before moving on, verify that you can answer these three questions in your own words:

- [ ] Right after `epoll_wait()` returns, where do the received HTTP response bytes live, and which system call moves them into `request->response`?
- [ ] Why do Linux NIC drivers split packet reception into a short Hard IRQ and a batched NAPI poll (softirq) instead of running TCP/IP inside the Hard IRQ?
- [ ] In a single OS thread handling three requests at once, what distinct roles do `struct Request`, `O_NONBLOCK`, and `epoll_wait()` each play?

## Comparing 10,000 Threads with One Thread + epoll

This comparison sends requests to the same localhost test server using blocking I/O and `epoll`. The simulation described below uses `COUNT=10000`. The current default is `COUNT=1000`; pass `COUNT=10000` to reproduce the 10,000-request conditions. It runs each program once, in sequence:

| Program         | What it does                                                                                                                    |
| :-------------- | :------------------------------------------------------------------------------------------------------------------------------ |
| `pthread_http`  | Uses one thread per request. Each thread uses blocking sockets (10,000 threads total; the main thread handles one request too). |
| `epoll_compare` | One thread monitors 10,000 nonblocking sockets with `epoll_wait()` and advances whichever connections are ready.                |

The server waits five seconds before replying to each request. Each mode's run time includes that wait plus setup and processing, so the full `make compare` run normally takes a little over ten seconds. Both clients check the HTTP status and the body expected from this test server. `COUNT` changes the number of requests and connections (and the pthread count), not the five-second delay. A smaller value reduces resource use but does not make this demo much faster. The target runs each mode once in pthread-then-epoll order; run it more than once when comparing measurements.

The output reports the client process only; it does not include the Go server or whole-machine CPU and memory use:

- `elapsed`: wall-clock time from client initialization until all responses are checked, including setup time.
- `cpu_user` / `cpu_system`: user / system CPU seconds used by all threads in the client process.
- `cpu_avg`: `(cpu_user + cpu_system) / elapsed * 100`. One fully used CPU core is 100%, so this can exceed 100% when multiple cores are used.
- `peak_rss`: the client's peak resident memory. `peak_vmsize`: the client's peak virtual memory from Linux `/proc` (`VmPeak`).

This localhost demo has long waits and results vary by environment. It does not show that `epoll` is always faster in production or compare CPU-heavy work. The pthread example mostly waits; it does not measure the benefit of parallel CPU processing. Run on Linux with GCC, Go, and curl available, and leave TCP port `18080` free.

```bash
# From software/assets/epoll
make compare COUNT=10000
```

Some environments cannot create 10,000 threads or file descriptors. Try a smaller count there:

```bash
make compare COUNT=100
```

## Cleanup

Remove the generated binaries.

```bash
# From software/assets/epoll
make clean
# Expected output:
# rm -f epoll_http pthread_http epoll_compare server/fake_server libevent_readiness
```

## Summary

1. `O_NONBLOCK` ensures `connect()`, `send()`, and `recv()` return immediately instead of blocking the thread when they cannot proceed.
2. `epoll_ctl()` registers sockets and `data.ptr` (`Request *`) with the kernel, and `epoll_wait()` returns only ready descriptors.
3. The application advances work from saved state and byte offsets in `struct Request`, returning on `EAGAIN` to wait for the next notification.
4. When traffic crosses a physical NIC, packets travel through the NIC (DMA) -> kernel RX buffer -> Hard IRQ -> NAPI (softirq) -> TCP/IP stack -> kernel socket receive queue, without touching user-space arrays. This localhost example does not use a physical NIC.
5. `epoll` delivers readiness notifications only; the `recv()` system call is what copies bytes from the kernel socket queue into user space.
6. The 10,000-connection comparison measures client CPU and memory use for this wait-heavy example; it does not show general speed or CPU-heavy workload performance.

## References

- [epoll(7)](https://man7.org/linux/man-pages/man7/epoll.7.html)
- [epoll_ctl(2)](https://man7.org/linux/man-pages/man2/epoll_ctl.2.html)
- [epoll_wait(2)](https://man7.org/linux/man-pages/man2/epoll_wait.2.html)
- [connect(2)](https://man7.org/linux/man-pages/man2/connect.2.html)
- [recv(2)](https://man7.org/linux/man-pages/man2/recv.2.html)
- [Linux Kernel Documentation: NAPI](https://docs.kernel.org/networking/napi.html)
- [Linux Kernel Documentation: Scaling in the Linux Networking Stack](https://docs.kernel.org/networking/scaling.html)
