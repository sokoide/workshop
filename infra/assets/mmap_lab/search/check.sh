#!/bin/sh
set -eu

bin=$1
tmp=$(mktemp -d "${TMPDIR:-/tmp}/mmap-index.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

expect_failure() {
    expected=$1
    pattern=$2
    shift 2
    status=0
    "$bin" "$@" >"$tmp/result" 2>&1 || status=$?
    if [ "$status" -ne "$expected" ] || ! grep -q "$pattern" "$tmp/result"; then
        printf 'unexpected result (exit %s):\n' "$status" >&2
        cat "$tmp/result" >&2
        exit 1
    fi
}

"$bin" generate "$tmp/fresh" 64
"$bin" get "$tmp/fresh" 42 >"$tmp/mmap"
"$bin" get "$tmp/fresh" 42 pread >"$tmp/pread"
for result in "$tmp/mmap" "$tmp/pread"; do
    grep -q '^index_entry=42 slot=49 record_bytes=4096$' "$result"
done
grep -q 'mapped_virtual_bytes=262144$' "$tmp/mmap"
grep -q 'mapped_virtual_bytes=0$' "$tmp/pread"
grep '^found key=42 offset=[0-9][0-9]* value=artifact-00000042$' "$tmp/mmap"
grep '^found ' "$tmp/mmap" >"$tmp/mapped-found"
grep '^found ' "$tmp/pread" >"$tmp/pread-found"
cmp "$tmp/mapped-found" "$tmp/pread-found"
if grep -q 'offset=172032 ' "$tmp/mapped-found"; then
    echo 'key 42 unexpectedly occupies slot 42' >&2
    exit 1
fi

expect_failure 2 '^not found: key=64$' get "$tmp/fresh" 64
expect_failure 2 '^not found: key=18446744073709551615$' \
    get "$tmp/fresh" 18446744073709551615
expect_failure 1 'integer out of range' get "$tmp/fresh" 18446744073709551616
expect_failure 1 'record count must be' generate "$tmp/never-created" 0
test ! -e "$tmp/never-created"
expect_failure 1 'create fresh dataset directory' generate "$tmp/fresh" 2
# The existing output must remain intact after the rejected regeneration.
"$bin" get "$tmp/fresh" 42 >/dev/null

# Keep the file a valid multiple of the record length, but leave index
# references to records past EOF. Refuse it before creating a mapping.
dd if=/dev/zero of="$tmp/fresh/records.bin" bs=4096 count=1 2>/dev/null
expect_failure 1 'invalid offset' get "$tmp/fresh" 42
"$bin" generate "$tmp/single" 1 >/dev/null
"$bin" get "$tmp/single" 0 | grep '^found key=0 offset=0 value=artifact-00000000$'
# Make an incomplete final index entry and reject it before searching.
printf x >>"$tmp/single/index.bin"
expect_failure 1 'invalid fixture length' get "$tmp/single" 0
echo 'mmap index checks passed'
