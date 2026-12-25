#include "frame_contract.h"
#include <limits.h>
#include <stdio.h>
#include <string.h>

_Static_assert(CHAR_BIT == 8, "The wire format uses 8-bit bytes.");

struct example {
    const char *name;
    unsigned char wire[10];
    size_t n;
    int accept;
};

/* Independent expectations: compare fields, not padding or C strings. */
static int check(const unsigned char *wire, size_t n, int expect)
{
    const struct label previous = {3, {'O', 'L', 'D'}};
    struct label dst = previous;
    int actual = decode_label(wire, n, &dst);
    if (actual != expect) return 0;
    if (!expect) {
        return dst.length == previous.length
            && memcmp(dst.bytes, previous.bytes, sizeof dst.bytes) == 0;
    }
    unsigned char bytes[8] = {0}; /* Specification: 1..8, zero unused bytes. */
    memcpy(bytes, wire + 1, n - 1);
    return dst.length == n - 1 && memcmp(dst.bytes, bytes, sizeof bytes) == 0;
}

int main(void)
{
    static const struct example cases[] = {
        {"one", {1, 'A'}, 2, 1},
        {"max-eight", {8, '1','2','3','4','5','6','7','8'}, 9, 1},
        {"binary-zero", {2, 0, 'A'}, 3, 1},
        {"zero-length", {0}, 1, 0},
        {"nine", {9, 1,2,3,4,5,6,7,8,9}, 10, 0},
        {"incomplete", {3, 'A', 'B'}, 3, 0},
        {"trailing", {1, 'A', 'B'}, 3, 0},
    };
    int failures = 0;
    int ok = check(NULL, 0, 0);
    printf("%-15s %s\n", "no-header", ok ? "PASS" : "FAIL");
    if (!ok) ++failures;
    for (size_t i = 0; i < sizeof cases / sizeof *cases; ++i) {
        const struct example *c = &cases[i];
        ok = check(c->wire, c->n, c->accept);
        printf("%-15s %s\n", c->name, ok ? "PASS" : "FAIL");
        if (!ok) ++failures;
    }

    /* Prove that the destination is independent of the caller's storage. */
    unsigned char source[] = {2, 'C', 'D'};
    struct label dst = {0, {0}};
    ok = decode_label(source, sizeof source, &dst);
    source[1] = 'X';
    ok = ok && dst.length == 2 && dst.bytes[0] == 'C' && dst.bytes[1] == 'D';
    printf("%-15s %s\n", "ownership", ok ? "PASS" : "FAIL");
    if (!ok) ++failures;

    /* Bounded input enumeration. Every header value, 11 actual sizes,
     * two deterministic payload patterns. Buffer is always truly n bytes. */
    unsigned checked = 0;
    unsigned mismatches = 0;
    unsigned accepted = 0;
    for (size_t n = 1; n <= 11; ++n) {
        unsigned char wire[n];
        for (unsigned h = 0; h < 256; ++h) {
            for (unsigned variant = 0; variant < 2; ++variant) {
                wire[0] = (unsigned char)h;
                for (size_t i = 1; i < n; ++i) {
                    wire[i] = variant ? (unsigned char)(h + i) : 0;
                }
                /* Oracle derives legal header from actual frame size.
                 * It does not use the implementation's LABEL_LIMIT. */
                int expect = (n >= 2 && n <= 9 && h == n - 1);
                ++checked;
                accepted += (unsigned)expect;
                if (!check(wire, n, expect)) ++mismatches;
            }
        }
    }
    printf("matrix: %u inputs, %u expected accepts, %u mismatches\n",
           checked, accepted, mismatches);
    if (mismatches != 0) ++failures;
    printf("%d failure group(s)\n", failures);
    return failures != 0;
}
