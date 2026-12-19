# A tiny database 1/4: B+ tree, external merge sort, and WAL recovery

> **⏱️ Estimated Time**: About 55 minutes (15 reading/setup, 40 hands-on)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, Go 1.22 or later
>
> **💡 Glossary**: A leaf holds values, a run is a sorted temporary file, and a write-ahead log (WAL) records a change before it is applied.

## Goal

Store an account ID as a key and its balance as a value. Read accounts in ID order, import a file too large for memory, and replace two balances without leaving just one updated if the writer stops. Use one integer KV store to see what the tree, sort and log each solve. Account 1 (Alice) starts at 100 and account 2 (Bob) at 50. Keep this same database for the rest of the series.

```mermaid
flowchart LR
  I[Unsorted input] --> R[Small sorted runs]
  R --> B[Merged base file]
  B --> T[B+ tree rebuilt at startup]
  W[Synced WAL] -->|replay after base| T
  T --> S[Range scan]
```

All four layers are already in the reference program. Rather than rebuild the database, test one new guarantee at a time.

| Part             | Code boundary            | Question to test                                               |
| ---------------- | ------------------------ | -------------------------------------------------------------- |
| 1. Persistent KV | `Tree.Scan`, `DB.Commit` | Can a scan cross leaves? Does an interrupted batch survive?    |
| 2. Transactions  | `DB.Update`              | Can two payments spend the same balance?                       |
| 3. Tables        | `DB.Transfer`            | Can a rejected transfer change only the balances?              |
| 4. SQL           | `ExecuteSQL`             | Can an index reduce rows examined without changing the answer? |

## Prerequisites

- [ ] Go 1.22+ and a POSIX-style shell. No containers, cloud costs or external services.
- [ ] Familiarity with arrays and binary search. No prerequisite workshops.
- [ ] Start in the repository root and use the same terminal throughout. Work in a fresh temporary directory, never on existing data.

## Steps

### STEP 1: Trace a leaf split

[Complete implementation: tree.go](assets/tiny_kv/tree.go). Insert 1, 2, 3, 4 on paper. A leaf holds at most three keys. On inserting 4, the leaves become `[1,2] → [3,4]` and the root separator is `3`. Searching for 3 goes right. Splitting a leaf keeps 3 in the leaf; splitting an internal node moves its middle separator up. Values live only in leaves. A range scan descends once to its lower bound, then walks sideways.

```bash
cd software/assets/tiny_kv
LAB=$(mktemp -d)
go build -o "$LAB/kv" .
go test -run '^(TestFirstLeafSplit|TestTree)$' -v
# Expected output (excerpt): separator=3 leaves=[1 2] -> [3 4] scan[2,3]=[{2 20} {3 30}]
```

### ✅ Checkpoint

- [ ] `TestTree` passes. It checks leaf depths, separator values, sibling links and lookup results after overwrites.
- [ ] What would routing an equal key left do? You would miss its leaf during descent and could insert a duplicate into a different leaf on update.

### STEP 2: Sort memory-sized chunks and merge the runs

[Complete implementation: bulk.go](assets/tiny_kv/bulk.go). Read the seven rows below two at a time. The first two runs are `[(2,50),(4,40)]` and `[(1,100),(4,41)]`. Merge adjacent runs two at a time; advance only the input with the smaller head key. When keys tie, emit from the earlier run first. The last value wins when records are applied to the tree. Predict the final value of key 4 before running the command.

```bash
printf '4 40\n2 50\n4 41\n1 100\n5 50\n3 35\n4 42\n' | "$LAB/kv" build "$LAB/db" 2
"$LAB/kv" scan "$LAB/db" 2 4
# Expected output:
# 2 50
# 3 35
# 4 42
go test -run '^TestBulk$' -v
# Expected output: --- PASS: TestBulk
```

### ✅ Checkpoint

- [ ] Keys come out in order, and only the last value of 4 is visible. `TestBulk` checks the same input using run sizes 1, 2, 3, 7 and 200.
- [ ] What doubles when input doubles? Not the initial sort buffer or the number of merge streams. You use more temporary disk and do more merge work. For R runs there are at most ⌈log₂ R⌉ passes, each with O(N) record I/O.
- [ ] **Limit**: the sort is bounded, but the serving index fits in RAM. The base is a sorted record stream with duplicates, not a file of B+ tree pages. This is not a page-cache or bottom-up tree-construction exercise.

