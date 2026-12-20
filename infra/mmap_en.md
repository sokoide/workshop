# mmap Lab: Search Large Data with Only the Index Loaded into Your Heap

> **⏱️ Estimated Time**: About 40 minutes (5 to set up, 35 for the lab)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, a C compiler (Clang/GCC), and Make
>
> **💡 Glossary**: [mmap](glossary_en.md#mmap), [page cache](glossary_en.md#file-page-cache), [dirty pages and writeback](glossary_en.md#dirty-page-writeback)

## Goal

Search a build-artifact catalog without loading every record into RAM. First, binary-search an in-memory index for an ID and use its file offset to access the data. Next, use a separate small file to distinguish **visibility, writeback, and memory reclamation**.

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

### STEP 1: Separate the index and data, then fetch one ID

Start at the repository root. Record order in the data file is not ID order.

```sh
make -C infra/assets/mmap_lab/search
cd infra/assets/mmap_lab/search
lab=$(mktemp -d)
./build/mmap_index generate "$lab/data"
./build/mmap_index get "$lab/data" 42 mmap
# Expected output: 64 MiB of data, a 256 KiB index, and the record for ID 42
```

Open the [complete search source](assets/mmap_lab/search/mmap_index.c). Each index entry is 16 bytes: a little-endian 64-bit ID and a 64-bit file offset. The program reads those entries into RAM once and can binary-search them because they are in ID order. Records are 4,096 bytes, and the index stores the **byte offset within the data file**. After checking that the offset and size fit, the program reads the first 64 bytes of the record at `mapped_base + offset`. The 4,096-byte record size is independent of OS page size. Each command invocation loads and validates all N index entries before the O(log N) lookup; a long-lived service can validate the index once and reuse it.

Mapping 64 MiB reserves **64 MiB of virtual address space**, not necessarily 64 MiB of physical RAM. Touching a page makes its bytes available; this may not require storage I/O if the page is already cached, and read-ahead can bring neighboring pages in. “Only the index is loaded into memory” means **the application does not copy the complete file into a separate heap buffer**; it does not mean file pages never occupy physical RAM.

### ✅ Checkpoint

- [ ] Distinguish physical record order from the index's ID order. Look up an offset instead of deriving it from the ID.
- [ ] Explain whether the mapping immediately needs 64 MiB of address space or 64 MiB of physical RAM.

### STEP 2: Read the same offset with pread

```sh
./build/mmap_index get "$lab/data" 42 pread
# Expected output: the same ID 42 record as with mmap
make check
# Expected output: matches between methods; missing ID and invalid index bounds rejected
```

`pread` also reads one record at a given file offset. Ordinary buffered I/O and file mappings can both use the OS page cache, but the interface differs:

| Method | What your app does                       | Trade-off                                                                                     |
| ------ | ---------------------------------------- | --------------------------------------------------------------------------------------------- |
| mmap   | Access bytes at a virtual address        | An access can fault. If the file is extremely large, consider page-aligned windows            |
| pread  | Specify an offset and read into a buffer | Handle short reads or errors explicitly; no need to reserve address space for the entire file |

Use a mapped pointer only while its mapping is valid. Validate bounds, including possible integer overflow, before adding a record length to an offset. Do not let another process truncate a file while readers still use its mapping: an access to a page beyond the new end can cause `SIGBUS`. This lab does not try truncation. A practical update design leaves a generation immutable while readers use it, creates a new file, then switches readers to the new generation.

### ✅ Checkpoint

- [ ] Both methods returned the same data. Explain why a couple of timings cannot establish which one is always faster.
- [ ] What if the index grows too big for RAM? For example, keep a top-level index resident and read lower levels through mapped pages or explicit reads.

### STEP 3: Compare read-only, private, and shared mappings

Return to the repository root and run the separate write experiment.

```sh
cd ../../../..
make -C infra/assets/mmap_lab/lifetime
./infra/assets/mmap_lab/lifetime/build/lifetime read
./infra/assets/mmap_lab/lifetime/build/lifetime private
./infra/assets/mmap_lab/lifetime/build/lifetime shared --fsync
# Expected output: residency observations; private mapped=B, pread=A; shared mapped=B, pread=B
```

| Mapping                      | Reading                                                                | Writing                                                                                                       |
| ---------------------------- | ---------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| `PROT_READ`                  | Brings file pages in as needed. Reading alone does not make them dirty | No write permission. The lab does not attempt an invalid write                                                |
| `MAP_PRIVATE` + `PROT_WRITE` | Starts from the file's contents                                        | The modified page is private (Copy-on-Write). It is not written back to the original file                     |
| `MAP_SHARED` + `PROT_WRITE`  | Reads the file-backed pages                                            | Changes update the file-backed cache and can be visible to normal reads. Visibility does not prove durability |

The [complete lifecycle program](assets/mmap_lab/lifetime/lifetime.c) creates a fresh 16 MiB file on each run and initializes a single byte to A. One read-only run on macOS arm64 (16 KiB pages) reported 1/1024 pages before touching and 3/1024 afterwards. Those are observations, not expected fixed counts. `make -C infra/assets/mmap_lab/lifetime test` checks what the reads return, not residency counts.

A normal read through a separate descriptor can see a shared change **because it uses the same page cache**. A private change instead stays private; a changed memory value does not mean the file was saved. Concurrent readers and writers of data structures also need a protocol for coordination, such as locks and a well-defined publication order.

### ✅ Checkpoint

- [ ] The private mapping showed a modified value but rereading the file gave the original.
- [ ] Explain why reading a shared change before `msync` does not show it reached durable storage.

### STEP 4: Separate writeback from physical memory reclamation

Use the same output to inspect the stages before and after `msync` and unmapping. These are separate boundaries. Access permissions (`PROT_READ` / `PROT_WRITE`) and sharing (`MAP_SHARED` / `MAP_PRIVATE`) are separate choices:

| Question                    | When it happens                                                                                                                                                                                                                                               |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Shared writeback**        | The OS writes dirty pages back in the background. Dirty volume, age, and memory pressure can affect the timing; it is implementation- and configuration-dependent, not a promised number of seconds                                                           |
| **An explicit sync point**  | Wait for `msync(MS_SYNC)` on the mapped range to complete or report an error. Start at a page-aligned address. File creation, size changes, or renames can require additional durability steps such as `fsync` and directory synchronization on the target OS |
| **Reclaim physical memory** | Under pressure, the OS can automatically reclaim clean file-backed pages even if the mapping still exists. Access can bring a page in again. Dirty file-backed pages generally need writeback before they can be reclaimed without losing changes             |
| **Remove a mapping**        | `munmap` removes the address range from the process. It does not force the OS to discard the file cache, and it is not a durability flush. Closing the file descriptor alone does not remove an existing mapping                                              |

A page made private by writing to `MAP_PRIVATE` is not written back to the original file. Its changes are discarded when the process removes the mapping. Clean file pages used for reading, however, can remain in the OS cache afterwards.

`mincore` reports residency at a moment in time. Read-ahead, other processes, and memory pressure can change the counts. Do not treat mapping length, process RSS, the kernel file cache, and allocated disk space as interchangeable. The lab neither simulates power loss nor forces cache eviction.

### ✅ Checkpoint

- [ ] Explain the difference among writeback, page reclamation, and `munmap`.
- [ ] Explain why visibility to another process and persistence across a restart require different guarantees.

## What you learned

- Binary-search a small in-memory index, then access the large mapped data by offset.
- Read-only, `MAP_PRIVATE`, and `MAP_SHARED` differ in whether changes reach the backing file.
- Mapping length is not RSS; the OS can reclaim clean pages automatically.
- Continue to the [Embedded KV lab](embedded_kv_en.md) to see how bbolt updates data while an older reader remains active.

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
rm -r "$lab"
# Expected output: only the lab's generated index and data are removed
```

## References

- [POSIX: mmap](https://pubs.opengroup.org/onlinepubs/9799919799/functions/mmap.html)
- [POSIX: msync](https://pubs.opengroup.org/onlinepubs/9799919799/functions/msync.html)
- [Linux man-pages: mincore](https://man7.org/linux/man-pages/man2/mincore.2.html)
- [Linux man-pages: fsync](https://man7.org/linux/man-pages/man2/fsync.2.html)
- [Linux kernel: VM and dirty-page settings](https://docs.kernel.org/admin-guide/sysctl/vm.html)
