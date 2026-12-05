CC ?= gcc
CFLAGS ?= -Wall -Wextra -Werror -std=c11 -O2

.PHONY: all build build-server test run clean

all: build

build: epoll_http

epoll_http: epoll_http.c
	$(CC) $(CFLAGS) -o $@ $<

build-server:
	cd server && go build -o fake_server .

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

clean:
	rm -f epoll_http server/fake_server
