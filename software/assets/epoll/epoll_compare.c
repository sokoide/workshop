#include "compare_common.h"
#include <sys/epoll.h>

enum request_phase { CONNECTING, SENDING, READING, DONE };
struct request_state {
    int fd;
    enum request_phase phase;
    size_t sent_bytes, received_bytes; /* Progress saved between readiness events. */
    char response[RESPONSE_SIZE];
};
static void finish(int epoll_fd, struct request_state *request, int *requests_remaining)
{
    if (epoll_ctl(epoll_fd, EPOLL_CTL_DEL, request->fd, NULL))
        die("epoll_ctl DEL");
    close(request->fd);
    request->phase = DONE;
    --*requests_remaining;
}
static void update(int epoll_fd, struct request_state *request, unsigned events)
{
    struct epoll_event event = {.events = events, .data.ptr = request};
    if (epoll_ctl(epoll_fd, EPOLL_CTL_MOD, request->fd, &event))
        die("epoll_ctl MOD");
}
int main(void)
{
    init();
    int epoll_fd = epoll_create1(EPOLL_CLOEXEC);
    if (epoll_fd < 0)
        die("epoll_create1");
    struct request_state *rs = calloc(COUNT, sizeof *rs);
    if (!rs)
        die("calloc");
    for (int i = 0; i < COUNT; i++) {
        struct request_state *request = &rs[i];
        /* Start each connection without blocking, then watch it for connect completion. */
        request->fd = socket(AF_INET, SOCK_STREAM | SOCK_NONBLOCK, 0);
        if (request->fd < 0)
            die("socket");
        int connect_result = connect(request->fd, (struct sockaddr *)&address, sizeof address);
        if (connect_result && errno != EINPROGRESS)
            die("connect");
        request->phase = connect_result == 0 ? SENDING : CONNECTING;
        struct epoll_event event = {.events = EPOLLOUT, .data.ptr = request};
        if (epoll_ctl(epoll_fd, EPOLL_CTL_ADD, request->fd, &event))
            die("epoll_ctl ADD");
    }
    int requests_remaining = COUNT, success = 0;
    /* This is the maximum number returned per wait, not the total socket limit. */
    struct epoll_event events[128];
    while (requests_remaining) {
        struct timespec now;
        if (clock_gettime(CLOCK_MONOTONIC, &now))
            die("clock_gettime");
        double remaining_ms =
            TIMEOUT_SECONDS * 1000.0 -
            ((now.tv_sec - start_time.tv_sec) * 1000.0 + (now.tv_nsec - start_time.tv_nsec) / 1e6);
        if (remaining_ms <= 0) {
            fprintf(stderr, "timeout: %d requests remain\n", requests_remaining);
            return 1;
        }
        int ready_count = epoll_wait(epoll_fd, events, 128, (int)remaining_ms + 1);
        if (ready_count < 0) {
            if (errno == EINTR)
                continue;
            die("epoll_wait");
        }
        for (int i = 0; i < ready_count; i++) {
            struct request_state *request = events[i].data.ptr;
            if (request->phase == CONNECTING) {
                int error = 0;
                socklen_t len = sizeof error;
                /* EPOLLOUT means connect finished; SO_ERROR distinguishes success from failure. */
                if (getsockopt(request->fd, SOL_SOCKET, SO_ERROR, &error, &len))
                    die("getsockopt");
                if (error) {
                    errno = error;
                    die("connect completion");
                }
                request->phase = SENDING;
            }
            if (request->phase == SENDING) {
                /* Save partial progress and wait again if the socket would block. */
                while (request->sent_bytes < sizeof http_request - 1) {
                    ssize_t bytes = send(request->fd, http_request + request->sent_bytes,
                                         sizeof http_request - 1 - request->sent_bytes, 0);
                    if (bytes > 0)
                        request->sent_bytes += (size_t)bytes;
                    else if (bytes < 0 && errno == EINTR)
                        continue;
                    else if (bytes < 0 && (errno == EAGAIN || errno == EWOULDBLOCK))
                        break;
                    else
                        die("send");
                }
                if (request->sent_bytes == sizeof http_request - 1) {
                    request->phase = READING;
                    update(epoll_fd, request, EPOLLIN);
                } else
                    continue;
            }
            if (request->phase == READING) {
                /* Drain available bytes until the response closes or recv() would block. */
                for (;;) {
                    if (request->received_bytes == sizeof request->response - 1) {
                        fprintf(stderr, "response too large\n");
                        return 1;
                    }
                    ssize_t bytes = recv(request->fd, request->response + request->received_bytes,
                                         sizeof request->response - 1 - request->received_bytes, 0);
                    if (bytes > 0) {
                        request->received_bytes += (size_t)bytes;
                        request->response[request->received_bytes] = 0;
                    } else if (bytes == 0) {
                        success +=
                            matches_test_response(request->response, request->received_bytes);
                        finish(epoll_fd, request, &requests_remaining);
                        break;
                    } else if (errno == EINTR)
                        continue;
                    else if (errno == EAGAIN || errno == EWOULDBLOCK)
                        break;
                    else
                        die("recv");
                }
            }
        }
    }
    report("epoll", success, 1);
    free(rs);
    close(epoll_fd);
    return success == COUNT ? 0 : 1;
}
