package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"
)

type config struct {
	engine, order, out        string
	keys, rounds, batch, size int
	seed                      int64
	auto, summary             bool
}

func parse(args []string, diagnostics io.Writer) (config, error) {
	var c config
	f := flag.NewFlagSet("embedded-kv", flag.ContinueOnError)
	f.SetOutput(diagnostics)
	f.StringVar(&c.engine, "engine", "both", "both, pebble, or bbolt")
	f.StringVar(&c.order, "order", "sorted", "sorted or random initial inserts (overwrites are always shuffled)")
	f.StringVar(&c.out, "out", "", "new output directory to retain; if empty, use and remove a temporary directory")
	f.IntVar(&c.keys, "keys", 12000, "number of distinct keys")
	f.IntVar(&c.rounds, "rounds", 3, "number of overwrite passes")
	f.IntVar(&c.batch, "batch", 128, "writes per sync commit")
	f.IntVar(&c.size, "value-bytes", 256, "size of every value, excluding the key")
	f.Int64Var(&c.seed, "seed", 42, "seed for values and operation order")
	f.BoolVar(&c.summary, "summary", false, "show only write, maintenance and verification phases")
	f.BoolVar(&c.auto, "auto-compact", false, "enable Pebble background compaction (off for controlled runs)")
	if err := f.Parse(args); err != nil {
		return c, err
	}
	if f.NArg() != 0 ||
		(c.engine != "both" && c.engine != "pebble" && c.engine != "bbolt") ||
		(c.order != "sorted" && c.order != "random") {
		return c, errors.New("unexpected argument, engine, or insertion order; use -h")
	}
	if c.keys < 2 || c.keys > 100000 || c.rounds < 1 || c.rounds > 10 ||
		c.batch < 1 || c.batch > 4096 || c.size < 16 || c.size > 4096 ||
		int64(c.keys)*int64(c.size) > 64<<20 {
		return c, errors.New("use keys 2..100000, rounds 1..10, batch 1..4096, values 16..4096 bytes, at most 64 MiB of live values")
	}
	return c, nil
}

