package main

import "sort"

const maxKeys = 3 // deliberately small so splits are visible

type Pair struct{ Key, Value int64 }

type node struct {
	keys     []int64
	values   []int64 // leaves only; internal keys are separators
	children []*node
	next     *node
}
type Tree struct{ root *node }

func insertAt[T any](s []T, i int, v T) []T {
	s = append(s, v)
	copy(s[i+1:], s[i:])
	s[i] = v
	return s
}

func (t *Tree) Put(p Pair) {
	if t.root == nil {
		t.root = &node{}
	}
	if sep, right := t.root.put(p); right != nil {
		t.root = &node{keys: []int64{sep}, children: []*node{t.root, right}}
	}
}

// A split returns the lowest key of the new right subtree to the parent.
func (n *node) put(p Pair) (int64, *node) {
	if len(n.children) == 0 {
		i := sort.Search(len(n.keys), func(i int) bool { return n.keys[i] >= p.Key })
		if i < len(n.keys) && n.keys[i] == p.Key {
			n.values[i] = p.Value
			return 0, nil
		}
		n.keys = insertAt(n.keys, i, p.Key)
		n.values = insertAt(n.values, i, p.Value)
		if len(n.keys) <= maxKeys {
			return 0, nil
		}
		m := len(n.keys) / 2
		r := &node{keys: n.keys[m:], values: n.values[m:], next: n.next}
		n.keys = n.keys[:m:m]
		n.values = n.values[:m:m]
		n.next = r
		return r.keys[0], r
	}
	i := n.branch(p.Key)
	sep, r := n.children[i].put(p)
	if r == nil {
		return 0, nil
	}
	n.keys = insertAt(n.keys, i, sep)
	n.children = insertAt(n.children, i+1, r)
	if len(n.keys) <= maxKeys {
		return 0, nil
	}
	m := len(n.keys) / 2
	up := n.keys[m]
	r = &node{keys: n.keys[m+1:], children: n.children[m+1:]}
	n.keys = n.keys[:m:m]
	n.children = n.children[: m+1 : m+1]
	return up, r
}

func (n *node) branch(k int64) int {
	return sort.Search(len(n.keys), func(i int) bool { return n.keys[i] > k })
}

// Scan follows linked leaves after a single descent; both bounds are inclusive.
func (t *Tree) Scan(lo, hi int64, visit func(Pair)) {
	n := t.root
	for n != nil && len(n.children) > 0 {
		n = n.children[n.branch(lo)]
	}
	for ; n != nil; n = n.next {
		for i, k := range n.keys {
			if k > hi {
				return
			}
			if k >= lo {
				visit(Pair{k, n.values[i]})
			}
		}
	}
}
