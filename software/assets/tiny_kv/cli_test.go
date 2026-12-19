package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// Every command opens and closes the same directory, as on the learner's CLI.
// Check one contract across all four chapters rather than only each layer's Go API.
func TestWorkshopCLI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "db")
	cmd := func(input, want, problem string, op string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		err := run(append([]string{op, dir}, args...), strings.NewReader(input), &out)
		if problem == "" && err != nil || problem != "" && (err == nil || !strings.Contains(err.Error(), problem)) {
			t.Fatalf("%s %v: err=%v, want error containing %q", op, args, err, problem)
		}
		if out.String() != want {
			t.Fatalf("%s %v: got %q, want %q", op, args, out.String(), want)
		}
	}
	cmd("2 50\n1 90\n1 100\n", "", "", "build", "1")
	cmd("", "1 100\n2 50\n", "", "scan", "1", "2")
	cmd("", "", "", "transfer", "1", "1", "2", "30")
	cmd("", "", "account 999 does not exist", "transfer", "2", "1", "999", "10")
	cmd("", "1 70\n2 80\n", "", "scan", "1", "2")
	cmd("", "", "", "transfer", "2", "2", "1", "10")
	cmd("", "1 1 2 30\n2 2 1 10\n", "", "history")

	q := "SELECT id, amount FROM transfers WHERE from_id = 1;"
	cmd("", "plan: TableScan(transfers)\n", "", "sql", "EXPLAIN "+q)
	cmd("", "plan: TableScan(transfers)\nid amount\n1 30\nrows_read=2 index_entries_read=0\n", "", "sql", q)
	cmd("", "CREATE INDEX\n", "", "sql", "CREATE INDEX transfers_from ON transfers(from_id)")
	cmd("", "plan: IndexScan(transfers.from_id)\nid amount\n1 30\nrows_read=1 index_entries_read=1\n", "", "sql", q)
	cmd("", "", "", "transfer", "3", "1", "2", "1")
	cmd("", "plan: IndexScan(transfers.from_id)\nid amount\n1 30\n3 1\nrows_read=2 index_entries_read=2\n", "", "sql", q)
}
