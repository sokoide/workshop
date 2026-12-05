# epoll Single-Thread Async HTTP GET Sample (C + Go Fake Server)

Minimal Linux `epoll` example accompanying `software/epoll_en.md` and `software/epoll_ja.md`.
The C client executes three concurrent HTTP GET requests on a single OS thread (`Threads: 1`) against a tiny Go fake server (`/fake1/<seconds>`).

## Files

- `epoll_http.c`: Single-threaded `epoll` client (`O_NONBLOCK`, `EINPROGRESS`, `ev.data.ptr`, `EAGAIN` yield/resume)
- `server/`: Simple Go HTTP server implementing `/fake1/<seconds>` (sleeps `<seconds>` and returns `200 OK`)
- `Makefile`: `build`, `test`, `run`, and `clean` targets

## Usage (Linux)

```bash
make test
make run
```
