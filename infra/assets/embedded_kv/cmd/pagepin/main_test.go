package main

import (
	"path/filepath"
	"testing"
)

func TestSnapshotPinsPagesUntilNextWrite(t *testing.T) {
	r, err := observe(filepath.Join(t.TempDir(), "pagepin.db"))
	if err != nil {
		t.Fatal(err)
	}
	// The exact counts are implementation- and page-size-dependent.
	if r.held.pending <= r.released.pending {
		t.Errorf("expected fewer pending pages after the snapshot closes: held=%+v released=%+v", r.held, r.released)
	}
}
