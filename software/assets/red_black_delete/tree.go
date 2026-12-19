package main

import "fmt"

type node struct {
	key     int
	red     bool
	p, l, r *node
}

// Tree is an ordered set. Construct it with newTree; do not copy it.
type Tree struct {
	root, nilLeaf *node
	trace         []string
}

func newTree() *Tree {
	n := &node{}
	n.l, n.r, n.p = n, n, n
	return &Tree{root: n, nilLeaf: n}
}

// rotate raises the right child for a left rotation, or the left child for a right rotation.
func (t *Tree) rotate(x *node, left bool) {
	y := x.l
	if left {
		y = x.r
		x.r = y.l
		if y.l != t.nilLeaf {
			y.l.p = x
		}
	} else {
		x.l = y.r
		if y.r != t.nilLeaf {
			y.r.p = x
		}
	}
	y.p = x.p
	if x.p == t.nilLeaf {
		t.root = y
	} else if x == x.p.l {
		x.p.l = y
	} else {
		x.p.r = y
	}
	if left {
		y.l = x
	} else {
		y.r = x
	}
	x.p = y
}

func (t *Tree) insert(k int) bool {
	p, x := t.nilLeaf, t.root
	for x != t.nilLeaf {
		p = x
		if k < x.key {
			x = x.l
		} else if k > x.key {
			x = x.r
		} else {
			return false
		}
	}
	n := &node{key: k, red: true, p: p, l: t.nilLeaf, r: t.nilLeaf}
	if p == t.nilLeaf {
		t.root = n
	} else if k < p.key {
		p.l = n
	} else {
		p.r = n
	}
	for n.p.red {
		g := n.p.p
		left := n.p == g.l
		u := g.l
		if left {
			u = g.r
		}
		if u.red {
			n.p.red = false
			u.red = false
			g.red = true
			n = g
			continue
		}
		if (left && n == n.p.r) || (!left && n == n.p.l) {
			n = n.p
			t.rotate(n, left)
		}
		n.p.red = false
		g.red = true
		t.rotate(g, !left)
	}
	t.root.red = false
	return true
}

func (t *Tree) replace(x, y *node) {
	if x.p == t.nilLeaf {
		t.root = y
	} else if x == x.p.l {
		x.p.l = y
	} else {
		x.p.r = y
	}
	y.p = x.p // Even a NIL replacement needs a parent during fix-up.
}

func (t *Tree) erase(k int) bool {
	t.trace = nil
	z := t.root
	for z != t.nilLeaf && z.key != k {
		if k < z.key {
			z = z.l
		} else {
			z = z.r
		}
	}
	if z == t.nilLeaf {
		return false
	}
	y := z
	if z.l != t.nilLeaf && z.r != t.nilLeaf {
		y = z.r
		for y.l != t.nilLeaf {
			y = y.l
		}
		z.key = y.key // Move the successor key; splice out the successor node.
	}
	x := y.r
	if y.l != t.nilLeaf {
		x = y.l
	}
	t.replace(y, x)
	if !y.red {
		t.fixDelete(x)
	}
	t.nilLeaf.p = t.nilLeaf
	return true
}

// relatives names near/far relative to x, not relative to the root.
func relatives(p *node, left bool) (s, near, far *node) {
	if left {
		s = p.r
		return s, s.l, s.r
	}
	s = p.l
	return s, s.r, s.l
}

func (t *Tree) fixDelete(x *node) {
	for x != t.root && !x.red {
		p := x.p
		left := x == p.l
		side := "R"
		if left {
			side = "L"
		}
		s, near, far := relatives(p, left)
		if s.red {
			t.trace = append(t.trace, side+"1")
			s.red = false
			p.red = true
			t.rotate(p, left)
			s, near, far = relatives(p, left)
		}
		if !near.red && !far.red {
			t.trace = append(t.trace, side+"2")
			s.red = true
			x = p
			continue
		}
		if !far.red {
			t.trace = append(t.trace, side+"3")
			near.red = false
			s.red = true
			t.rotate(s, !left)
			s, _, far = relatives(p, left)
		}
		t.trace = append(t.trace, side+"4")
		s.red = p.red
		p.red = false
		far.red = false
		t.rotate(p, left)
		x = t.root
	}
	x.red = false
}

// validate counts NIL as one black node. Bounds are nodes, so extreme int keys work too.
func (t *Tree) validate() (int, error) {
	n := t.nilLeaf
	if n.red || n.l != n || n.r != n || n.p != n {
		return 0, fmt.Errorf("invalid NIL leaf")
	}
	if t.root.red || t.root.p != n {
		return 0, fmt.Errorf("invalid root")
	}
	seen := map[*node]bool{}
	var walk func(x, p, lo, hi *node) (int, error)
	walk = func(x, p, lo, hi *node) (int, error) {
		if x == n {
			return 1, nil
		}
		if x == nil || seen[x] || x.p != p {
			return 0, fmt.Errorf("broken parent link or cycle")
		}
		seen[x] = true
		if (lo != nil && x.key <= lo.key) || (hi != nil && x.key >= hi.key) {
			return 0, fmt.Errorf("out of order at %d", x.key)
		}
		if x.l == nil || x.r == nil {
			return 0, fmt.Errorf("missing child pointer at %d", x.key)
		}
		if x.red && (x.l.red || x.r.red) {
			return 0, fmt.Errorf("red-red edge at %d", x.key)
		}
		l, e := walk(x.l, x, lo, x)
		if e != nil {
			return 0, e
		}
		r, e := walk(x.r, x, x, hi)
		if e != nil {
			return 0, e
		}
		if l != r {
			return 0, fmt.Errorf("unequal black height at %d (%d vs %d)", x.key, l, r)
		}
		if !x.red {
			l++
		}
		return l, nil
	}
	return walk(t.root, n, nil, nil)
}

func (t *Tree) keys() []int {
	out := []int{}
	var visit func(*node)
	visit = func(x *node) {
		if x != t.nilLeaf {
			visit(x.l)
			out = append(out, x.key)
			visit(x.r)
		}
	}
	visit(t.root)
	return out
}
