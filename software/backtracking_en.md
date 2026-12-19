# Backtracking lab: from constrained permutations to eight queens

> **⏱️ Estimated Time**: Approx. 35 minutes (5 minutes of setup, 30 of experiments)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS / Linux, C++17, Make

## Goal

Arrange 1, 2, 3, 4 so that adjacent numbers differ by at least two. If you start with **1, 2**, nothing you add can fix the arrangement. When should the search notice? Move a check within the same recursive search and verify that **less work gives exactly the same answers**. Then reinterpret the numbers as a chessboard and place eight queens so none attacks another.

## Prerequisites

- A C++17 compiler and standard library (e.g. Clang 15+ or GCC 12+), GNU Make 3.81+, and a POSIX shell. No containers, cloud resources or external libraries.
- Familiarity with arrays and function calls. Use the [complete program](assets/backtracking/search.cpp) and [tests](assets/backtracking/test.sh). Start in the repository root and use the same terminal for every step.

## Steps

### STEP 1: Trace permutations without constraints

```sh
cd software/assets/backtracking
make
./search perm plain 3 --show
# Expected output:
# 1 2 3
# 1 3 2
# 2 1 3
# 2 3 1
# 3 2 1
# 3 1 2
# solutions=6 nodes=16 attempts=15
```

Depth k means the first k positions are fixed. For each remaining candidate, **swap** it into position k, explore one level deeper, then swap the same positions again to **undo** the choice. This is depth-first search (DFS). Find those three lines in `Search::visit`. The output need not be in dictionary order.

### ✅ Checkpoint

- [ ] Identify all 3! = 6 permutations. Why isn't the node count six? Counting the empty root and the partial arrangements gives 1 + 3 + 6 + 6 = 16.

### STEP 2: Move the check from the leaf to the prefix

```sh
./search perm leaf 4 --show
# Expected output:
# 2 4 1 3
# 3 1 4 2
# solutions=2 nodes=65 attempts=64
./search perm prune 4 --show
# Expected output: same two solutions, then solutions=2 nodes=17 attempts=32
```

`leaf` generates every permutation and checks every position at completion. `prune` checks **only the newly adjacent pair** just after placing each candidate. An extension cannot repair a violation in the fixed prefix, so skipping that branch is safe. `attempts` counts placements tried, while `nodes` counts visits actually entered, including the root. Undo the swap even when the candidate is rejected.

Trace one prefix:

```text
[] → [1] → [1,2]             ← reject here: 1 and 2 differ by one
               ├→ [1,2,3] → [1,2,3,4]
               └→ [1,2,4] → [1,2,4,3]
```

### ✅ Checkpoint

- [ ] Which arrangements disappear when you reject the prefix “1, 2”? Both 1 2 3 4 and 1 2 4 3. Counts by depth are 1, 4, 12, 24, 24 for `leaf` and 1, 4, 6, 4, 2 for `prune`.

### STEP 3: Count search work without printing solutions

```sh
./search perm leaf 9
# Expected output: solutions=47622 nodes=986410 attempts=986409
./search perm prune 9
# Expected output: solutions=47622 nodes=167514 attempts=211817
```

There are 9! = 362,880 **unconstrained** permutations of 1 through 9. Both runs count the same 47,622 valid ones. Omitting `--show` keeps solution printing out of the comparison. What you saved was **818,896 visits**, not a measured amount of wall-clock time.

Separate the number of nodes from the work at each node. The full permutation tree has Θ(n!) nodes, but this `leaf` scans all n positions at each of n! leaves, taking Θ(n·n!) time excluding output. `prune` checks each candidate in constant time and tries at most as many candidates as there are edges in the original tree. For this particular adjacency rule, the valid permutations themselves asymptotically form a positive constant fraction of n! ([A002464](https://oeis.org/A002464)). The pruned search therefore takes Θ(n!) time, not polynomial time. Both use Θ(n) auxiliary space: one array, a stack of depth n, and no stored list of solutions.

**Change the rule on paper:** suppose adjacent values must differ by at least 3 instead of 2. For `n=4` only 1 and 4 can be neighbors; no length-four path exists. In a scratch copy, change the threshold in `Search::compatible`, rebuild, and predict which count stays unchanged. Both modes must report zero solutions, but only the pruned tree changes shape.

```sh
trial=$(mktemp -d)
sed 's/) >= 2;/) >= 3;/' search.cpp > "$trial/search.cpp"
c++ -std=c++17 "$trial/search.cpp" -o "$trial/search"
"$trial/search" perm leaf 4
# Expected output: solutions=0 nodes=65 attempts=64
"$trial/search" perm prune 4
# Expected output: solutions=0 nodes=7 attempts=20
rm "$trial/search" "$trial/search.cpp" && rmdir "$trial"
```

### ✅ Checkpoint

- [ ] Which method can report more `attempts` than `nodes - 1`? In `prune`, the parent tries a candidate but never visits the child if the check fails.

### STEP 4: Use the same search for eight queens

Interpret each array position as a row and the value as a column (starting at 1). For example, “2 4 1 3” places a queen in row 1, column 2, then row 2, column 4, and so on. A permutation already prevents sharing a row or column. Only **diagonals** need checking: the new queen in row k attacks an earlier queen in row r if their absolute column difference equals k−r.

```sh
./search queens leaf 8
# Expected output: solutions=92 nodes=109601 attempts=109600
./search queens prune 8
# Expected output: solutions=92 nodes=2057 attempts=5508
make test
# Expected output (last line): PASS: counts, solution lists and invalid input
```

Both searches start from **8! column permutations**, not the 8⁸ placements that allow repeated columns. Prefix diagonal checks reduce the visits by a factor of about 53. Rotations and reflections count separately in the 92 solutions. A diagonal check scans earlier rows, so the ratio of visits is not a wall-clock speedup.

### ✅ Checkpoint

- [ ] What if the first two rows use columns 2 and 3? Both differences are one: the queens attack each other. No later queen can undo that, so prune now.

## What you learned

- DFS with undo reuses one partial arrangement. Pruning is a separate idea: it needs a violation that cannot be fixed by a later choice.
- Candidate attempts, visits, and the cost of validating complete solutions measure different things. For small inputs, compare the actual answers as well as their count.
- For a next challenge, express “one queen per row and column” as a matrix and compare it with the constraint representation in [Knuth's Dancing Links](https://arxiv.org/abs/cs/0011047).

## Troubleshooting

| Symptom                      | Cause and fix                                                                           |
| ---------------------------- | --------------------------------------------------------------------------------------- |
| Make lists unrelated targets | Check with `pwd` that you entered the asset directory.                                  |
| `from_chars` not found       | Select a C++17-capable compiler and standard library (e.g. `make CXX=clang++`).         |
| `usage: ...` is printed      | Pass a problem, a mode, then an integer from 1 to 10. Only permutations accept `plain`. |

## Cleanup

```sh
make clean
test ! -e search && echo clean
# Expected output: clean (the source and tests remain)
```

## References

- [C++ working draft: swap](https://eel.is/c++draft/utility.swap)
- [OEIS A002464: permutations without adjacent consecutive numbers](https://oeis.org/A002464)
- [OEIS A000170: number of n-queens solutions](https://oeis.org/A000170)
