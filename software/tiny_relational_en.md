# A tiny database 3/4: Build tables and constraints on the KV store

> **⏱️ Estimated Time**: About 40 minutes (15 reading/setup, 25 hands-on)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, Go 1.22 or later
>
> **💡 Glossary**: A primary key uniquely identifies a row. A foreign key requires the referenced row to exist.

## Goal

Read the transfer from Part 2 as a row in `transfers`, not as a difference between two balances. Before adding SQL, implement typed rows and constraints, and see why the balances and history commit together. Keep using the same B+ tree, WAL, and database directory.

```mermaid
flowchart TD
  A["accounts: id, balance"] --> K["Integer keys and values"]
  T["transfers: id, from_id, to_id, amount"] --> K
  T -->|from_id / to_id| A
  K --> W["Same B+ tree and WAL"]
```

## Prerequisites

- [ ] Commit transfer ID 1 in [Part 2](tiny_transactions_en.md) and stay in `software/assets/tiny_kv` in the same shell.
- [ ] Keep `$LAB/kv` and `$LAB/db`. If you changed shells, set `LAB` to the absolute path you saved.

## Steps

### STEP 1: Read the existing keys and history as rows

`AccountRow` and `TransferRow` are Go types in [relational.go](assets/tiny_kv/relational.go). Account 1 is still **key 1 → balance**. For a transfer, `id` is the primary key and three keys, distinguished by their high bits, hold `from_id`, `to_id`, and `amount`. For transfer `id=1`, the key for `from_id` is `(1 << 60) | 1`. The logical table and the physical KV layout are separate decisions.

```bash
"$LAB/kv" balance "$LAB/db" 1
# Expected output: 1 70
"$LAB/kv" history "$LAB/db"
# Expected output: 1 1 2 30   (id from_id to_id amount)
"$LAB/kv" scan "$LAB/db" 1152921504606846977 1152921504606846977
# Expected output: 1152921504606846977 1
```

The last scan reads `(1 << 60) | 1` in decimal. Its value, 1, is the source account ID, not a balance or an amount.

### ✅ Checkpoint

- [ ] The same data is there without rebuilding or copying the database. Account ID 1 and transfer ID 1 do not collide: they identify rows in different tables.

### STEP 2: Try invalid writes and confirm history does not grow

The `account` and `transfer` commands call typed Go APIs. IDs run from 1 through 1,073,741,823; balances and amounts are integers. The APIs reject duplicate primary keys, unknown accounts, insufficient funds, self-transfers, nonpositive transfer amounts, and balance overflow.

```bash
"$LAB/kv" account "$LAB/db" 1 999
# Expected output: duplicate account ID 1 (nonzero exit)
"$LAB/kv" transfer "$LAB/db" 2 1 999 10
# Expected output: account 999 does not exist (nonzero exit)
"$LAB/kv" transfer "$LAB/db" 2 1 2 999
# Expected output: insufficient funds (nonzero exit)
"$LAB/kv" balance "$LAB/db" 1
# Expected output: 1 70
"$LAB/kv" history "$LAB/db"
# Expected output: 1 1 2 30
```

### ✅ Checkpoint

- [ ] Why check the foreign keys inside the lock? If deletion were added later, it could otherwise remove an account between the check and the write. Keep validation and writing in the same transaction.
- [ ] Raw `put` bypasses these constraints. This lab reuses the key layout from Part 1, not an arbitrary KV database converted by a migration tool.

### STEP 3: Add valid history and test recovery boundaries

```bash
"$LAB/kv" transfer "$LAB/db" 2 2 1 10
"$LAB/kv" transfer "$LAB/db" 3 3 4 5
"$LAB/kv" transfer "$LAB/db" 4 2 1 5
"$LAB/kv" transfer "$LAB/db" 5 3 4 5
"$LAB/kv" history "$LAB/db"
# Expected output:
# 1 1 2 30
# 2 2 1 10
# 3 3 4 5
# 4 2 1 5
# 5 3 4 5
go test -race -run '^(TestRelationalConstraints|TestTransferAtomicRecovery)$' -v
# Expected output: both tests PASS
```

### ✅ Checkpoint

- [ ] One transfer updates two balance keys and three history keys. Part 4 adds one index key. It is still a single WAL frame.
- [ ] The recovery test saves all 113 possible prefixes of a 112-byte indexed transfer frame (0 through 112 bytes). Only the complete frame changes both balances, history, and the index.

## What you learned

- Rows, primary keys and reference constraints can be designed without SQL.
- A table is a logical view of data. In this implementation both tables use one integer KV.
- **Next**: [Part 4: SQL and query plans](tiny_rdb_en.md). Use these five transfers to find only those sent from account 1.

## Troubleshooting

| Symptom                 | Cause and fix                                                                      |
| ----------------------- | ---------------------------------------------------------------------------------- |
| `duplicate transfer ID` | That command already ran. Use `history` to identify where you stopped.             |
| `history` is empty      | Check that `$LAB` points to the database with your committed transfer from Part 2. |

## Cleanup

Keep the same `$LAB/db` for Part 4. Delete it only if stopping here.

```bash
test -n "${LAB:-}" && test -f "$LAB/kv" && rm -r "$LAB"
# Expected output: none
```

## References

- [PostgreSQL: Primary keys, foreign keys, and other constraints](https://www.postgresql.org/docs/current/ddl-constraints.html)
- [SQLite: Foreign key support](https://sqlite.org/foreignkeys.html)
