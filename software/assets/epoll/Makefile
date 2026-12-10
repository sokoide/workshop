CC ?= gcc
CFLAGS ?= -Wall -Wextra -Werror -std=c11 -O2
COUNT ?= 1000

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
	sh run-clients.sh ./epoll_http

compare: build-server build-compare
	sh run-clients.sh ./pthread_http ./epoll_compare

clean:
	rm -f epoll_http pthread_http epoll_compare server/fake_server
