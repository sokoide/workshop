#define _POSIX_C_SOURCE 200809L
#define _FILE_OFFSET_BITS 64

#include <errno.h>
#include <fcntl.h>
#include <inttypes.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

/* On disk: sorted index [u64 key][u64 byte offset]; data [u64 key][value padded to 4096 B].
 * Integers are explicitly little-endian. 4096 is our record size, not an OS page size. */
enum { RECORD = 4096, ENTRY = 16, HEADER = 64, DEFAULT_COUNT = 16384, MAX_COUNT = 262144 };

static void fail(const char *message)
{
    fprintf(stderr, "%s\n", message);
    exit(1);
}

static void sys_fail(const char *message)
{
    perror(message);
    exit(1);
}

static void put_u64(unsigned char *dst, uint64_t value)
{
    for (size_t i = 0; i < 8; i++)
        dst[i] = (unsigned char)(value >> (8 * i));
}

static uint64_t get_u64(const unsigned char *src)
{
    uint64_t value = 0;
    for (size_t i = 0; i < 8; i++)
        value |= (uint64_t)src[i] << (8 * i);
    return value;
}

static uint64_t parse_u64(const char *text)
{
    if (*text == '\0' || text[strspn(text, "0123456789")] != '\0')
        fail("expected an unsigned decimal integer");
    errno = 0;
    uintmax_t value = strtoumax(text, NULL, 10);
    if (errno == ERANGE || value > UINT64_MAX)
        fail("integer out of range");
    return (uint64_t)value;
}

static void write_all(int fd, const void *src, size_t size)
{
    const unsigned char *p = src;
    while (size) {
        ssize_t n = write(fd, p, size);
        if (n < 0 && errno == EINTR)
            continue;
        if (n < 0)
            sys_fail("write fixture");
        if (n == 0)
            fail("short fixture write");
        p += n;
        size -= (size_t)n;
    }
}

static void pread_all(int fd, void *dst, size_t size, off_t offset)
{
    unsigned char *p = dst;
    while (size) {
        ssize_t n = pread(fd, p, size, offset);
        if (n < 0 && errno == EINTR)
            continue;
        if (n < 0)
            sys_fail("read fixture");
        if (n == 0)
            fail("unexpected EOF");
        p += n;
        offset += n;
        size -= (size_t)n;
    }
}

/* A fixed-seed shuffle is only for reproducible fixture layout. */
static uint32_t shuffle_word(uint32_t *state)
{
    uint32_t x = *state;
    x ^= x << 13;
    x ^= x >> 17;
    x ^= x << 5;
    return *state = x;
}

static void close_checked(int fd)
{
    if (close(fd) < 0)
        sys_fail("close");
}

static void generate(const char *directory, size_t count)
{
    uint32_t *keys = malloc(count * sizeof *keys);
    unsigned char *index = malloc(count * ENTRY);
    if (!keys || !index)
        sys_fail("allocate fixture index");
    for (size_t i = 0; i < count; i++)
        keys[i] = (uint32_t)i;
    uint32_t state = UINT32_C(0xe71234a5);
    for (size_t i = count - 1; i > 0; i--) {
        size_t j = shuffle_word(&state) % (i + 1);
        uint32_t tmp = keys[i];
        keys[i] = keys[j];
        keys[j] = tmp;
    }

    if (mkdir(directory, 0700) < 0)
        sys_fail("create fresh dataset directory");
    int dir = open(directory, O_RDONLY | O_DIRECTORY);
    if (dir < 0)
        sys_fail("open dataset directory");
    int data = openat(dir, "records.bin", O_WRONLY | O_CREAT | O_EXCL, 0600);
    if (data < 0)
        sys_fail("create records.bin");

    unsigned char record[RECORD];
    memset(record, '.', sizeof record);
    for (size_t slot = 0; slot < count; slot++) {
        uint32_t key = keys[slot];
        put_u64(record, key);
        snprintf((char *)record + 8, HEADER - 8, "artifact-%08" PRIu32, key);
        write_all(data, record, sizeof record);
        unsigned char *entry = index + (size_t)key * ENTRY;
        put_u64(entry, key);
        put_u64(entry + 8, (uint64_t)slot * RECORD);
    }
    close_checked(data);

    int idx = openat(dir, "index.bin", O_WRONLY | O_CREAT | O_EXCL, 0600);
    if (idx < 0)
        sys_fail("create index.bin");
    write_all(idx, index, count * ENTRY);
    close_checked(idx);
    close_checked(dir);
    free(index);
    free(keys);
    printf("generated records=%zu data_bytes=%" PRIu64 " index_bytes=%zu\n",
           count, (uint64_t)count * RECORD, count * ENTRY);
}

static int open_file(int dir, const char *name)
{
    /* Nonblocking open means an accidental FIFO cannot block the size check. */
    int fd = openat(dir, name, O_RDONLY | O_NONBLOCK);
    if (fd < 0)
        sys_fail(name);
    return fd;
}

