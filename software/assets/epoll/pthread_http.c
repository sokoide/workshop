#include "compare_common.h"
#include <pthread.h>

static pthread_barrier_t barrier;
static int results[COUNT];

/* Each worker blocks in connect()/send()/recv(); the barrier starts their requests together. */
static void *worker(void *arg)
{
    int id = *(int *)arg;
    int barrier_result = pthread_barrier_wait(&barrier);
    if (barrier_result != 0 && barrier_result != PTHREAD_BARRIER_SERIAL_THREAD)
        return NULL;
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0)
        return NULL;
    struct timeval timeout = {.tv_sec = TIMEOUT_SECONDS};
    if (setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof timeout) ||
        setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &timeout, sizeof timeout) ||
        connect(fd, (struct sockaddr *)&address, sizeof address))
        goto done;
    size_t sent_bytes = 0, response_bytes = 0;
    char response[RESPONSE_SIZE] = {0};
    /* Blocking send() can still accept only part of a request. */
    while (sent_bytes < sizeof http_request - 1) {
        ssize_t bytes =
            send(fd, http_request + sent_bytes, sizeof http_request - 1 - sent_bytes, 0);
        if (bytes > 0)
            sent_bytes += (size_t)bytes;
        else if (bytes < 0 && errno == EINTR)
            continue;
        else
            goto done;
    }
    for (;;) {
        if (response_bytes == sizeof response - 1)
            goto done;
        ssize_t bytes =
            recv(fd, response + response_bytes, sizeof response - 1 - response_bytes, 0);
        if (bytes > 0) {
            response_bytes += (size_t)bytes;
            response[response_bytes] = 0;
        } else if (bytes == 0) {
            results[id] = matches_test_response(response, response_bytes);
            break;
        } else if (errno != EINTR)
            break;
    }
done:
    close(fd);
    return NULL;
}
int main(void)
{
    init();
    /* The main thread is the final worker, so COUNT is also the total thread count. */
    pthread_t threads[COUNT > 1 ? COUNT - 1 : 1];
    int ids[COUNT];
    int barrier_error = pthread_barrier_init(&barrier, NULL, COUNT);
    if (barrier_error) {
        errno = barrier_error;
        die("pthread_barrier_init");
    }
    for (int i = 0; i < COUNT; i++)
        ids[i] = i;
    /* Hold every worker at the barrier until all request workers have been created. */
    for (int i = 0; i < COUNT - 1; i++) {
        int err = pthread_create(&threads[i], NULL, worker, &ids[i]);
        if (err) {
            errno = err;
            die("pthread_create");
        }
    }
    worker(&ids[COUNT - 1]);
    for (int i = 0; i < COUNT - 1; i++) {
        int err = pthread_join(threads[i], NULL);
        if (err) {
            errno = err;
            die("pthread_join");
        }
    }
    int success = 0;
    for (int i = 0; i < COUNT; i++)
        success += results[i];
    report("pthread", success, COUNT);
    pthread_barrier_destroy(&barrier);
    return success == COUNT ? 0 : 1;
}
