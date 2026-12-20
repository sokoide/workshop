# Embedded KV Lab: Pebble's LSM-tree and bbolt's Copy-on-Write B+ Tree

> **⏱️ Estimated Time**: About 45 minutes (5 to set up, 40 for the lab)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, Go 1.23 or newer
>
> **💡 Glossary**: [LSM-tree](glossary_en.md#lsm-tree), [Copy-on-Write B+ tree](glossary_en.md#cow-bplus-tree), [amplification](glossary_en.md#storage-amplification)

## Goal

Imagine a CI build cache: the key is a build ID, and the value is build metadata. After overwriting entries and expiring half, **why do the files and timings differ even when the query results agree**? Send the same operations to Pebble and bbolt, and measure commits, lookups, and maintenance separately.

```mermaid
flowchart LR
    D["Same keys, values, operations"] --> L["Pebble: WAL + MemTable"]
    L -->|flush| S["Sorted SSTables"]
    S -->|compaction| M["New SSTables"]
    D --> B["bbolt: Write new B+ tree pages"]
    B -->|commit| P["Publish a new root"]
    P --> F["Reuse old pages once no longer needed"]
```

## Prerequisites

- Start at the repository root and use the same POSIX shell throughout. Use Go 1.23 or later and a local scratch directory. The first dependency download needs network access; no database server or containers are required.
- The [Go implementation](assets/embedded_kv/) uses Pebble v1.1.5 and bbolt v1.4.3. All data is generated for the lab.
- If you want to implement the building blocks first, see [Tiny Persistent KV](../software/tiny_kv_en.md) for a small B+ tree and WAL. This lab instead observes two real engines; that lab is optional.

## Steps

### STEP 1: Predict where deleted bytes go

On paper, write three operations on one key `K`: `A → B → delete`. Imagine a reader that started before the update to `B` and is still running.

| Operation                  | Pebble: LSM-tree                                                                                                                   | bbolt: Copy-on-Write B+ tree                                                                                              |
| -------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| Commit `A → B`             | Record the change in the WAL and make it visible in an in-memory sorted structure (MemTable). Flushing builds an immutable SSTable | Write a new leaf page and the required ancestor pages. Publish the new root in the commit's metadata page                 |
| Delete `K`                 | A tombstone hides the old value. Compaction can discard obsolete versions when safe                                                | The key is missing from the new tree. Old pages become candidates for reuse after readers that can refer to them are gone |
| An old reader asks for `K` | It reads the version visible at its snapshot sequence. Compaction cannot drop a version still required                             | It follows the root from when its transaction began. A concurrent write does not overwrite those pages                    |

**A flush is not compaction.** Flushing writes a MemTable to an SSTable; compaction reads existing tables, resolves versions and tombstones, and writes new tables. A normal bbolt update does not copy the entire file: it copies changed pages and shares unchanged branches. Unlike an engine with a separate write-ahead log, bbolt commits by writing pages and its metadata page.

### ✅ Checkpoint

- [ ] Explain why the latest reader cannot find the key but the old reader can still get `A`.
- [ ] Predict whether the filesystem-reported file length has decreased at this point in either engine.

### STEP 2: Measure writes, hits, misses, and range reads on the same workload

```sh
cd infra/assets/embedded_kv
go test ./...
go run . -engine both -keys 12000 -rounds 3 -batch 128 -value-bytes 256
# Expected output: both engines report writes, reads, deletion, and maintenance; verification passes
```

Keys and values are generated from a fixed seed. Each overwrite round updates the same key set with new values. Reads distinguish existing keys, absent keys, and short ranges. Pebble commits with its WAL enabled and sync requested; bbolt commits through write transactions without skipping sync. Both commit groups of `-batch` operations and neither uses value compression for the comparison. A read phase uses a snapshot, so this does not measure opening a new read transaction per key.

| What to look at       | How to interpret it                                                                                                                                                                                       |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Write elapsed time    | Compare time through the synchronous commit boundary; also look at time spent on Pebble flushing and later compaction separately                                                                          |
| Point hits and misses | An LSM-tree favors newer versions and may have to consider memory and more than one sorted table. Bloom filters can eliminate candidates for an absent key; they do not eliminate the need to merge scans |
| Short ranges          | An LSM-tree may merge several sorted streams. bbolt advances an ordered cursor in one snapshot. Both benefit from the OS page cache                                                                       |

The lab defaults to disabling Pebble's automatic compaction so overlapping tables are easier to observe. Run a separate test with `-auto-compact` to compare behavior closer to normal operation. These reads follow writes in the same process: this is not a cold-cache or random SSD read test.

`ops` is the operation count; `ms` is total milliseconds for the phase. For a range lookup, `ops` counts seeks, not rows returned. `point-miss` probes outside the key range, an easy miss. `probe-miss-before/after` probes **keys that were actually deleted**, in the same order; don't equate those two kinds of miss.

In one macOS arm64 / Go 1.27.5 run, Pebble / bbolt took **470 / 865 ms** for `load`, **86 / 10 ms** for `point-hit`, and **6.8 / 0.46 ms** for `short-range`. This is one observation, not a ranking: OS caches, engine order, data size, key distribution, and batch boundaries can change it. Use `-engine pebble` or `-engine bbolt` to run one engine independently.

### ✅ Checkpoint

- [ ] Compare the hit, miss, and range rows. Explain differences in terms of which pages or tables can be candidates.
- [ ] If one write phase appears faster, check the subsequent flush and maintenance work before drawing a conclusion.

### STEP 3: Delete half and compare logical size with file length

In the Step 2 output, compare the rows before deletion, after deleting half, and after `compact`.

- `live_bytes` is the logical size of current keys and values. Deleting half reduces it. `disk_bytes` is file length as reported by the OS, not physical allocation (compare `du -sk`), peak usage during work, or total bytes written.
- For Pebble, inspect `wal_bytes` and `sst_bytes`. Tombstones and older versions may coexist after deletion, and flushing can add tables. Compaction rewrites tables, old and new files can coexist temporarily, and the directory is not guaranteed to shrink immediately.
- bbolt can reuse freed pages inside the original file, but deletion does not normally truncate it. The lab's `compact` step **copies live data to a new bbolt file**. Distinguish the new file's length from the sum while both files are still present.
- `disk_bytes / live_bytes` estimates space amplification at this point. **Write amplification** is physical bytes written divided by logical bytes written by the application; final file length cannot tell you that. **Read amplification** is work such as pages, blocks, or runs examined per logical read, not elapsed time itself.

File lengths from the same run, in MiB (1 MiB = 1,048,576 bytes). Look for the changes between rows rather than expecting the same exact values.

| Phase                                    | Logical size | Pebble file length (L0 files) |                     bbolt file length |
| ---------------------------------------- | -----------: | ----------------------------: | ------------------------------------: |
| After load (and Pebble flush)            |         3.08 |                      4.61 (2) |                                  8.00 |
| After three overwrite passes (and flush) |         3.08 |                     22.81 (8) |                                 16.00 |
| After deleting half (and flush)          |         1.54 |                     22.90 (9) |                                 16.00 |
| `verify-reopen` after maintenance        |         1.54 |                      1.57 (0) | New file 2.00; original 16.00 remains |

For Pebble, `l0_files` counts tables in the top level, not files touched by every read. Immediately after `compact`, obsolete SSTables may still be awaiting deletion and reusable WAL files can remain. Consult `verify-reopen` for a later file-length reading, but WAL recycling and cleanup can vary even after reopen. For table-only reclamation, check `sst_bytes` (12.64 MiB after deletion → 1.57 MiB after maintenance here). Its timing includes reopening and scanning all live rows, so don't compare it with lookup times. For the before/after read comparison, use `probe-hit-before/after` and `probe-miss-before/after`, which repeat the identical key sequences.

To inspect the files yourself, explicitly keep the output. `du` reports allocated space and need not match the reported file lengths.

```sh
lab=$(mktemp -d)
go run . -out "$lab/db"
du -sk "$lab/db"/*
# Expected output: allocated blocks for pebble, bbolt.db, and bbolt-compacted.db
# Delete only this scratch lab directory after inspecting it.
rm -r "$lab"
```

If you have time, observe a long-lived bbolt read separately.

```sh
go run ./cmd/pagepin
# Expected output: the old reader sees the value before the overwrite; a later write after closing it makes pages reusable
```

(Page counts vary. The demo preallocates mmap headroom so the writer can progress with an open reader; do not use its file length as a capacity benchmark.)

### ✅ Checkpoint

- [ ] Separately decide whether deleted keys are invisible and whether file lengths have dropped.
- [ ] Explain why both approaches can need some spare disk space during maintenance.

### STEP 4: Change one workload variable and rerun

```sh
go run . -engine both -keys 1500 -rounds 1 -batch 1
go run . -engine both -keys 1500 -rounds 1 -batch 128
# Expected output: same keys and values, substantially different numbers of synchronous commits
go run . -engine both -keys 12000 -rounds 3 -batch 128 -order sorted
go run . -engine both -keys 12000 -rounds 3 -batch 128 -order random
# Expected output: only the initial load order changes; the overwrite workloads are the same
```

A larger batch reduces synchronous commits but also changes the application's unit of atomicity. For ascending inserts bbolt often keeps touching the same leaf, while random keys can spread a batch across pages. For Pebble, insertion order, overlap, and the timing of flushes and compactions can matter too. Repeat each condition a few times: compare medians and variation rather than ranking engines from one Mac and one workload.

### ✅ Checkpoint

- [ ] Which matters in your application: syncing a single write, grouped writes, or short range scans? Pick one measured row that matches.
- [ ] Separate the engine effects from the effects of batching, caching, compression, and background work.

## What you learned

- Pebble accepts writes in a log and memory and later reorganizes immutable tables. bbolt uses Copy-on-Write pages and only reuses old pages once they are no longer needed by snapshots.
- Overwrites, missing-key lookups, short ranges, and reclaiming space after deletion call for different measurements.
- If ordered reads and simple single-file operation matter most, try bbolt; for heavy updates, try Pebble if you can budget its flush and compaction work. Measure with your data and commit requirements.
- Revisit [Tiny Persistent KV](../software/tiny_kv_en.md) and compare what should be committed after a crash in each design.
- The separate [mmap lab](mmap_en.md) demonstrates page caching and the file mappings used by engines such as bbolt.

## Troubleshooting

| Symptom                                  | What to check                                                                                                                               |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| Dependency downloads fail                | Check Go version, proxy configuration, and networking. Downloads are for initial setup                                                      |
| `-out` is rejected                       | The tool will not overwrite data; choose a new path or omit the flag                                                                        |
| An overwrite trial waits a long time     | Start with defaults. Committing each write can be slow, and many rounds with automatic compaction disabled retain more tables               |
| File length does not drop after deletion | First confirm keys are no longer visible. Pebble may still have old tables, and bbolt can reuse free pages without changing the file length |

## Cleanup

Without `-out`, lab data is removed automatically. If you kept it with `-out`, verify the printed path is the lab-only directory before deleting it. There is no server to stop.

## References

- [Pebble project documentation](https://github.com/cockroachdb/pebble)
- [Cockroach Labs: Pebble storage layer](https://www.cockroachlabs.com/docs/stable/architecture/storage-layer)
- [bbolt project documentation: transactions, reads, and pages](https://github.com/etcd-io/bbolt)
- [The Log-Structured Merge-Tree (original paper)](https://www.cs.umb.edu/~poneil/lsmtree.pdf)
