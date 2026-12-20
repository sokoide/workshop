#if defined(__APPLE__)
#define _DARWIN_C_SOURCE
#else
#define _DEFAULT_SOURCE
#define _FILE_OFFSET_BITS 64
#endif
#define _POSIX_C_SOURCE 200809L

#include <errno.h>
#include <fcntl.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

static char path[] = "/tmp/workshop-mmap.XXXXXX";

static void remove_temp(void)
{
    if (unlink(path) == -1)
        perror("unlink temporary file");
}

static void fail(const char *what)
{
    perror(what);
    exit(EXIT_FAILURE);
}

static void verify(char actual, char expected)
{
    if (actual != expected) {
        fprintf(stderr, "Expected byte %u, got %u\n",
                (unsigned)(unsigned char)expected, (unsigned)(unsigned char)actual);
        exit(EXIT_FAILURE);
    }
}

static char read_byte(int fd, off_t offset)
{
    char byte;
    ssize_t n;
    do {
        n = pread(fd, &byte, 1, offset);
    } while (n == -1 && errno == EINTR);
    if (n == -1)
        fail("pread");
    if (n != 1) {
        fputs("Unexpected EOF\n", stderr);
        exit(EXIT_FAILURE);
    }
    return byte;
}

static void write_initial_byte(int fd, off_t offset)
{
    const char byte = 'A';
    ssize_t n;
    do {
        n = pwrite(fd, &byte, 1, offset);
    } while (n == -1 && errno == EINTR);
    if (n == -1)
        fail("pwrite");
    if (n != 1) {
        fputs("Unexpected short write\n", stderr);
        exit(EXIT_FAILURE);
    }
}

static void show_residency(void *mapping, size_t length, size_t pages,
                           const char *when)
{
#if defined(__APPLE__)
    typedef char mincore_byte;
#else
    typedef unsigned char mincore_byte;
#endif
    mincore_byte *vec = calloc(pages, sizeof(*vec));
    if (vec == NULL)
        fail("calloc");
    if (mincore(mapping, length, vec) == -1) {
        printf("%s: mincore unavailable (%s)\n", when, strerror(errno));
    } else {
        size_t resident = 0;
        for (size_t i = 0; i < pages; ++i)
            resident += (vec[i] & 1) != 0;
        printf("%s: mincore reported %zu/%zu resident pages\n",
               when, resident, pages);
    }
    free(vec);
}

static void observe_reads(void *mapping, size_t length, size_t page, size_t offset)
{
    volatile const char *bytes = mapping;
    size_t pages = length / page;
    show_residency(mapping, length, pages, "before touching");
    verify(bytes[0], '\0');
    verify(bytes[offset], 'A');
    verify(bytes[length - page], '\0');
    show_residency(mapping, length, pages, "after touching 3 distant pages");
    puts("Initialization and read-ahead can affect both observations.");
}

static void sync_page(int fd, char *address, size_t page, bool sync_fd)
{
    puts("pread can see the shared update through the OS cache; this is not a disk check.");
    // address is page-aligned; only the changed page is synchronized.
    if (msync(address, page, MS_SYNC) == -1)
        fail("msync(MS_SYNC)");
    puts("msync(MS_SYNC) succeeded");
    if (sync_fd) {
        if (fsync(fd) == -1)
            fail("fsync");
        puts("fsync succeeded");
    }
}

int main(int argc, char **argv)
{
    const bool read_only = argc >= 2 && strcmp(argv[1], "read") == 0;
    const bool private_write = argc >= 2 && strcmp(argv[1], "private") == 0;
    const bool shared_write = argc >= 2 && strcmp(argv[1], "shared") == 0;
    const bool sync_fd = argc == 3 && shared_write && strcmp(argv[2], "--fsync") == 0;
    if ((!read_only && !private_write && !shared_write) ||
        (argc != 2 && !sync_fd)) {
        fprintf(stderr, "Usage: %s read|private|shared [--fsync (shared only)]\n",
                argv[0]);
        return EXIT_FAILURE;
    }

    const long page_size = sysconf(_SC_PAGESIZE);
    if (page_size <= 0) {
        fputs("Cannot determine page size\n", stderr);
        return EXIT_FAILURE;
    }
    const size_t page = (size_t)page_size;
    const size_t pages = (16U * 1024U * 1024U) / page;
    if (pages < 6) {
        fputs("Page size too large for this 16 MiB experiment\n", stderr);
        return EXIT_FAILURE;
    }
    const size_t length = pages * page;
    const size_t offset = page * (pages / 2);

    int fd = mkstemp(path);
    if (fd == -1)
        fail("mkstemp");
    if (atexit(remove_temp) != 0) {
        remove_temp();
        fputs("Cannot register temporary-file cleanup\n", stderr);
        return EXIT_FAILURE;
    }
    if (ftruncate(fd, (off_t)length) == -1)
        fail("ftruncate");
    // The rest of the extended file reads as zero. Leaving it unwritten
    // avoids loading the two distant pages into cache during initialization.
    write_initial_byte(fd, (off_t)offset);

    // Only MAP_SHARED with PROT_WRITE needs a writable file descriptor.
    if (!shared_write) {
        if (close(fd) == -1)
            fail("close initialized file");
        fd = open(path, O_RDONLY);
        if (fd == -1)
            fail("open read-only");
    }
    void *mapping = mmap(NULL, length, PROT_READ | (read_only ? 0 : PROT_WRITE),
                         shared_write ? MAP_SHARED : MAP_PRIVATE, fd, (off_t)0);
    if (mapping == MAP_FAILED)
        fail("mmap");
    printf("%s: %zu bytes of virtual address space, %zu pages (%zu bytes/page)\n",
           argv[1], length, pages, page);

    // The volatile accesses ensure the compiler emits the loads and stores.
    volatile char *bytes = mapping;
    if (read_only) {
        observe_reads(mapping, length, page, offset);
    } else {
        verify(bytes[offset], 'A');
        bytes[offset] = 'B';
        const char mapped = bytes[offset];
        const char file = read_byte(fd, (off_t)offset);
        printf("after store, before explicit sync: mapped=%c, pread=%c\n",
               mapped, file);
        verify(mapped, 'B');
        verify(file, shared_write ? 'B' : 'A');

        if (shared_write) {
            sync_page(fd, (char *)mapping + offset, page, sync_fd);
            verify(read_byte(fd, (off_t)offset), 'B');
            puts("after explicit sync: pread=B");
        }
    }

    if (munmap(mapping, length) == -1)
        fail("munmap");
    puts("munmap succeeded: this mapping is gone; the OS may retain file pages in cache.");
    if (close(fd) == -1)
        fail("close");
    fd = open(path, O_RDONLY);
    if (fd == -1)
        fail("reopen after unmapping");
    const char reopened = read_byte(fd, (off_t)offset);
    printf("reopened file: pread=%c (reopening is not a power-loss test)\n",
           reopened);
    verify(reopened, shared_write ? 'B' : 'A');
    if (close(fd) == -1)
        fail("close reopened file");
    return EXIT_SUCCESS;
}
