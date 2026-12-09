# Learning Asynchronous I/O with epoll (C HTTP Client)

> **⏱️ Time**: About 45 minutes
> **🎯 Level**: Intermediate
> **💻 Environment**: Linux, `gcc` or `clang`, Go 1.23+

This workshop walks through a C program that waits for three HTTP requests at the same time on one OS thread. The goal is not to build a general HTTP client. It is to connect two layers into one clear story:

1. How the application uses `epoll` and nonblocking sockets to resume work from saved state.
2. How the OS and hardware—NIC, driver, interrupts, TCP/IP stack, and system calls—cooperate to deliver incoming network bytes to the application.

## Goal

- Explain why `O_NONBLOCK` makes socket operations return immediately instead of sleeping.
- Trace `epoll_create1`, `epoll_ctl`, and `epoll_wait`, and see how `event.data.ptr` maps a ready socket back to its request state.
- Save progress and wait for the next event when `send()` or `recv()` cannot finish in one call.
- Explain how a packet travels from the NIC through the Network Driver, interrupts (IRQ / NAPI), and the TCP/IP protocol stack into kernel memory, and how `epoll_wait()` and `recv()` hand that data to user space.

## Setup and Run

The sample lives in [`software/assets/epoll/`](assets/epoll/). Because this workshop focuses on Linux `epoll`, a Linux environment is required. macOS `kqueue` and Windows I/O Completion Ports (IOCP) serve a similar role on those operating systems, but are outside this workshop's scope.

```bash
cd software/assets/epoll
make test
make run
# Expected output:
# /fake1/1: ok path=/fake1/1 slept=1s
# /fake1/2: ok path=/fake1/2 slept=2s
# /fake1/3: ok path=/fake1/3 slept=3s
```

`make run` starts the Go test server ([`server/main.go`](assets/epoll/server/main.go)) and builds and runs the C client. Although the client starts requests in the order `/fake1/3`, `/fake1/1`, `/fake1/2`, the responses print in `/fake1/1` -> `/fake1/2` -> `/fake1/3` order because the server sleeps for the number of seconds in each path.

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

To make this possible, the program does not keep a C call stack suspended while waiting. Instead, it stores what to do next (`state`) and how many bytes have been transferred (`sent_bytes`, `received_bytes`) inside `struct Request` on the heap, and continues from that struct whenever an event arrives.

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

### The Three epoll System Calls

This sample creates a monitoring instance with `epoll_create1()`, registers, modifies, and removes sockets with `epoll_ctl()`, and waits for ready sockets with `epoll_wait()`. These three system calls form the core `epoll` workflow.

#### `epoll_create1()` — Create the Monitoring Instance

```c
int epoll_fd = epoll_create1(0);
```

- `epoll_create1()` creates an epoll instance inside the kernel to track monitored file descriptors (fds) and the events of interest for each one.
- Passing `0` requests no optional flags. Passing `EPOLL_CLOEXEC` prevents the descriptor from being inherited across `exec`. This sample never calls `exec`, so `0` is enough.
- On success, it returns a file descriptor representing the epoll instance (`epoll_fd`), which is later passed to `epoll_ctl()` and `epoll_wait()`.
- On failure, it returns `-1` and sets `errno`.

This call does not create a socket. It creates the kernel-side “container” used to monitor multiple sockets together.

#### `epoll_ctl()` — Configure Which Sockets and Events to Monitor

```c
epoll_ctl(epoll_fd, EPOLL_CTL_ADD, request->fd, &event);
```

Reading the arguments left to right:

1. `epoll_fd`: the epoll instance to update.
2. `EPOLL_CTL_ADD`: add a new file descriptor to the monitored set.
3. `request->fd`: the socket to monitor.
4. `&event`: which conditions to watch for and what user value to return with each notification.

Here, `event.events = EPOLLOUT` asks for a notification when the socket becomes writable, and `event.data.ptr = request` associates the event with its `Request` struct. Once the connection finishes and the HTTP request is sent, `EPOLL_CTL_MOD` switches monitoring to `EPOLLIN` (readable). When the response finishes, `EPOLL_CTL_DEL` removes the socket from monitoring, passing `NULL` as the fourth argument.

The call returns `0` on success and `-1` on failure. This sample prints the error with `perror()` and exits on failure.

