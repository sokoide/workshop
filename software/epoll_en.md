# Learning Asynchronous I/O with epoll (C HTTP Client)

> **Time**: About 45 minutes
> **Level**: Intermediate
> **Environment**: Linux, `gcc` or `clang`, Go 1.23+

This workshop walks through a C program that waits for three HTTP requests at the same time on one OS thread. The goal is not to build a general HTTP client. It is to understand how each `epoll` event lets the program continue from saved request state.

## What You Will Learn

- `O_NONBLOCK` makes socket operations return instead of waiting for the network.
- `epoll_ctl` registers sockets and the events to watch for.
- `epoll_wait` returns ready sockets, and `event.data.ptr` identifies the matching request state.
- When a send or receive cannot finish at once, save progress and wait for the next event.

## Setup and Run

The sample is in [`software/assets/epoll/`](assets/epoll/). This workshop covers Linux `epoll` only, so it requires a Linux environment. macOS `kqueue` and Windows I/O Completion Ports (IOCP) are corresponding mechanisms for asynchronous I/O on those operating systems, but are outside this workshop's scope.

```bash
cd software/assets/epoll
make test
make run
```

`make run` starts the Go test server and builds and runs the C client. The three response bodies appear in the order `/fake1/1`, `/fake1/2`, `/fake1/3`. The server waits for the number of seconds in each path before replying.

## First, See the Whole Flow

```text
main
  ├─ epoll_create1: create the event collection
  ├─ start_request × 3: create sockets, connect, and register writable events
  └─ while (active > 0)
       ├─ epoll_wait: wait until at least one socket is ready
       └─ handle_event: advance that socket's request state
```

The program does not keep a C function call suspended while waiting. It saves what to do next and the send/receive progress in `struct Request`. When an event arrives, it uses that structure to continue.

## Reading the C Code

The code is [`epoll_http.c`](assets/epoll/epoll_http.c). Follow it in this order to understand the control flow.

### The Three epoll System Calls

This sample creates an instance with `epoll_create1()`, adds, changes, and removes sockets with `epoll_ctl()`, and waits for ready sockets with `epoll_wait()`. These three calls are the basic flow for using epoll.

#### `epoll_create1()` — Create the Monitoring Instance

```c
int epoll_fd = epoll_create1(0);
```

- `epoll_create1()` creates an epoll instance that manages file descriptors and the events of interest for them.
- The argument `0` means no optional flags are requested. Passing `EPOLL_CLOEXEC` would prevent this file descriptor from being inherited by a program started with `exec`. This sample does not call `exec`, so it uses `0`.
- On success, it returns a file descriptor for the epoll instance. The program stores it in `epoll_fd` and passes it to `epoll_ctl()` and `epoll_wait()`.
- On failure, it returns `-1` and sets `errno` to describe the error.

This does not create a socket. It creates the “container” used to monitor multiple sockets.

#### `epoll_ctl()` — Configure Which Sockets and Events to Monitor

```c
epoll_ctl(epoll_fd, EPOLL_CTL_ADD, request->fd, &event);
```

The arguments, from left to right, mean:

1. `epoll_fd`: the epoll instance to change.
2. `EPOLL_CTL_ADD`: add a new file descriptor to the monitored set.
3. `request->fd`: the socket to monitor.
4. `&event`: the condition to notify about and the value to return with the notification.

Here, `event.events = EPOLLOUT` requests a notification when the socket is writable, and `event.data.ptr = request` associates the event with its `Request`. After the connection completes and the request is sent, `EPOLL_CTL_MOD` switches the notification to `EPOLLIN` (readable). When processing finishes, `EPOLL_CTL_DEL` removes the socket from monitoring. This sample passes `NULL` as the fourth argument for `DEL`.

The call returns `0` on success and `-1` on failure. This sample prints the error with `perror()` and exits if it fails.

#### `epoll_wait()` — Wait for Ready Events

```c
int count = epoll_wait(epoll_fd, events, REQUEST_COUNT, -1);
```

1. `epoll_fd`: the epoll instance to wait on.
2. `events`: the array where ready events are returned.
3. `REQUEST_COUNT`: the maximum number of events that fit in the array.
4. `-1`: no timeout; wait until an event arrives.

When events are ready, the call returns their count. The program processes entries from `events[0]` through `events[count - 1]`. In each entry, `events[i].events` contains the ready condition (for example, `EPOLLIN`), and `events[i].data.ptr` is the `Request *` saved at registration. This connects a ready socket to its application state.

On error, the call returns `-1`. If a signal interrupted the wait (`EINTR`), the program waits again; other errors are treated as failures.

### 1. `struct Request` and Its States

```c
enum RequestState { CONNECTING, WRITING, READING, DONE };
```

