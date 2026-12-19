# A tiny database 2/4: Add transactions to the KV store

> **⏱️ Estimated Time**: About 35 minutes (10 reading/setup, 25 hands-on)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, Go 1.22 or later
>
> **💡 Glossary**: Atomicity means all or nothing, isolation governs interactions between concurrent operations, and durability governs which committed changes can be recovered.

## Goal

[Alice starts with 100 and Bob with 50](tiny_kv_en.md). If two requests each send 80 from Alice to a different recipient, only one should succeed. Making each batch of writes atomic is not enough. Put the balance read, the funds check, and the writes in one transaction.

```mermaid
flowchart LR
  R[Lock and read balances] --> V{Valid transfer?}
  V -->|Yes| P[Stage changes]
  V -->|No| D[Discard changes and unlock]
  P --> W[Append and sync the WAL]
  W --> T[Apply to tree and unlock]
```

## Prerequisites

- [ ] Finish [Part 1](tiny_kv_en.md) and stay in `software/assets/tiny_kv` in the same shell.
- [ ] Keep `$LAB/kv` and `$LAB/db` from Part 1. If resuming later, set `LAB` to the absolute path you saved. Do not use the cut-tail copy at `$LAB/cut`.
- [ ] For `go test -race`, use a Go race-detector-supported 64-bit target with cgo and a C compiler. If unavailable, omit `-race` to run the same assertions without data-race detection.
- [ ] The examples share one DB handle across goroutines. Do not open the same directory from separate processes at once.

## Steps

### STEP 1: Reproduce a race that atomic batches cannot fix

[Complete test: bank_demo_test.go](assets/tiny_kv/bank_demo_test.go) creates a scratch DB with one account holding 100 and two recipients holding zero. First, force both requests to read 100 before either request writes; their decisions then use the same stale value.

```bash
go test -race -run '^TestBankIsolation$' -v
# Expected output:
# stale-read-then-batch: successful transfers=2, total balance=180
# transaction: successful transfers=1, total balance=100
```

### ✅ Checkpoint

- [ ] In the broken version the sender has 20 and the recipients have 80 each. No batch was torn: **both requests wrote 20 based on the same stale read**.
- [ ] Either recipient can win in the safe version, but the success count and total balance are fixed. This is a race in the business operation even if Go sees no data race.

### STEP 2: Test rollback and restart separately

In [tx.go](assets/tiny_kv/tx.go), `Update` holds a write lock and stages its changes. Code inside the callback can read those staged values. A callback error discards them; success writes one frame to the same WAL. [bank_demo.go](assets/tiny_kv/bank_demo.go) checks the transfer rules inside that boundary.

**Code excerpt:** the callback's return is the decision point. `moveBalance` checks funds and stages both updates. If it rejects the recipient, the callback fails and no partial transfer commits.

```go
err := db.Update(func(tx *Tx) error {
    return moveBalance(tx, 1, 2, 30)
})
```

```bash
go test -race -run '^(TestBankRollback|TestTxProcessExit)$' -v
# Expected output: both tests PASS
```

### ✅ Checkpoint

- [ ] The rollback test sees 70 and 80 inside the callback, but reopening shows 100 and 50 after the callback returns an error.
- [ ] When the child exits while staging a change, both values stay old. When it exits after a successful, synced `Update`, both values are recovered. This is not a power-loss test.
- [ ] If `Sync` itself fails, the outcome can be unknown. Do not continue with that handle; reopen and inspect the state. This differs from an ordinary callback error.

### STEP 3: Transfer 30 in the database from Part 1

Do not build a new database. The transfer ID is `1`, the source account is `1`, and the destination is `2`. The CLI records the balances and history together. Inspect just the balances now and look at the history layout in Part 3.

```bash
"$LAB/kv" scan "$LAB/db" 1 2
# Expected output: 1 100 / 2 50 (two lines)
"$LAB/kv" transfer "$LAB/db" 1 1 2 30
# Expected output: none
"$LAB/kv" scan "$LAB/db" 1 2
# Expected output: 1 70 / 2 80 (two lines)
```

### ✅ Checkpoint

- [ ] Accounts 1 and 2 still total 150. From here on, do not use raw `put` to update balances.

## What you learned

- An atomic batch is different from a transaction that includes the reads and checks.
- One coarse lock serializes operations on one DB handle. This is simple, but a writer blocks readers. There is no MVCC or interprocess locking.
- `Update` can write up to 256 distinct keys in one frame. Both `View` and `Update` take the same `sync.Mutex`, so even readers wait for one another. Use only the supplied `Tx` inside a callback: calling `View` or `Update` on the same handle would wait for your own lock.
- **Next**: [Part 3: Tables and constraints](tiny_relational_en.md). Treat the same balances and transfer history as rows.

## Troubleshooting

| Symptom                                | Cause and fix                                                          |
| -------------------------------------- | ---------------------------------------------------------------------- |
| The first scan already shows 70 and 80 | Step 3 already ran. Do not reuse transfer ID 1; continue to Part 3.    |
| The balances differ from the example   | Reopen the original, unmodified `$LAB/db` from Part 1, not `$LAB/cut`. |

## Cleanup

Keep `$LAB/db` to continue. Delete it only if stopping here.

```bash
test -n "${LAB:-}" && test -f "$LAB/kv" && rm -r "$LAB"
# Expected output: none
```

## References

- [Go: sync.Mutex](https://pkg.go.dev/sync#Mutex)
- [Go: File.Sync](https://pkg.go.dev/os#File.Sync)