### STEP 3: Load balances in a batch and recover a partial tail

[Complete implementation: wal.go](assets/tiny_kv/wal.go). A bulk balance import does not yet check the domain rules of a transfer. Each batch occupies one frame: `header and count | key/value pairs | CRC32 | DONE`. Commit appends the WAL, syncs the file, updates the tree and only then reports success. A separate scan process reads the base and replays complete frames in order. CRC32 detects accidental damage; it does not authenticate records.

```bash
"$LAB/kv" put "$LAB/db" 5 55
"$LAB/kv" put "$LAB/db" 4 400 7 70
"$LAB/kv" scan "$LAB/db" 4 7
# Expected output:
# 4 400
# 5 55
# 7 70
```

On a **copy**, simulate the last five bytes of the second transaction never reaching the log. This is a model of an interrupted append, not permission to lose a transaction already acknowledged in the original.

```bash
cp -R "$LAB/db" "$LAB/cut"
size=$(wc -c < "$LAB/db/wal")
dd if="$LAB/db/wal" of="$LAB/cut/wal" bs=1 count=$((size - 5)) 2>/dev/null
"$LAB/kv" scan "$LAB/cut" 4 7
# Expected output:
# 4 42
# 5 55
"$LAB/kv" put "$LAB/cut" 7 77
"$LAB/kv" scan "$LAB/cut" 7 7
# Expected output: 7 77
go test -run 'TestCrashBoundaries|TestCorruption|TestProcessExit' -v
# Expected output: all three tests PASS
```

### ✅ Checkpoint

- [ ] On the copy, neither update to 4 or 7 appears. Recovery cuts the partial tail back to the last valid boundary, so a later write survives another restart. When the declared frame length is present but its CRC mismatches, recovery stops with an error. If the last record count is corrupted to a larger valid count, the bytes can instead look like a torn tail and be truncated. This is not a repair tool for arbitrary media corruption.
- [ ] `TestProcessExit` exits a child process after sync without normal cleanup and reopens both keys in the parent. In contrast, `TestCrashBoundaries` cuts the log at every possible byte boundary.
- [ ] What if the process dies after sync but before its reply? The update can survive even when the caller cannot tell whether it succeeded. Continue with the [idempotency workshop](idempotency_en.md).

## What you learned

- Explain ordered scans using separators and linked leaves.
- Keep duplicate keys in input order across sorted runs with bounded memory.
- Distinguish complete WAL frames from incomplete tails and detected corruption.
- **Guarantees**: one process exclusively owns this teaching store. A process exit does not clear the OS page cache. The cut-tail experiment models a retained byte prefix, not a physical power failure. Durable creation/publishing of the base and directory, arbitrary corruption and device reordering, simultaneous access from different processes, checkpointing and WAL compaction are outside the model. Startup reads the entire base and WAL and pays the cost of rebuilding the tree.

**Next**: [Part 2: Transactions](tiny_transactions_en.md). An atomic batch can still break balances when reading them, checking the funds, and writing the changes are separate operations.

## Troubleshooting

| Symptom                      | Cause and fix                                                                                                         |
| ---------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `destination already exists` | Build refuses to replace a database. Try a fresh directory name.                                                      |
| `invalid WAL frame`          | A complete frame contains invalid data. Keep a diagnostic copy and rebuild this teaching database in a new directory. |
| `go.mod file not found`      | Run the Go commands in the module selected in step 1, not the repository root.                                        |

## Cleanup

To continue, skip cleanup and keep the same terminal, working directory and `$LAB`. To resume in a different shell, note the absolute path with `printf '%s\n' "$LAB"`, return to the Go module, and set `LAB` again. The next part uses the original `$LAB/db`.

Delete the lab only if stopping here.

```bash
test -n "${LAB:-}" && test -f "$LAB/kv" && rm -r "$LAB"
# Expected output: none
```

## References

- [PostgreSQL: B-Tree implementation and page splits](https://www.postgresql.org/docs/current/btree.html)
- [SQLite: WAL and checkpointing (a different implementation)](https://sqlite.org/wal.html)
- [Go: File.Sync contract](https://pkg.go.dev/os#File.Sync)
