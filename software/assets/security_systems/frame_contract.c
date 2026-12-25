#include "frame_contract.h"
#include <string.h>

int decode_label(const unsigned char *wire, size_t n, struct label *out)
{
    if (n == 0) return 0;
    size_t count = wire[0];
    if (count == 0 || count > LABEL_LIMIT || count != n - 1) return 0;
#ifdef STRICT_READER
    if (count == LABEL_LIMIT) return 0; /* Deliberately rejects a valid frame. */
#endif
    struct label next = {0, {0}};
    next.length = (unsigned char)count;
    memcpy(next.bytes, wire + 1, count);
    *out = next;
    return 1;
}
