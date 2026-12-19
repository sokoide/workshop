# Introduction to Succinct Data Structures (Go Perspective)

> **⏱️ Estimated Time**: Approx. 90 minutes
> **🎯 Level**: Advanced
> **💻 Environment**: Go 1.22+, any OS

Succinct data structures are not just about data compression; they allow you to **search and operate on data directly in its compressed state (without deserialization)**. They represent data in a size close to its theoretical minimum (information-theoretic lower bound) while supporting operations like `rank/select/access` at high speed.

In this guide, we will first look at a standard `Trie`, then follow the flow of "converting a tree into a bit string" using `LOUDS`. The essence of Succinct is **replacing a forest of pointers with contiguous arrays and bit strings**.

---

## Goal

By the end of this guide, you can:

- Explain what makes a data structure succinct: representing data in `n + o(n)` bits and operating on it without decompression
- Trace the compression path from a pointer-based Trie through Radix Tree and Double Array to LOUDS bit strings
- Run the included Go examples (pointer Trie, Double Array Trie, minimal `rank`) and read their output
- Choose between Radix Tree / Double Array / LOUDS for a given workload (routing, fixed dictionaries, hundreds of millions of keys)

---

## Trace a Tiny Dictionary First

For the keys `an`, `ant`, and `as`, list the nodes in breadth-first order: root, `a`, `an`, `as`, `ant`. Predict the child counts and the terminal flags before checking: counts = `1 2 1 0 0`, shape = `10 110 10 0 0`, incoming edge labels = `a n s t`, terminal flags = `0 0 1 1 1`. The shape tells you which nodes are connected; it cannot tell you whether `a` or `an` is a whole word.

## Prerequisites

### Succinct vs. Compressed

- **Succinct**: The original data is recoverable, and the size aims for `n + o(n)` bits for a theoretical lower bound `n`.
- **Compressed**: Becomes smaller on average, but worst-case scenario and operation costs are implementation-dependent.

### Why it Works in Practice

- Better memory locality, improving cache hit rates.
- Array offsets can avoid pointer chasing. Whether cache misses or branch mispredictions decrease must be measured.
- Effective for large-scale dictionaries, full-text search, and column-oriented data.

### 3 Key Points to Remember

- **Structure in bit strings**: Represent the shape of trees or arrays with bits instead of pointers.
- **Operations reduce to `rank/select`**: Determine "which child index" or "where the parent is" using bitwise operations.
- **Optimized for Reading**: Best for fixed dictionaries or read-heavy workloads.

---

## 1. Pointer-based Trie (Comparison Target)

This is a typical implementation. While easy to understand, it incurs significant overhead due to `map` and pointers for each node.

```go
package main

import "fmt"

type trieNode struct {
	children map[byte]*trieNode
	isWord   bool
}

type trie struct {
	root *trieNode
}

func newTrie() *trie {
	return &trie{root: &trieNode{children: make(map[byte]*trieNode)}}
}

func (t *trie) Insert(word string) {
	n := t.root
	for i := 0; i < len(word); i++ {
		c := word[i]
		if n.children[c] == nil {
			n.children[c] = &trieNode{children: make(map[byte]*trieNode)}
		}
		n = n.children[c]
	}
	n.isWord = true
}

func (t *trie) Search(word string) bool {
	n := t.root
	for i := 0; i < len(word); i++ {
		c := word[i]
		next := n.children[c]
		if next == nil {
			return false
		}
		n = next
	}
	return n.isWord
}

func main() {
	t := newTrie()
	for _, w := range []string{"app", "apple", "banana", "ball"} {
		t.Insert(w)
	}
	fmt.Println(t.Search("app"))   // true
	fmt.Println(t.Search("appl"))  // false
	fmt.Println(t.Search("apple")) // true
}
```

Save the listing above as `main.go` and run it (a single file needs no `go mod init`):

```bash
go run main.go
# Expected output:
# true
# false
# true
```

### Structure Image

```mermaid
graph TD
    R["root"]
    R --> A["a"]
    R --> B["b"]
    A --> AP1["p"]
    AP1 --> AP2["p"]
    AP2 --> ALEAF["* app"]
    AP2 --> L["l"]
    L --> E["e"]
    E --> APPLE["* apple"]
    B --> BA["a"]
    BA --> BAN["n..."]
    BA --> BAL["l..."]
```