static uint64_t file_size(int fd, uint64_t max)
{
    struct stat st;
    if (fstat(fd, &st) < 0)
        sys_fail("fstat");
    if (!S_ISREG(st.st_mode) || st.st_size <= 0 || (uintmax_t)st.st_size > max)
        fail("fixture must be a nonempty regular file within the lab size limit");
    return (uint64_t)st.st_size;
}

/* Return the first entry whose ID is at least key, or count at the end. */
static size_t lower_bound(const unsigned char *index, size_t count, uint64_t key)
{
    size_t lo = 0, hi = count;
    while (lo < hi) {
        size_t mid = lo + (hi - lo) / 2;
        if (get_u64(index + mid * ENTRY) < key)
            lo = mid + 1;
        else
            hi = mid;
    }
    return lo;
}

static int lookup(const char *directory, uint64_t key, bool use_mmap)
{
    int dir = open(directory, O_RDONLY | O_DIRECTORY);
    if (dir < 0)
        sys_fail("open dataset directory");
    int idx = open_file(dir, "index.bin");
    int data = open_file(dir, "records.bin");
    close_checked(dir);

    size_t index_size = (size_t)file_size(idx, (uint64_t)MAX_COUNT * ENTRY);
    uint64_t data_size = file_size(data, (uint64_t)MAX_COUNT * RECORD);
    if (index_size % ENTRY || data_size % RECORD)
        fail("invalid fixture length");
    unsigned char *index = malloc(index_size);
    if (!index)
        sys_fail("allocate index");
    pread_all(idx, index, index_size, 0);
    close_checked(idx);

    size_t count = index_size / ENTRY;
    for (size_t i = 0; i < count; i++) {
        const unsigned char *entry = index + i * ENTRY;
        uint64_t offset = get_u64(entry + 8);
        if (offset % RECORD || offset > data_size - RECORD)
            fail("invalid offset in index");
        if (i && get_u64(entry - ENTRY) >= get_u64(entry))
            fail("index keys not strictly sorted");
    }
    if (count != data_size / RECORD)
        fail("index and data record counts differ");

    size_t lo = lower_bound(index, count, key);
    if (lo == count || get_u64(index + lo * ENTRY) != key) {
        printf("not found: key=%" PRIu64 "\n", key);
        free(index);
        close_checked(data);
        return 2;
    }
    uint64_t offset = get_u64(index + lo * ENTRY + 8);
    unsigned char buffer[HEADER];
    void *mapping = MAP_FAILED;
    const unsigned char *record;
    if (use_mmap) {
        if (data_size > SIZE_MAX)
            fail("file cannot fit in this address space");
        mapping = mmap(NULL, (size_t)data_size, PROT_READ, MAP_PRIVATE, data, 0);
        if (mapping == MAP_FAILED)
            sys_fail("mmap");
        record = (const unsigned char *)mapping + (size_t)offset;
    } else {
        pread_all(data, buffer, sizeof buffer, (off_t)offset);
        record = buffer;
    }
    if (get_u64(record) != key || !memchr(record + 8, '\0', HEADER - 8))
        fail("invalid record header");
    printf("mode=%s index_heap_bytes=%zu data_file_bytes=%" PRIu64
           " mapped_virtual_bytes=%" PRIu64 "\n",
           use_mmap ? "mmap" : "pread", index_size, data_size,
           use_mmap ? data_size : UINT64_C(0));
    printf("index_entry=%zu slot=%" PRIu64 " record_bytes=%d\n",
           lo, offset / RECORD, RECORD);
    printf("found key=%" PRIu64 " offset=%" PRIu64 " value=%s\n",
           key, offset, (const char *)record + 8);
    if (use_mmap && munmap(mapping, (size_t)data_size) != 0)
        sys_fail("munmap");
    free(index);
    close_checked(data);
    return 0;
}

int main(int argc, char **argv)
{
    if ((argc == 3 || argc == 4) && strcmp(argv[1], "generate") == 0) {
        uint64_t count = argc == 4 ? parse_u64(argv[3]) : DEFAULT_COUNT;
        if (count == 0 || count > MAX_COUNT)
            fail("record count must be 1..262144");
        generate(argv[2], (size_t)count);
        return 0;
    }
    if ((argc == 4 || argc == 5) && strcmp(argv[1], "get") == 0) {
        uint64_t key = parse_u64(argv[3]);
        const char *mode = argc == 5 ? argv[4] : "mmap";
        if (strcmp(mode, "mmap") == 0)
            return lookup(argv[2], key, true);
        if (strcmp(mode, "pread") == 0)
            return lookup(argv[2], key, false);
    }
    fprintf(stderr, "usage: %s generate DIR [COUNT]\n"
                    "       %s get DIR KEY [mmap|pread]\n", argv[0], argv[0]);
    return 1;
}
