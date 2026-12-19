#include "frames.h"
#include <stdio.h>
#include <string.h>

typedef struct { size_t n; uint8_t bytes[sizeof sample]; } Capture;
static void record(const uint8_t *p, size_t n, void *ctx) {
    Capture *c = ctx;
    if (c->n + n + 1 <= sizeof c->bytes) {
        c->bytes[c->n++] = (uint8_t)n;
        memcpy(c->bytes + c->n, p, n);
        c->n += n;
    }
}

int main(void) {
    /* Each bit says whether a read ends after that byte: all 2^8 partitions. */
    for (unsigned mask = 0; mask < 256; mask++) {
        Frames f = {0}; Capture c = {0}; size_t start = 0;
        for (size_t i = 0; i < sizeof sample; i++) {
            if (i + 1 == sizeof sample || (mask & (1u << i))) {
                if (frames_feed(&f, sample + start, i - start + 1, record, &c)) return 1;
                start = i + 1;
            }
        }
        if (frames_eof(&f) || f.count != 3 || c.n != sizeof sample ||
            memcmp(c.bytes, sample, sizeof sample)) return 1;
    }
    Frames f = {0}; Capture c = {0};
    const uint8_t bad1[] = {0}, bad2[] = {9};
    if (!frames_feed(&f, bad1, 1, record, &c) ||
        !frames_feed(&f, bad2, 1, record, &c) ||
        frames_feed(&f, sample, 2, record, &c) || !frames_eof(&f)) return 1;
    puts("PASS: 256 chunkings; invalid lengths and truncated EOF rejected");
    return 0;
}
