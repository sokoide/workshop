package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/cockroachdb/pebble"
	"github.com/cockroachdb/pebble/bloom"
	bolt "go.etcd.io/bbolt"
)

type record struct {
	key, value []byte // A nil value means delete; values otherwise are nonempty.
}

type reader interface {
	visit(key []byte, check func([]byte) error) error
	scan(start []byte, limit int, check func(key, value []byte) error) (int, error)
}

type engine interface {
	write([]record) error
	read(func(reader) error) error
	flush() error
	compact(start, end []byte) (engine, error)
	layout() (diskUsage, error)
	close() error
}

type diskUsage struct {
	total, wal, sst, aux int64
	l0                   int64 // -1 means not applicable.
}

type pebbleEngine struct {
	db  *pebble.DB
	dir string
}

func openPebble(dir string, auto bool) (*pebbleEngine, error) {
	// With background compaction off, do not stall the small teaching
	// workload waiting for a compaction. Automatic mode uses the default.
	stopWrites := 0
	if !auto {
		stopWrites = 1 << 20
	}
	db, err := pebble.Open(dir, &pebble.Options{
		DisableAutomaticCompactions: !auto,
		L0StopWritesThreshold:       stopWrites,
		Levels: []pebble.LevelOptions{{
			Compression:  pebble.NoCompression,
			FilterPolicy: bloom.FilterPolicy(10),
			FilterType:   pebble.TableFilter,
		}},
		// Avoid engine-dependent informational output on reopening WALs.
		Logger: quietLogger{},
	})
	if err != nil {
		return nil, err
	}
	return &pebbleEngine{db, dir}, nil
}

// Pebble invokes Fatalf only for unrecoverable conditions.
type quietLogger struct{}

func (quietLogger) Infof(string, ...interface{}) {}
func (quietLogger) Fatalf(format string, args ...interface{}) {
	pebble.DefaultLogger.Fatalf(format, args...)
}

func (p *pebbleEngine) write(records []record) (err error) {
	batch := p.db.NewBatch()
	defer func() { err = errors.Join(err, batch.Close()) }()
	for _, r := range records {
		if r.value == nil {
			err = batch.Delete(r.key, nil)
		} else {
			err = batch.Set(r.key, r.value, nil)
		}
		if err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (p *pebbleEngine) read(f func(reader) error) (err error) {
	snapshot := p.db.NewSnapshot()
	defer func() { err = errors.Join(err, snapshot.Close()) }()
	return f(pebbleReader{snapshot})
}

type pebbleReader struct{ snapshot *pebble.Snapshot }

func (r pebbleReader) visit(key []byte, check func([]byte) error) (err error) {
	value, closer, err := r.snapshot.Get(key)
	if errors.Is(err, pebble.ErrNotFound) {
		return check(nil)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closer.Close()) }()
	return check(value)
}

func (r pebbleReader) scan(start []byte, limit int, check func(key, value []byte) error) (n int, err error) {
	iter, err := r.snapshot.NewIter(nil)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, iter.Close()) }()
	for ok := iter.SeekGE(start); ok && n < limit; ok = iter.Next() {
		if err := check(iter.Key(), iter.Value()); err != nil {
			return n, err
		}
		n++
	}
	return n, iter.Error()
}

func (p *pebbleEngine) flush() error { return p.db.Flush() }
func (p *pebbleEngine) compact(start, end []byte) (engine, error) {
	return p, p.db.Compact(start, end, false)
}
func (p *pebbleEngine) close() error { return p.db.Close() }

func (p *pebbleEngine) layout() (d diskUsage, err error) {
	d.l0 = p.db.Metrics().Levels[0].NumFiles
	err = filepath.WalkDir(p.dir, func(path string, entry os.DirEntry, err error) error {
		// Automatic compaction may retire a file between listing it and Stat.
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		size := info.Size()
		d.total += size
		switch filepath.Ext(path) {
		case ".log":
			d.wal += size
		case ".sst":
			d.sst += size
		default:
			d.aux += size
		}
		return nil
	})
	return d, err
}

var bucketName = []byte("items")

type bboltEngine struct {
	db   *bolt.DB
	path string
}

func openBbolt(path string, create bool) (*bboltEngine, error) {
	db, err := bolt.Open(path, 0600, &bolt.Options{ReadOnly: !create})
	if err != nil {
		return nil, err
	}
	b := &bboltEngine{db, path}
	if create {
		if err := db.Update(func(tx *bolt.Tx) error {
			_, err := tx.CreateBucketIfNotExists(bucketName)
			return err
		}); err != nil {
			return nil, errors.Join(err, b.close())
		}
	}
	return b, nil
}

func (b *bboltEngine) write(records []record) error {
	return b.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket(bucketName)
		for _, r := range records {
			var err error
			if r.value == nil {
				err = bucket.Delete(r.key)
			} else {
				err = bucket.Put(r.key, r.value)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (b *bboltEngine) read(f func(reader) error) error {
	return b.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket(bucketName)
		if bucket == nil {
			return errors.New("missing workshop bucket")
		}
		return f(boltReader{bucket})
	})
}

type boltReader struct{ bucket *bolt.Bucket }

func (r boltReader) visit(key []byte, check func([]byte) error) error {
	return check(r.bucket.Get(key))
}

func (r boltReader) scan(start []byte, limit int, check func(key, value []byte) error) (int, error) {
	cursor := r.bucket.Cursor()
	n := 0
	for key, value := cursor.Seek(start); key != nil && n < limit; key, value = cursor.Next() {
		if err := check(key, value); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (b *bboltEngine) flush() error { return nil }
func (b *bboltEngine) compact(_, _ []byte) (engine, error) {
	path := filepath.Join(filepath.Dir(b.path), "bbolt-compacted.db")
	dst, err := bolt.Open(path, 0600, nil)
	if err != nil {
		return nil, err
	}
	if err := bolt.Compact(dst, b.db, 4<<20); err != nil {
		return nil, errors.Join(err, dst.Close())
	}
	return &bboltEngine{dst, path}, nil
}
func (b *bboltEngine) close() error { return b.db.Close() }

func (b *bboltEngine) layout() (diskUsage, error) {
	info, err := os.Stat(b.path)
	if err != nil {
		return diskUsage{}, err
	}
	return diskUsage{total: info.Size(), aux: info.Size(), l0: -1}, nil
}
