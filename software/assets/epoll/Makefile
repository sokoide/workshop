CC ?= gcc
CFLAGS ?= -Wall -Wextra -Werror -std=c11 -O2
COUNT ?= 10000

.PHONY: all build build-server build-compare test run compare clean

all: build

build: epoll_http

epoll_http: epoll_http.c
	$(CC) $(CFLAGS) -o $@ $<

build-server:
	cd server && GO111MODULE=off go build -o fake_server main.go

build-compare:
	$(CC) $(CFLAGS) -pthread -DCOUNT=$(COUNT) -o pthread_http pthread_http.c
	$(CC) $(CFLAGS) -DCOUNT=$(COUNT) -o epoll_compare epoll_compare.c

test:
	cd server && go test -race -v ./...

run: build build-server
	@./server/fake_server 127.0.0.1:18080 >/dev/null 2>&1 & \
	SERVER_PID=$$!; \
	trap 'kill $$SERVER_PID 2>/dev/null || true' EXIT; \
	i=0; while [ $$i -lt 40 ]; do \
		if command -v curl >/dev/null 2>&1; then \
			curl -sf http://127.0.0.1:18080/fake1/0 >/dev/null 2>&1 && break; \
		else \
			sleep 0.2; break; \
		fi; \
		i=$$((i + 1)); sleep 0.05; \
	done; \
	./epoll_http

compare: build-server build-compare
	@set -eu; \
	./server/fake_server 127.0.0.1:18080 >/dev/null 2>&1 & \
	SERVER_PID=$$!; \
	trap 'kill "$$SERVER_PID" 2>/dev/null || true; wait "$$SERVER_PID" 2>/dev/null || true' EXIT; \
	i=0; while [ $$i -lt 40 ]; do \
		if curl --silent --fail --max-time 1 http://127.0.0.1:18080/fake1/0 >/dev/null 2>&1; then break; fi; \
		if ! kill -0 "$$SERVER_PID" 2>/dev/null; then echo 'fake_server exited; check whether port 18080 is already in use' >&2; exit 1; fi; \
		i=$$((i + 1)); sleep 0.1; \
	done; \
	if [ $$i -eq 40 ]; then echo 'fake_server did not become ready' >&2; exit 1; fi; \
	if ! kill -0 "$$SERVER_PID" 2>/dev/null; then echo 'fake_server exited; check whether port 18080 is already in use' >&2; exit 1; fi; \
	./pthread_http; \
	./epoll_compare

clean:
	rm -f epoll_http pthread_http epoll_compare server/fake_server
