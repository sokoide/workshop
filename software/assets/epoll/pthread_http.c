#include "compare_common.h"
#include <pthread.h>

static pthread_barrier_t barrier;
static int results[COUNT];

static void *worker(void *arg) {
    int id = *(int *)arg;
    int b = pthread_barrier_wait(&barrier);
    if (b != 0 && b != PTHREAD_BARRIER_SERIAL_THREAD) return NULL;
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return NULL;
    struct timeval timeout = { .tv_sec = TIMEOUT_SECONDS };
    if (setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof timeout) ||
        setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &timeout, sizeof timeout) ||
        connect(fd, (struct sockaddr *)&address, sizeof address)) goto done;
    size_t sent = 0, used = 0;
    char response[RESPONSE_SIZE] = {0};
    while (sent < sizeof request - 1) {
        ssize_t n = send(fd, request + sent, sizeof request - 1 - sent, 0);
        if (n > 0) sent += (size_t)n;
        else if (n < 0 && errno == EINTR) continue;
        else goto done;
    }
    for (;;) {
        if (used == sizeof response - 1) goto done;
        ssize_t n = recv(fd, response + used, sizeof response - 1 - used, 0);
        if (n > 0) { used += (size_t)n; response[used] = 0; }
        else if (n == 0) { results[id] = valid(response, used); break; }
        else if (errno != EINTR) break;
    }
done:
    close(fd);
    return NULL;
}
int main(void) {
    init();
    pthread_t threads[COUNT - 1];
    int ids[COUNT];
    if (pthread_barrier_init(&barrier, NULL, COUNT)) die("pthread_barrier_init");
    for (int i = 0; i < COUNT; i++) ids[i] = i;
    for (int i = 0; i < COUNT - 1; i++) {
        int err = pthread_create(&threads[i], NULL, worker, &ids[i]);
        if (err) { errno = err; die("pthread_create"); }
    }
    worker(&ids[COUNT - 1]);
    for (int i = 0; i < COUNT - 1; i++) {
        int err = pthread_join(threads[i], NULL);
        if (err) { errno = err; die("pthread_join"); }
    }
    int success = 0;
    for (int i = 0; i < COUNT; i++) success += results[i];
    report("pthread", success, COUNT);
    pthread_barrier_destroy(&barrier);
    return success == COUNT ? 0 : 1;
}