#### `epoll_wait()` — Wait for Ready Events

```c
int count = epoll_wait(epoll_fd, events, REQUEST_COUNT, -1);
```

1. `epoll_fd`: the epoll instance to wait on.
2. `events`: the user-space array where the kernel writes ready events.
3. `REQUEST_COUNT`: maximum number of events the array can hold.
4. `-1`: no timeout; sleep until at least one registered event becomes ready.

When events are ready, `epoll_wait()` returns their count, and the loop processes `events[0]` through `events[count - 1]`. Each `events[i].events` contains the ready flags (such as `EPOLLIN`), and `events[i].data.ptr` is the `Request *` stored at registration. That links each ready socket back to its application state.

On error, it returns `-1`. If a signal interrupted the wait (`EINTR`), the loop retries; other errors terminate the program.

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

1. `calloc()` allocates a `Request` on the heap so its state and buffers outlive the function call while waiting for events.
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

When a response finishes, `close_request()` removes the socket with `EPOLL_CTL_DEL` and closes it. After all requests finish, `main()` frees each `Request` and closes `epoll_fd`.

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
strace -e trace=epoll_create1,epoll_ctl,epoll_wait,connect,sendto,recvfrom ./epoll_http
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

Whether `strace` prints `send`/`recv` or `sendto`/`recvfrom` depends on the libc and architecture.

## Scope and Limitations

- The example is limited to plain HTTP on `127.0.0.1`. It does not cover DNS, TLS, or full HTTP header parsing.
- End of response is detected via `Connection: close` (`recv()` returning `0`). A general HTTP client must parse headers and handle `Content-Length`, `Transfer-Encoding`, and persistent connections.
- It uses the default Level-Triggered mode. With Edge-Triggered (`EPOLLET`), each readiness event must drain reads or writes completely until `EAGAIN`.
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

### 1. NIC and Network Driver — What the Driver Actually Does

A **device driver** is not a user application or separate daemon—it is **hardware-specific control code running inside the OS kernel**. Because the core OS cannot know the register layout of every NIC (Network Interface Card) model on the market, the driver bridges vendor hardware differences to the kernel's generic networking layer.

Before a single packet arrives, the driver has to set up the landing zone:

1. **Preparing RX buffers and descriptors (RX descriptor ring)**: At initialization and during operation, the driver allocates receive buffers (**RX buffers**) in kernel memory and registers empty buffers in a ring-shaped descriptor table (**RX descriptor ring**) holding each buffer's address, length, and ownership state, then points the NIC to that table.
2. **DMA (Direct Memory Access)**: When an Ethernet frame arrives off the wire, the NIC does not interrupt the CPU to copy bytes one by one. Instead, it follows the RX descriptors populated by the driver and uses **DMA to write the frame directly into the registered kernel RX buffer**, updating the descriptor with completion status and frame length.

So the first destination in memory is never your application's array—it is a kernel-managed RX buffer pre-allocated by the driver. Once notified, the driver:

- Checks the RX descriptors to see which buffers received new frames.
- Wraps each frame in the kernel's standard packet structure (`sk_buff`, often called `skb`) and passes it up to the network stack.
- Replenishes the ring with fresh empty RX buffers for future packets.

### 2. Interrupts and NAPI / softirq — Why Processing Splits into Two Halves

A **hardware interrupt (Hard IRQ)** is a notification from a device to a CPU saying: **“Pause whatever instruction stream you are running right now and jump to the kernel's registered IRQ handler.”** It is the hardware-initiated counterpart to a system call.

Why not run the entire TCP/IP stack directly inside that Hard IRQ handler?

Hard IRQ context has strict constraints. While the handler is running, normal tasks cannot be scheduled on that CPU, and interrupt context cannot sleep. How interrupts are masked or nested depends on the device and kernel configuration; other CPUs do not necessarily stop. Still, on a fast link, handling an interrupt and doing heavy work for every packet can leave that CPU too little time for normal tasks. When interrupt handling prevents later receive processing and applications from making progress, this condition is called **receive livelock**.

To avoid that, common Linux network drivers split reception into two parts: the IRQ handler schedules receive polling (**NAPI poll**), and the poll function processes packets later. **NAPI** is the mechanism that manages this receive polling.

