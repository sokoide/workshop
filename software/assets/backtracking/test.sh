#!/bin/sh
set -eu

check() {
    expected=$1
    shift
    actual=$(./search "$@")
    if [ "$actual" != "$expected" ]; then
        printf 'FAIL %s\nexpected: %s\nactual: %s\n' "$*" "$expected" "$actual" >&2
        exit 1
    fi
}

small='2 4 1 3
3 1 4 2'
check "$small
solutions=2 nodes=65 attempts=64" perm leaf 4 --show
check "$small
solutions=2 nodes=17 attempts=32" perm prune 4 --show
check 'solutions=24 nodes=65 attempts=64' perm plain 4
check 'solutions=47622 nodes=986410 attempts=986409' perm leaf 9
check 'solutions=47622 nodes=167514 attempts=211817' perm prune 9
check 'solutions=92 nodes=109601 attempts=109600' queens leaf 8
check 'solutions=92 nodes=2057 attempts=5508' queens prune 8
check 'solutions=1 nodes=2 attempts=1' queens prune 1
check 'solutions=0 nodes=6 attempts=11' queens prune 3

# Counts alone would not detect counting a different solution twice.
for problem in perm queens; do
    for n in 1 2 3 4 5 6 7 8; do
        leaf=$(./search "$problem" leaf "$n" --show)
        prune=$(./search "$problem" prune "$n" --show)
        [ "${leaf%solutions=*}" = "${prune%solutions=*}" ] || {
            echo "FAIL: solution lists differ: $problem $n" >&2
            exit 1
        }
    done
done

if ./search queens plain 4 >/dev/null 2>&1 || ./search perm prune 9x >/dev/null 2>&1; then
    echo 'FAIL: invalid input accepted' >&2
    exit 1
fi
echo 'PASS: counts, solution lists and invalid input'
