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
#include <unistd.h>

#define SERVER_IP "127.0.0.1"
#define SERVER_PORT 18080
#define REQUEST_COUNT 3
#define RESPONSE_SIZE 4096

/* Each request keeps its progress here while the program handles other sockets. */
enum RequestState { CONNECTING, WRITING, READING, DONE };

struct Request {
    int fd;                         /* Socket for this request. */
    const char *path;               /* URL path sent to the test server. */
    enum RequestState state;        /* What to do when this socket is ready. */
    char message[256];              /* HTTP request to send. */
    size_t message_length;          /* Number of bytes in message. */
    size_t sent_bytes;              /* Number of bytes already sent. */
    char response[RESPONSE_SIZE];  /* Bytes received so far, plus '\0'. */
    size_t received_bytes;          /* Number of response bytes stored. */
};

static void fail(const char *operation)
{
    perror(operation);              /* perror prints operation and current errno. */
    exit(EXIT_FAILURE);
}

static struct Request *start_request(int epoll_fd, const char *path)
{
    struct Request *request = calloc(1, sizeof(*request));
    if (request == NULL) {
        fail("calloc");
    }

    request->path = path;
    request->fd = socket(AF_INET, SOCK_STREAM, 0);
    if (request->fd == -1) {
        fail("socket");
    }

    /* Make connect(), send(), and recv() return instead of waiting for the network. */
    int flags = fcntl(request->fd, F_GETFL, 0);
    if (flags == -1 || fcntl(request->fd, F_SETFL, flags | O_NONBLOCK) == -1) {
        fail("fcntl");
    }

    struct sockaddr_in address = {0};
    address.sin_family = AF_INET;                 /* IPv4 address follows. */
    address.sin_port = htons(SERVER_PORT);        /* Store port in network byte order. */
    if (inet_pton(AF_INET, SERVER_IP, &address.sin_addr) != 1) {
        fprintf(stderr, "invalid server address\n");
        exit(EXIT_FAILURE);
    }

    /* A nonblocking connect may still be in progress when connect() returns. */
    if (connect(request->fd, (struct sockaddr *)&address, sizeof(address)) == -1) {
        if (errno != EINPROGRESS) {
            fail("connect");
        }
        request->state = CONNECTING;
    } else {
        request->state = WRITING;                 /* Connection completed immediately. */
    }

    int length = snprintf(request->message, sizeof(request->message),
                          "GET %s HTTP/1.1\r\nHost: %s:%d\r\n"
                          "Connection: close\r\n\r\n",
                          path, SERVER_IP, SERVER_PORT);
    if (length < 0 || (size_t)length >= sizeof(request->message)) {
        fprintf(stderr, "HTTP request is too long\n");
        exit(EXIT_FAILURE);
    }
    request->message_length = (size_t)length;

    /* epoll returns this pointer with the event, identifying the request to resume. */
    struct epoll_event event = {0};
    event.events = EPOLLOUT;                     /* First wait until the socket can write. */
    event.data.ptr = request;
    if (epoll_ctl(epoll_fd, EPOLL_CTL_ADD, request->fd, &event) == -1) {
        fail("epoll_ctl ADD");
    }

    return request;
}

static void close_request(int epoll_fd, struct Request *request, int *active)
{
    /* Remove the socket from epoll before closing it. */
    (void)epoll_ctl(epoll_fd, EPOLL_CTL_DEL, request->fd, NULL);
    close(request->fd);
    request->state = DONE;
    (*active)--;                                 /* One fewer request remains. */
}

static void handle_event(int epoll_fd, struct epoll_event event, int *active)
{
    struct Request *request = event.data.ptr;    /* Recover the request saved at ADD. */

    if (request->state == CONNECTING) {
        int socket_error = 0;
        socklen_t length = sizeof(socket_error);
        /* Writable means connect finished; SO_ERROR tells whether it succeeded. */
        if (getsockopt(request->fd, SOL_SOCKET, SO_ERROR,
                       &socket_error, &length) == -1) {
            fail("getsockopt");
        }
        if (socket_error != 0) {
            errno = socket_error;                /* Make perror show the connect error. */
            fail("connect completion");
        }
        request->state = WRITING;
    }

    if (request->state == WRITING) {
        while (request->sent_bytes < request->message_length) {
            /* send() may accept only part of the message, so remember the offset. */
            ssize_t count = send(request->fd,
                                 request->message + request->sent_bytes,
                                 request->message_length - request->sent_bytes, 0);
            if (count > 0) {
                request->sent_bytes += (size_t)count;
                continue;
            }
            if (count == -1 && errno == EINTR) {
                continue;                        /* Retry if a signal interrupted send(). */
            }
            if (count == -1 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
                return;                          /* Wait for the next writable event. */
            }
            fail("send");
        }

        request->state = READING;
        event.events = EPOLLIN;                  /* Now wait for response bytes. */
        event.data.ptr = request;
        if (epoll_ctl(epoll_fd, EPOLL_CTL_MOD, request->fd, &event) == -1) {
            fail("epoll_ctl MOD");
        }
        return;                                  /* Let the loop handle other requests. */
    }

    if (request->state == READING) {
        for (;;) {
            size_t space = sizeof(request->response) - 1 - request->received_bytes;
            if (space == 0) {
                fprintf(stderr, "%s: response is too large\n", request->path);
                exit(EXIT_FAILURE);
            }

            /* Read available bytes; zero means the server closed the connection. */
            ssize_t count = recv(request->fd,
                                 request->response + request->received_bytes,
                                 space, 0);
            if (count > 0) {
                request->received_bytes += (size_t)count;
                request->response[request->received_bytes] = '\0';
                continue;
            }
            if (count == 0) {
                const char *body = strstr(request->response, "\r\n\r\n");
                printf("%s: %s", request->path, body ? body + 4 : request->response);
                close_request(epoll_fd, request, active);
                return;
            }
            if (errno == EINTR) {
                continue;                        /* Retry if a signal interrupted recv(). */
            }
            if (errno == EAGAIN || errno == EWOULDBLOCK) {
                return;                          /* Keep saved bytes; wait for more. */
            }
            fail("recv");
        }
    }
}

int main(void)
{
    int epoll_fd = epoll_create1(0);              /* Create the event collection. */
    if (epoll_fd == -1) {
        fail("epoll_create1");
    }

    const char *paths[REQUEST_COUNT] = {
        "/fake1/3", "/fake1/1", "/fake1/2"
    };
    struct Request *requests[REQUEST_COUNT];
    for (int i = 0; i < REQUEST_COUNT; i++) {
        requests[i] = start_request(epoll_fd, paths[i]);
    }

    int active = REQUEST_COUNT;
    struct epoll_event events[REQUEST_COUNT];
    while (active > 0) {
        /* Sleep until at least one socket is ready; -1 means no timeout. */
        int count = epoll_wait(epoll_fd, events, REQUEST_COUNT, -1);
        if (count == -1) {
            if (errno == EINTR) {
                continue;                       /* A signal interrupted the wait. */
            }
            fail("epoll_wait");
        }

        for (int i = 0; i < count; i++) {
            handle_event(epoll_fd, events[i], &active);
        }
    }

    for (int i = 0; i < REQUEST_COUNT; i++) {
        free(requests[i]);
    }
    close(epoll_fd);
    return EXIT_SUCCESS;
}
