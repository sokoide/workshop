package main

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRelationalConstraints(t *testing.T) {
	db, err := Open(base(t, "1 100\n2 50\n", 2))
	check(t, err)
	defer db.Close()

	// Those balances were made with the chapter-one KV, not copied into another store.
	check(t, db.CreateAccount(3, math.MaxInt64))
	for _, bad := range [][2]int64{{1, 10}, {0, 0}, {maxRowID + 1, 2}, {4, -1}} {
		if db.CreateAccount(bad[0], bad[1]) == nil {
			t.Fatal("accepted account", bad)
		}
	}
	check(t, db.Transfer(9, 1, 2, 30))
	for _, bad := range [][4]int64{
		{9, 1, 2, 1}, {10, 8, 2, 2}, {10, 1, 8, 2}, {10, 1, 1, 1},
		{10, 1, 2, 0}, {10, 1, 2, -1}, {10, 2, 1, 81}, {10, 1, 3, 1},
		{maxRowID + 1, 1, 2, 1}, {10, 1, maxRowID + 1, 1},
	} {
		if db.Transfer(bad[0], bad[1], bad[2], bad[3]) == nil {
			t.Fatal("accepted transfer", bad)
		}
	}
	a, _, err := db.QueryAccounts(nil)
	check(t, err)
	if !reflect.DeepEqual(a, []AccountRow{{1, 70}, {2, 80}, {3, math.MaxInt64}}) {
		t.Fatal(a)
	}
	r, _, err := db.QueryTransfers(nil)
	check(t, err)
	if !reflect.DeepEqual(r, []TransferRow{{9, 1, 2, 30}}) {
		t.Fatal(r)
	}
}

func TestTransferIndex(t *testing.T) {
	dir := base(t, "1 500\n2 500\n", 2)
	db, err := Open(dir)
	check(t, err)
	check(t, db.Transfer(3, 1, 2, 10))
	check(t, db.Transfer(1, 2, 1, 22))
	check(t, db.Transfer(2, 1, 2, 5))
	id := int64(1)
	before, s, err := db.QueryTransfers(&id)
	check(t, err)
	if s != (QueryStats{"TableScan(transfers)", 3, 0}) || len(before) != 2 {
		t.Fatal(s, before)
	}
	check(t, db.CreateTransferIndex())
	if db.CreateTransferIndex() == nil {
		t.Fatal("duplicate index")
	}
	after, s, err := db.QueryTransfers(&id)
	check(t, err)
	if !reflect.DeepEqual(before, after) || s != (QueryStats{"IndexScan(transfers.from_id)", 2, 2}) {
		t.Fatal(s, after)
	}
	check(t, db.Transfer(4, 1, 2, 1))
	check(t, db.Close())
	db, err = Open(dir)
	check(t, err)
	defer db.Close()
	p, err := db.PlanTransfers(&id)
	check(t, err)
	after, s, err = db.QueryTransfers(&id)
	check(t, err)
	if p != s.Plan || !reflect.DeepEqual(after, append(before, TransferRow{4, 1, 2, 1})) || s.RowsRead != 3 || s.IndexEntriesRead != 3 {
		t.Fatal(p, s, after)
	}
}

func TestRelationalKeyBounds(t *testing.T) {
	db, err := Open(base(t, "1 20\n", 1))
	check(t, err)
	defer db.Close()
	check(t, db.CreateAccount(maxRowID, 0))
	check(t, db.CreateTransferIndex())
	check(t, db.Transfer(maxRowID, 1, maxRowID, 20))
	check(t, db.Transfer(1, maxRowID, 1, 5))
	for _, id := range []int64{1, maxRowID} {
		rows, stats, err := db.QueryTransfers(&id)
		check(t, err)
		if len(rows) != 1 || rows[0].FromID != id || stats.IndexEntriesRead != 1 {
			t.Fatal(rows, stats)
		}
	}
	for _, id := range []int64{-1, 0, maxRowID + 1, math.MaxInt64} {
		rows, _, err := db.QueryTransfers(&id)
		check(t, err)
		if len(rows) != 0 {
			t.Fatal(rows)
		}
	}
}

func TestBackfillLimitIsAtomic(t *testing.T) {
	// Every transfer has a unique ID. Backfill and publish must fit one WAL frame.
	for _, n := range []int{maxBatch - 1, maxBatch} {
		db, err := Open(base(t, "1 300\n2 0\n", 2))
		check(t, err)
		for i := 1; i <= n; i++ {
			check(t, db.Transfer(int64(i), 1, 2, 1))
		}
		err = db.CreateTransferIndex()
		if (n < maxBatch) != (err == nil) {
			t.Fatal(n, err)
		}
		from := int64(1)
		rows, s, err := db.QueryTransfers(&from)
		check(t, err)
		if len(rows) != n || (s.IndexEntriesRead > 0) != (n < maxBatch) {
			t.Fatal(n, len(rows), s)
		}
		check(t, db.Close())
	}
}

// Simulate a crash retaining only a byte prefix of the final frame, on a copy.
// No surviving prefix may expose balances without the matching history/index.
func TestTransferAtomicRecovery(t *testing.T) {
	dir := base(t, "1 100\n2 50\n", 2)
	db, err := Open(dir)
	check(t, err)
	check(t, db.CreateTransferIndex())
	path := filepath.Join(dir, "wal")
	stat, err := os.Stat(path)
	check(t, err)
	boundary := int(stat.Size())
	check(t, db.Transfer(7, 1, 2, 30))
	check(t, db.Close())
	whole, err := os.ReadFile(path)
	check(t, err)
	copyDir := base(t, "1 100\n2 50\n", 2)
	id := int64(1)
	for keep := boundary; keep <= len(whole); keep++ {
		check(t, os.WriteFile(filepath.Join(copyDir, "wal"), whole[:keep], 0600))
		db, err := Open(copyDir)
		check(t, err)
		accounts, _, err := db.QueryAccounts(nil)
		check(t, err)
		history, stats, err := db.QueryTransfers(&id)
		check(t, err)
		wantAccounts := []AccountRow{{1, 100}, {2, 50}}
		var wantHistory []TransferRow
		if keep == len(whole) {
			wantAccounts = []AccountRow{{1, 70}, {2, 80}}
			wantHistory = []TransferRow{{7, 1, 2, 30}}
		}
		if !reflect.DeepEqual(accounts, wantAccounts) || !reflect.DeepEqual(history, wantHistory) ||
			stats.Plan != transferIndexPlan || stats.IndexEntriesRead != len(wantHistory) {
			t.Fatalf("kept %d bytes: balances %v, history %v, stats %v", keep-boundary, accounts, history, stats)
		}
		check(t, db.Close())
	}
}
