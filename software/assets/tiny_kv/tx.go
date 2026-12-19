package main

import (
	"errors"
	"sort"
)

// Tx is valid only in its callback; don't share it with goroutines, nest
// transactions or call methods on the same DB while holding its lock.
type Tx struct {
	tree   *Tree
	writes map[int64]int64 // nil for a read-only View
}

// Update holds one mutex across the entire read/check/write sequence. An
// error (or panic) from fn discards its private write set without writing WAL.
func (db *DB) Update(fn func(*Tx) error) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.ready(); err != nil {
		return err
	}
	tx := &Tx{tree: &db.tree, writes: make(map[int64]int64)}
	defer tx.end()
	if err := fn(tx); err != nil {
		return err
	}
	if len(tx.writes) == 0 {
		return nil
	}
	return db.commitLocked(tx.sortedWrites())
}

// View takes the same mutex: several Get/Scan calls see one committed state.
func (db *DB) View(fn func(*Tx) error) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.ready(); err != nil {
		return err
	}
	tx := &Tx{tree: &db.tree}
	defer tx.end()
	return fn(tx)
}

func (tx *Tx) end() { tx.tree = nil; tx.writes = nil }

func (tx *Tx) Get(key int64) (int64, bool) {
	if tx.tree == nil {
		panic("transaction callback has ended")
	}
	if v, ok := tx.writes[key]; ok {
		return v, true
	}
	var v int64
	var found bool
	tx.tree.Scan(key, key, func(p Pair) { v, found = p.Value, true })
	return v, found
}

func (tx *Tx) Put(key, value int64) error {
	if tx.tree == nil {
		return errors.New("transaction callback has ended")
	}
	if tx.writes == nil {
		return errors.New("read-only transaction")
	}
	tx.writes[key] = value
	return nil
}

func (tx *Tx) sortedWrites() []Pair {
	w := make([]Pair, 0, len(tx.writes))
	for k, v := range tx.writes {
		w = append(w, Pair{k, v})
	}
	sort.Slice(w, func(i, j int) bool { return w[i].Key < w[j].Key })
	return w
}

// Scan visits each key in inclusive [lo,hi] once in ascending order. Merge an
// ordered snapshot of the write set with the B+ tree, not a copy of the DB.
func (tx *Tx) Scan(lo, hi int64, visit func(Pair)) {
	if tx.tree == nil {
		panic("transaction callback has ended")
	}
	if hi < lo {
		return
	}
	if len(tx.writes) == 0 {
		tx.tree.Scan(lo, hi, visit)
		return
	}
	w := tx.sortedWrites()
	i := sort.Search(len(w), func(i int) bool { return w[i].Key >= lo })
	tx.tree.Scan(lo, hi, func(p Pair) {
		for i < len(w) && w[i].Key < p.Key {
			visit(w[i])
			i++
		}
		if i < len(w) && w[i].Key == p.Key {
			p = w[i]
			i++
		}
		visit(p)
	})
	for i < len(w) && w[i].Key <= hi {
		visit(w[i])
		i++
	}
}

// Scan is the first chapter's one-operation convenience API.
func (db *DB) Scan(lo, hi int64, visit func(Pair)) error {
	return db.View(func(tx *Tx) error { tx.Scan(lo, hi, visit); return nil })
}
