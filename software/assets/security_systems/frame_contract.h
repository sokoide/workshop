#ifndef FRAME_CONTRACT_H
#define FRAME_CONTRACT_H

#include <stddef.h>

enum { LABEL_LIMIT = 8 };

struct label {
    unsigned char length;
    unsigned char bytes[LABEL_LIMIT];
};

/*
 * If n > 0, wire points to at least n readable bytes for the call.
 * out points to a valid writable struct label. The value of *out
 * is unchanged on rejection. On success, *out owns its payload copy.
 */
int decode_label(const unsigned char *wire, size_t n, struct label *out);

#endif
