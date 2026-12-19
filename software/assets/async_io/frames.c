#include "frames.h"
#include <stdio.h>

const uint8_t sample[9] = {3, 'C', 'A', 'T', 1, 'X', 2, 'O', 'K'};

int frames_feed(Frames *f, const uint8_t *p, size_t n, FrameSink sink, void *ctx) {
    for (size_t i = 0; i < n; i++) {
        if (!f->want) {
            if (!p[i] || p[i] > FRAME_MAX) return -1;
            f->want = p[i];
        } else {
            f->data[f->have++] = p[i];
            if (f->have == f->want) {
                sink(f->data, f->want, ctx);
                ++f->count;
                f->have = f->want = 0;
            }
        }
    }
    return 0;
}
int frames_eof(const Frames *f) { return f->want == 0 ? 0 : -1; }
void print_frame(const uint8_t *p, size_t n, void *ctx) {
    (void)ctx;
    fputs("frame=", stdout);
    fwrite(p, 1, n, stdout);
    putchar('\n');
}
