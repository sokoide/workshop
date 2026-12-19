package main

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"sort"
	"strings"
	"testing"
)

func check(t *testing.T, tree *Tree, set map[int]bool) {
	t.Helper()
	if _, err := tree.validate(); err != nil {
		t.Fatal(err)
	}
	want := make([]int, 0, len(set))
	for k := range set {
		want = append(want, k)
	}
	sort.Ints(want)
	if got := tree.keys(); !slices.Equal(got, want) {
		t.Fatalf("keys=%v want=%v", got, want)
	}
}

func TestCases(t *testing.T) {
	for _, f := range []struct {
		name      string
		keys, pre []int
		del       int
		steps     []int
	}{
		{"red-sibling", []int{1, 2, 3, 4, 5, 6}, nil, 1, []int{1, 2}},
		{"two-black-children", []int{2, 1, 3, 0}, []int{0}, 1, []int{2}},
		{"near-red", []int{2, 1, 4, 3}, nil, 1, []int{3, 4}},
		{"far-red", []int{2, 1, 3, 4}, nil, 1, []int{4}},
	} {
		for _, sign := range []int{1, -1} {
			side := "L"
			if sign < 0 {
				side = "R"
			}
			t.Run(f.name+"/"+side, func(t *testing.T) {
				tree := newTree()
				set := map[int]bool{}
				for _, k := range f.keys {
					tree.insert(sign * k)
					set[sign*k] = true
					check(t, tree, set)
				}
				for _, k := range f.pre {
					tree.erase(sign * k)
					delete(set, sign*k)
					check(t, tree, set)
				}
				tree.erase(sign * f.del)
				delete(set, sign*f.del)
				check(t, tree, set)
				want := []string{}
				for _, i := range f.steps {
					want = append(want, fmt.Sprintf("%s%d", side, i))
				}
				if !slices.Equal(tree.trace, want) {
					t.Fatalf("trace=%v want=%v", tree.trace, want)
				}
			})
		}
	}
}

func TestEdges(t *testing.T) {
	tree := newTree()
	set := map[int]bool{}
	check(t, tree, set)
	if tree.erase(1) {
		t.Fatal("erased missing key")
	}
	for _, k := range []int{0, math.MinInt, math.MaxInt, 10, 11, -5, 12} {
		if !tree.insert(k) || tree.insert(k) {
			t.Fatalf("insert/duplicate %d", k)
		}
		set[k] = true
		check(t, tree, set)
	}
	for _, k := range []int{0, 11, math.MinInt, 12, 10, math.MaxInt, -5} {
		if !tree.erase(k) || tree.erase(k) {
			t.Fatalf("erase/missing %d", k)
		}
		delete(set, k)
		check(t, tree, set)
	}
}

func TestRandomAgainstSet(t *testing.T) {
	for seed := int64(0); seed < 16; seed++ {
		r := rand.New(rand.NewSource(seed))
		tree := newTree()
		set := map[int]bool{}
		for i := 0; i < 512; i++ {
			k := r.Intn(81) - 40
			had := set[k]
			if r.Intn(2) == 0 {
				if tree.insert(k) == had {
					t.Fatalf("seed=%d step=%d insert %d", seed, i, k)
				}
				set[k] = true
			} else {
				if tree.erase(k) != had {
					t.Fatalf("seed=%d step=%d erase %d", seed, i, k)
				}
				delete(set, k)
			}
			check(t, tree, set)
		}
	}
}

func TestDetectColorLoss(t *testing.T) {
	tree := newTree()
	for _, k := range []int{2, 1, 4, 3} {
		tree.insert(k)
	}
	tree.erase(1)
	// The far child (4) should be black after L4. Recreate the missing recolor.
	tree.root.r.red = true
	_, err := tree.validate()
	if err == nil || !strings.Contains(err.Error(), "unequal black height") {
		t.Fatalf("unexpected diagnosis: %v", err)
	}
	t.Log(err)
}

// Two-child deletion moves the successor's key without moving its color.
func TestSuccessorColor(t *testing.T) {
	for _, tc := range []struct {
		keys []int
		want []string
	}{
		{[]int{2, 1, 3}, nil},               // Black target 2; its successor 3 is a red leaf.
		{[]int{2, 1, 3, 0}, []string{"R4"}}, // Black target 2; its successor 3 is black.
	} {
		tree := newTree()
		set := make(map[int]bool)
		for _, k := range tc.keys {
			tree.insert(k)
			set[k] = true
		}
		tree.erase(2)
		delete(set, 2)
		check(t, tree, set)
		if !slices.Equal(tree.trace, tc.want) {
			t.Fatalf("insert %v, erase 2: trace %v, want %v", tc.keys, tree.trace, tc.want)
		}
		t.Logf("insert %v, erase 2: cases %v", tc.keys, tree.trace)
	}
}
