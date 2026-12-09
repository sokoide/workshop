#ifndef EPOLL_COMPARE_COMMON_H
#define EPOLL_COMPARE_COMMON_H
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <errno.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <sys/socket.h>
#include <time.h>
#include <unistd.h>

#ifndef COUNT
#define COUNT 10000
#endif
_Static_assert(COUNT > 0, "COUNT must be greater than zero");
#define RESPONSE_SIZE 4096
#define TIMEOUT_SECONDS 30
static const char http_request[] = "GET /fake1/5 HTTP/1.1\r\nHost: "
                                   "127.0.0.1:18080\r\nConnection: close\r\n\r\n";
static struct sockaddr_in address;
static struct timespec start_time;
static void die(const char *s)
{
    perror(s);
    exit(EXIT_FAILURE);
}
static void init(void)
{
    signal(SIGPIPE, SIG_IGN);
    address.sin_family = AF_INET;
    address.sin_port = htons(18080);
    if (inet_pton(AF_INET, "127.0.0.1", &address.sin_addr) != 1)
        exit(EXIT_FAILURE);
    if (clock_gettime(CLOCK_MONOTONIC, &start_time))
        die("clock_gettime");
}
static int matches_test_response(const char *response, size_t length)
{
    /* This checks the known fake-server response, not arbitrary HTTP messages. */
    static const char body[] = "ok path=/fake1/5 slept=5s\n";
    const char *body_start = strstr(response, "\r\n\r\n");
    return length > 12 && strncmp(response, "HTTP/1.1 200 ", 13) == 0 && body_start &&
           strcmp(body_start + 4, body) == 0;
}
static void report(const char *mode, int success, int threads)
{
    struct timespec end;
    struct rusage usage;
    /* RUSAGE_SELF includes all client threads, but excludes the Go server process. */
    if (getrusage(RUSAGE_SELF, &usage) || clock_gettime(CLOCK_MONOTONIC, &end))
        die("report");
    double elapsed = (end.tv_sec - start_time.tv_sec) + (end.tv_nsec - start_time.tv_nsec) / 1e9;
    double user_cpu = usage.ru_utime.tv_sec + usage.ru_utime.tv_usec / 1e6;
    double system_cpu = usage.ru_stime.tv_sec + usage.ru_stime.tv_usec / 1e6;
    double average_cpu = elapsed > 0 ? (user_cpu + system_cpu) / elapsed * 100 : 0;
    FILE *f = fopen("/proc/self/status", "r");
    if (!f)
        die("/proc/self/status");
    char line[256];
    long vmpeak = -1;
    while (fgets(line, sizeof line, f))
        if (sscanf(line, "VmPeak: %ld kB", &vmpeak) == 1)
            break;
    fclose(f);
    printf("mode=%s success=%d/%d threads=%d elapsed=%.3f s cpu_user=%.3f s "
           "cpu_system=%.3f s cpu_avg=%.2f%% peak_rss=%ld KiB peak_vmsize=%ld "
           "KiB\n",
           mode, success, COUNT, threads, elapsed, user_cpu, system_cpu, average_cpu,
           usage.ru_maxrss, vmpeak);
}
#endif
