package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const maxBatch = 256

// Frame: "TX01" | uint32 count | count * Pair | crc32(header+payload) | "DONE".
// A process may die at any byte. A partial frame is never applied.
func frame(pairs []Pair) ([]byte, error) {
	if len(pairs) == 0 || len(pairs) > maxBatch {
		return nil, fmt.Errorf("batch must contain 1..%d pairs", maxBatch)
	}
	b := make([]byte, 8+16*len(pairs)+8)
	copy(b, "TX01")
	le.PutUint32(b[4:], uint32(len(pairs)))
	for i, p := range pairs {
		o := 8 + 16*i
		le.PutUint64(b[o:], uint64(p.Key))
		le.PutUint64(b[o+8:], uint64(p.Value))
	}
	end := len(b) - 8
	le.PutUint32(b[end:], crc32.ChecksumIEEE(b[:end]))
	copy(b[end+4:], "DONE")
	return b, nil
}

type DB struct {
	mu     sync.Mutex
	tree   Tree
	wal    *os.File
	failed bool
}

// Open rebuilds an in-memory index from the immutable base and committed WAL.
// Only one open handle may own the directory; the mutex is not a file lock.
func Open(dir string) (*DB, error) {
	b, e := os.Open(filepath.Join(dir, "base"))
	if e != nil {
		return nil, e
	}
	db := new(DB)
	r := bufio.NewReader(b)
	for {
		p, e := readPair(r)
		if e == io.EOF {
			break
		}
		if e != nil {
			b.Close()
			return nil, e
		}
		db.tree.Put(p)
	}
	if e := b.Close(); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(filepath.Join(dir, "wal"), os.O_RDWR, 0)
	if e != nil {
		return nil, e
	}
	db.wal = f
	if e := db.replay(); e != nil {
		f.Close()
		return nil, e
	}
	return db, nil
}
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.wal == nil {
		return os.ErrClosed
	}
	err := db.wal.Close()
	db.wal = nil
	return err
}
func (db *DB) replay() error {
	f := db.wal
	var good int64
	r := bufio.NewReader(f)
	for {
		var h [8]byte
		_, e := io.ReadFull(r, h[:])
		if e == io.EOF {
			break
		}
		if e == io.ErrUnexpectedEOF {
			break
		}
		if e != nil {
			return e
		}
		count := le.Uint32(h[4:])
		if string(h[:4]) != "TX01" || count == 0 || count > maxBatch {
			return fmt.Errorf("invalid WAL header at %d", good)
		}
		b := make([]byte, 16*count+8)
		_, e = io.ReadFull(r, b)
		if e == io.EOF || e == io.ErrUnexpectedEOF {
			break
		}
		if e != nil {
			return e
		}
		end := len(b) - 8
		crc := crc32.Update(crc32.ChecksumIEEE(h[:]), crc32.IEEETable, b[:end])
		if string(b[end+4:]) != "DONE" || le.Uint32(b[end:]) != crc {
			return fmt.Errorf("invalid WAL frame at %d", good)
		}
		payload := bytes.NewReader(b[:end])
		for i := uint32(0); i < count; i++ {
			p, e := readPair(payload)
			if e != nil {
				return e
			}
			db.tree.Put(p)
		}
		good += int64(8 + len(b))
	}
	// Repair the suffix so future appends are not stranded after an incomplete frame.
	stat, e := f.Stat()
	if e != nil {
		return e
	}
	if stat.Size() != good {
		if e := f.Truncate(good); e != nil {
			return e
		}
		if e := f.Sync(); e != nil {
			return e
		}
	}
	_, e = f.Seek(good, io.SeekStart)
	return e
}

// Commit writes a batch of already-computed values; use Update when they
// depend on reads that must be serialized with the write.
func (db *DB) Commit(pairs []Pair) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.ready(); err != nil {
		return err
	}
	return db.commitLocked(pairs)
}

func (db *DB) ready() error {
	if db.wal == nil {
		return os.ErrClosed
	}
	if db.failed {
		return errors.New("WAL write previously failed: close and reopen")
	}
	return nil
}

func (db *DB) commitLocked(pairs []Pair) error {
	b, e := frame(pairs)
	if e != nil {
		return e
	}
	if _, e = db.wal.Write(b); e == nil {
		e = db.wal.Sync()
	}
	if e != nil {
		db.failed = true
		return fmt.Errorf("WAL outcome uncertain; close and reopen: %w", e)
	} // outcome uncertain; never acknowledge or append here
	for _, p := range pairs {
		db.tree.Put(p)
	}
	return nil
}
