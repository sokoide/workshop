package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestRetryFaultBoundaries(t *testing.T) {
	for _, tc := range []struct {
		dedup                  bool
		f                      fault
		firstStock, finalStock int
	}{
		{false, beforeCommit, 10, 8}, {true, beforeCommit, 10, 8},
		{false, loseReply, 8, 6}, {true, loseReply, 8, 8},
	} {
		d := image{10, map[string]receipt{}}
		_, err := (server{&d, tc.dedup}).reserve("k", 2, tc.f)
		if !errors.Is(err, timeout) || d.stock != tc.firstStock {
			t.Fatalf("first: %+v %+v %v", tc, d, err)
		}
		if _, ok := d.seen["k"]; ok != (tc.dedup && tc.f == loseReply) {
			t.Fatal("ledger and effect not atomic", tc)
		}
		s := server{&d, tc.dedup} // fresh instance with the persistent image
		got, err := s.reserve("k", 2, none)
		if err != nil || got != tc.finalStock || d.stock != got {
			t.Fatal("replay", tc, d, got, err)
		}
	}
}
func TestReplayReturnsOriginalReceipt(t *testing.T) {
	d := image{10, map[string]receipt{}}
	s := server{&d, true}
	if _, err := s.reserve("a", 2, loseReply); !errors.Is(err, timeout) {
		t.Fatal(err)
	}
	if _, err := s.reserve("b", 1, none); err != nil {
		t.Fatal(err)
	}
	if got, err := s.reserve("a", 2, none); got != 8 || err != nil || d.stock != 7 {
		t.Fatal(d, got, err)
	}
	if _, err := s.reserve("a", 1, none); !errors.Is(err, keyConflict) || d.stock != 7 {
		t.Fatal(d, err)
	}
}
func TestClockCounterexample(t *testing.T) {
	a, b := clock{id: 0}, clock{id: 1}
	x := a.tick()
	b.tick()
	y := b.tick()
	z := b.receive(x)
	reply := b.tick() // separate send event
	ack := a.receive(reply)
	if x.l >= y.l || relation(x.v, y.v) != "concurrent" {
		t.Fatal(x, y)
	}
	if z.l != 3 || z.v != (vector{1, 3}) || relation(y.v, z.v) != "before" || relation(x.v, z.v) != "before" {
		t.Fatal(z)
	}
	if ack.l != 5 || ack.v != (vector{2, 4}) || relation(ack.v, x.v) != "after" || relation(x.v, x.v) != "equal" {
		t.Fatal(ack)
	}
}
func TestPartitionAndRecovery(t *testing.T) {
	c := newCluster()
	a, b, cc := c.nodes[0], c.nodes[1], c.nodes[2]
	if !c.elect(a) || !c.propose(a, "base") {
		t.Fatal("bootstrap")
	}
	c.isolated = "A"
	if c.propose(a, "minority") || a.commit != 1 || a.last() != 2 {
		t.Fatal("minority committed or did not retain proposal")
	}
	if !c.elect(b) || !c.propose(b, "majority") || b.commit != 2 || cc.commit != 2 || !a.leader || a.log[2].value != "minority" {
		t.Fatal("partition did not produce divergent views")
	}
	c.isolated = ""
	if !c.round(b) {
		t.Fatal("no quorum")
	}
	for _, n := range c.nodes {
		if n.commit != 2 || n.term != 2 || n.leader != (n == b) || !slices.Equal(n.log, []entry{{0, "-"}, {1, "base"}, {2, "majority"}}) {
			t.Fatalf("not reconciled: %+v", n)
		}
	}
}
func TestVoteAndLogGuards(t *testing.T) {
	c := newCluster()
	a, b := c.nodes[0], c.nodes[1]
	if !c.elect(a) || !c.propose(a, "x") {
		t.Fatal("bootstrap")
	}
	if b.vote(2, "C", 0, 9) || !b.vote(2, "A", 1, 1) || b.vote(2, "C", 1, 1) {
		t.Fatal("stale log or double vote")
	}
	if b.appendEntries(1, 1, 1, nil, 1) || b.appendEntries(2, 1, 9, nil, 1) {
		t.Fatal("stale term or predecessor mismatch accepted")
	}
	if c.round(a) || a.leader || a.term != 2 {
		t.Fatal("old leader ignored higher term")
	}
}
func TestOnlyCurrentTermAdvancesCommit(t *testing.T) {
	c := newCluster()
	a, b := c.nodes[0], c.nodes[1]
	if !c.elect(a) {
		t.Fatal("bootstrap")
	}
	// A's old-term entry reached B, but A disappeared before announcing a commit.
	a.log = append(a.log, entry{a.term, "previous"})
	if !c.syncPeer(a, b) {
		t.Fatal("sync")
	}
	c.isolated = "A"
	if !c.elect(b) || c.round(b) || b.commit != 0 {
		t.Fatal("old-term entry directly committed")
	}
	if !c.propose(b, "current") || b.commit != 2 || c.nodes[2].commit != 2 {
		t.Fatal("current entry did not commit its prefix")
	}
}

func TestDeliveryOrderChangesCausality(t *testing.T) {
	for _, tc := range []struct {
		early    bool
		local    string
		relation string
	}{
		{false, "B.local L=2 V=[0 2]", "concurrent"},
		{true, "B.local L=4 V=[1 3]", "before"},
	} {
		var out bytes.Buffer
		clocksDemo(&out, tc.early)
		if !strings.Contains(out.String(), tc.local) || !strings.Contains(out.String(), "send vs local: "+tc.relation+"; send vs receive: before") {
			t.Fatalf("early=%v: %s", tc.early, out.String())
		}
	}
}
