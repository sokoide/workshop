#ifndef WORKSHOP_FRAMES_H
#define WORKSHOP_FRAMES_H
#include <stddef.h>
#include <stdint.h>

/* Frames: one unsigned length (1..8), then exactly that many payload bytes. */
enum { FRAME_MAX = 8, READ_SIZE = 2 };
typedef struct {
    uint8_t want, have, data[FRAME_MAX];
    unsigned count;
} Frames;
typedef void (*FrameSink)(const uint8_t *, size_t, void *);

int frames_feed(Frames *, const uint8_t *, size_t, FrameSink, void *);
int frames_eof(const Frames *);
void print_frame(const uint8_t *, size_t, void *);
extern const uint8_t sample[9]; /* 03 CAT 01 X 02 OK */
#endif
