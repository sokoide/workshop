package main

import (
	"errors"
	"fmt"
)

// Two built-in relations, one integer B+ tree. Account keys are unchanged from
// the KV lesson. The high four bits separate transfer columns, index and catalog.
// A composite index key packs two 30-bit IDs in (from_id, transfer_id) order.
const (
	idBits             = 30
	maxRowID     int64 = 1<<idBits - 1
	fromColumn   int64 = 1 << 60
	toColumn     int64 = 2 << 60
	amountColumn int64 = 3 << 60
	fromIndex    int64 = 4 << 60
	indexCatalog int64 = 5 << 60
)

func validRowID(id int64) bool      { return id >= 1 && id <= maxRowID }
func indexKey(from, id int64) int64 { return fromIndex | from<<idBits | id }

type AccountRow struct{ ID, Balance int64 }
type TransferRow struct{ ID, FromID, ToID, Amount int64 }

// Reads count logical base rows and secondary-index entries separately. They
// are not B+ tree page I/O, physical disk reads, or elapsed time.
type QueryStats struct {
	Plan                       string
	RowsRead, IndexEntriesRead int
}

const (
	transferScanPlan  = "TableScan(transfers)"
	transferIndexPlan = "IndexScan(transfers.from_id)"
	transferPKPlan    = "PrimaryKeyLookup(transfers.id)"
)

func (db *DB) CreateAccount(id, balance int64) error {
	if !validRowID(id) || balance < 0 {
		return errors.New("account needs a valid ID and a nonnegative balance")
	}
	return db.Update(func(tx *Tx) error {
		if _, exists := tx.Get(id); exists {
			return fmt.Errorf("duplicate account ID %d", id)
		}
		return tx.Put(id, balance)
	})
}

func (db *DB) AccountBalance(id int64) (balance int64, found bool, err error) {
	err = db.View(func(tx *Tx) error {
		if validRowID(id) {
			balance, found = tx.Get(id)
		}
		return nil
	})
	return
}

func (db *DB) Transfer(id, from, to, amount int64) error {
	if !validRowID(id) || !validRowID(from) || !validRowID(to) {
		return fmt.Errorf("IDs must be in 1..%d", maxRowID)
	}
	return db.Update(func(tx *Tx) error {
		if _, exists := tx.Get(fromColumn | id); exists {
			return fmt.Errorf("duplicate transfer ID %d", id)
		}
		// Both foreign keys and both balance changes are checked inside this
		// transaction: no second writer can pass the same old balance check.
		if err := moveBalance(tx, from, to, amount); err != nil {
			return err
		}
		for _, p := range []Pair{{fromColumn | id, from}, {toColumn | id, to}, {amountColumn | id, amount}} {
			if err := tx.Put(p.Key, p.Value); err != nil {
				return err
			}
		}
		if _, indexed := tx.Get(indexCatalog); indexed {
			return tx.Put(indexKey(from, id), id)
		}
		return nil
	})
}

// The catalog marker is written in the same transaction as the backfill. A
// failed or interrupted build cannot publish an index missing historical rows.
func (db *DB) CreateTransferIndex() error {
	return db.Update(func(tx *Tx) error {
		if _, exists := tx.Get(indexCatalog); exists {
			return errors.New("index on transfers.from_id already exists")
		}
		var n int
		var err error
		tx.Scan(fromColumn|1, fromColumn|maxRowID, func(p Pair) {
			if err != nil {
				return
			}
			n++
			if n >= maxBatch {
				err = fmt.Errorf("one-frame index build supports at most %d existing transfers", maxBatch-1)
				return
			}
			if !validRowID(p.Value) {
				err = errors.New("invalid stored from_id")
				return
			}
			id := p.Key - fromColumn
			err = tx.Put(indexKey(p.Value, id), id)
		})
		if err != nil {
			return err
		}
		return tx.Put(indexCatalog, 1)
	})
}

func accountPlan(id *int64) string {
	if id != nil {
		return "PrimaryKeyLookup(accounts.id)"
	}
	return "TableScan(accounts)"
}
func (db *DB) QueryAccounts(id *int64) (rows []AccountRow, stats QueryStats, err error) {
	stats.Plan = accountPlan(id)
	err = db.View(func(tx *Tx) error {
		lo, hi := int64(1), maxRowID
		if id != nil {
			if !validRowID(*id) {
				return nil
			}
			lo, hi = *id, *id
		}
		tx.Scan(lo, hi, func(p Pair) { stats.RowsRead++; rows = append(rows, AccountRow{p.Key, p.Value}) })
		return nil
	})
	return
}

func transferPlan(tx *Tx, from *int64) string {
	if from != nil {
		if _, ok := tx.Get(indexCatalog); ok {
			return transferIndexPlan
		}
	}
	return transferScanPlan
}
func (db *DB) PlanTransfers(from *int64) (plan string, err error) {
	err = db.View(func(tx *Tx) error { plan = transferPlan(tx, from); return nil })
	return
}

// A logical transfer is stored as three KV entries. The from_id entry is the
// row's primary-key anchor. No need to decode text to find the other columns.
func materializeTransfer(tx *Tx, id, from int64) (TransferRow, error) {
	to, okTo := tx.Get(toColumn | id)
	amount, okAmount := tx.Get(amountColumn | id)
	if !okTo || !okAmount {
		return TransferRow{}, fmt.Errorf("incomplete transfer row %d", id)
	}
	return TransferRow{id, from, to, amount}, nil
}

func (db *DB) QueryTransferByID(id int64) (rows []TransferRow, stats QueryStats, err error) {
	stats.Plan = transferPKPlan
	err = db.View(func(tx *Tx) error {
		if !validRowID(id) {
			return nil
		}
		from, ok := tx.Get(fromColumn | id)
		if !ok {
			return nil
		}
		stats.RowsRead++
		row, e := materializeTransfer(tx, id, from)
		if e != nil {
			return e
		}
		rows = append(rows, row)
		return nil
	})
	return
}
func (db *DB) QueryTransfers(from *int64) (rows []TransferRow, stats QueryStats, err error) {
	err = db.View(func(tx *Tx) error {
		stats.Plan = transferPlan(tx, from)
		if from != nil && !validRowID(*from) {
			return nil
		}
		var e error
		emit := func(id, src int64) {
			row, problem := materializeTransfer(tx, id, src)
			if problem != nil {
				e = problem
				return
			}
			rows = append(rows, row)
		}
		if stats.Plan == transferIndexPlan {
			tx.Scan(indexKey(*from, 1), indexKey(*from, maxRowID), func(p Pair) {
				if e != nil {
					return
				}
				stats.IndexEntriesRead++
				id := p.Value
				src, ok := tx.Get(fromColumn | id)
				if !validRowID(id) || p.Key != indexKey(*from, id) || !ok || src != *from {
					e = fmt.Errorf("invalid secondary index entry for transfer %d", id)
					return
				}
				stats.RowsRead++
				emit(id, src)
			})
		} else {
			tx.Scan(fromColumn|1, fromColumn|maxRowID, func(p Pair) {
				if e != nil {
					return
				}
				stats.RowsRead++
				if from == nil || p.Value == *from {
					emit(p.Key-fromColumn, p.Value)
				}
			})
		}
		return e
	})
	return
}
