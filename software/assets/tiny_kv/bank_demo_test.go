package main

import (
	"errors"
	"strings"
	"testing"
)

func TestBankIsolation(t *testing.T) {
	for _, tc := range []struct {
		name string
		safe bool
	}{
		{"stale-read-then-batch", false},
		{"transaction", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir() + "/db"
			if err := Build(dir, strings.NewReader("1 100\n2 0\n3 0\n"), 2); err != nil {
				t.Fatal(err)
			}
			db, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					t.Error(err)
				}
			}()

			ready, start, results := make(chan struct{}, 2), make(chan struct{}), make(chan error, 2)
			for _, to := range []int64{2, 3} {
				go func(to int64) {
					if tc.safe {
						<-start
						results <- db.Update(func(tx *Tx) error { return moveBalance(tx, 1, to, 80) })
						return
					}
					// Both goroutines read before either writes, so the stale
					// decision is deterministic even though Commit is atomic.
					var balance int64
					err := db.View(func(tx *Tx) error {
						balance, _ = tx.Get(1)
						return nil
					})
					ready <- struct{}{}
					<-start
					if err != nil {
						results <- err
						return
					}
					if balance < 80 {
						results <- errors.New("insufficient funds")
						return
					}
					results <- db.Commit([]Pair{{1, balance - 80}, {to, 80}})
				}(to)
			}
			if !tc.safe {
				<-ready
				<-ready
			}
			close(start)
			succeeded := 0
			for i := 0; i < 2; i++ {
				if err := <-results; err == nil {
					succeeded++
				} else if !tc.safe || err.Error() != "insufficient funds" {
					t.Fatal(err)
				}
			}
			var total int64
			if err := db.View(func(tx *Tx) error {
				for id := int64(1); id <= 3; id++ {
					balance, _ := tx.Get(id)
					total += balance
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			t.Logf("successful transfers=%d, total balance=%d", succeeded, total)
			if tc.safe && (succeeded != 1 || total != 100) || !tc.safe && (succeeded != 2 || total != 180) {
				t.Fatalf("successful transfers=%d, total balance=%d", succeeded, total)
			}
		})
	}
}

func TestBankRollback(t *testing.T) {
	dir := t.TempDir() + "/db"
	if err := Build(dir, strings.NewReader("1 100\n2 50\n"), 2); err != nil {
		t.Fatal(err)
	}
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop after staging both writes")
	err = db.Update(func(tx *Tx) error {
		if err := moveBalance(tx, 1, 2, 30); err != nil {
			return err
		}
		a, _ := tx.Get(1)
		b, _ := tx.Get(2)
		if a != 70 || b != 80 {
			return errors.New("staged balances are not visible inside the transaction")
		}
		return stop
	})
	if closeErr := db.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if !errors.Is(err, stop) {
		t.Fatalf("want deliberate callback error, got %v", err)
	}
	db, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := db.View(func(tx *Tx) error {
		a, _ := tx.Get(1)
		b, _ := tx.Get(2)
		if a != 100 || b != 50 {
			t.Errorf("balances after reopening = %d, %d; want 100, 50", a, b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