While intuitive, the memory efficiency degrades as the number of words increases because each node holds a `map` and pointers.

### Why Pointer-based Implementation Consumes More Memory

The theoretical information of a `Trie` is simply "which node has which character branch" and "is it the end of a word." However, pointer-based implementations carry a lot of extra information for runtime convenience.

- Each node has pointers.
- The `map` itself has headers and buckets.
- Nodes are scattered on the heap, resulting in fine-grained allocations.
- The ratio of "management cost" to actual data tends to be large.

In short, you only want to represent the "shape of the tree," but you are paying a lot of memory for **pointers, hash tables, and allocator management information**.

### ✅ Checkpoint

- [ ] You ran the pointer-based Trie example and can name where its memory goes (per-node maps, pointers, allocator overhead)

---

## 2. Radix Tree / Patricia Trie (Structure Compression)

Merge single-child chains into strings on the edges, stopping at branch points and word endings. Although `app` has only one child in this example, merging through it without recording the word boundary would lose the key `app`.

- **Pros**: Reduced tree depth and dramatically fewer nodes. Used in Go's `httprouter`.
- **Cons**: String splitting and splicing make the implementation slightly more complex.

### Structure Image

```mermaid
graph TD
    R["root"]
    R -- "app" --> AP["app *"]
    AP -- "le" --> APPLE["apple *"]
    R -- "ba" --> BA["ba"]
    BA -- "nana" --> BANANA["banana *"]
    BA -- "ll" --> BALL["ball *"]
```

### ✅ Checkpoint

- [ ] You can explain what a Radix Tree compresses relative to the pointer-based Trie (single-child chains folded into labeled edges)

---

## 3. Double Array Trie (Acceleration via Arrays)

Two integer arrays (`base` and `check`) encode transitions without child pointers. A separate `term` flag distinguishes words from prefixes. This trades construction time and possibly unused slots for a small, predictable number of operations per input byte.

- **Transition formula**: `next_state = base[current_state] + code(char)`
- **Verification**: `check[next_state] == current_state` (verifies if the transition is valid)

### Pros

- **Lookup cost**: Transition achieved via simple array index access (O(1) per character).
- **Pointer-less**: Densely packed in memory, leading to excellent cache efficiency.

### Cons

- **Construction Cost**: Heavy construction as it requires searching for empty slots while filling.
- **Dynamic Updates**: Primarily suitable for static dictionaries.

### Conversion Flow

```mermaid
flowchart LR
    T["Trie"] --> A["Queue root at slot 0"]
    A --> B["Determine base[s]<br>(Find position where children don't collide)"]
    B --> C["next = base[s] + code(c)<br>Record check[next] = s"]
    C --> D["Set term flag for<br>terminal nodes"]
```

### Example (`app`, `apple`, `ban` - 3 words)

The table lists the occupied slots from the Go program below. The builder visits prefixes in breadth-first order, but a slot number is **not** the prefix’s position in that traversal. Codes are `a=1, …, z=26`.

```text
prefix   state   base   check   term
(root)      0      1       0      0
a           2      1       0      0
b           3      3       0      0
ap         17      2       2      0
ba          4      1       3      0
app        18      1      17      1
ban        15      0       4      1
appl       13      1      18      0
apple       6      0      13      1
```

Trace `app`: start at 0; `a` gives 1 + 1 = 2; `p` gives 1 + 16 = 17; the next `p` gives 2 + 16 = 18. Each child’s `check` equals the previous state, and `term[18]` is true. Why not `ap`? It reaches state 17, but that state is not terminal.

### Visualizing the Transformation

```mermaid
graph TD
    subgraph "Pointer Trie (Before Conversion)"
        R0["root"] --> A0["a"]
        R0 --> B0["b"]
        A0 --> P10["p"]
        P10 --> P20["p *"]
        P20 --> L0["l"]
        L0 --> E0["e *"]
        B0 --> BA0["a"]
        BA0 --> N0["n *"]
    end
    subgraph "Double Array (After Conversion)"
        direction LR
        T1["base[17] = 2"]
        T2["check[18] = 17"]
        T3["term[18] = true"]
    end
    P20 -. "No pointers<br>Replaced by array access" .-> T1
```

### Go Implementation Example

