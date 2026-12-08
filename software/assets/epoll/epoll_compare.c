#include "compare_common.h"
#include <fcntl.h>
#include <sys/epoll.h>

enum state { CONNECTING, SENDING, READING, DONE };
struct request_state {
    int fd;
    enum state state;
    size_t sent, used;
    char response[RESPONSE_SIZE];
};
static void finish(int epfd, struct request_state *r, int *remaining) {
    if (epoll_ctl(epfd, EPOLL_CTL_DEL, r->fd, NULL)) die("epoll_ctl DEL");
    close(r->fd);
    r->state = DONE;
    --*remaining;
}
static void update(int epfd, struct request_state *r, unsigned events) {
    struct epoll_event ev = { .events = events, .data.ptr = r };
    if (epoll_ctl(epfd, EPOLL_CTL_MOD, r->fd, &ev)) die("epoll_ctl MOD");
}
int main(void) {
    init();
    int epfd = epoll_create1(EPOLL_CLOEXEC);
    if (epfd < 0) die("epoll_create1");
    struct request_state *rs = calloc(COUNT, sizeof *rs);
    if (!rs) die("calloc");
    for (int i = 0; i < COUNT; i++) {
        struct request_state *r = &rs[i];
        r->fd = socket(AF_INET, SOCK_STREAM | SOCK_NONBLOCK, 0);
        if (r->fd < 0) die("socket");
        int rc = connect(r->fd, (struct sockaddr *)&address, sizeof address);
        if (rc && errno != EINPROGRESS) die("connect");
        r->state = rc == 0 ? SENDING : CONNECTING;
        struct epoll_event ev = { .events = EPOLLOUT, .data.ptr = r };
        if (epoll_ctl(epfd, EPOLL_CTL_ADD, r->fd, &ev)) die("epoll_ctl ADD");
    }
    int remaining = COUNT, success = 0;
    struct epoll_event events[128];
    while (remaining) {
        struct timespec now;
        if (clock_gettime(CLOCK_MONOTONIC, &now)) die("clock_gettime");
        double remaining_ms = TIMEOUT_SECONDS * 1000.0 -
            ((now.tv_sec - start_time.tv_sec) * 1000.0 + (now.tv_nsec - start_time.tv_nsec) / 1e6);
        if (remaining_ms <= 0) { fprintf(stderr, "timeout: %d requests remain\n", remaining); return 1; }
        int n = epoll_wait(epfd, events, 128, (int)remaining_ms + 1);
        if (n < 0) { if (errno == EINTR) continue; die("epoll_wait"); }
        for (int i = 0; i < n; i++) {
            struct request_state *r = events[i].data.ptr;
            if (r->state == CONNECTING) {
                int error = 0; socklen_t len = sizeof error;
                if (getsockopt(r->fd, SOL_SOCKET, SO_ERROR, &error, &len)) die("getsockopt");
                if (error) { errno = error; die("connect completion"); }
                r->state = SENDING;
            }
            if (r->state == SENDING) {
                while (r->sent < sizeof request - 1) {
                    ssize_t k = send(r->fd, request + r->sent, sizeof request - 1 - r->sent, 0);
                    if (k > 0) r->sent += (size_t)k;
                    else if (k < 0 && errno == EINTR) continue;
                    else if (k < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) break;
                    else die("send");
                }
                if (r->sent == sizeof request - 1) { r->state = READING; update(epfd, r, EPOLLIN); }
                else continue;
            }
            if (r->state == READING) {
                for (;;) {
                    if (r->used == sizeof r->response - 1) { fprintf(stderr, "response too large\n"); return 1; }
                    ssize_t k = recv(r->fd, r->response + r->used, sizeof r->response - 1 - r->used, 0);
                    if (k > 0) { r->used += (size_t)k; r->response[r->used] = 0; }
                    else if (k == 0) { success += valid(r->response, r->used); finish(epfd, r, &remaining); break; }
                    else if (errno == EINTR) continue;
                    else if (errno == EAGAIN || errno == EWOULDBLOCK) break;
                    else die("recv");
                }
            }
        }
    }
    report("epoll", success, 1);
    free(rs); close(epfd);
    return success == COUNT ? 0 : 1;
}
