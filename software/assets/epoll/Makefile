CC ?= gcc
CFLAGS ?= -Wall -Wextra -Werror -std=c11 -O2
COUNT ?= 1000
PKG_CONFIG ?= pkg-config

.PHONY: all build build-server build-compare test run compare libevent-demo clean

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
	sh run-clients.sh ./epoll_http

compare: build-server build-compare
	sh run-clients.sh ./pthread_http ./epoll_compare

libevent_readiness: libevent_readiness.c
	@$(PKG_CONFIG) --exists 'libevent >= 2.1' || { echo 'Install Libevent 2.1+ development files and pkg-config' >&2; exit 1; }
	$(CC) $(CPPFLAGS) $(CFLAGS) -o $@ $< $$($(PKG_CONFIG) --cflags --libs libevent) $(LDFLAGS) $(LDLIBS)

libevent-demo: libevent_readiness
	./libevent_readiness

clean:
	rm -f epoll_http pthread_http epoll_compare server/fake_server libevent_readiness