A simple Double Array Trie construction and search (limited to lowercase alphabet).

```go
package main

import "fmt"

const alphabetSize = 26

// DoubleArrayTrie represents a Trie with three arrays: base, check, and term.
// base[s] + code(c) = next state, and check[next] == s verifies the transition.
type DoubleArrayTrie struct {
	base  []int
	check []int
	term  []bool
}

// newDAT initializes with small slice sizes.
func newDAT(size int) *DoubleArrayTrie {
	d := &DoubleArrayTrie{
		base:  make([]int, size),
		check: make([]int, size),
		term:  make([]bool, size),
	}
	for i := range d.check {
		d.check[i] = -1 // Unused
	}
	return d
}

// code converts byte c to a 1-based integer ('a'=1, 'b'=2, ...).
func code(c byte) int { return int(c-'a') + 1 }

// Build constructs a Double Array from a list of words (minimal demo).
// Input keys use ASCII lowercase letters; insertion order does not matter.
func Build(words []string) *DoubleArrayTrie {
	// First, create a pointer-based Trie, then convert to DA.
	type node struct {
		children [alphabetSize + 1]*node
		isWord   bool
	}
	insert := func(root *node, word string) {
		n := root
		for i := 0; i < len(word); i++ {
			idx := code(word[i])
			if n.children[idx] == nil {
				n.children[idx] = &node{}
			}
			n = n.children[idx]
		}
		n.isWord = true
	}

	root := &node{}
	for _, w := range words {
		insert(root, w)
	}

	dat := newDAT(1024)
	dat.check[0] = 0 // Root's check is itself or 0

	// Pack into DA using BFS.
	type item struct {
		n     *node
		state int
	}
	queue := []item{{root, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		if cur.n.isWord {
			dat.term[cur.state] = true
		}

		// Collect children.
		var children []int
		for c := 1; c <= alphabetSize; c++ {
			if cur.n.children[c] != nil {
				children = append(children, c)
			}
		}
		if len(children) == 0 {
			continue
		}

		// Find base: minimum value b such that base[s] + children[i] are all empty slots.
		b := 1
	outer:
		for {
			ok := true
			for _, c := range children {
				next := b + c
				if next >= len(dat.base) || dat.check[next] != -1 {
					ok = false
					break
				}
			}
			if ok {
				break outer
			}
			b++
			// Expand arrays if necessary.
			for b+alphabetSize >= len(dat.base) {
				dat.base = append(dat.base, make([]int, 256)...)
				dat.check = append(dat.check, make([]int, 256)...)
				dat.term = append(dat.term, make([]bool, 256)...)
				for i := len(dat.check) - 256; i < len(dat.check); i++ {
					dat.check[i] = -1
				}
			}
		}

		dat.base[cur.state] = b
		for _, c := range children {
			next := b + c
			dat.check[next] = cur.state
			queue = append(queue, item{cur.n.children[c], next})
		}
	}
	return dat
}

// Search determines if the word is in the dictionary.
func (d *DoubleArrayTrie) Search(word string) bool {
	s := 0
	for i := 0; i < len(word); i++ {
		c := code(word[i])
		next := d.base[s] + c
		if next < 0 || next >= len(d.check) || d.check[next] != s {
			return false
		}
		s = next
	}
	return d.term[s]
}

func main() {
	words := []string{"app", "apple", "ban"}
	dat := Build(words)

	tests := []string{"app", "apple", "ap", "ban", "band", "a"}
	for _, w := range tests {
		fmt.Printf("Search(%q) = %v\n", w, dat.Search(w))
	}
}
```

Save the listing above as `main.go` and run it:

```bash
go run main.go
# Expected output:
# Search("app") = true
# Search("apple") = true
# Search("ap") = false
# Search("ban") = true
# Search("band") = false
# Search("a") = false
```

### Key Understanding Points

- `base[s] + code(c)` becomes the next state number (replaces pointers).
- `check[next] == s` verifies if the transition actually originated from this parent.
- The `base` value is searched as the "minimum offset where all children fit into empty slots."
- In production, this is often combined with pre-calculating array sizes, sparse compression, or DAFSA.

### ✅ Checkpoint

- [ ] You ran the Double Array Trie example and can explain how `base[s] + code(c)` plus the `check` array replaces pointer traversal