1. **Top Half — Hard IRQ handler (runs in microseconds)**:
   - Confirms the NIC has received work, **temporarily masks (disables) further receive IRQs** from that NIC, adds the device to the CPU's NAPI poll list, and exits immediately.
2. **Bottom Half — NAPI poll (usually `softirq`, or a dedicated kernel thread with threaded NAPI)**:
   - At a safe point right after the Hard IRQ finishes, the kernel runs the NAPI poll loop (typically in `NET_RX_SOFTIRQ` context).
   - The poll loop processes up to a bounded **budget** of RX descriptors in a batch, passes packets up to the network stack, and refills empty RX buffers.
   - Once the queue is drained, it re-enables the NIC's receive interrupts.

Because drivers batch packets while interrupts are masked—and NICs also support **interrupt coalescing** or **busy polling**—there is not necessarily one Hard IRQ per packet.

### 3. The TCP/IP Protocol Stack — Turning Packets Back into a Byte Stream

The **TCP/IP protocol stack** is the set of kernel routines that validate each network layer, strip off framing headers (decapsulation), and turn discrete packets back into the byte stream your application reads.

Inside an RX buffer, an incoming frame looks like nested envelopes created by the sender:

```text
+-----------------+-----------+------------+------------------------------------+
| Ethernet Header | IP Header | TCP Header | Payload (HTTP response bytes)      |
+-----------------+-----------+------------+------------------------------------+
  L2: MAC / Type    L3: IP      L4: Ports    Bytes the app wants from recv()
```

The kernel strips these layers from the bottom up:

1. **L2 (Ethernet layer)**: Checks MAC addressing/frame validity and EtherType (e.g., IPv4), strips the Ethernet header, and hands the payload to IP.
2. **L3 (IP layer)**: Verifies destination IP, header length, and checksum, sees that the inner protocol is TCP, strips the IP header, and passes the segment to TCP.
3. **L4 (TCP layer)**:
   - **Socket lookup**: Uses the 4-tuple `(source IP, source port, destination IP, destination port)` to identify the kernel TCP socket for the packet. In the C code, `request->fd` is a process-local file descriptor that refers to its socket through the process's file-descriptor table; the 4-tuple is not the fd itself.
   - **Ordering and reliability**: Packets can arrive out of order, fragmented, or duplicated, or require acknowledgment. TCP uses sequence numbers to reorder segments, discard duplicates, drive ACK/retransmission state, and strip the TCP header.
   - **Queuing payload data**: The decapsulated payload (for example, a kernel-managed buffer such as an `skb` pointing to `HTTP/1.1 200 OK\r\n...`) is appended to that **TCP socket's receive queue** in kernel memory. The stack does not necessarily copy payload bytes from the RX buffer into a fresh buffer at every layer; it often adjusts header pointers and defers the actual byte copy into user space until `recv()`.

Thanks to this layer, discrete packets arriving off the wire become a clean, ordered byte stream for the application.

### 4. Where Data Lives During Interrupts and How the App Retrieves It

This is the single biggest point of confusion: **interrupt handlers and softirqs do NOT write bytes into your `request->response` array.**

At the moment a Hard IRQ or softirq runs, there is no guarantee your process is even on the CPU (another process might be running, or your thread may be asleep inside `epoll_wait()`). An interrupt handler therefore cannot safely dereference a user-space virtual address like `request->response`.

Instead, data advances through **four handoff stages**. Stages 1–3 update kernel buffer ownership and readiness state; the copy into user space happens at stage 4 (`recv()`).

| Stage                  | Who runs and in what context       | Kernel/User location               | What is tracked or written                                                 |
| :--------------------- | :--------------------------------- | :--------------------------------- | :------------------------------------------------------------------------- |
| 1. Packet arrival      | NIC (DMA)                          | Kernel **RX buffer**               | Full raw Ethernet frame                                                    |
| 2. Stack processing    | NAPI poll / softirq (kernel)       | Kernel **socket receive queue**    | Kernel buffers (`skb`, etc.) with headers stripped and TCP payload ordered |
| 3. Wakeup notification | Socket -> epoll callback (softirq) | Kernel **epoll ready list**        | Reference to the ready interest-list entry (no payload bytes)              |
| 4. Data retrieval      | App thread (`recv()` syscall)      | User-space **`request->response`** | HTTP response bytes copied out of the kernel socket receive queue          |

