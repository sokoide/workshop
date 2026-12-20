# mmap lab: Find where ID 42 lives

> **⏱️ Estimated Time**: About 40 minutes (5 to set up, 35 for the lab)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, a C compiler (Clang/GCC), and Make
>
> **💡 Glossary**: [mmap](glossary_en.md#mmap), [page cache](glossary_en.md#file-page-cache), [dirty pages and writeback](glossary_en.md#dirty-page-writeback)

## Goal

Find ID 42 in a 64 MiB build artifact catalog using a 256 KiB index. Read the same location with `mmap` and `pread`. Then change one byte in a separate file and see what survives reopening.

```mermaid
flowchart LR
    K["ID = 42"] --> I["RAM: sorted index<br/>ID to file offset"]
    I -->|"binary search"| V["Virtual address: mapped base + offset"]
    V -->|"read"| P["OS file page cache"]
    P <-->|"read or write back as needed"| D["Data file"]
```

## Prerequisites

- Start at the repository root. Use macOS (including Apple Silicon) or Linux, a C compiler, Make, and roughly 100 MiB of scratch disk space. No containers or elevated privileges required.
- The index exercise generates disposable data; the write exercise uses a separate small disposable file. Neither changes system-wide cache settings.
- For a database example that uses mmap and Copy-on-Write, see bbolt in [Embedded KV](embedded_kv_en.md). This lab can be taken independently.

## Steps

### STEP 1: Does ID 42 live in slot 42?

Keep the same terminal throughout. The index is sorted by ID. A fixed seed shuffles the data file. All positions start at zero.

```sh
cd infra/assets/mmap_lab/search
make
lab=$(mktemp -d)
./build/mmap_index generate "$lab/data"
./build/mmap_index get "$lab/data" 42 mmap
# Output:
# mode=mmap index_heap_bytes=262144 data_file_bytes=67108864 mapped_virtual_bytes=67108864
# index_entry=42 slot=11867 record_bytes=4096
# found key=42 offset=48607232 value=artifact-00000042
```

Follow `lookup` in [mmap_index.c](assets/mmap_lab/search/mmap_index.c) in execution order.

1. `pread_all` loads `index.bin` into the heap. Each entry contains an 8-byte ID and an 8-byte file offset. Both fields are little-endian. That gives `16384 × 16 = 262144` bytes.
2. Check every entry for ascending IDs and valid offsets. `lower_bound` uses binary search to find the first ID at least as large as the target. The caller checks equality. Each invocation spends O(N) preparing the index and O(log N) searching it.
3. Index entry 42 gives a byte offset from the start of `records.bin`. Divide by the record length to get the physical slot, `48607232 ÷ 4096 = 11867`.

**Check it yourself.** Skip the 8-byte ID and display the next 17 bytes. In `od`, `-j` skips bytes, `-N` limits the length and `-tc` displays characters.

```sh
od -An -tc -j $((48607232 + 8)) -N 17 "$lab/data/records.bin"
# Output: a r t i f a c t - 0 0 0 0 0 0 4 2
```

### ✅ Checkpoint

- [ ] Look up `43` and substitute its `offset` in the `od` command. Do the last two characters read `4 3`?

### STEP 2: Read through a pointer or into a buffer

Look up 42 again. Which will change, `mapped_virtual_bytes` or the `found` line?

```sh
./build/mmap_index get "$lab/data" 42 pread
# Output: ... mapped_virtual_bytes=0
# found key=42 offset=48607232 value=artifact-00000042
./build/mmap_index get "$lab/data" 16384 mmap || printf 'exit=%s\n' "$?"
# Output: not found: key=16384
# exit=2
make check
# Output: mmap index checks passed
```

IDs run from 0 to 16383, so the missing ID needs only an index search. Here are the two paths for a hit. `data` is the open data file descriptor and `offset` is the validated byte position.

```c
mapping = mmap(NULL, (size_t)data_size, PROT_READ, MAP_PRIVATE, data, 0);
if (mapping == MAP_FAILED)
    sys_fail("mmap");
record = (const unsigned char *)mapping + (size_t)offset;
```

`NULL` lets the OS choose the starting address. Map `data_size` bytes read-only from file position 0. The return value is the base address. Casting to a byte pointer lets us add the offset in bytes. The 64 MiB describes virtual space. Pages can enter RAM on access or through read-ahead.

```c
unsigned char buffer[HEADER];
pread_all(data, buffer, sizeof buffer, (off_t)offset);
record = buffer;
```

`HEADER` is 64 bytes. `pread_all` advances by the number of bytes returned by `pread` and retries short reads until it has 64 bytes. Both paths check the ID and string terminator. Both can benefit from the OS page cache.

### ✅ Checkpoint

- [ ] With `mapped_virtual_bytes=0` the index still occupies 256 KiB of heap.
- [ ] Rejecting `offset > data_size - RECORD` avoids overflow in addition. Keep the file intact while readers use it. Truncation after validation can cause `SIGBUS` on access beyond the new end.

### STEP 3: Change one byte. Will A or B survive?

The separate [lifetime.c](assets/mmap_lab/lifetime/lifetime.c) creates a fresh 16 MiB file each time and writes `A` at the start of its middle page. Both `private` and `shared` perform the same assignment.

```c
volatile char *bytes = mapping;
bytes[offset] = 'B';
const char mapped = bytes[offset];
const char file = read_byte(fd, (off_t)offset);
```

`volatile` keeps the memory accesses in the compiled program. `read_byte` calls `pread` for one byte on the same file descriptor. Both modes allow writes to the mapping with `PROT_READ | PROT_WRITE`.

```sh
cd ../lifetime
make
./build/lifetime private
./build/lifetime shared
```

| Mode          | mapped after store | pread before sync | After reopening |
| ------------- | ------------------ | ----------------- | --------------- |
| `MAP_PRIVATE` | B                  | A                 | A               |
| `MAP_SHARED`  | B                  | B                 | B               |

A private write creates a private copy of the modified page. A shared write updates the file-backed page. The cache can expose B even before explicit sync.

### ✅ Checkpoint

- [ ] Private mode can write B even with `open(path, O_RDONLY)` because it changes a private page. Shared writes require a writable descriptor.

### STEP 4: Separate sync from memory reclamation

```sh
./build/lifetime shared --fsync
# Output: msync(MS_SYNC) succeeded
# fsync succeeded
# after explicit sync: pread=B
./build/lifetime read
make test
```

1. `shared` always calls `msync(address, page, MS_SYNC)` to wait for the changed page to sync. The address is page-aligned. `--fsync` adds a subsequent file sync via `fsync(fd)`. Either error stops the program.
2. `munmap` invalidates the pointer. Closing the descriptor alone leaves the mapping in place. Reopening can still read cached data, so this does not test power-loss recovery.
3. `read` touches the first, middle and last pages read-only. `mincore` samples resident pages before and after. Writing A during initialization can put the middle page in memory before the first sample.

| Example run  | OS page size | Before → after  |
| ------------ | ------------ | --------------- |
| macOS arm64  | 16 KiB       | 1/1024 → 3/1024 |
| Ubuntu arm64 | 4 KiB        | 1/4096 → 3/4096 |

The OS can reclaim clean pages when needed. Dirty shared pages require writeback. Cached pages can survive `munmap`. A `mincore` sample measures residency at one instant. It gives neither process RSS nor proof of eviction.

### ✅ Checkpoint

- [ ] Why do two 16 MiB mappings have different page counts? Step 1 records are 4096 bytes on both systems.
- [ ] `make test` checks the bytes read in all four runs. Read-ahead may change residency counts without failing the test.

## What you learned

The index locates bytes in a file. `mmap` lets you access them through a pointer. Visibility, writeback and page reclamation are separate events. Try the [embedded KV lab](embedded_kv_en.md) to see when bbolt can reuse old pages.

## Troubleshooting

| Symptom                                    | Check                                                                                           |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------- |
| Data generation is rejected                | Use a new path that does not exist; generation never overwrites an existing data directory      |
| Wrong ID or no record                      | Check the ID range passed to the generator, and use the index and data file from the same run   |
| Residency counts differ                    | OS, ordering, read-ahead, and cache state all matter. No particular residency count is required |
| Rereading a shared value works immediately | It may have come from the page cache. This does not establish durable storage                   |

## Cleanup

In the original shell, remove only the scratch directory created for this exercise.

```sh
rm "${lab:?}/data/index.bin" "$lab/data/records.bin"
rmdir "$lab/data" "$lab"
# Expected output: only the lab's generated index and data are removed
```

## References

- [POSIX: mmap](https://pubs.opengroup.org/onlinepubs/9799919799/functions/mmap.html)
- [POSIX: msync](https://pubs.opengroup.org/onlinepubs/9799919799/functions/msync.html)
- [Linux man-pages: mincore](https://man7.org/linux/man-pages/man2/mincore.2.html)
- [Linux man-pages: fsync](https://man7.org/linux/man-pages/man2/fsync.2.html)
- [Linux kernel: VM and dirty-page settings](https://docs.kernel.org/admin-guide/sysctl/vm.html)