---

## 4. Succinct Trie Concept (LOUDS)

LOUDS (Level-Order Unary Degree Sequence) arranges each node of the tree (Trie) in Breadth-First Search (BFS) order and represents the structure as a bit string instead of pointers.

- Represent the number of children for each node as `1...10` (a sequence of `1`s equal to the number of children, terminated by a `0`).
- Store edge labels (characters) in a separate array.
- Restore parent-child relationships using `rank/select`.

### Conversion Flow

```mermaid
flowchart LR
    T["Trie"] --> B["Arrange nodes in BFS order"]
    B --> L["Convert children count to LOUDS"]
    B --> C["Store edge labels in an array"]
    L --> Q["Restore parent-child with rank/select"]
    C --> Q
```

### Example (Concept)

```text
Children count per node: [3, 2, 1, 0, 1, 0, ...]
LOUDS:                   1110 110 10 0 10 0 ...
```

### Visualizing in ASCII

```text
Trie:
root
├─ a
│  └─ p
│     └─ p *
└─ b
   └─ a *

BFS Order:
[root][a][b][p][a][p]

Children Count:
root=2, a=1, b=1, p=1, a=0, p=0

LOUDS:
110 10 10 10 0 0
```

The reading method is simple: `110` for 2 children, `10` for 1 child, and `0` for 0 children. The shape of the tree is packed into this bit string, and character information is placed in a separate label array.

In this example, the root's terminating `0` is at zero-based position 2, so `select0(1)` returns 2. The first two `1` bits represent the root's outgoing edges. The first leads to `a` at BFS index 1, and the second to `b` at BFS index 2. The root is at BFS index 0. `rank1(i)` counts `1` bits through position `i`, giving the child index for an edge bit. An auxiliary index speeds up these queries by avoiding a scan from the beginning of the bit vector.

### Benefits of LOUDS

LOUDS maps the tree structure into a contiguous bit string instead of pointers. This provides the following improvements:

- Eliminates the need for per-node pointers.
- No `map` is used, so hash table management costs disappear.
- Data is densely packed in arrays, leading to better cache locality.
- Tree structures can be handled with "arrays + bitwise operations," making it scalable for massive dictionaries.

In essence, while pointer-based trees are a "collection of objects," LOUDS treated the **tree as data that can be directly operated on as a serialized array, without needing to be deserialized**.

### Disadvantages of LOUDS

While memory efficient, implementation and updates are more difficult.

- Requires understanding and implementing `rank/select`, which has a high learning curve.
- Local updates (like adding a single node) are difficult; it usually requires reconstruction.
- Difficult to trace the structure visually during debugging.
- For small data, the effect might not justify the implementation complexity.
- If label search or auxiliary index design is incorrect, the expected speed will not be achieved.

### ✅ Checkpoint

- [ ] You can decode a LOUDS bit string (`1...10` per node in BFS order) back into the tree shape it encodes

---

## 5. Minimal Rank Implementation in Go (For Learning)

The following is a minimal example of "holding a bit string in `[]uint64`." `Rank1` uses linear scanning for educational purposes, but the implementation style is natural for Go.

```go
package succinct

import "math/bits"

type BitVector struct {
	words []uint64
	nbits int
}

func NewBitVector(nbits int) *BitVector {
	return &BitVector{
		words: make([]uint64, (nbits+63)/64),
		nbits: nbits,
	}
}

func (bv *BitVector) Set(i int) {
	if i < 0 || i >= bv.nbits {
		return
	}
	bv.words[i/64] |= 1 << (i % 64)
}

func (bv *BitVector) Get(i int) bool {
	if i < 0 || i >= bv.nbits {
		return false
	}
	return (bv.words[i/64]>>(i%64))&1 == 1
}

// Rank1 returns number of 1-bits in [0, i].
func (bv *BitVector) Rank1(i int) int {
	if bv.nbits == 0 {
		return 0
	}
	if i < 0 {
		return 0
	}
	if i >= bv.nbits {
		i = bv.nbits - 1
	}

	full := i / 64
	sum := 0
	for w := 0; w < full; w++ {
		sum += bits.OnesCount64(bv.words[w])
	}

	lastBits := (i % 64) + 1
	mask := ^uint64(0)
	if lastBits < 64 {
		mask = (uint64(1) << lastBits) - 1
	}
	sum += bits.OnesCount64(bv.words[full] & mask)
	return sum
}
```

