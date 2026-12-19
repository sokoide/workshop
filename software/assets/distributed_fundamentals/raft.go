package main

import (
	"fmt"
	"io"
)

const quorum = 2 // fixed membership A, B, C
type entry struct {
	term  int
	value string
}
type node struct {
	id, votedFor string
	term, commit int
	leader       bool
	log          []entry // sentinel at index 0
}

func (n *node) last() int { return len(n.log) - 1 }
func (n *node) observe(term int) {
	if term > n.term {
		n.term = term
		n.votedFor = ""
		n.leader = false
	}
}
func (n *node) vote(term int, id string, lastTerm, lastIndex int) bool {
	n.observe(term)
	ownTerm := n.log[n.last()].term
	if term < n.term || (n.votedFor != "" && n.votedFor != id) || lastTerm < ownTerm || (lastTerm == ownTerm && lastIndex < n.last()) {
		return false
	}
	n.votedFor = id
	return true
}

// Receive AppendEntries. Only delete a suffix once an incoming entry conflicts.
func (n *node) appendEntries(term, prev, prevTerm int, entries []entry, leaderCommit int) bool {
	n.observe(term)
	if term < n.term {
		return false
	}
	n.leader = false
	if prev > n.last() || n.log[prev].term != prevTerm {
		return false
	}
	for i, e := range entries {
		at := prev + 1 + i
		if at <= n.last() && n.log[at].term == e.term {
			continue
		}
		if at <= n.commit {
			panic("protocol invariant: overwriting committed entry")
		}
		n.log = append(n.log[:at], entries[i:]...)
		break
	}
	n.commit = max(n.commit, min(leaderCommit, prev+len(entries)))
	return true
}

type cluster struct {
	nodes    [3]*node
	isolated string
}

func newCluster() *cluster {
	c := new(cluster)
	for i, id := range []string{"A", "B", "C"} {
		c.nodes[i] = &node{id: id, log: []entry{{0, "-"}}}
	}
	return c
}
func (c *cluster) connected(a, b *node) bool {
	return a == b || (a.id != c.isolated && b.id != c.isolated)
}

// The caller supplies the election timeout. Vote replies, not the fixture,
// determine whether a candidate becomes leader.
func (c *cluster) elect(n *node) bool {
	n.observe(n.term + 1)
	n.votedFor = n.id
	count := 1
	for _, p := range c.nodes {
		if p == n || !c.connected(n, p) {
			continue
		}
		ok := p.vote(n.term, n.id, n.log[n.last()].term, n.last())
		if p.term > n.term {
			n.observe(p.term)
			return false
		}
		if ok {
			count++
		}
	}
	n.leader = count >= quorum
	return n.leader
}

// Synchronous exchange. Starting optimistic each time for clarity (real Raft
// retains a per-peer nextIndex); on mismatch retry from an earlier prefix.
func (c *cluster) syncPeer(n, p *node) bool {
	if !n.leader || !c.connected(n, p) {
		return false
	}
	for prev := n.last(); prev >= 0; prev-- {
		ok := p.appendEntries(n.term, prev, n.log[prev].term, n.log[prev+1:], n.commit)
		if p.term > n.term {
			n.observe(p.term)
			return false
		}
		if ok {
			return true
		}
	}
	return false
}

func (c *cluster) round(n *node) bool {
	if !n.leader {
		return false
	}
	acks := 1
	for _, p := range c.nodes {
		if p != n && c.syncPeer(n, p) {
			acks++
		}
	}
	if !n.leader || acks < quorum || n.log[n.last()].term != n.term {
		return false
	}
	n.commit = n.last()
	// Deliver heartbeats so connected followers learn the new commitIndex.
	for _, p := range c.nodes {
		if p != n {
			c.syncPeer(n, p)
		}
	}
	return true
}
func (c *cluster) propose(n *node, value string) bool {
	if !n.leader {
		return false
	}
	n.log = append(n.log, entry{n.term, value})
	return c.round(n)
}
func raftDemo(w io.Writer) {
	c := newCluster()
	a, b := c.nodes[0], c.nodes[1]
	c.elect(a)
	c.propose(a, "base")
	fmt.Fprintf(w, "healthy: leader=A term=%d commit=%d\n", a.term, a.commit)
	c.isolated = "A"
	ok := c.propose(a, "minority")
	fmt.Fprintf(w, "split A | BC: A.local=%s A.commit=%d acknowledged=%t\n", a.log[a.last()].value, a.commit, ok)
	c.elect(b)
	ok = c.propose(b, "majority")
	fmt.Fprintf(w, "split A | BC: leader=B term=%d B.commit=%d acknowledged=%t\n", b.term, b.commit, ok)
	c.isolated = ""
	c.round(b)
	for _, n := range c.nodes {
		fmt.Fprintf(w, "heal: %s term=%d leader=%t commit=%d log=%s,%s\n", n.id, n.term, n.leader, n.commit, n.log[1].value, n.log[2].value)
	}
}
