# epoll Single-Thread Async HTTP GET Sample (C + Go Fake Server)

Minimal Linux `epoll` example accompanying `software/epoll_en.md` and `software/epoll_ja.md`.
The C client executes three concurrent HTTP GET requests on a single OS thread (`Threads: 1`) against a tiny Go fake server (`/fake1/<seconds>`).

## Files

- `epoll_http.c`: Single-threaded `epoll` client (`O_NONBLOCK`, `EINPROGRESS`, `ev.data.ptr`, `EAGAIN` yield/resume)
- `pthread_http.c` / `epoll_compare.c`: 10,000 blocking threads vs one `epoll` thread comparison
- `server/`: Simple Go HTTP server implementing `/fake1/<seconds>` (sleeps `<seconds>` and returns `200 OK`)
- `Makefile`: `build`, `test`, `run`, `build-compare`, `compare`, and `clean` targets

## Usage (Linux)

```bash
make test
make run

# Compare 10,000 pthreads with one epoll thread (Linux; several seconds)
make compare

# Optionally use a smaller request count
make compare COUNT=100
```

`make compare` builds the comparison programs and a local fake server. The pthread client creates one blocking thread per request; the epoll client keeps the same number of nonblocking sockets in one OS thread. Both validate all HTTP responses and print elapsed time and process memory statistics. The pthread version needs enough process/thread resources; the default count is 10,000.
