# Software Security (5): Native Code and Memory Safety

> **⏱️ Estimated Time**: Approx. 35 minutes (10 minutes reading, 25 minutes hands-on)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux, C11 compiler and GNU Make

## Goal

Our document service receives build labels. A client sends one length byte followed by 1–8 opaque bytes; a valid label may contain a zero byte. Learn to distinguish three things: the length declared by the sender, the bytes the caller actually supplies, and the destination capacity. Practice rejecting invalid data **without changing the previous label**.

The practical value of CTF Pwn and Reversing for SWEs is understanding memory, binary interfaces and the limits of mitigations, then writing better contracts and regression tests. This lab compiles only a benign parser and its tests. You will not need an exploit, a deliberately memory-unsafe implementation or an external target.

```mermaid
flowchart LR
    F["Frame: length + payload"] --> V["Validate actual length and capacity"]
    V -->|"Valid"| C["Copy to temporary value"]
    C --> O["Commit owned output"]
    V -->|"Invalid"| R["Reject; previous output unchanged"]
```

## Prerequisites

- [ ] C pointers, structs and basic array operations.
- [ ] C11 with variable-length array support (Clang 16+ or GCC 12+), GNU Make 3.81+, `file` and `nm`. Sanitizer runtimes must be provided by your compiler toolchain.
- [ ] Start in the workshop repository root. No external services, Docker, administrator rights or network access are needed.
- Developed and tested with Apple Clang 21 on macOS arm64. Linux with Clang/GCC is a supported target for these commands but was not runtime-tested in this revision.

## Steps

### STEP 1: Predict the boundary behavior

Read the contract before the code. A byte count is **not** a C string length; the payload is binary and not necessarily terminated by NUL.

| Header (decimal)    | Total bytes supplied | Expected result |
| ------------------- | -------------------- | --------------- |
| 1                   | 2                    | Accept          |
| 8                   | 9                    | Accept          |
| 2 (payload has NUL) | 3                    | Accept          |
| None                | 0                    | Reject          |
| 0                   | 1                    | Reject          |
| 9                   | 10                   | Reject          |
| 3                   | 3                    | Reject          |
| 1                   | 3                    | Reject          |

Open a new terminal in the repository root. Copy only the original lab files to a unique working directory so the repository's sources remain unchanged. Keep this terminal for the rest of the workshop.

```sh
ROOT=$(pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/security-systems.XXXXXX")
cp "$ROOT/software/assets/security_systems/Makefile" \
   "$ROOT/software/assets/security_systems/frame_contract.h" \
   "$ROOT/software/assets/security_systems/frame_contract.c" \
   "$ROOT/software/assets/security_systems/test_frame.c" "$WORK/"
cd "$WORK"
make test
# Expected output: all nine named cases PASS
# matrix: 5632 inputs, 16 expected accepts, 0 mismatches
# 0 failure group(s)
```

The full reference files are [frame_contract.h](assets/security_systems/frame_contract.h), [frame_contract.c](assets/security_systems/frame_contract.c) and [test_frame.c](assets/security_systems/test_frame.c). The tests include an ownership check: mutating the caller's input after successful decoding does not change the output's copied bytes.

### ✅ Checkpoint

- [ ] All nine named cases pass.
- [ ] Explain why a header of 8 requires **9 total bytes**, and why a NUL in the payload is allowed.

### STEP 2: Read the parser as a contract

**Trace by hand.** In `incomplete`, a length of three is followed by A and B. Three bytes fit the eight-byte destination, but only two bytes follow the header. Which check stops the copy? In `nine` the input is complete but the destination is too small.

This is an excerpt from the safe implementation (the optional strict exercise branch is omitted). Read the checks in order.

```c
if (n == 0) return 0;
size_t count = wire[0];
if (count == 0 || count > LABEL_LIMIT || count != n - 1) return 0;
struct label next = {0, {0}};
next.length = (unsigned char)count;
memcpy(next.bytes, wire + 1, count);
*out = next;
return 1;
```

- Check `n == 0` before reading the header or subtracting one from this unsigned length.
- Compare both payload capacity and actual byte count. Rejecting trailing bytes is part of **this protocol**, not a rule for every frame format.
- Stage the result in `next`, then assign only on success. This preserves the old label on rejection; it does not promise thread-safe atomic assignment.
- The caller must provide a valid output object, and at least `n` readable input bytes if `n > 0`. C cannot derive the allocated size from an arbitrary pointer. Failing this precondition is a caller error, not a rejected wire frame.

For every possible eight-bit header, the test also enumerates total frame sizes 1 through 11 and two deterministic payload patterns (zero and varying bytes). This is 256 × 11 × 2 = 5,632 inputs; 16 are expected to pass. The oracle computes legal headers from frame size and the independent specification limit of 8, **not** the parser's constant. Successful output includes zeroed unused bytes; rejected output must retain both its original length and all stored bytes. This bounded property test is not exhaustive over arbitrary payloads, pointer states or thread schedules, and is not a coverage-guided fuzzer.

### ✅ Checkpoint

- [ ] Explain why checking declared length alone is insufficient.
- [ ] Explain why returning success and reporting the old value on rejection are separate properties.

### STEP 3: Find a boundary regression without an unsafe read