The state says what to do when an event arrives.

- `CONNECTING`: check whether `connect()` has completed.
- `WRITING`: send the HTTP request.
- `READING`: read the response.
- `DONE`: this request has finished.

`sent_bytes` and `received_bytes` store the current offsets. If `send()` or `recv()` handles only part of the data, the next event can continue at the saved offset.

### 2. `start_request()` — Register a Socket

1. `calloc()` creates a `Request`. The program needs to retain its information while waiting for events.
2. `socket()` creates a TCP socket.
3. `fcntl()` enables `O_NONBLOCK`. From this point, `connect()`, `send()`, and `recv()` return instead of waiting when they cannot make progress immediately.
4. If `connect()` returns `-1` with `EINPROGRESS`, save `CONNECTING`. This is a normal result for a nonblocking connection.
5. `epoll_ctl(..., EPOLL_CTL_ADD, ...)` registers the socket. The program first waits for `EPOLLOUT` (writable) and stores the matching `Request *` in `event.data.ptr`.

`data.ptr` does not make the kernel resume C code. `epoll_wait()` returns the same value so the application can choose which request state to advance.

### 3. `main()` — Wait for Events

The final `-1` in `epoll_wait(epoll_fd, events, REQUEST_COUNT, -1)` means no timeout. The loop examines the number of entries returned in `events[]` and passes each one to `handle_event()`.

`while (active > 0)` means “repeat waiting and handling events while requests remain unfinished.” `EINTR` means a signal interrupted the wait, so the program tries again.

### 4. `handle_event()` — Advance the State

- Get the `Request *` from `event.data.ptr`.
- For `CONNECTING`, check the result with `getsockopt(..., SO_ERROR, ...)`. A socket becoming writable does not by itself prove that the connection succeeded.
- For `WRITING`, keep calling `send()`. On a partial send, advance `sent_bytes`. On `EAGAIN` / `EWOULDBLOCK`, return with the state intact and wait for another notification.
- After sending the full request, use `EPOLL_CTL_MOD` to switch monitoring to `EPOLLIN` (readable), then return.
- For `READING`, keep calling `recv()` and append received bytes to `response`. On `EAGAIN`, return with those bytes saved. When the server closes the connection, `recv()` returns 0 and the response is complete.

`EINTR` means a signal interrupted the system call. `EAGAIN` / `EWOULDBLOCK` means a nonblocking socket has no data it can process right now. They have different meanings, so the code handles them separately.

### 5. Cleanup

When the response is complete, the program removes the socket with `EPOLL_CTL_DEL` and closes it. At the end, `main()` frees each `Request` and closes the epoll instance.

## Observe the Behavior

Run `make run` and confirm that responses appear in the 1-second, 2-second, then 3-second order. Sequential blocking requests would take about 6 seconds in total. This example starts all three first and waits for their responses together, so the total is about 3 seconds.

On Linux, use `strace` to inspect the system calls. Start the server in another terminal first.

```bash
cd software/assets/epoll/server
go run . 127.0.0.1:18080
```

```bash
cd software/assets/epoll
make build
strace -e trace=epoll_create1,epoll_ctl,epoll_wait,connect,sendto,recvfrom ./epoll_http
```

Look for `connect()` with `EINPROGRESS`, `EPOLL_CTL_ADD`, `epoll_wait()`, send/receive calls, and `EPOLL_CTL_MOD`. The syscall names shown by `strace` and whether it labels calls `send`/`recv` or `sendto`/`recvfrom` can vary by environment.

## Scope and Limitations

- The example is limited to plain HTTP on `127.0.0.1`. It does not cover DNS, TLS, or complete HTTP header parsing.
- It uses `Connection: close` and treats the connection closing as the end of the response. A general HTTP client must parse headers and follow rules such as `Content-Length`.
- It uses the default Level-Triggered mode. With Edge-Triggered mode, each readiness notification must be handled by reading or writing until `EAGAIN`.
- This example uses readiness notifications. `epoll` itself does not read data or automatically resume C code.

## From Network Reception to `recv()`

This section follows a common Linux receive path from the NIC to an application buffer. The exact order and CPU assignment depend on the NIC, driver, and kernel configuration. In particular, the interrupt handler does not perform the entire TCP/IP processing path.

```text
Packet arrives from the network
  ↓
NIC receives it and uses DMA to write it into an RX buffer in host memory
  ↓ completion is reported through an RX descriptor
Hardware interrupt (IRQ)
  ↓ driver checks device state, masks/acknowledges the IRQ, and schedules NAPI
NAPI poll (usually softirq; can use a dedicated kernel thread if configured)
  ↓ processes RX descriptors and passes packets to the network stack
Ethernet → IP → TCP
  ↓ IP/TCP checks, connection lookup, TCP ordering and reassembly
Receive queue for the target TCP socket (kernel memory)
  ↓ socket becomes readable
epoll records a ready event and wakes a thread blocked in epoll_wait()
  ↓ epoll_wait() returns event information to user space
recv(fd, app_buffer, ...)
  ↓ recv() syscall transfers available socket data into app_buffer in user space
Application reads the received bytes
```

