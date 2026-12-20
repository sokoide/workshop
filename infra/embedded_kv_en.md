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

### STEP 1: Evict four of eight entries

Start with a tiny cache. How many commits do eight inserts need if each batch holds three entries?

```sh
cd infra/assets/embedded_kv
go test ./...
go run . -summary -keys 8 -rounds 1 -batch 3
```

Find these columns for both engines. `-summary` still runs the reads and checks. `ops` counts operations. `commits` counts successful application write batches, excluding internal maintenance transactions and OS sync calls.

```text
phase            ops commits live_bytes
load               8       3       2152
overwrite-1        8       3       2152
delete-half        4       2       1076
compact            0       0       1076
verify-reopen      4       0       1076
```

1. `load` commits 3 + 3 + 2 entries. Each key such as `item/00000000` takes 13 bytes and each value takes 256. Logical size is `8 × (13 + 256) = 2152` bytes.
2. `overwrite-1` replaces each value with one of the same length. `delete-half` removes odd IDs.
3. `compact` reorganizes storage. `verify-reopen` reopens the database and checks IDs 0, 2, 4, 6 and their latest values in order. A mismatch stops the program.

In [main.go](assets/embedded_kv/main.go), `writeBatches` splits the array of record indices (`order`) and passes just two entries in the last batch.

```go
for chunk := range slices.Chunk(order, c.batch) {
    for i, index := range chunk {
        batch[i] = data[index]
    }
    if err := db.write(batch[:len(chunk)]); err != nil {
        return err
    }
    commits++
}
```

In [engines.go](assets/embedded_kv/engines.go), a `nil` value means delete. Pebble groups `Set` / `Delete` calls with `batch.Commit(pebble.Sync)`. bbolt runs `Put` / `Delete` inside `db.Update` and commits when the callback succeeds.

### ✅ Checkpoint

- [ ] Rerun with `-keys 9`. Five even IDs survive, so the final `live_bytes` is 1345. Did `disk_bytes` fall in proportion?

### STEP 2: Will the old reader see A or B?

Start a bbolt read right after writing A. Keep it open while a separate transaction writes B to the same key.

```sh
go run ./cmd/pagepin
# Output: old reader sees A; new reader sees B after the same overwrite
```

In [pagepin](assets/embedded_kv/cmd/pagepin/main.go), `db.Begin(false)` returns a read-only transaction. This snapshot sees the tree as it stood when the read began.

- At `snapshot held`, the old root leads to A and the new root to B. bbolt writes the changed leaf and necessary ancestors to new pages, then publishes a new root in a metadata page. This is **copy-on-write**.
- `snapshot.Rollback()` ends the read. B remains committed. After the next small write, compare pages waiting for reuse (`pending_pages`) with reusable ones (`free_pages`).

### ✅ Checkpoint

- [ ] On one Mac pending pages went from 21 to 2 and free pages from 0 to 19. Counts vary. This experiment reserves a 16 MiB mapping so the writer can proceed without waiting to remap. Compare file lengths in the next step.

### STEP 3: Compare file lengths before and after evicting half of 12,000 entries

```sh
lab=$(mktemp -d)
go run . -out "$lab/db"
du -sk "$lab/db"/*
# Output: bbolt-compacted.db, bbolt.db, pebble
```

Omit `-summary` to display reads and flushes as well. Defaults use seed 42, sorted inserts, three shuffled overwrite passes and batches of 128 with synchronous commits. Values are uncompressed. Here is one run on macOS arm64 with Go 1.27.5 (MiB).

| Phase                                    | Logical size | Pebble file length (L0 files) |                     bbolt file length |
| ---------------------------------------- | -----------: | ----------------------------: | ------------------------------------: |
| After load (and Pebble flush)            |         3.08 |                      4.61 (2) |                                  8.00 |
| After three overwrite passes (and flush) |         3.08 |                     22.81 (8) |                                 16.00 |
| After deleting half (and flush)          |         1.54 |                     22.90 (9) |                                 16.00 |
| `verify-reopen` after maintenance        |         1.54 |                      1.57 (0) | New file 2.00; original 16.00 remains |

