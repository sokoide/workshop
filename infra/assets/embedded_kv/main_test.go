package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRunBothVerifyAndMeasurePhases(t *testing.T) {
	// An odd key count plus an uneven batch tests both remainder edges.
	path := filepath.Join(t.TempDir(), "lab")
	var output bytes.Buffer
	err := run([]string{"-out", path, "-keys", "33", "-batch", "7", "-rounds", "2",
		"-order", "random", "-value-bytes", "32"}, &output, &output)
	if err != nil {
		t.Fatalf("%v\n%s", err, &output)
	}
	type measurement struct{ ops, live, disk, wal, sst, aux int }
	rows := make(map[string]measurement)
	for _, line := range strings.Split(output.String(), "\n") {
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "engine\t") || line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 10 {
			t.Fatalf("expected ten columns, got %q", line)
		}
		number := func(i int) int {
			n, err := strconv.Atoi(f[i])
			if err != nil || n < 0 {
				t.Fatalf("invalid column %d in %q", i, line)
			}
			return n
		}
		m := measurement{number(2), number(4), number(5), number(6), number(7), number(8)}
		if m.disk != m.wal+m.sst+m.aux {
			t.Fatalf("file sizes do not sum: %q", line)
		}
		rows[f[0]+"/"+f[1]] = m
	}
	for _, name := range []string{"pebble", "bbolt"} {
		if rows[name+"/load"].live != 33*45 || rows[name+"/delete-half"].live != 17*45 {
			t.Fatalf("%s live bytes incorrect\n%s", name, &output)
		}
		if rows[name+"/verify-reopen"].ops != 17 || rows[name+"/probe-miss-before"].ops != 16 ||
			rows[name+"/probe-miss-after"].ops != 16 || rows[name+"/probe-hit-before"].ops != 17 ||
			rows[name+"/probe-hit-after"].ops != 17 {
			t.Fatalf("%s missing probes\n%s", name, &output)
		}
	}
	if rows["pebble/flush-overwrite-2"].sst == 0 {
		t.Fatalf("missing flushed SST data\n%s", &output)
	}
	for _, file := range []string{"bbolt.db", "bbolt-compacted.db"} {
		if _, err := os.Stat(filepath.Join(path, file)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOutNeverOverwritesExistingDirectory(t *testing.T) {
	dir := t.TempDir()
	kept := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(kept, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run([]string{"-out", dir}, &output, &output); err == nil {
		t.Fatal("accepted existing directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "keep.txt" {
		t.Fatalf("changed the existing directory: %v %v", entries, err)
	}
	data, err := os.ReadFile(kept)
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("changed the sentinel: %q %v", data, err)
	}
	link := filepath.Join(t.TempDir(), "reused")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-out", link}, &output, &output); err == nil {
		t.Fatal("accepted an existing symlink")
	}
}

func TestTemporaryOutputIsRemoved(t *testing.T) {
	var output bytes.Buffer
	if err := run([]string{"-keys", "3", "-batch", "2", "-rounds", "1"}, &output, &output); err != nil {
		t.Fatalf("%v\n%s", err, &output)
	}
	first, _, _ := strings.Cut(output.String(), "\n")
	dir, _, ok := strings.Cut(strings.TrimPrefix(first, "# dir="), " host=")
	if !ok || dir == "" {
		t.Fatalf("could not find temporary path in %q", first)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("temporary directory was not removed: %v", err)
	}
}

func TestSummaryShowsActualBatchesAndSurvivors(t *testing.T) {
	var out bytes.Buffer
	err := run([]string{"-summary", "-keys", "8", "-batch", "3", "-rounds", "1"}, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pebble", "bbolt"} {
		for _, want := range []string{"load 8 3 2152", "overwrite-1 8 3 2152", "delete-half 4 2 1076", "verify-reopen 4 0 1076"} {
			if !strings.Contains(strings.Join(strings.Fields(out.String()), " "), name+" "+want+" ") {
				t.Fatalf("missing %s %s\n%s", name, want, &out)
			}
		}
	}
}
