#ifndef COMMON_H
#define COMMON_H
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
#define RESPONSE_SIZE 4096
#define TIMEOUT_SECONDS 30
static const char request[] = "GET /fake1/5 HTTP/1.1\r\nHost: 127.0.0.1:18080\r\nConnection: close\r\n\r\n";
static struct sockaddr_in address;
static struct timespec start_time;
static void die(const char *s) { perror(s); exit(EXIT_FAILURE); }
static void init(void) {
    signal(SIGPIPE, SIG_IGN);
    address.sin_family = AF_INET;
    address.sin_port = htons(18080);
    if (inet_pton(AF_INET, "127.0.0.1", &address.sin_addr) != 1) exit(EXIT_FAILURE);
    if (clock_gettime(CLOCK_MONOTONIC, &start_time)) die("clock_gettime");
}
static int valid(const char *s, size_t n) {
    static const char body[] = "ok path=/fake1/5 slept=5s\n";
    const char *p = strstr(s, "\r\n\r\n");
    return n > 12 && strncmp(s, "HTTP/1.1 200 ", 13) == 0 && p &&
           strcmp(p + 4, body) == 0;
}
static void report(const char *mode, int success, int threads) {
    struct timespec end;
    struct rusage usage;
    if (clock_gettime(CLOCK_MONOTONIC, &end) || getrusage(RUSAGE_SELF, &usage)) die("report");
    double elapsed = (end.tv_sec - start_time.tv_sec) + (end.tv_nsec - start_time.tv_nsec) / 1e9;
    FILE *f = fopen("/proc/self/status", "r");
    if (!f) die("/proc/self/status");
    char line[256]; long vmpeak = -1;
    while (fgets(line, sizeof line, f)) if (sscanf(line, "VmPeak: %ld kB", &vmpeak) == 1) break;
    fclose(f);
    printf("mode=%s success=%d/%d threads=%d elapsed=%.3f s peak_rss=%ld KiB peak_vmsize=%ld KiB\n",
           mode, success, COUNT, threads, elapsed, usage.ru_maxrss, vmpeak);
}
#endif