### 1. NIC and Network Driver

When a NIC (Network Interface Card) receives an Ethernet frame, it typically uses DMA (Direct Memory Access) to write the frame into an RX buffer in host memory. RX queue descriptors communicate information such as the buffer location, length, and completion status between the NIC and driver. The first destination is therefore a kernel-managed receive buffer, not an array in the application.

The Network Driver handles the NIC-specific receive queues and descriptors. When it learns that reception has completed, it is notified by an interrupt and checks the device state. To avoid excessive per-packet interrupt work under load, common Linux drivers schedule NAPI and process received packets in batches.

### 2. Interrupts and NAPI / softirq

A NIC IRQ (hardware interrupt) tells a CPU that the receive queue has work to process. The IRQ handler typically checks device state, masks or acknowledges the interrupt, schedules NAPI processing, and returns quickly. It is not designed to perform all TCP/IP processing for every packet inside the hard interrupt handler.

The scheduled NAPI poll checks RX descriptors and passes received packets to the network stack. It usually runs in softirq (software interrupt) context, though threaded NAPI can run in a kernel thread. NIC interrupt coalescing and busy polling are also possible, so there is not necessarily one IRQ for every packet.

### 3. The TCP/IP Protocol Stack and the Socket Receive Queue

The TCP/IP protocol stack is kernel code that processes packets according to the rules of each network layer. At a high level, after link-layer processing, IP checks the destination and IP packet, and TCP matches the packet to a connection and port. TCP uses sequence numbers to put data in order, handle retransmissions and reassemble segments, then provides the application with an ordered byte stream.

Once the target TCP socket is identified, received data is queued in kernel memory for that socket. The queue does not contain the application's `response` array; it contains packet and socket buffers managed by the kernel. When data is available to read, the socket becomes readable.

### 4. From `epoll_wait()` Wakeup to `recv()`

Registering a socket with `epoll_ctl()` lets the kernel report when that socket becomes readable. When it does, epoll records a ready event and wakes a thread sleeping in `epoll_wait()`. Internally, readiness is propagated through wait queues and callbacks, but the driver does not call the application's `recv()` function.

`epoll_wait()` returns event information saying “this file descriptor is readable now.” It does not return the response body. In this sample, `events[i].data.ptr` identifies the `Request *`, and then `handle_event()` calls `recv(request->fd, request->response + request->received_bytes, ...)`.

`recv()` is a system call made by user space. The kernel takes available bytes from the socket receive queue, copies them into the user-space buffer supplied by the caller, and returns the number of bytes copied. The full response may not be available in one call, so the sample updates `received_bytes`; on `EAGAIN`, it keeps the partial data and waits for another `EPOLLIN` event.

### 5. Relationship Between Syscalls and Hardware Interrupts

Syscalls and hardware interrupts are separate entry paths. `epoll_wait()` and `recv()` are requests made by the application to the kernel. A NIC IRQ is an asynchronous notification from a device to a CPU. The IRQ path advances packet processing; once the socket becomes readable, `epoll_wait()` returns, and then the application calls `recv()` to obtain the data.

If data is already in the receive queue, `epoll_wait()` may return immediately without sleeping. Configurations such as NAPI busy polling can also advance packet processing without waiting for an interrupt. The diagram shows a common interrupt-driven path, not the only possible one.

## Summary

1. `O_NONBLOCK` prevents socket operations from waiting.
2. `epoll_ctl` registers the file descriptors and events to watch.
3. `epoll_wait` returns ready file descriptors and their `data.ptr` values.
4. The application advances saved state, then returns to wait if it cannot make more progress yet.

## References

- [epoll(7)](https://man7.org/linux/man-pages/man7/epoll.7.html)
- [epoll_ctl(2)](https://man7.org/linux/man-pages/man2/epoll_ctl.2.html)
- [epoll_wait(2)](https://man7.org/linux/man-pages/man2/epoll_wait.2.html)
- [connect(2)](https://man7.org/linux/man-pages/man2/connect.2.html)
- [Linux Kernel Documentation: NAPI](https://docs.kernel.org/networking/napi.html)
- [Linux Kernel Documentation: Scaling in the Linux Networking Stack](https://docs.kernel.org/networking/scaling.html)
- [recv(2)](https://man7.org/linux/man-pages/man2/recv.2.html)