// os.Mkdir, not Stat followed by MkdirAll, prevents a race from reopening
// a pre-existing database or following a final-component symlink.
func newOutput(path string) (string, error) {
	if path == "" {
		return os.MkdirTemp("", "workshop-embedded-kv-")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(abs, 0700); err != nil {
		return "", fmt.Errorf("output must not exist and its parent must exist: %w", err)
	}
	return abs, nil
}

func keyAt(i int) []byte {
	return []byte(fmt.Sprintf("item/%08d", i))
}

func permutation(n int, seed int64) []int {
	return rand.New(rand.NewSource(seed)).Perm(n)
}

func records(c config, keys [][]byte, generation int) []record {
	// Buffer preparation is outside the timed phase. The payload is
	// pseudo-random (incompressible-ish), deterministic, and not secret.
	rng := rand.New(rand.NewSource(c.seed ^ int64(generation)*104729))
	buf := make([]byte, len(keys)*c.size)
	_, _ = rng.Read(buf) // math/rand.Rand.Read always fills the buffer.
	out := make([]record, len(keys))
	for i, key := range keys {
		out[i] = record{key, buf[i*c.size : (i+1)*c.size : (i+1)*c.size]}
	}
	return out
}

func points(db engine, data []record, order []int) error {
	return db.read(func(r reader) error {
		for _, i := range order {
			entry := data[i]
			if err := r.visit(entry.key, func(value []byte) error {
				if !bytes.Equal(value, entry.value) {
					return fmt.Errorf("wrong value for %s (got %d bytes; want %d)", entry.key, len(value), len(entry.value))
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

const rangeWidth = 16

func ranges(db engine, data []record, starts []int) error {
	return db.read(func(r reader) error {
		for _, start := range starts {
			pos := start
			n, err := r.scan(data[start].key, rangeWidth, func(key, value []byte) error {
				if pos >= len(data) || !bytes.Equal(key, data[pos].key) || !bytes.Equal(value, data[pos].value) {
					return fmt.Errorf("unexpected range row %d: %s", pos, key)
				}
				pos++
				return nil
			})
			if err != nil {
				return err
			}
			if n != min(rangeWidth, len(data)-start) {
				return fmt.Errorf("short range starting at %d", start)
			}
		}
		return nil
	})
}

func verifySurvivors(db engine, data []record) error {
	return db.read(func(r reader) error {
		i := 0
		n, err := r.scan(data[0].key[:0], len(data), func(key, value []byte) error {
			if i >= len(data) || !bytes.Equal(key, data[i].key) || !bytes.Equal(value, data[i].value) {
				return fmt.Errorf("wrong live row at offset %d: %s", i, key)
			}
			i += 2
			return nil
		})
		if err != nil {
			return err
		}
		if n != (len(data)+1)/2 {
			return fmt.Errorf("live row count %d, want %d", n, (len(data)+1)/2)
		}
		return nil
	})
}

func runEngine(c config, name, dir string, out io.Writer) (err error) {
	var db engine
	var reopenPath string
	if name == "pebble" {
		reopenPath = filepath.Join(dir, "pebble")
		db, err = openPebble(reopenPath, c.auto)
	} else {
		reopenPath = filepath.Join(dir, "bbolt.db")
		db, err = openBbolt(reopenPath, true)
	}
	if err != nil {
		return err
	}
	defer func() {
		if db != nil {
			err = errors.Join(err, db.close())
		}
	}()
	keys := make([][]byte, c.keys)
	sequential := make([]int, c.keys)
	misses := make([]record, c.keys)
	for i := range keys {
		sequential[i] = i
		keys[i] = keyAt(i)
		misses[i].key = keyAt(i + c.keys)
	}
	shuffled := permutation(c.keys, c.seed^9138)
	loadOrder := sequential
	if c.order == "random" {
		loadOrder = shuffled
	}
	liveBytes := int64(c.keys) * int64(c.size+len(keys[0]))

	commits := 0
	phase := func(label string, ops int, fn func() error) error {
		commits = 0
		start := time.Now()
		if err := fn(); err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		dur := time.Since(start)
		if c.summary && commits == 0 && label != "compact" && label != "verify-reopen" {
			return nil
		}
		layout, err := db.layout()
		if err != nil {
			return err
		}
		if c.summary {
			_, err = fmt.Fprintf(out, "%-7s %-14s %6d %7d %10d %10d %9.3f\n",
				name, label, ops, commits, liveBytes, layout.total, dur.Seconds()*1000)
			return err
		}
		l0 := "-"
		if layout.l0 >= 0 {
			l0 = strconv.FormatInt(layout.l0, 10)
		}
		_, err = fmt.Fprintf(out, "%s\t%s\t%d\t%.3f\t%d\t%d\t%d\t%d\t%d\t%s\n",
			name, label, ops, float64(dur)/float64(time.Millisecond),
			liveBytes, layout.total, layout.wal, layout.sst, layout.aux, l0)
		return err
	}

	// Each successful write commits one chunk, including a short last chunk.
	writeBatches := func(data []record, order []int) error {
		batch := make([]record, c.batch)
		for chunk := range slices.Chunk(order, c.batch) {
			for i, index := range chunk {
				batch[i] = data[index]
			}
			if err := db.write(batch[:len(chunk)]); err != nil {
				return err
			}
			commits++
		}
		return nil
	}

	data := records(c, keys, 0)
	if err := phase("load", c.keys, func() error {
		return writeBatches(data, loadOrder)
	}); err != nil {
		return err
	}
	if name == "pebble" {
		if err := phase("flush-load", 0, db.flush); err != nil {
			return err
		}
	}
	for round := 1; round <= c.rounds; round++ {
		data = records(c, keys, round)
		order := permutation(c.keys, c.seed^int64(round)*53609)
		if err := phase(fmt.Sprintf("overwrite-%d", round), c.keys, func() error {
			return writeBatches(data, order)
		}); err != nil {
			return err
		}
		if name == "pebble" {
			if err := phase(fmt.Sprintf("flush-overwrite-%d", round), 0, db.flush); err != nil {
				return err
			}
		}
	}
	if err := phase("point-hit", c.keys, func() error { return points(db, data, shuffled) }); err != nil {
		return err
	}
	if err := phase("point-miss", c.keys, func() error { return points(db, misses, shuffled) }); err != nil {
		return err
	}
	starts := shuffled[:min(256, len(shuffled))]
	if err := phase("short-range", len(starts), func() error { return ranges(db, data, starts) }); err != nil {
		return err
	}
	dels := make([]record, c.keys/2)
	for i := range dels {
		dels[i].key = data[2*i+1].key
	}
	liveBytes = int64((c.keys+1)/2) * int64(c.size+len(keys[0]))
	deleteOrder := permutation(len(dels), c.seed^222)
	if err := phase("delete-half", len(dels), func() error {
		return writeBatches(dels, deleteOrder)
	}); err != nil {
		return err
	}
	if name == "pebble" {
		if err := phase("flush-delete", 0, db.flush); err != nil {
			return err
		}
	}
	var surviving, removed []int
	for _, i := range shuffled {
		if i%2 == 0 {
			surviving = append(surviving, i)
		} else {
			removed = append(removed, i/2)
		}
	}
	probe := func(suffix string) error {
		if err := phase("probe-hit-"+suffix, len(surviving), func() error {
			return points(db, data, surviving)
		}); err != nil {
			return err
		}
		return phase("probe-miss-"+suffix, len(removed), func() error {
			return points(db, dels, removed)
		})
	}
	if err := probe("before"); err != nil {
		return err
	}
	if err := phase("compact", 0, func() error {
		next, err := db.compact(keys[0], keyAt(c.keys))
		if err != nil {
			return err
		}
		if next != db {
			old := db
			db = next
			reopenPath = filepath.Join(dir, "bbolt-compacted.db")
			return old.close()
		}
		return nil
	}); err != nil {
		return err
	}
	if name == "bbolt" {
		info, err := os.Stat(filepath.Join(dir, "bbolt.db"))
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "# bbolt compact/probe-after/verify-reopen measure bbolt-compacted.db; retained bbolt.db bytes=%d\n", info.Size())
	}
	if err := probe("after"); err != nil {
		return err
	}
	closeErr := db.close()
	db = nil
	if closeErr != nil {
		return closeErr
	}
	return phase("verify-reopen", (c.keys+1)/2, func() error {
		var openErr error
		if name == "pebble" {
			var p *pebbleEngine
			p, openErr = openPebble(reopenPath, c.auto)
			if openErr == nil {
				db = p
			}
		} else {
			var b *bboltEngine
			b, openErr = openBbolt(reopenPath, false)
			if openErr == nil {
				db = b
			}
		}
		if openErr != nil {
			return openErr
		}
		return verifySurvivors(db, data)
	})
}

func run(args []string, out, diagnostics io.Writer) (err error) {
	c, err := parse(args, diagnostics)
	if err != nil {
		return err
	}
	dir, err := newOutput(c.out)
	if err != nil {
		return err
	}
	if c.out == "" {
		defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	}
	fmt.Fprintf(out, "# dir=%s host=%s/%s go=%s keys=%d rounds=%d batch=%d value_bytes=%d order=%s seed=%d auto_compact=%t\n",
		dir, runtime.GOOS, runtime.GOARCH, runtime.Version(), c.keys, c.rounds, c.batch, c.size, c.order, c.seed, c.auto)
	if c.summary {
		fmt.Fprintln(out, "engine  phase             ops commits live_bytes disk_bytes        ms")
	} else {
		fmt.Fprintln(out, "engine\tphase\tops\tms\tlive_bytes\tdisk_bytes\twal_bytes\tsst_bytes\taux_bytes\tl0_files")
	}
	for _, name := range []string{"pebble", "bbolt"} {
		if c.engine != "both" && c.engine != name {
			continue
		}
		if err := runEngine(c, name, dir, out); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
