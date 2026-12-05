#define _POSIX_C_SOURCE 200809L

#include <arpa/inet.h>
#include <errno.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/epoll.h>
#include <sys/socket.h>
#include <time.h>
#include <unistd.h>

#define SERVER_IP   "127.0.0.1"
#define SERVER_PORT 18080
#define MAX_REQS    3

enum State { ST_CONNECTING, ST_WRITING, ST_READING, ST_DONE };

struct HttpReq {
    int fd;
    const char *path;
    enum State state;
    char send_buf[256];
    size_t send_len;
    size_t send_off;
    char recv_buf[4096];
    size_t recv_len;
    int wakeups;
    int yields;
};

static long elapsed_ms(const struct timespec *start) {
    struct timespec now;
    clock_gettime(CLOCK_MONOTONIC, &now);
    return (now.tv_sec - start->tv_sec) * 1000L +
           (now.tv_nsec - start->tv_nsec) / 1000000L;
}

static void print_process_threads(void) {
    FILE *fp = fopen("/proc/self/status", "r");
    if (!fp) {
        return;
    }
    char line[256];
    while (fgets(line, sizeof(line), fp)) {
        if (strncmp(line, "Threads:", 8) == 0) {
            printf("Process %s", line);
            break;
        }
    }
    fclose(fp);
}

static void finish_req(int epfd, struct HttpReq *req, int *active, const char *err_msg) {
    epoll_ctl(epfd, EPOLL_CTL_DEL, req->fd, NULL);
    close(req->fd);
    req->state = ST_DONE;
    (*active)--;
    if (err_msg) {
        fprintf(stderr, "[error] %s: %s\n", req->path, err_msg);
    }
}

static struct HttpReq *start_get(int epfd, const char *path) {
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) {
        perror("socket");
        exit(1);
    }
    int flags = fcntl(fd, F_GETFL, 0);
    if (flags < 0 || fcntl(fd, F_SETFL, flags | O_NONBLOCK) < 0) {
        perror("fcntl(O_NONBLOCK)");
        exit(1);
    }

    struct sockaddr_in addr;
    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons(SERVER_PORT);
    if (inet_pton(AF_INET, SERVER_IP, &addr.sin_addr) != 1) {
        fprintf(stderr, "inet_pton failed\n");
        exit(1);
    }

    int rc = connect(fd, (struct sockaddr *)&addr, sizeof(addr));
    if (rc < 0 && errno != EINPROGRESS) {
        perror("connect");
        exit(1);
    }

    /* Allocate continuation state on the heap; no thread is bound to this request. */
    struct HttpReq *req = calloc(1, sizeof(*req));
    if (!req) {
        perror("calloc");
        exit(1);
    }
    req->fd = fd;
    req->path = path;
    req->state = (rc == 0) ? ST_WRITING : ST_CONNECTING;
    int n = snprintf(req->send_buf, sizeof(req->send_buf),
                     "GET %s HTTP/1.1\r\nHost: %s:%d\r\nConnection: close\r\n\r\n",
                     path, SERVER_IP, SERVER_PORT);
    req->send_len = (size_t)n;

    struct epoll_event ev;
    memset(&ev, 0, sizeof(ev));
    ev.events = EPOLLOUT;
    ev.data.ptr = req; /* Kernel stores our heap pointer and returns it on wakeup. */
    if (epoll_ctl(epfd, EPOLL_CTL_ADD, fd, &ev) < 0) {
        perror("epoll_ctl(ADD)");
        exit(1);
    }
    printf("[start]  %-14s fd=%d ptr=%p (%s)\n",
           req->path, req->fd, (void *)req,
           (req->state == ST_CONNECTING) ? "EINPROGRESS -> wait EPOLLOUT" : "connected -> wait EPOLLOUT");
    return req;
}

static void handle_write(int epfd, struct HttpReq *req, int *active, const struct timespec *t0) {
    while (req->send_off < req->send_len) {
        ssize_t n = send(req->fd, req->send_buf + req->send_off, req->send_len - req->send_off, 0);
        if (n > 0) {
            req->send_off += (size_t)n;
            continue;
        }
        if (n < 0 && errno == EINTR) {
            continue;
        }
        if (n < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
            req->yields++;
            printf("[%4ldms] %-14s send EAGAIN -> yield\n", elapsed_ms(t0), req->path);
            return;
        }
        finish_req(epfd, req, active, strerror(errno));
        return;
    }

    req->state = ST_READING;
    struct epoll_event ev;
    memset(&ev, 0, sizeof(ev));
    ev.events = EPOLLIN;
    ev.data.ptr = req;
    if (epoll_ctl(epfd, EPOLL_CTL_MOD, req->fd, &ev) < 0) {
        finish_req(epfd, req, active, strerror(errno));
        return;
    }
    printf("[%4ldms] %-14s sent GET -> switched to EPOLLIN (yield to loop)\n",
           elapsed_ms(t0), req->path);
}

