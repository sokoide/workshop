package main

import (
	"fmt"
	"io"
)

// Fixed process identities: component 0 is A; component 1 is B.
type vector [2]int
type stamp struct {
	l int
	v vector
}
type clock struct {
	id int
	stamp
}

func (c *clock) tick() stamp {
	c.l++
	c.v[c.id]++
	return c.stamp // array value: snapshots do not alias future events
}
func (c *clock) receive(msg stamp) stamp {
	c.l = max(c.l, msg.l)
	for i := range c.v {
		c.v[i] = max(c.v[i], msg.v[i])
	}
	return c.tick()
}

func before(a, b vector) bool {
	for i := range a {
		if a[i] > b[i] {
			return false
		}
	}
	return a != b
}
func relation(a, b vector) string {
	switch {
	case a == b:
		return "equal"
	case before(a, b):
		return "before"
	case before(b, a):
		return "after"
	default:
		return "concurrent"
	}
}
func clocksDemo(w io.Writer, early bool) {
	a, b := clock{id: 0}, clock{id: 1}
	x := a.tick() // A.send
	var y, z stamp
	if early {
		z = b.receive(x)
	}
	b.tick()
	y = b.tick() // B's second local event, not counting the receive
	if !early {
		z = b.receive(x)
	}
	fmt.Fprintf(w, "A.send L=%d V=%v; ", x.l, x.v)
	if early {
		fmt.Fprintf(w, "B.receive L=%d V=%v; B.local L=%d V=%v\n", z.l, z.v, y.l, y.v)
	} else {
		fmt.Fprintf(w, "B.local L=%d V=%v; B.receive L=%d V=%v\n", y.l, y.v, z.l, z.v)
	}
	fmt.Fprintf(w, "send vs local: %s; send vs receive: %s\n", relation(x.v, y.v), relation(x.v, z.v))
}
