package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
)

type fault int

const (
	none fault = iota
	beforeCommit
	loseReply
)

var timeout = errors.New("timeout")
var keyConflict = errors.New("key reused with different quantity")

type receipt struct{ quantity, remaining int }
type image struct {
	stock int
	seen  map[string]receipt
}

// Only this image survives a modeled restart. Replacing it models an atomic
// transaction, not filesystem persistence. The server owns no cached replies.
type server struct {
	disk  *image
	dedup bool
}

func (s server) reserve(key string, quantity int, f fault) (int, error) {
	d := s.disk
	if s.dedup {
		if old, ok := d.seen[key]; ok {
			if old.quantity != quantity {
				return 0, keyConflict
			}
			return old.remaining, nil
		}
	}
	if quantity <= 0 || d.stock < quantity {
		return 0, errors.New("invalid quantity or insufficient stock")
	}
	next := image{d.stock - quantity, maps.Clone(d.seen)}
	if s.dedup {
		next.seen[key] = receipt{quantity, next.stock}
	}
	if f == beforeCommit {
		return 0, timeout
	}
	*d = next
	if f == loseReply {
		return 0, timeout
	}
	return next.stock, nil
}

func retryDemo(w io.Writer, f fault) {
	for _, dedup := range []bool{false, true} {
		d := image{10, make(map[string]receipt)}
		_, first := (server{&d, dedup}).reserve("request-7", 2, f)
		atTimeout := d.stock
		result, err := (server{&d, dedup}).reserve("request-7", 2, none)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(w, "dedup=%t first=%v stock_at_timeout=%d retry_result=%d final_stock=%d\n", dedup, first, atTimeout, result, d.stock)
	}
}
