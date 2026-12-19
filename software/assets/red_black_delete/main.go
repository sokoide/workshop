package main

import (
	"fmt"
	"os"
)

func main() {
	t := newTree()
	for _, k := range []int{2, 1, 4, 3} {
		t.insert(k)
	}
	fmt.Printf("before: %v\n", t.keys())
	t.erase(1)
	fmt.Printf("erase 1: %v; keys: %v\n", t.trace, t.keys())
	h, err := t.validate()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("valid: black height %d (including NIL)\n", h)
}
