# A tiny database 4/4: Run the same SQL two ways

> **⏱️ Estimated Time**: About 30 minutes (10 reading/setup, 20 hands-on)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, Go 1.22 or later
>
> **💡 Glossary**: A predicate decides which rows match. Projection chooses the returned columns. A plan describes how the engine will find those rows.

## Goal

Which transfers did Alice send, and how much were they? Ask that question twice without changing the SQL. Between runs, add a secondary index. Predict **both** the rows returned and the rows the executor must inspect. Those two counts need not match.

```mermaid
flowchart LR
  Q[SQL text] --> P[Parse and validate columns]
  P --> C[Choose access path]
  C --> S[Scan transfer rows and filter]
  C --> I[Scan sender index and fetch matching rows]
  S --> R[Project id and amount]
  I --> R
```

## Prerequisites

- [ ] Go 1.22+, a POSIX-style shell and the [tables and constraints workshop](tiny_relational_en.md). No extra packages, server, containers or cloud costs.
- [ ] Keep the terminal, binary and database from part 3. The working directory is `software/assets/tiny_kv` relative to the repository root. After a break, set `LAB` to your original temporary directory and return to that working directory. Do **not** rebuild or reseed the database.
- [ ] Open only one process against the directory at a time. All commands below are sequential. Each invocation opens, replays and closes the same store.

## Steps

### STEP 1: Predict what a table scan reads

Check that part 3 left five transfers and no index. Then select only two columns, and only for sender 1. Keep the statement in a shell variable so the second run cannot accidentally ask a different question.

```bash
DB="$LAB/db"
"$LAB/kv" history "$DB"
# Expected output: transfer id, sender, recipient, amount (no header)
# 1 1 2 30
# 2 2 1 10
# 3 3 4 5
# 4 2 1 5
# 5 3 4 5
q='SELECT id, amount FROM transfers WHERE from_id = 1;'
"$LAB/kv" sql "$DB" "EXPLAIN $q"
# Expected output: plan: TableScan(transfers)
"$LAB/kv" sql "$DB" "$q"
# Expected output:
# plan: TableScan(transfers)
# id amount
# 1 30
# rows_read=5 index_entries_read=0
```

### ✅ Checkpoint

- [ ] One row was returned, but five transfer rows were examined. The scan tests the sender of each row; choosing fewer output columns does not make the predicate selective at the storage layer.
- [ ] `EXPLAIN` picked the plan without executing the SELECT. The counts under the ordinary SELECT are observed logical reads, not estimates. Opening the database still rebuilds its in-memory B+ tree for either command.

### STEP 2: Build a secondary index and repeat the same SQL

The index orders entries by `(from_id, transfer_id)`. All of Alice's entries are neighbors. Their transfer IDs point back to the base rows for the amount. Index creation must cover the old history **before** a query is allowed to use it: existing entries and the catalog flag that publishes the index go in one transaction.

```bash
"$LAB/kv" sql "$DB" 'CREATE INDEX transfers_from ON transfers(from_id);'
# Expected output: CREATE INDEX
"$LAB/kv" sql "$DB" "EXPLAIN $q"
# Expected output: plan: IndexScan(transfers.from_id)
"$LAB/kv" sql "$DB" "$q"
# Expected output:
# plan: IndexScan(transfers.from_id)
# id amount
# 1 30
# rows_read=1 index_entries_read=1
```

### ✅ Checkpoint

- [ ] The old transfer is still returned even though it predates the index. One base row and one index entry were examined, not zero base rows. This index does not contain the amount.
- [ ] Would that prove a fivefold speedup? No. The counters are logical transfer rows and index entries, **not** KV lookups, B+ tree nodes, disk pages, WAL replay or wall-clock time. The planner uses a fixed rule, not cost estimates.

### STEP 3: Transfer again and check that the index stays current

The original transfer command runs the same transaction as in part 3. Once the index exists, that transaction also adds an index entry. A later process must see the new row without rebuilding the index manually.

```bash
"$LAB/kv" transfer "$DB" 6 1 2 3
# Expected output: none
"$LAB/kv" sql "$DB" "$q"
# Expected output:
# plan: IndexScan(transfers.from_id)
# id amount
# 1 30
# 6 3
# rows_read=2 index_entries_read=2
go test -run '^(TestSQLPlansAndProjection|TestTransferIndex)$' -v
# Expected output: both tests PASS
```

### ✅ Checkpoint

- [ ] The index finds transfer 1, which was backfilled, and transfer 6, indexed at insertion time. If indexing were a separate commit, a stop between commits could leave a valid transfer missing from this result.
- [ ] Try `SELECT amount FROM transfers WHERE id = 6;` with the same CLI. Predict the plan: it is a primary-key lookup, not a sender-index scan. Expected amount: 3.
- [ ] The example emits rows in ID order because of these access paths; SQL without `ORDER BY` does not promise that order in general.

**Change one variable:** query account 7, which has not sent any money. An empty result could come from scanning all transfers or finding no matching index entry. Leave the account and transfer data unchanged.

```bash
"$LAB/kv" sql "$DB" 'SELECT id FROM transfers WHERE from_id = 7;'
# Expected output:
# plan: IndexScan(transfers.from_id)
# id
# rows_read=0 index_entries_read=0
go test -run '^TestWorkshopCLI$' -v
# Expected output: --- PASS: TestWorkshopCLI
```

Zero counts matched row and index-entry visits, not zero work: the engine still checks the catalog and seeks the range in the B+ tree.

## What you learned

- SQL describes the result; the executor can produce it by different access paths. [sql.go](assets/tiny_kv/sql.go) parses a single statement, validates the supported syntax, then calls the [relational layer](assets/tiny_kv/relational.go).
- The two schemas are fixed: `accounts(id,balance)` and `transfers(id,from_id,to_id,amount)`. Try `SELECT *` or a projection, with an optional equality on `id` or on `transfers.from_id`. `INSERT INTO accounts (id,balance) VALUES (...,...)` calls the same account constraints. Record transfers through the transfer operation, never by inserting history alone.
- This is **not** a general SQL server: there is no arbitrary `CREATE TABLE`, `JOIN`, `ORDER BY`, SQL `UPDATE`, or SQL `BEGIN/COMMIT`. A useful next exercise is joining each transfer with its source account in Go, first scanning accounts and then using primary-key lookups. Keep the result fixed and compare logical work as above.

## Troubleshooting

| Symptom                                                        | Cause and fix                                                                                                                                                                                   |
| -------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The first plan is already an index scan or ID 6 already exists | This directory has already reached a later step. Inspect it with `history` and `EXPLAIN`; resume there or recreate parts 1–3 in a **new** temporary directory.                                  |
| Creating an index on a larger history fails                    | A single WAL frame fits 256 key/value pairs: up to 255 existing transfers plus one catalog flag for this backfill. Build earlier in a fresh exercise; later transfers can still grow the index. |
| SQL is rejected                                                | Pass one quoted statement per invocation. Use the exact supported index name, table and column above. For an unsupported query, simplify it; the CLI does not silently ignore the extra syntax. |

## Cleanup

Once you are done with **all four parts**, remove only the temporary lab directory made in part 1. To keep exploring, retain the directory instead; no server needs stopping.

```bash
test -n "${LAB:-}" && test -f "$LAB/kv" && rm -r "$LAB"
# Expected output: none
```

## References

- [PostgreSQL: using EXPLAIN](https://www.postgresql.org/docs/current/using-explain.html)
- [SQLite: how a query planner uses indexes](https://www.sqlite.org/queryplanner.html)
