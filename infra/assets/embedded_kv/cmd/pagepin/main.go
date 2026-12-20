// Command pagepin observes which bbolt pages a read snapshot keeps alive.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	bolt "go.etcd.io/bbolt"
)

const (
	payloadBytes = 256 << 10
	// This experiment does a fixed number of small writes. Leave enough room
	// that a writer does not need to remap while our read transaction is open.
	initialMmapBytes = 16 << 20
)

type sample struct {
	pending, free int
	fileBytes     int64
}

type observation struct {
	before, held, released sample
}

func measure(db *bolt.DB, path string) (sample, error) {
	st := db.Stats()
	f, err := os.Stat(path)
	if err != nil {
		return sample{}, err
	}
	return sample{pending: st.PendingPageN, free: st.FreePageN, fileBytes: f.Size()}, nil
}

func observe(path string) (result observation, err error) {
	db, err := bolt.Open(path, 0600, &bolt.Options{InitialMmapSize: initialMmapBytes})
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()

	payload, housekeeping := []byte("payload"), []byte("housekeeping")
	key := []byte("sample")
	oldValue := bytes.Repeat([]byte{'A'}, payloadBytes)
	newValue := bytes.Repeat([]byte{'B'}, payloadBytes)
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket(payload)
		if err != nil {
			return err
		}
		if _, err := tx.CreateBucket(housekeeping); err != nil {
			return err
		}
		return b.Put(key, oldValue)
	}); err != nil {
		return result, fmt.Errorf("initialize: %w", err)
	}
	result.before, err = measure(db, path)
	if err != nil {
		return result, err
	}

	snapshot, err := db.Begin(false)
	if err != nil {
		return result, fmt.Errorf("begin snapshot: %w", err)
	}
	defer func() {
		if snapshot != nil {
			err = errors.Join(err, snapshot.Rollback())
		}
	}()
	if err := db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(payload).Put(key, newValue)
	}); err != nil {
		return result, fmt.Errorf("overwrite: %w", err)
	}
	if !bytes.Equal(snapshot.Bucket(payload).Get(key), oldValue) {
		return result, fmt.Errorf("old reader lost version A")
	}
	if err := db.View(func(tx *bolt.Tx) error {
		if !bytes.Equal(tx.Bucket(payload).Get(key), newValue) {
			return fmt.Errorf("new reader did not see version B")
		}
		return nil
	}); err != nil {
		return result, err
	}
	result.held, err = measure(db, path)
	if err != nil {
		return result, err
	}

	if err := snapshot.Rollback(); err != nil {
		return result, fmt.Errorf("close snapshot: %w", err)
	}
	snapshot = nil
	// A later write transaction releases eligible pending pages. Update a
	// separate small bucket so we do not rewrite the large value once more.
	if err := db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(housekeeping).Put([]byte("marker"), []byte("done"))
	}); err != nil {
		return result, fmt.Errorf("post-snapshot write: %w", err)
	}
	result.released, err = measure(db, path)
	return result, err
}

func run(out io.Writer) (err error) {
	dir, err := os.MkdirTemp("", "workshop-pagepin-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	r, err := observe(filepath.Join(dir, "pagepin.db"))
	if err != nil {
		return err
	}

	fmt.Fprintln(out, "old reader sees A; new reader sees B after the same overwrite")
	fmt.Fprintln(out, "phase                             pending_pages  free_pages  file_bytes")
	for _, row := range []struct {
		label string
		sample
	}{
		{"before snapshot", r.before},
		{"snapshot held after overwrite", r.held},
		{"snapshot closed + next write", r.released},
	} {
		fmt.Fprintf(out, "%-33s %13d %11d %11d\n", row.label, row.pending, row.free, row.fileBytes)
	}
	fmt.Fprintln(out, "Pending pages are not yet reusable; free pages can be reused inside the file.")
	fmt.Fprintln(out, "Reuse does not mean that the file shrinks. file_bytes is apparent length, not blocks on disk.")
	fmt.Fprintln(out, "The initial mmap leaves headroom for this fixed workload; readers can otherwise block a remap.")
	return nil
}

func main() {
	if err := run(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