The supplied strict variant compiles the same implementation with one additional, deliberately over-restrictive check. Predict which valid input it incorrectly rejects before executing.

```sh
make test-strict
# Expected output: max-eight FAIL; matrix ... 2 mismatches
# 2 failure group(s); nonzero exit status
```

The red result is intentional. In the **working copy** of `frame_contract.c`, remove just the following extra predicate and its preprocessor wrapper. Leave the original capacity, zero-length and actual-length checks intact.

```c
#ifdef STRICT_READER
    if (count == LABEL_LIMIT) return 0; /* Deliberately rejects a valid frame. */
#endif
```

```sh
make clean
make test-strict
make test
# Expected output for each: matrix: 5632 inputs, 16 expected accepts, 0 mismatches
# 0 failure group(s)
```

This is a specification regression, not a memory-unsafe demonstration. A secure implementation must reject invalid inputs and accept legitimately supported ones.

### ✅ Checkpoint

- [ ] The strict variant is now green and the baseline is still green.
- [ ] The two original mismatches were the two payload patterns at the valid upper boundary.

### STEP 4: Gain independent evidence from compiler tools

```sh
make sanitize
# Expected output: 0 failure group(s), no ASan/UBSan diagnostics
make inspect
# Expected output: object format/architecture and a decode_label or _decode_label symbol
```

AddressSanitizer (ASan) instruments memory operations to detect certain invalid accesses and lifetime errors during execution. UndefinedBehaviorSanitizer (UBSan) detects selected undefined operations at runtime. They do not prove correctness or catch every class of undefined behavior.

| Technique              | Evidence and limits                                                                                                      |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| Compiler warnings      | Potential mistakes at compilation; cannot prove the contract                                                             |
| Static analysis (SAST) | Examines source or intermediate representation without running the target; false positives and missed cases are possible |
| Dynamic analysis       | Observes executed paths (e.g. sanitizers); unexecuted paths remain untested                                              |
| Fuzz/property testing  | Many generated inputs checked against invariants; generator and oracle quality matter                                    |
| Binary inspection      | Build format, architecture and symbol metadata; does not prove runtime safety                                            |

An ABI (application binary interface) defines how compiled parts agree on items such as argument passing, data layout and return values. `file` reports the compiled **object format and architecture**, not the entire calling convention. `nm` shows symbols (Mach-O may show `_decode_label`); optimization and platform details change the rest of the output. The host ABI and the frame's explicit one-byte wire format are independent. Never serialize an arbitrary C struct by assuming its in-memory layout is a stable network format.

Modern tools and mitigations complement one another: ASLR randomizes selected addresses, non-executable memory restricts where instructions can execute, and stack canaries can detect certain stack corruption. None validates the protocol's length fields; memory-safe languages reduce many memory risks but still require business rules and resource bounds.

### ✅ Checkpoint

- [ ] Sanitized tests exit successfully; inspect reports your own object and expected symbol.
- [ ] Explain why the strict variant's initial failure is invisible to a sanitizer but visible to a specification test.

## What you learned

- Validate sender-declared lengths separately from storage and the number of readable bytes.
- Test acceptance, rejection, unchanged state and ownership as distinct invariants.
- Use safe boundary regression tests and independent oracles, not merely happy-path tests or tool output.
- Combine static checks, runtime instrumentation and binary metadata with explicit specifications.
- Continue with [Secure Coding in Go](secure_coding_en.md), [8086 Assembly](8086_en.md) for CPU-level reasoning, and [Async I/O](async_io_en.md) for state and system-call boundaries.

## Troubleshooting

| Symptom                          | Cause and fix                                                                                                                       |
| -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| Strict variant initially fails   | Expected in STEP 3; remove only the extra strict-only predicate from your copy.                                                     |
| C compiler rejects VLA or flags  | Use a C11-capable Clang/GCC with VLA support as listed; do not silently disable warnings.                                           |
| Sanitizer runtime/linker missing | Use a compiler installation that includes ASan and UBSan for your platform. Plain tests are not equivalent to sanitizer validation. |
| Different symbol/format          | Mach-O vs ELF and compiler toolchain differences are expected. Look for `decode_label` (optionally prefixed by underscore).         |

## Cleanup

No background process was started. In the working directory, remove only built artifacts, then return to the original repository root. Retain the disposable copy if you want to reuse your edits.

```sh
make clean
cd "$ROOT"
# Expected output: generated binaries removed; original repo untouched
```

To discard your edited copy as well, in the same terminal:

```sh
rm -f "$WORK/Makefile" "$WORK/frame_contract.h" "$WORK/frame_contract.c" "$WORK/test_frame.c"
rmdir "$WORK"
# Expected output: only the temporary copy is removed; rmdir refuses nonempty directories
```

## References

- [SEI CERT C Coding Standard](https://wiki.sei.cmu.edu/confluence/display/c/SEI+CERT+C+Coding+Standard)
- [Clang AddressSanitizer documentation](https://clang.llvm.org/docs/AddressSanitizer.html)
- [Clang UndefinedBehaviorSanitizer documentation](https://clang.llvm.org/docs/UndefinedBehaviorSanitizer.html)
- [GNU nm documentation](https://sourceware.org/binutils/docs/binutils/nm.html)