static void handle_read(int epfd, struct HttpReq *req, int *active, const struct timespec *t0) {
    for (;;) {
        size_t space = sizeof(req->recv_buf) - 1 - req->recv_len;
        if (space == 0) {
            finish_req(epfd, req, active, "response buffer full");
            return;
        }
        ssize_t n = recv(req->fd, req->recv_buf + req->recv_len, space, 0);
        if (n > 0) {
            req->recv_len += (size_t)n;
            req->recv_buf[req->recv_len] = '\0';
            continue;
        }
        if (n == 0) {
            const char *body = strstr(req->recv_buf, "\r\n\r\n");
            body = body ? body + 4 : req->recv_buf;
            printf("[%4ldms] %-14s DONE (wakeups=%d, yields=%d) body=%s",
                   elapsed_ms(t0), req->path, req->wakeups, req->yields, body);
            if (req->recv_len == 0 || req->recv_buf[req->recv_len - 1] != '\n') {
                printf("\n");
            }
            finish_req(epfd, req, active, NULL);
            return;
        }
        if (errno == EINTR) {
            continue;
        }
        if (errno == EAGAIN || errno == EWOULDBLOCK) {
            req->yields++;
            printf("[%4ldms] %-14s recv EAGAIN (buffered=%zuB) -> yield to epoll_wait\n",
                   elapsed_ms(t0), req->path, req->recv_len);
            return;
        }
        finish_req(epfd, req, active, strerror(errno));
        return;
    }
}

static void step_req(int epfd, struct HttpReq *req, uint32_t events, int *active, const struct timespec *t0) {
    req->wakeups++;
    if (req->state == ST_CONNECTING) {
        int so_err = 0;
        socklen_t len = sizeof(so_err);
        if (getsockopt(req->fd, SOL_SOCKET, SO_ERROR, &so_err, &len) < 0 || so_err != 0) {
            finish_req(epfd, req, active, strerror(so_err ? so_err : errno));
            return;
        }
        req->state = ST_WRITING;
    }
    if (req->state == ST_WRITING && (events & (EPOLLOUT | EPOLLERR | EPOLLHUP))) {
        handle_write(epfd, req, active, t0);
        return;
    }
    if (req->state == ST_READING && (events & (EPOLLIN | EPOLLERR | EPOLLHUP))) {
        handle_read(epfd, req, active, t0);
    }
}

int main(void) {
    int epfd = epoll_create1(EPOLL_CLOEXEC);
    if (epfd < 0) {
        perror("epoll_create1");
        return 1;
    }

    print_process_threads();

    struct timespec t0;
    clock_gettime(CLOCK_MONOTONIC, &t0);

    const char *paths[MAX_REQS] = {"/fake1/3", "/fake1/1", "/fake1/2"};
    struct HttpReq *reqs[MAX_REQS];
    for (int i = 0; i < MAX_REQS; i++) {
        reqs[i] = start_get(epfd, paths[i]);
    }

    int active = MAX_REQS;
    struct epoll_event events[MAX_REQS];
    while (active > 0) {
        int n = epoll_wait(epfd, events, MAX_REQS, -1);
        if (n < 0) {
            if (errno == EINTR) {
                continue;
            }
            perror("epoll_wait");
            break;
        }
        for (int i = 0; i < n; i++) {
            /* Resume the exact continuation pointer returned by the kernel. */
            struct HttpReq *req = (struct HttpReq *)events[i].data.ptr;
            step_req(epfd, req, events[i].events, &active, &t0);
        }
    }

    printf("Total elapsed: %ldms (all %d requests completed on 1 OS thread)\n",
           elapsed_ms(&t0), MAX_REQS);

    for (int i = 0; i < MAX_REQS; i++) {
        if (reqs[i]->state != ST_DONE) {
            close(reqs[i]->fd);
        }
        free(reqs[i]);
    }
    close(epfd);
    return 0;
}
