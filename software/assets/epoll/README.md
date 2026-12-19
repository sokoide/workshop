# epoll Single-Thread Async HTTP GET Sample (C + Go Fake Server)

Minimal Linux `epoll` example accompanying `software/epoll_en.md` and `software/epoll_ja.md`.
The C client executes three concurrent HTTP GET requests on a single OS thread (`Threads: 1`) against a tiny Go fake server (`/fake1/<seconds>`).

## Files

- `epoll_http.c`: Single-threaded `epoll` client (`O_NONBLOCK`, `EINPROGRESS`, `ev.data.ptr`, `EAGAIN` yield/resume)
- `libevent_readiness.c`: Optional Libevent readiness demo for Linux and macOS
- `pthread_http.c` / `epoll_compare.c`: 10,000 blocking threads vs one `epoll` thread comparison
- `compare_common.h`: Shared request data, test-response check, and client metrics
- `server/`: Simple Go HTTP server implementing `/fake1/<seconds>` (sleeps `<seconds>` and returns `200 OK`)
- `run-clients.sh`: Starts the server, waits for readiness, runs the clients, and stops the server
- `Makefile`: `build`, `test`, `run`, `build-compare`, `compare`, `libevent-demo`, and `clean` targets

## Usage (Linux)

Install a C compiler, Go, and curl. Leave TCP port `18080` free.

```bash
make test
make run

# Compare 10,000 pthreads with one epoll thread (Linux; about 10 seconds)
make compare COUNT=10000

# Optionally use a smaller request count
make compare COUNT=100
```

`make compare` defaults to `COUNT=1000`; pass `COUNT=10000` to reproduce the 10,000-request simulation in the workshop. The target builds the comparison programs and a local fake server, then runs each client once. The pthread client creates one blocking thread per request; the epoll client keeps the same number of nonblocking sockets in one OS thread. Both check the status and body expected from this test server; this is not a general HTTP parser.

Each client prints elapsed time, user/system CPU time, average CPU use, peak RSS, and peak virtual memory (`VmPeak`). These are measurements of the client process; `getrusage(RUSAGE_SELF)` includes all its threads but excludes the Go server. Average CPU use is `(user + system CPU seconds) / elapsed seconds * 100`, so one fully used core is 100% and the value can exceed 100% when multiple cores are active. Each mode's run time includes the server's five-second delay plus setup and processing, so the full comparison normally takes a little over ten seconds. The target runs each mode once in pthread-then-epoll order; repeat it to compare measurements. The pthread version needs enough process/thread resources; the default count is 1,000.

## Optional Libevent demo (Linux or macOS)

With Libevent 2.1+ development files and `pkg-config` available, run
`make libevent-demo`. It reports the selected backend and receives two
fragments over a local socket pair. No Go server is needed for this target.
