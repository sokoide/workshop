# From epoll to kqueue to IOCP: who actually reads the bytes?

> **⏱️ Estimated Time**: 40 minutes (one native backend; allow 10 minutes per extra OS)
> **🎯 Level**: Intermediate
> **💻 Environment**: Linux, macOS, or Windows; C11 compiler; no network service

## Goal

Read the same three messages through three different kernel APIs. When an event arrives, should you **perform a read** or **use a read that has already finished**? Keep that decision in the OS-specific code, not in the application protocol.

| Backend      | What you register or submit                                          | What comes back                                                   | Where are the bytes?                              |
| ------------ | -------------------------------------------------------------------- | ----------------------------------------------------------------- | ------------------------------------------------- |
| Linux epoll  | Interest in a readable descriptor                                    | A descriptor token and event flags                                | Call `read` to fill your buffer                   |
| macOS kqueue | A descriptor and the `EVFILT_READ` filter                            | A matching event; EOF may also be flagged                         | Call `read`; event metadata is not the payload    |
| Windows IOCP | Associate a handle with a port, then submit an overlapped `ReadFile` | Completion key, operation pointer, byte count and success/failure | Already in **that operation's** buffer on success |

## Prerequisites

- Linux 5+ or macOS 12+: C11 compiler and Make 3.81+. Windows 10/11: Visual Studio 2022 Build Tools with the C++ workload (includes the C compiler) and a Windows SDK.
- Open a shell at the repository root; use a Developer Command Prompt on Windows. Choose the step for your OS; comparison does not require owning all three. No service, sudo, downloads or cloud costs.
- Optional preparation: [the Linux epoll HTTP client](epoll_en.md). Here the transport stays on the same machine and the protocol is deliberately smaller than HTTP.

## Steps

### STEP 1: Predict the parser's state after two bytes

Wire format: one unsigned length (1–8), then that many payload bytes. The producer sends `03 C A T | 01 X | 02 O K`; the bars describe **logical** boundaries, not I/O boundaries. In the [shared parser](assets/async_io/frames.c), `want` is the target length and `have` is the number collected. After reading `03 C`, predict both counters. After reading another chunk `A T 01`, predict what has been emitted.

Run from the repository root (Unix shell):

```bash
cd software/assets/async_io
make build/test_frames && ./build/test_frames
# Expected output: PASS: 256 chunkings; invalid lengths and truncated EOF rejected
```

On Windows the first command block in STEP 3 runs this same test. The [test](assets/async_io/test_frames.c) tries every cut/no-cut choice in the eight gaps of the input: one read, nine one-byte reads, and everything between. These are parser tests, not OS event simulations.

### ✅ Checkpoint

- [ ] After the first chunk: `want=3, have=1`, no output. After the second: emitted `CAT`, now `want=1, have=0`.
- [ ] EOF now would be a truncated frame, not a fourth empty message.

### STEP 2: Drain a ready descriptor on Linux or macOS

Run in the directory from STEP 1. The [readiness example](assets/async_io/ready.c) uses a local pipe, not a socket or external server. The compiler selects a real kernel API for the host.

```bash
make test run
# Expected output (last four lines):
# frame=CAT
# frame=X
# frame=OK
# frames=3
```

Follow `watch → wait_readable → read`. Linux registers `EPOLLIN`; macOS registers `EVFILT_READ`. Both use level-triggered notifications here. Initially the producer writes only `03 C`. After those bytes are drained, a nonblocking read returns `EAGAIN`: the pipe is empty **now**, but its writer is still open. To make this repeatable without threads or sleeps, the harness then supplies the remaining bytes and closes the writer. Wait again and drain even if the event also mentions hangup/EOF. A Unix `read` of zero bytes for this nonzero buffer size signals end of stream.

Now observe the point at which a real event loop must give up the CPU without losing state:

```bash
make trace
# Expected output includes (selected lines):
# read=2 want=3 have=1 frames=0
# EAGAIN: want=3 have=1
# ready: try read
# read=2 want=0 have=0 frames=1
# EOF: frames=3
```

Notice that the first wakeup produced **no** complete message. The second supplied the remaining bytes for all three. These counts are a consequence of this staged pipe, not a promise about packet delivery or the number of events per frame.

### ✅ Checkpoint

- [ ] Why not discard a partial message at `EAGAIN`? Because `A T` completes the message on the **next** wakeup.
- [ ] Why not finish immediately on hangup? The last seven bytes can still be in the pipe.

### STEP 3: Consume a completed read on Windows

From the repository root in a **Developer Command Prompt**:

```bat
cd software\assets\async_io
test-windows.cmd
rem Expected output ends with: frame=CAT, frame=X, frame=OK, frames=3 (four lines).
```

The [native Windows example](assets/async_io/iocp.c) uses a local byte-mode named pipe. It connects both ends before attaching the read handle to an IOCP. It submits a two-byte overlapped read **before** the producer writes. A pending read is not an error; even an immediate success queues a completion in the default notification mode used here. Only after dequeuing does the loop pass the reported byte count to the same parser and reuse the buffer. The closed named pipe reports `ERROR_BROKEN_PIPE`, which can appear at submission or as a failed completion; do not wait for a packet after immediate failure. This is named-pipe behavior, not a general rule for all socket APIs.

### ✅ Checkpoint

- [ ] Why not call another `ReadFile` to retrieve the bytes of this completion? It would request the **next** bytes.
- [ ] If you allowed two reads in flight, each would need its own live `OVERLAPPED` and buffer, identifiable until its completion is consumed.

## What you learned

- Reassemble messages by length, not by counting wakeups, reads or completions.
- Readiness tells you to try an operation; completion describes an operation you previously submitted.
- The kernel contracts need separate tests. A single matching transcript does not establish identical scheduling. The runnable test on each OS also checks the transcript against [the same fixture](assets/async_io/expected.txt).
- Next, revisit [the epoll HTTP client](epoll_en.md) and identify the per-request state that survives multiple wakeups.

Verification at authoring time: the Linux arm64 epoll and macOS arm64 kqueue programs passed the parser tests and transcript check with real pipes. The Windows C sources were cross-compiled to x86-64 object files; native Windows linking and execution of `test-windows.cmd` remain unverified.

## Troubleshooting

| Symptom                       | Explanation / fix                                                                                                                       |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `cl` not found                | Start the VS Developer Command Prompt after installing the C++ workload. WSL targets Linux epoll, not Windows IOCP.                     |
| The last frame disappeared    | Check whether you exited on hangup before draining, or reset parser state after a short read.                                           |
| A modified Windows loop hangs | Keep one packet per submitted operation; don't consume an immediate success twice or wait for a packet from an immediately failed read. |

## Cleanup

No background process survives the sample. From the asset directory, remove only generated files if desired:

```bash
rm -rf ./build
# Expected output: none (Linux/macOS).
```

```bat
if exist build rmdir /s /q build
rem Expected output: none (Windows).
```

## References

- [Linux man-pages: epoll(7)](https://man7.org/linux/man-pages/man7/epoll.7.html)
- [FreeBSD manual: kqueue(2), kevent(2)](https://man.freebsd.org/cgi/man.cgi?query=kqueue&sektion=2)
- [Microsoft: I/O completion ports](https://learn.microsoft.com/en-us/windows/win32/fileio/i-o-completion-ports)
- [Microsoft: ReadFile](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-readfile)
- [Microsoft: GetQueuedCompletionStatus](https://learn.microsoft.com/en-us/windows/win32/api/ioapiset/nf-ioapiset-getqueuedcompletionstatus)
