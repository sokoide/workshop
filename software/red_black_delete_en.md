# Red-black tree deletion: where did the black node go?

> **⏱️ Estimated Time**: 35 minutes (10 reading, 25 tracing and testing)
> **🎯 Level**: Intermediate
> **💻 Environment**: Linux or macOS terminal, Go 1.21+

## Goal

Deleting a leaf from a binary search tree (BST) leaves the keys in the right order. Why can it still break a red-black tree? Trace one deletion, predict two rotations, then see a checker catch a bug that sorted output misses.

## Prerequisites

- Start in the repository root, in one terminal. No network, services, or paid resources.
- Go 1.21+ and familiarity with BST traversal. All commands are read-only with respect to the working tree.
- Complete files: [tree and validator](assets/red_black_delete/tree.go), [demo](assets/red_black_delete/main.go), [tests and fixtures](assets/red_black_delete/tree_test.go).

## Steps

### STEP 1: Find the short path before running the code

Insert 2, 1, 4, 3 in that order. Here is the starting tree; every missing child is a black sentinel called NIL.

```text
        2(B)
       /    \
    1(B)    4(B)
            /
          3(R)
```

Count black nodes from root to each NIL, **including both endpoints if black**. All paths have 3. Now cover node 1: that side has just 2. The deficit is on a path, not a new color stored in a node. Removing a red leaf would not create it. When deleting a node with two children, our code copies the smallest key from its right subtree; it is the color of the **physically removed successor**, not the color at the requested key, that matters.

```bash
cd software/assets/red_black_delete
go run .
# Expected output:
# before: [1 2 3 4]
# erase 1: [L3 L4]; keys: [2 3 4]
# valid: black height 3 (including NIL)
```

### ✅ Checkpoint

- [ ] Which child replaces 1? A NIL leaf. It still needs a parent pointer during repair.
- [ ] What if the replacement were red? Paint it black and stop: every path through it gains one black node.

### STEP 2: Predict the rotation and its mirror

`L` means the deficient child is on its parent's **left**; it is not a rotation direction. Its sibling is on the right. The sibling's **near** child faces the deficit (left here); its **far** child faces away. With a right-side deficit, swap left/right throughout.

| Case | Observation                                    | Action for a left deficit                                                                                       |
| ---- | ---------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| L1   | Red sibling                                    | Recolor sibling black and parent red; rotate parent left. Inspect the **new** sibling.                          |
| L2   | Black sibling with two black children          | Recolor sibling red; move the deficit up to the parent. A red parent absorbs it; reaching the root ends repair. |
| L3   | Black sibling, red near child, black far child | Recolor near child black and sibling red; rotate sibling right. The new sibling now has a red far child.        |
| L4   | Black sibling, red far child                   | Give sibling the parent's color; paint parent and far child black. Rotate parent left and finish.               |

Try the drawing from step 1: after L3, 3 is the sibling and 4 is its red far child. After L4, 3 is the black root with black children 2 and 4. Predict the trace if you negate every key before inserting and deleting: it should be R3 then R4.

```bash
go test -run TestCases -v
# Expected output (excerpt):
# --- PASS: TestCases/near-red/L
# --- PASS: TestCases/near-red/R
# PASS
```

**Change one insertion, not the deletion.** Both trials below delete the black root 2. With `[2,1,3]` its successor 3 is red, so removing it needs no fix-up. Inserting 0 before deletion recolors 3 black. Which side of the replacement now has the deficit?

```bash
go test -run '^TestSuccessorColor$' -v
# Expected output (excerpt):
# insert [2 1 3], erase 2: cases []
# insert [2 1 3 0], erase 2: cases [R4]
```

### ✅ Checkpoint

- [ ] Locate the two rotations in `fixDelete`. Does either rotation change key order? No: the middle subtree changes parent, but stays between the same bounding keys.
- [ ] Identify the one case that can propagate through many ancestors: L2/R2. The others change the local shape or finish repair.

### STEP 3: Catch a tree that is sorted but invalid

`TestDetectColorLoss` recreates a forgotten recolor after L4: it turns node 4 red. Predict which side of node 3 is now short, then run the test. The test **passes** only when the checker correctly rejects this tree.

```bash
go test -run TestDetectColorLoss -v
# Expected output (excerpt): unequal black height at 3 (2 vs 1)
go test -count=1 ./...
# Expected output: ok  workshop/red-black-delete ...
```

The focused tests assert all four cases on both sides. The differential test performs 16 × 512 seeded insert/delete operations: after each operation it compares the keys with a sorted reference set and independently checks the tree's invariants. The suite also deletes down to the empty tree, uses extreme integer keys, and checks duplicate insertions and missing deletions.

### ✅ Checkpoint

- [ ] Why didn't sorted output reveal the fault? Keys and pointers are unchanged; only the right path's black count changed.
- [ ] Find where the checker verifies a black root/NIL, strict key bounds, parent links, no red-red edge and equal black height.

## What you learned

- Separate key removal from physical node removal. Repair depends on the latter's original color.
- Naming near/far relative to the deficit lets one fix-up function handle both mirrors.
- Search, insertion and deletion are worst-case O(log n); the full-tree invariant scan is O(n) and is a test instrument, not part of normal deletion.
- Next: compare the pointer-based tree with the [succinct tree representation](succinct_en.md).

## Troubleshooting

| Symptom                                            | Cause and fix                                                                                                                                  |
| -------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| `go.mod file not found`                            | Run the commands inside `software/assets/red_black_delete`.                                                                                    |
| Your hand trace predicts L4 immediately            | A missing child is black. In the initial tree the red 3 is **near**, so L3 must happen first.                                                  |
| Your trace has the right keys but different colors | Verify the initial insertion order and include the black NIL when comparing counts. Black-height conventions in other books can differ by one. |

## Cleanup

No source files, local binaries, or services were created; `go run` and `go test` use the normal Go build cache. To return to the repository root from the asset directory:

```bash
cd ../../..
```

## References

- [Linux kernel documentation: red-black trees and rb_erase](https://docs.kernel.org/core-api/rbtree.html)
- [Pat Morin, Open Data Structures: Red-Black Trees](https://opendatastructures.org/ods-java/9_Red_Black_Trees.html) (a related 2-4 tree formulation, not this case numbering).