- **Pebble** records updates in a log (WAL) and an in-memory table (MemTable). `flush-*` writes a sorted file (SSTable). A tombstone hides an old value, so deletion can add a table. `compact` reorganizes tables while retaining versions needed by snapshots. Automatic compaction defaults to off in this lab.
- **bbolt** can reuse space inside `bbolt.db`. Here `compact` copies live entries into `bbolt-compacted.db`. Subsequent `disk_bytes` measures only the new file. With the original 16 MiB still present, both files total 18 MiB in this example.
- `disk_bytes` sums file lengths. `du -sk` reports allocated space in KiB. Pebble breaks lengths down into `wal_bytes`, `sst_bytes` and other `aux_bytes`. File retirement and WAL reuse affect these numbers. `l0_files` counts tables at the first level.

### ✅ Checkpoint

- [ ] Compare Pebble’s `flush-delete` with `verify-reopen`. Here `sst_bytes` went from 12.64 to 1.57 MiB while 6,000 keys stayed live.
- [ ] `disk_bytes / live_bytes` estimates space amplification. Write amplification requires cumulative bytes written. Read amplification requires work counts such as pages examined. File lengths and timings alone cannot give either.

### STEP 4: Compare two kinds of miss

Read `ms` (total milliseconds including validation) alongside `ops` in the same output. Each read phase uses a single snapshot.

| Row                        | Work                                                                     |
| -------------------------- | ------------------------------------------------------------------------ |
| `point-hit` / `point-miss` | 12,000 existing keys and 12,000 never-inserted keys outside the range    |
| `short-range`              | Up to 16 rows from each of 256 starts. `ops` counts starts               |
| `probe-hit-before/after`   | Same 6,000 surviving keys in the same order before and after maintenance |
| `probe-miss-before/after`  | Same 6,000 deleted keys in the same order before and after maintenance   |

For range reads Pebble may merge results from several tables. bbolt seeks to the start in its tree and advances a cursor. Both run in the same process right after writes.

In this run Pebble took 168.5 then 36.9 ms for the deleted keys. Before compaction several tables may be candidates. Bloom filters can rule some out. Cache effects also matter, so the timings cannot isolate compaction’s contribution. `verify-reopen` includes opening the database and checking every survivor.

Change only the batch size next. Syncing each write can take a while.

```sh
go run . -summary -keys 1500 -rounds 1 -batch 128
go run . -summary -keys 1500 -rounds 1 -batch 1
# Output: load commits = 12, then 1500
```

### ✅ Checkpoint

- [ ] Larger batches change the unit of atomicity too. Check `flush-*` and `compact` in the full output alongside `load`.
- [ ] Compare Step 3 defaults with `go run . -order random` to vary initial insertion order alone, or `go run . -auto-compact` to enable Pebble background compaction. Repeat each condition and compare medians and spread.

## What you learned

Identical query results can hide differences in how engines retain old versions and reuse space. In the [mmap lab](mmap_en.md), trace a lookup down to the file bytes.

## Troubleshooting

| Symptom                                  | What to check                                                                                                                               |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| Dependency downloads fail                | Check Go version, proxy configuration, and networking. Downloads are for initial setup                                                      |
| `-out` is rejected                       | The tool will not overwrite data; choose a new path or omit the flag                                                                        |
| An overwrite trial waits a long time     | Start with defaults. Committing each write can be slow, and many rounds with automatic compaction disabled retain more tables               |
| File length does not drop after deletion | First confirm keys are no longer visible. Pebble may still have old tables, and bbolt can reuse free pages without changing the file length |

## Cleanup

Remove only the temporary directory from Step 3. Runs without `-out` clean up automatically.

```sh
rm -r "${lab:?}/db"
rmdir "$lab"
```

## References

- [Pebble project documentation](https://github.com/cockroachdb/pebble)
- [Cockroach Labs: Pebble storage layer](https://www.cockroachlabs.com/docs/stable/architecture/storage-layer)
- [bbolt project documentation: transactions, reads, and pages](https://github.com/etcd-io/bbolt)
- [The Log-Structured Merge-Tree (original paper)](https://www.cs.umb.edu/~poneil/lsmtree.pdf)