This is library code, not a standalone program. To exercise the word boundary, save it in a fresh directory as `bitvector.go`. In that directory, save the following as `bitvector_test.go`:

```go
package succinct

import "testing"

func TestRankBoundary(t *testing.T) {
	bv := NewBitVector(65)
	bv.Set(0)
	bv.Set(64)
	if bv.Rank1(63) != 1 || bv.Rank1(64) != 2 {
		t.Fatal("rank must include the bit at its index")
	}
}
```

```bash
go test -v bitvector.go bitvector_test.go
# Expected output: --- PASS: TestRankBoundary
```

### Key Understanding Points

- Pack bit strings into `[]uint64` instead of `[]bool`.
- Use `math/bits` to count the number of `1`s.
- In practice, instead of scanning everything in `Rank1`, auxiliary arrays are added for acceleration.

### ✅ Checkpoint

- [ ] For an inclusive rank, why do positions 63 and 64 differ here? Index 64 is the first bit in the second word. The teaching implementation scans the preceding words, so its cost grows with the query position.

---

## 6. Complexity and Trade-offs

| Implementation         | Space Efficiency      | Search Speed       | Updates   | Main Use Cases                |
| :--------------------- | :-------------------- | :----------------- | :-------- | :---------------------------- |
| **Pointer-based Trie** | Low (Heavy pointers)  | Medium             | Fast      | Prototyping, frequent updates |
| **Radix Tree**         | Medium (Merged nodes) | Medium-High        | Medium    | Routers, path searching       |
| **Double Array**       | High (Arrays only)    | **Extremely High** | Difficult | Static dictionaries           |
| **LOUDS**              | **Extremely High**    | Medium-High        | Difficult | Large-scale / low-memory      |

The ratings are design heuristics, not benchmark results. Actual memory includes holes in a double array and the LOUDS labels and navigation indexes.

### In a Nutshell

- **Pointer-based**: Easy to build and update, but consumes memory due to runtime overhead.
- **Double Array**: Difficult to build, but extremely fast lookup and compact.
- **LOUDS**: The shape alone uses 2N − 1 bits here; count labels, terminals and navigation indexes separately.

### Rough Estimate: A 6 Million Node Trie

Assume a byte-oriented trie with `N = 6 million` nodes including the root. Prefix sharing depends on the dictionary. Count the nodes in your dataset to estimate its size.

#### Pointer-based Trie Breakdown

If this guide’s `trieNode` occupies 16 bytes on your target, the node bodies alone use `6 million × 16 = 96 MB`. Child map metadata, allocated capacity, and allocator overhead add to that. Map sizes depend on the Go version and number of children.

#### LOUDS Trie Breakdown

- The shape uses one `1` for each of the `N - 1` edges and one `0` for each of the `N` nodes, for `2N - 1` bits (about 1.5 MB).
- Labels take one byte per incoming edge for each non-root node (about 6 MB).
- End-of-word flags take one bit per node (about 0.75 MB).

These three arrays total about 8.25 MB. An implementation also needs space for its `rank/select` index and allocated slice capacity. Here, one MB is one million bytes.

#### Conclusion from Comparison

Individual nodes and packed arrays have different memory costs for the same dictionary. To choose a representation, measure peak build memory, retained memory, and lookup latency for hits and misses on the same dataset.

### What to Count When Comparing Memory

| Representation | Main quantities to count                                 |
| -------------- | -------------------------------------------------------- |
| Pointer-based  | Node count and each node’s map capacity                  |
| Radix tree     | Node count after path compression and edge label storage |
| Double array   | Array length including empty slots and bytes per element |
| LOUDS          | Shape bits, labels, terminal flags, and auxiliary index  |

**Criteria for Practical Decision**

- Fixed or near-fixed dictionaries/indices: Consider **Succinct (LOUDS)** or **Double Array**.
- Frequent updates or early stage of development: Prioritize **Standard Trie**.

### Usage Cheat Sheet

