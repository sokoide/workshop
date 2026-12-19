package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var le = binary.LittleEndian

// The sorted base and intermediate runs contain fixed-size little-endian pairs.
func readPair(r io.Reader) (Pair, error) {
	var b [16]byte
	_, e := io.ReadFull(r, b[:])
	return Pair{int64(le.Uint64(b[:8])), int64(le.Uint64(b[8:]))}, e
}
func writePair(w io.Writer, p Pair) error {
	var b [16]byte
	le.PutUint64(b[:8], uint64(p.Key))
	le.PutUint64(b[8:], uint64(p.Value))
	_, e := w.Write(b[:])
	return e
}

func output(path string, fill func(io.Writer) error) (err error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	b := bufio.NewWriter(f)
	if e = fill(b); e != nil {
		return e
	}
	return b.Flush()
}

// Merge two consecutive source intervals. On equality emit left first:
// stable order survives every pass and the last value later wins on Put.
func merge(a, b, dst string) error {
	f, e := os.Open(a)
	if e != nil {
		return e
	}
	defer f.Close()
	g, e := os.Open(b)
	if e != nil {
		return e
	}
	defer g.Close()
	l, r := bufio.NewReader(f), bufio.NewReader(g)
	return output(dst, func(w io.Writer) error {
		x, xe := readPair(l)
		y, ye := readPair(r)
		for {
			if xe != nil && xe != io.EOF {
				return xe
			}
			if ye != nil && ye != io.EOF {
				return ye
			}
			if xe == io.EOF && ye == io.EOF {
				return nil
			}
			if ye == io.EOF || (xe == nil && x.Key <= y.Key) {
				if e := writePair(w, x); e != nil {
					return e
				}
				x, xe = readPair(l)
			} else {
				if e := writePair(w, y); e != nil {
					return e
				}
				y, ye = readPair(r)
			}
		}
	})
}

// Build only accepts a new directory. Stage the complete database as a sibling;
// a failed import never exposes an unfinished base. Single builder, no concurrent use.
func Build(dir string, in io.Reader, chunk int) error {
	if chunk < 1 || chunk > 1<<20 {
		return fmt.Errorf("chunk must be 1..1048576")
	}
	if _, e := os.Lstat(dir); !errors.Is(e, os.ErrNotExist) {
		if e != nil {
			return e
		}
		return fmt.Errorf("destination already exists")
	}
	stage, e := os.MkdirTemp(filepath.Dir(dir), ".tinykv-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	name := func(pass, idx int) string { return filepath.Join(stage, fmt.Sprintf("run-%d-%d", pass, idx)) }
	buf := make([]Pair, 0, chunk)
	n := 0
	flush := func() error {
		sort.SliceStable(buf, func(i, j int) bool { return buf[i].Key < buf[j].Key })
		e := output(name(0, n), func(w io.Writer) error {
			for _, p := range buf {
				if e := writePair(w, p); e != nil {
					return e
				}
			}
			return nil
		})
		buf = buf[:0]
		n++
		return e
	}
	scanner := bufio.NewScanner(in)
	for line := 1; scanner.Scan(); line++ {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 {
			return fmt.Errorf("line %d: need two integers", line)
		}
		k, e := strconv.ParseInt(fields[0], 10, 64)
		if e != nil {
			return fmt.Errorf("line %d: %w", line, e)
		}
		v, e := strconv.ParseInt(fields[1], 10, 64)
		if e != nil {
			return fmt.Errorf("line %d: %w", line, e)
		}
		buf = append(buf, Pair{k, v})
		if len(buf) == chunk {
			if e := flush(); e != nil {
				return e
			}
		}
	}
	if e := scanner.Err(); e != nil {
		return e
	}
	if len(buf) > 0 || n == 0 {
		if e := flush(); e != nil {
			return e
		}
	}
	pass := 0
	for n > 1 {
		for i := 0; i < n; i += 2 {
			a := name(pass, i)
			d := name(pass+1, i/2)
			if i+1 == n {
				if e := os.Rename(a, d); e != nil {
					return e
				}
				continue
			}
			b := name(pass, i+1)
			if e := merge(a, b, d); e != nil {
				return e
			}
			if e := os.Remove(a); e != nil {
				return e
			}
			if e := os.Remove(b); e != nil {
				return e
			}
		}
		n = (n + 1) / 2
		pass++
	}
	if e := os.Rename(name(pass, 0), filepath.Join(stage, "base")); e != nil {
		return e
	}
	if e := output(filepath.Join(stage, "wal"), func(io.Writer) error { return nil }); e != nil {
		return e
	}
	return os.Rename(stage, dir)
}
