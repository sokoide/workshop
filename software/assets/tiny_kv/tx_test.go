package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func txDB(t *testing.T, src string) (*DB, string) {
	t.Helper()
	dir := base(t, src, 2)
	db, err := Open(dir)
	check(t, err)
	t.Cleanup(func() {
		if db.wal != nil {
			check(t, db.Close())
		}
	})
	return db, dir
}

func TestTxRollbackAndReadYourWrites(t *testing.T) {
	db, dir := txDB(t, "1 10\n3 30\n")
	aborted := errors.New("recipient does not exist")
	err := db.Update(func(tx *Tx) error {
		for _, p := range []Pair{{4, 40}, {1, 13}, {2, 20}, {1, 11}} {
			if err := tx.Put(p.Key, p.Value); err != nil {
				return err
			}
		}
		v, ok := tx.Get(1)
		if !ok || v != 11 {
			t.Fatal("read did not see overwrite")
		}
		var rows []Pair
		tx.Scan(1, 3, func(p Pair) { rows = append(rows, p) })
		if want := []Pair{{1, 11}, {2, 20}, {3, 30}}; !reflect.DeepEqual(rows, want) {
			t.Fatal("unordered or stale range", rows)
		}
		return aborted
	})
	if !errors.Is(err, aborted) {
		t.Fatal(err)
	}
	check(t, db.View(func(tx *Tx) error {
		var rows []Pair
		tx.Scan(1, 4, func(p Pair) { rows = append(rows, p) })
		if !reflect.DeepEqual(rows, []Pair{{1, 10}, {3, 30}}) {
			t.Fatal(rows)
		}
		if err := tx.Put(2, 9); err == nil {
			t.Fatal("write in view")
		}
		return nil
	}))
	check(t, db.Update(func(*Tx) error { return nil }))
	b, err := os.ReadFile(filepath.Join(dir, "wal"))
	check(t, err)
	if len(b) != 0 {
		t.Fatal("rollback or empty update grew WAL")
	}
}

func TestTxConcurrentOverdraft(t *testing.T) {
	db, dir := txDB(t, "1 100\n2 0\n3 0\n")
	denied := errors.New("insufficient funds")
	start := make(chan struct{})
	result := make(chan error, 2)
	for _, dest := range []int64{2, 3} {
		go func(dest int64) {
			<-start
			result <- db.Update(func(tx *Tx) error {
				balance, _ := tx.Get(1)
				if balance < 80 {
					return denied
				}
				recipient, _ := tx.Get(dest)
				if err := tx.Put(1, balance-80); err != nil {
					return err
				}
				return tx.Put(dest, recipient+80)
			})
		}(dest)
	}
	close(start)
	a, b := <-result, <-result
	if !(a == nil && errors.Is(b, denied) || b == nil && errors.Is(a, denied)) {
		t.Fatalf("want exactly one success and one rejection: %v / %v", a, b)
	}
	check(t, db.Close())
	reopened, err := Open(dir)
	check(t, err)
	defer reopened.Close()
	check(t, reopened.View(func(tx *Tx) error {
		a, _ := tx.Get(1)
		b, _ := tx.Get(2)
		c, _ := tx.Get(3)
		if a != 20 || (b != 0 && b != 80) || b+c != 80 {
			t.Fatal(a, b, c)
		}
		return nil
	}))
}

func TestTxCanonicalFrameAndLimit(t *testing.T) {
	db, dir := txDB(t, "")
	err := db.Update(func(tx *Tx) error {
		for i := 0; i <= maxBatch; i++ {
			if err := tx.Put(int64(i), int64(i)); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		t.Fatal("oversize transaction committed")
	}
	check(t, db.Update(func(tx *Tx) error {
		for _, p := range []Pair{{3, 30}, {1, 10}, {3, 33}, {2, 20}} {
			if err := tx.Put(p.Key, p.Value); err != nil {
				return err
			}
		}
		return nil
	}))
	got, err := os.ReadFile(filepath.Join(dir, "wal"))
	check(t, err)
	want, err := frame([]Pair{{1, 10}, {2, 20}, {3, 33}})
	check(t, err)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("expected one sorted frame, last write wins")
	}
}

func TestTxRejectFailedHandle(t *testing.T) {
	db, dir := txDB(t, "1 10\n")
	// Inject an unavailable descriptor; the caller must reopen after a write/Sync error.
	check(t, db.wal.Close())
	err := db.Update(func(tx *Tx) error { return tx.Put(1, 11) })
	if err == nil {
		t.Fatal("reported success after WAL failure")
	}
	never := func(*Tx) error { t.Fatal("entered callback after I/O failure"); return nil }
	if db.View(never) == nil || db.Update(never) == nil {
		t.Fatal("failed handle reused")
	}
	_ = db.Close() // already closed by the injected fault
	reopened, err := Open(dir)
	check(t, err)
	defer reopened.Close()
	check(t, reopened.View(func(tx *Tx) error {
		v, ok := tx.Get(1)
		if !ok || v != 10 {
			return fmt.Errorf("got %d, %t", v, ok)
		}
		return nil
	}))
}

// Terminate before the callback returns or after Update has confirmed Sync.
// Neither variant relies on a graceful Close; this models a process exit only.
func TestTxProcessExit(t *testing.T) {
	const helper = "tinykv-update-exit-helper"
	args := os.Args
	if len(args) >= 4 && args[len(args)-3] == helper {
		mode, dir := args[len(args)-2], args[len(args)-1]
		db, err := Open(dir)
		check(t, err)
		check(t, db.Update(func(tx *Tx) error {
			if err := tx.Put(1, 70); err != nil {
				return err
			}
			if mode == "inside" {
				os.Exit(23)
			}
			return tx.Put(2, 80)
		}))
		os.Exit(23)
	}
	for _, mode := range []string{"inside", "after"} {
		t.Run(mode, func(t *testing.T) {
			dir := base(t, "1 100\n2 50\n", 1)
			out, err := exec.Command(os.Args[0], "-test.run=^TestTxProcessExit$", helper, mode, dir).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 23 {
				t.Fatalf("unexpected child exit: %v %s", err, out)
			}
			db, err := Open(dir)
			check(t, err)
			defer db.Close()
			check(t, db.View(func(tx *Tx) error {
				a, okA := tx.Get(1)
				b, okB := tx.Get(2)
				wantA, wantB := int64(100), int64(50)
				if mode == "after" {
					wantA, wantB = 70, 80
				}
				if !okA || !okB || a != wantA || b != wantB {
					t.Fatal(a, b)
				}
				return nil
			}))
		})
	}
}