```mermaid
flowchart TD
    A["Is the data large?"] -->|Yes| B["Is it read-heavy?"]
    A -->|No| N["Standard structures are enough"]
    B -->|Yes| C["Speed-focused or Memory-focused?"]
    B -->|No| D["Standard Trie (better for updates)"]
    C -->|Speed| E["Double Array Trie"]
    C -->|Memory| F["Succinct (LOUDS)"]
    C -->|Balance| G["Radix Tree"]
```

### ✅ Checkpoint

- [ ] You can pick a structure from the decision flow for a given requirement (speed / memory / update frequency)

---

## 7. SWE Implementation Guide (Go)

- Start by creating a baseline with `[]uint64` + `bits.OnesCount64`.
- Measure memory and latency using `go test -bench . -benchmem`.
- Add index construction (auxiliary arrays for rank/select) in a separate phase.
- Separate APIs by purpose: `Builder` (construction) and `Reader` (lookup).
- If updates are necessary, consider `immutable snapshots` + differential reconstruction.

### Implementation Order

1. Create `BitVector`.
2. Implement `Rank/Select`.
3. Add tree structure using `LOUDS`.
4. Benchmark and compare with standard Trie.

### ✅ Checkpoint

- [ ] You can recite the introduction order (`BitVector` -> `Rank/Select` -> `LOUDS`) and justify why each step builds on the previous one

---

## 8. Read a real LOUDS trie: Mozc

Open Mozc’s [LoudsTrie header](https://github.com/google/mozc/blob/master/src/storage/louds/louds_trie.h). Find `louds_`, `terminal_bit_vector_`, and `edge_character_`: they correspond to shape, end markers, and labels in the small dictionary. Mozc also uses a super-root, so do not copy the toy example’s raw indices into its code.

### Exact match, common-prefix search, and completion

For the same dictionary, the three operations answer different questions:

| Operation             | Query  | Result            | How                                        |
| --------------------- | ------ | ----------------- | ------------------------------------------ |
| Exact lookup          | `a`    | no                | A path exists but the node is not terminal |
| Common-prefix search  | `ants` | `an`, `ant`       | Report terminals visited on the query path |
| Predictive completion | `a`    | `an`, `ant`, `as` | Enumerate terminals below the prefix       |

### ✅ Checkpoint

- [ ] Find `HasKey` and `PrefixSearch` in the header. Which one can emit multiple terminals along one path? Which of the three operations needs to visit a subtree?

---

## 9. Decide what “one character” means

A Unicode trie does not allocate every possible character at every node. A sparse map stores only the outgoing labels that occur. A byte trie uses a smaller alphabet (0–255) but can create more levels. For example, `あ` is one code point and three UTF-8 bytes; `A` is one of each.

### Compare using the same workload

Count code points and bytes in your actual keys. Decide whether exact byte identity is the desired match: `é` and `e` followed by a combining acute accent look alike but have different byte sequences. If they must match, normalize both input and lookup keys consistently **before** building and searching. Neither LOUDS nor a double array decides this for you.

### ✅ Checkpoint

- [ ] Does a 256-symbol alphabet imply 256 allocated children per node? No. Distinguish the range of possible labels, the children actually present, and the chosen representation.

---

## Summary

- **Radix Tree**: Combines a path of single-child nodes into a labeled edge.
- **Double Array**: Looks up a transition by adding its label code to an offset and checking the parent; placement can leave holes.
- **LOUDS**: Encodes tree shape as bits. Labels, terminal markers, and the navigation index still take space.

---

## What you learned

- A succinct representation aims for space close to the information-theoretic lower bound while supporting operations directly. The bound depends on what is being represented; it is not the total size of this dictionary.
- `rank` and `select` let a tree navigator recover relationships from the shape bit vector.
- Routing and read-only dictionaries have different needs. Compare memory, update cost, and lookup speed using your actual keys and query mix rather than choosing by dictionary size alone.
- Build or study the layers in order: `BitVector -> rank/select -> LOUDS`.

---

## Cleanup

This guide uses no containers or external services — the examples are single-file Go programs. If you saved any of them into a scratch directory, delete it when you are done.

---

## References

- [Mozc: Google Japanese Input (real-world LOUDS usage)](https://github.com/google/mozc)
- [Apache Lucene FST (finite-state transducer dictionary)](https://lucene.apache.org/core/9_12_0/core/org/apache/lucene/util/fst/package-summary.html)
- [Go slices: usage and internals](https://go.dev/blog/slices-intro)
