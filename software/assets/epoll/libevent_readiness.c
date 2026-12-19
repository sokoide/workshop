#include <event2/event.h>
#include <event2/util.h>
#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <unistd.h>

struct reader {
    struct event_base *base;
    int writer;
    char bytes[6]; /* Five payload bytes plus room to detect excess input. */
    size_t used;
    int ok;
};

static void on_read(evutil_socket_t fd, short events, void *arg) {
    struct reader *r = arg;
    if (events & EV_TIMEOUT) {
        fputs("timed out waiting for the reader\n", stderr);
        event_base_loopbreak(r->base);
        return;
    }

    /* EV_READ is not a completed read: the callback still calls recv(). */
    ssize_t n = recv(fd, r->bytes + r->used, sizeof r->bytes - r->used, 0);
    if (n < 0 && (errno == EAGAIN || errno == EWOULDBLOCK || errno == EINTR))
        return;

    if (n > 0) {
        r->used += (size_t)n;
        if (r->used == 2 && r->writer >= 0) {
            /* Release the second fragment only after observing the first. */
            puts("received first fragment: he");
            if (write(r->writer, "llo", 3) != 3) {
                fputs("could not send the second fragment\n", stderr);
                event_base_loopbreak(r->base);
                return;
            }
            close(r->writer);
            r->writer = -1;
        }
        if (r->used < sizeof r->bytes)
            return; /* EV_PERSIST keeps the event registered. */
    }

    if (n == 0 && r->used == 5 && memcmp(r->bytes, "hello", 5) == 0) {
        puts("EOF: hello");
        r->ok = 1;
    } else if (n < 0) {
        perror("recv");
    } else {
        fputs("unexpected stream contents\n", stderr);
    }
    event_base_loopbreak(r->base);
}

int main(void) {
    int sockets[2];
    if (socketpair(AF_UNIX, SOCK_STREAM, 0, sockets) < 0) {
        perror("socketpair");
        return EXIT_FAILURE;
    }

    struct reader r = {.base = event_base_new(), .writer = sockets[1]};
    struct event *read_event = NULL;
    struct timeval timeout = {.tv_sec = 3};
    if (!r.base || evutil_make_socket_nonblocking(sockets[0]) < 0)
        goto cleanup;

    printf("backend: %s\n", event_base_get_method(r.base));
    read_event = event_new(r.base, sockets[0], EV_READ | EV_PERSIST, on_read, &r);
    if (!read_event || event_add(read_event, &timeout) < 0)
        goto cleanup;
    if (write(r.writer, "he", 2) != 2)
        goto cleanup;
    if (event_base_dispatch(r.base) < 0)
        r.ok = 0;

cleanup:
    if (read_event)
        event_free(read_event);
    if (r.base)
        event_base_free(r.base);
    close(sockets[0]);
    if (r.writer >= 0)
        close(r.writer);
    if (!r.ok)
        fputs("readiness demo failed\n", stderr);
    return r.ok ? EXIT_SUCCESS : EXIT_FAILURE;
}