Tracing stages 3 and 4 against `epoll_http.c` connects the whole mechanism:

1. **Pre-wiring (`epoll_ctl`)**: In `start_request()`, `EPOLL_CTL_ADD` registers `request->fd`, the watched events, and `event.data.ptr` (`Request *`) in the epoll instance's **interest list**, and sets up a callback for readiness changes on the socket's wait queue. After sending, `EPOLL_CTL_MOD` changes the event mask on that registered item to `EPOLLIN`.
2. **Socket becomes readable (callback -> `epoll_wait`)**: Once stage 2 queues data onto the socket's receive queue, the kernel invokes that callback, places the matching interest-list item onto the **ready list**, and wakes the thread sleeping in `epoll_wait()`. The driver never calls your `recv()` function.
3. **`epoll_wait()` returns event state + saved `data.ptr`**: `epoll_wait()` copies into `events[]` **the ready condition (`EPOLLIN`) along with the `data.ptr` (`Request *`) stored on the interest list when you registered**. The HTTP bytes are still sitting in the kernel's socket receive queue.
4. **Copying to user space (`recv`)**: Your woken thread calls `recv(request->fd, request->response + request->received_bytes, space, 0)`. Inside that system call, the kernel copies available bytes from the socket receive queue into `request->response` and releases them from the kernel queue. If `recv()` returns `EAGAIN`, the kernel queue is empty for now, so the client keeps `received_bytes` and goes back to `epoll_wait()`.

> **💡 Typical API Models (Readiness vs. Completion)**: Usage patterns like Linux `epoll`—where the kernel notifies you that a descriptor is ready and the application performs `recv()`/`send()`—are known as the **Readiness model**. By contrast, patterns like Windows IOCP or IO U-Ring (officially written `io_uring` on Linux) read/write submissions—where you submit an I/O request up front and receive completion notifications via a completion queue—are known as the **Completion model**.
>
> **What “Ring” Means in IO U-Ring**: `io_uring` is named after ring buffers shared between user space and kernel space. The application places I/O requests in the Submission Queue (SQ), and the kernel records results in the Completion Queue (CQ). These rings are mapped into user space, but they are shared with the kernel rather than being user-mode-only rings. `io_uring` can also report poll-operation results through its completion queue.

### 5. Relationship Between Syscalls and Hardware Interrupts

Both **system calls** and **hardware interrupts** enter the kernel, but they come from opposite directions and run under opposite rules:

| Aspect            | System Call (e.g. `epoll_ctl`, `epoll_wait`, `recv`)   | Hardware Interrupt / softirq (NIC IRQ / NAPI)                |
| :---------------- | :----------------------------------------------------- | :----------------------------------------------------------- |
| Triggered by      | Application in user space                              | External hardware device (NIC)                               |
| Timing            | Synchronous (at the moment code calls it)              | Asynchronous (whenever packets arrive)                       |
| Execution context | Calling thread (process context)                       | Interrupt / softirq context (not tied to a user process)     |
| Capabilities      | Can read/write user-space pointers and sleep if needed | Updates kernel queues/flags and wakes waiters (cannot sleep) |

In `epoll_http.c`, synchronous **syscalls** from the application (`connect`/`epoll_ctl` to wire monitoring, `epoll_wait` to sleep, and `recv` to drain bytes) meet asynchronous **interrupts -> NAPI / softirq -> TCP/IP** from the device at the kernel socket receive queue and the epoll interest/ready lists.

Note that if data is already waiting in the socket receive queue when `epoll_wait()` is called, the thread does not sleep and returns immediately. Likewise, mechanisms such as NAPI busy polling can poll for packets without waiting for an IRQ. The diagram illustrates the standard interrupt-driven receive path.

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
cd software/assets/epoll
make compare COUNT=10000
```

Some environments cannot create 10,000 threads or file descriptors. Try a smaller count there:

```bash
make compare COUNT=100
```

## Cleanup

Remove the generated binaries.

```bash
cd software/assets/epoll
make clean
# Expected output:
# rm -f epoll_http pthread_http epoll_compare server/fake_server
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
