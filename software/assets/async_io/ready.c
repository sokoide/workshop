/* Linux level-triggered epoll, or BSD/macOS level-triggered EVFILT_READ. */
#include "frames.h"
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#ifdef __linux__
#include <sys/epoll.h>
#else
#include <sys/event.h>
#include <sys/time.h>
#endif

static void fail(const char *where) { perror(where); exit(1); }
static int watch(int fd) {
#ifdef __linux__
    int q = epoll_create1(EPOLL_CLOEXEC);
    if (q < 0) fail("epoll_create1");
    struct epoll_event ev = {0};
    ev.events = EPOLLIN; ev.data.fd = fd;
    if (epoll_ctl(q, EPOLL_CTL_ADD, fd, &ev) < 0) fail("epoll_ctl");
#else
    int q = kqueue();
    if (q < 0) fail("kqueue");
    struct kevent ev;
    EV_SET(&ev, fd, EVFILT_READ, EV_ADD, 0, 0, NULL);
    if (kevent(q, &ev, 1, NULL, 0, NULL) < 0) fail("kevent register");
#endif
    return q;
}

static void wait_readable(int q) {
    int n;
#ifdef __linux__
    struct epoll_event ev;
    do { n = epoll_wait(q, &ev, 1, -1); } while (n < 0 && errno == EINTR);
#else
    struct kevent ev;
    do { n = kevent(q, NULL, 0, &ev, 1, NULL); } while (n < 0 && errno == EINTR);
    if (n > 0 && (ev.flags & EV_ERROR)) { errno = (int)ev.data; fail("kevent event"); }
#endif
    if (n < 0) fail("wait");
}

static void send_bytes(int fd, const uint8_t *data, size_t size) {
    size_t sent = 0;
    while (sent < size) {
        ssize_t n = write(fd, data + sent, size - sent);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) fail("write");
        sent += (size_t)n;
    }
}

int main(int argc, char **argv) {
    int trace = argc == 2 && !strcmp(argv[1], "--trace");
    if (argc > 1 && !trace) {
        fputs("usage: ready [--trace]\n", stderr);
        return 2;
    }
    int p[2];
    if (pipe(p) < 0) fail("pipe");
    int flags = fcntl(p[0], F_GETFL);
    if (flags < 0 || fcntl(p[0], F_SETFL, flags | O_NONBLOCK) < 0) fail("fcntl");
    int q = watch(p[0]);
    /* Staged producer makes EAGAIN observable without threads or sleeps. */
    send_bytes(p[1], sample, 2);
    Frames f = {0};
    for (;;) {
        wait_readable(q); /* Notification carries no payload. */
        if (trace) fputs("ready: try read\n", stderr);
        for (;;) {
            uint8_t buf[READ_SIZE];
            ssize_t n = read(p[0], buf, sizeof buf);
            if (!n) {
                if (trace) fprintf(stderr, "EOF: frames=%u\n", f.count);
                close(p[0]); close(q);
                if (frames_eof(&f)) { fputs("truncated frame\n", stderr); return 1; }
                printf("frames=%u\n", f.count);
                return 0;
            }
            if (n < 0) {
                if (errno == EINTR) continue;
                if (errno == EAGAIN || errno == EWOULDBLOCK) {
                    if (trace) fprintf(stderr, "EAGAIN: want=%u have=%u\n",
                                       (unsigned)f.want, (unsigned)f.have);
                    if (p[1] >= 0) {
                        send_bytes(p[1], sample + 2, sizeof sample - 2);
                        close(p[1]); p[1] = -1;
                    }
                    break; /* Keep partial frame; wait again. */
                }
                fail("read");
            }
            if (frames_feed(&f, buf, (size_t)n, print_frame, NULL)) {
                fputs("invalid length\n", stderr); return 1;
            }
            if (trace) fprintf(stderr, "read=%zd want=%u have=%u frames=%u\n",
                               n, (unsigned)f.want, (unsigned)f.have, f.count);
        }
    }
}
