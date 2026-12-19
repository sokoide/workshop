package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func scan(t *Tree, lo, hi int64) (r []Pair) {
	t.Scan(lo, hi, func(p Pair) { r = append(r, p) })
	return
}
func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func base(t *testing.T, src string, chunk int) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "db")
	check(t, Build(d, strings.NewReader(src), chunk))
	return d
}

func TestTree(t *testing.T) {
	tree := new(Tree)
	for _, k := range rand.New(rand.NewSource(42)).Perm(200) {
		tree.Put(Pair{int64(k), int64(-k)})
	}
	if len(tree.root.children) == 0 || len(tree.root.children[0].children) == 0 {
		t.Fatal("expected internal splits")
	}
	// Internal separator must equal the first key below the child to its right.
	var depth int
	var prev *node
	var walk func(*node, int) int64
	walk = func(n *node, d int) int64 {
		if len(n.keys) == 0 || len(n.keys) > maxKeys {
			t.Fatal("bad size")
		}
		for i := 1; i < len(n.keys); i++ {
			if n.keys[i-1] >= n.keys[i] {
				t.Fatal("unordered keys")
			}
		}
		if len(n.children) == 0 {
			if prev != nil && (prev.next != n || d != depth) {
				t.Fatal("bad sibling or depth")
			}
			depth = d
			prev = n
			return n.keys[0]
		}
		if len(n.children) != len(n.keys)+1 {
			t.Fatal("bad fanout")
		}
		first := walk(n.children[0], d+1)
		for i, c := range n.children[1:] {
			if walk(c, d+1) != n.keys[i] {
				t.Fatal("bad separator")
			}
		}
		return first
	}
	walk(tree.root, 0)
	if prev.next != nil {
		t.Fatal("bad last leaf")
	}
	for k := int64(0); k < 200; k++ {
		tree.Put(Pair{k, 3 * k})
		got := scan(tree, k, k)
		if len(got) != 1 || got[0].Value != 3*k {
			t.Fatal(k, got)
		}
	}
	for i, p := range scan(tree, 49, 150) {
		if p.Key != int64(49+i) {
			t.Fatal(i, p)
		}
	}
	if len(scan(tree, 49, 150)) != 102 || len(scan(tree, 500, 600)) != 0 {
		t.Fatal("bad range")
	}
}
func TestBulk(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	var src strings.Builder
	want := map[int64]int64{}
	for i := int64(0); i < 100; i++ {
		k := int64(rng.Intn(7) - 3)
		want[k] = i
		fmt.Fprintln(&src, k, i)
	}
	for _, chunk := range []int{1, 2, 3, 7, 200} {
		d := base(t, src.String(), chunk)
		db, e := Open(d)
		check(t, e)
		got := scan(&db.tree, -99, 99)
		if len(got) != len(want) {
			t.Fatal(got)
		}
		for i, p := range got {
			if p.Key != int64(i-3) || p.Value != want[p.Key] {
				t.Fatal(chunk, p)
			}
		}
		check(t, db.Close())
		files, e := os.ReadDir(d)
		check(t, e)
		if len(files) != 2 {
			t.Fatal(files)
		}
	}
}
func TestCrashBoundaries(t *testing.T) {
	// Keep one acknowledged transaction. Recreate every possible retained prefix
	// of the next two-key transaction; discard unacknowledged bytes only.
	d := base(t, "1 10\n", 2)
	db, e := Open(d)
	check(t, e)
	check(t, db.Commit([]Pair{{2, 20}}))
	check(t, db.Close())
	path := filepath.Join(d, "wal")
	prior, e := os.ReadFile(path)
	check(t, e)
	next, e := frame([]Pair{{1, 90}, {3, 30}})
	check(t, e)
	for cut := 0; cut <= len(next); cut++ {
		check(t, os.WriteFile(path, append(append([]byte{}, prior...), next[:cut]...), 0600))
		db, e := Open(d)
		check(t, e)
		want := []Pair{{1, 10}, {2, 20}}
		if cut == len(next) {
			want = []Pair{{1, 90}, {2, 20}, {3, 30}}
		}
		if got := scan(&db.tree, 0, 9); !reflect.DeepEqual(got, want) {
			t.Fatalf("prefix %d: got %v", cut, got)
		}
		check(t, db.Commit([]Pair{{4, 40}}))
		check(t, db.Close())
		db, e = Open(d)
		check(t, e)
		if got := scan(&db.tree, 0, 9); !reflect.DeepEqual(got, append(want, Pair{4, 40})) {
			t.Fatal(cut, got)
		}
		check(t, db.Close())
	}
}
func TestCorruption(t *testing.T) {
	d := base(t, "", 1)
	b, e := frame([]Pair{{1, 10}})
	check(t, e)
	b[9] ^= 1
	path := filepath.Join(d, "wal")
	check(t, os.WriteFile(path, b, 0600))
	if _, e := Open(d); e == nil {
		t.Fatal("silently accepted corrupt frame")
	}
	s, e := os.Stat(path)
	check(t, e)
	if s.Size() != int64(len(b)) {
		t.Fatal("truncated corruption")
	}
}
func TestFailedBuild(t *testing.T) {
	d := filepath.Join(t.TempDir(), "db")
	if e := Build(d, strings.NewReader("1 2\nwrong\n"), 1); e == nil {
		t.Fatal("invalid source accepted")
	}
	if _, e := os.Stat(d); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}

// Exit without Close or deferred cleanup after sync, before the client can
// receive a success reply. OS file cache remains alive: this is not power loss.
func TestProcessExit(t *testing.T) {
	if d := os.Getenv("TINYKV_CRASH_HELPER"); d != "" && len(os.Args) > 1 && os.Args[len(os.Args)-1] == "tinykv-exit-test-child" {
		db, e := Open(d)
		check(t, e)
		check(t, db.Commit([]Pair{{1, 11}, {2, 22}}))
		os.Exit(23)
	}
	d := base(t, "1 10\n", 2)
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessExit$", "tinykv-exit-test-child")
	cmd.Env = append(os.Environ(), "TINYKV_CRASH_HELPER="+d)
	out, err := cmd.CombinedOutput()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 23 {
		t.Fatalf("helper ended unexpectedly: %v: %s", err, out)
	}
	db, e := Open(d)
	check(t, e)
	defer db.Close()
	if got := scan(&db.tree, 0, 9); !reflect.DeepEqual(got, []Pair{{1, 11}, {2, 22}}) {
		t.Fatal(got)
	}
}

// Keep the drawing in the lesson tied to a real split, not only a passing invariant test.
func TestFirstLeafSplit(t *testing.T) {
	var tree Tree
	for k := int64(1); k <= 4; k++ {
		tree.Put(Pair{k, k * 10})
	}
	root := tree.root
	if len(root.children) != 2 || !reflect.DeepEqual(root.keys, []int64{3}) {
		t.Fatalf("unexpected root: %v", root.keys)
	}
	left, right := root.children[0], root.children[1]
	if left.next != right || right.next != nil ||
		!reflect.DeepEqual(left.keys, []int64{1, 2}) || !reflect.DeepEqual(right.keys, []int64{3, 4}) {
		t.Fatalf("unexpected leaf chain: %v -> %v", left.keys, right.keys)
	}
	rows := scan(&tree, 2, 3)
	if !reflect.DeepEqual(rows, []Pair{{2, 20}, {3, 30}}) {
		t.Fatal(rows)
	}
	t.Logf("separator=%d leaves=%v -> %v scan[2,3]=%v", root.keys[0], left.keys, right.keys, rows)
}
