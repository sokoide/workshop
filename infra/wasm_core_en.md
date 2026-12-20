# WebAssembly lab 1: Build a Wasm function to add CI stage durations

> **⏱️ Estimated Time**: Approx. 30 minutes (5 minutes setup, 25 minutes hands-on)
> **🎯 Level**: Beginner
> **💻 Environment**: macOS or Linux, Node.js 22+, GNU Make, WABT
>
> **💡 Glossary**: [WebAssembly](glossary_en.md#wasm), [WAT](glossary_en.md#wat), [imports and exports](glossary_en.md#wasm-imports-exports)

## Goal

A CI build takes 3 seconds and its tests take 4 seconds. Let Wasm add them and Node.js display 7 seconds. In the next lab you will hand the **same binary** to a browser. That sum is the elapsed time only if the stages run sequentially without gaps. If they start together and run in parallel, those same durations give 4 seconds of elapsed time, not 7.

WebAssembly and Wasm are two names for the same thing. WAT is the human-readable text format for a module; `.wasm` is the binary format. WASI is a separate layer. You don't need it to add two numbers.

```mermaid
flowchart LR
    A["duration.wat"] -->|wat2wasm| B["duration.wasm"]
    B -->|engine validates and compiles| C["Module"]
    C -->|instantiate| D["Instance"]
    E["Node.js host"] -->|"exports.sumSeconds(3, 4)"| D
    D -->|"7"| E
```

## Prerequisites

- Open one terminal at the repository root. After the first command, work from `infra/assets/wasm/core` in the same shell.
- Node.js 22+ with npm and GNU Make 3.81+. If WABT's `wat2wasm` and `wasm2wat` are not on your PATH, install version 1.0.39 locally as shown below. Only the first download needs network access. No admin privileges, cloud cost or prerequisite workshop.

## Steps

### STEP 1: Assemble WAT and trace the addition

```sh
cd infra/assets/wasm/core
make tools                 # optional if WABT is on PATH
make build
od -An -tx1 -N8 build/duration.wasm
# Expected output: 00 61 73 6d 01 00 00 00
make -s inspect
# Expected output (excerpt): local.get 0, local.get 1, i32.add, (export "sumSeconds" (func 0))
```

The first four bytes are Wasm's magic number. The next four encode binary format version 1, **not** a WASI version. The `inspect` target uses `wasm2wat` to disassemble the binary. Losing parameter names or comments does not change what the instructions do.

The [complete duration.wat](assets/wasm/core/duration.wat) takes two 32-bit integers and returns one. Trace `sumSeconds(3, 4)` with the top of the operand stack on the right:

| Instruction   | Operand stack afterward | Explanation                                        |
| ------------- | ----------------------- | -------------------------------------------------- |
| Entry         | `[]`                    | The arguments are in locals, not yet on the stack. |
| `local.get 0` | `[3]`                   | Push the first parameter.                          |
| `local.get 1` | `[3, 4]`                | Push the second parameter.                         |
| `i32.add`     | `[7]`                   | Pop two values and push their sum.                 |

### ✅ Checkpoint

- [ ] Inspect the binary header and find the three instructions in the disassembly.
- [ ] In JS, `2147483647 + 1` gives 2147483648. What does this export return? Hint: `i32.add` keeps the low 32 bits, and JS sees the returned `i32` as signed (−2147483648).

### STEP 2: Compare the same addition on x86-64, 68000, and 6502

Don't count instructions. Track **where the inputs, result, and carry live**. The WAT in Step 1 pushes its parameters from locals onto a typed operand stack. The three CPU examples below also compute 3 + 4, but use registers differently. These are explanatory excerpts without function entry, return, or output code.

**x86-64 (GNU as, Intel syntax, destination first)**: Both `EAX` and `ECX` are 32 bits. The result, 7, stays in `EAX`.

```asm
.intel_syntax noprefix
mov eax, 3
mov ecx, 4
add eax, ecx
```

**68000 (GNU as, Motorola-style syntax, source first)**: `MOVEQ` sign-extends an 8-bit immediate to 32 bits. The `.L` suffix on `ADD.L` selects a 32-bit operation. The result, 7, stays in `D0`.

```asm
moveq #3,%d0
moveq #4,%d1
add.l %d1,%d0
```

**6502 (ca65 syntax)**: `ADC` adds the other operand and the carry flag, `C`, to the 8-bit accumulator `A`. `CLD` selects binary arithmetic and `CLC` clears the carry-in. The result is `A = $07`, with `C = 0`.

```asm
cld
lda #$03
clc
adc #$04
```

Now use inputs 255 and 1. The result, 256, fits in Wasm's `i32`, x86-64's `EAX`, and the 68000's `D0` (use `move.l #255,%d0` to load 255 on the 68000). In one byte on the 6502, the result is `A = $00`, `C = 1`. To keep the two-byte result, carry from the low-byte sum into the high-byte sum. Here `X` saves the low byte; neither `TAX` nor `LDA` changes `C`.

```asm
cld
clc
lda #$ff
adc #$01
tax
lda #$00
adc #$00
```

Now `A:X = $01:$00`, or 256. For a 32-bit result, repeat across four bytes, low to high, and store the result in RAM or another suitable location. Wasm's `i32.add` expresses that width in one instruction and does not expose a CPU-style carry flag to later Wasm instructions.

The WAT operand stack is part of the **validation and execution model**. It does not require a RAM access for each instruction; an engine can keep values in native registers. It is not the 6502 hardware stack where `JSR` saves return addresses; the `ADC` above does not use that stack. The registers in these snippets are illustrative choices. A real native function must agree with its caller on an ABI, including arguments, results, and which registers must be preserved. In this lab the Wasm export `sumSeconds(i32, i32) -> i32` defines the boundary with JS.

Check the 32-bit Wasm result directly:

```sh
node --input-type=module -e '
  import { readFileSync } from "node:fs";
  const { instance } = await WebAssembly.instantiate(readFileSync("build/duration.wasm"), {});
  console.log(instance.exports.sumSeconds(255, 1));
'
# Expected output: 256
```

For the instruction details see [Intel: ADD](https://www.intel.com/content/www/us/en/developer/articles/technical/intel-sdm.html), [Motorola: MOVEQ / ADD](https://www.nxp.com/docs/en/reference-manual/M68000PRM.pdf), and [MOS Technology: ADC / CLC / CLD](https://www.bitsavers.org/components/mosTechnology/6500-50A_MCS6500pgmManJan76.pdf). The excerpts were checked in separate test wrappers using Rosetta (x86-64), QEMU (68000), and sim65 (6502). None of those tools is needed for the lab’s `make test`. An ARM64 Mac does not execute these instruction sets directly.

### ✅ Checkpoint

- [ ] What happens to 3 + 4 if `C` is already 1 before `ADC #$04`? Hint: `ADC` computes 3 + 4 + 1.
- [ ] What breaks if you insert `CLC` after `TAX` in the two-byte example? The low byte stays zero, but it loses the carry into the high byte, giving 0 instead of 256.

### STEP 3: Track two CI jobs using one Module

```sh
node observe.mjs
# Expected output:
# imports: none; exports: sumSeconds
# Build 3s + Test 4s = 7s
# host.onElapsed absent: LinkError
# host observed: job A=3,7 job B=2
# 7 / 2 = 3 (whole seconds); no samples (0 / 0): RuntimeError
```

In the [complete host program](assets/wasm/core/observe.mjs), `WebAssembly.compile(bytes)` returns a reusable **Module**. Instantiation makes **exports** available to call through `instance.exports`. Our first function, `sumSeconds`, requires no imports and retains no timings.

Compare the [complete pipeline.wat](assets/wasm/core/pipeline.wat). It keeps the total seconds and the number of recorded stages in mutable globals. After each new stage it passes the updated total to an **import**, `host.onElapsed`. The host makes two **Instances** from one Module and records each job’s notifications in a separate array. Job B starts at zero even after Job A reaches seven seconds, because each instance has its own internally defined globals. This differs from a design that explicitly imports shared state.

### ✅ Checkpoint

- [ ] Job A reports `3,7` and job B reports `2`, so their totals don’t mix.
- [ ] Which side implements `host.onElapsed`? WAT declares it, JS implements it. The module didn't print directly to the terminal.

### STEP 4: Distinguish a type error from a runtime trap

```sh
make -s test
# Expected output (last line): bad-stack.wat: rejected (type mismatch)
cat build/bad-stack.log
# Expected output (excerpt): type mismatch in i32.add
```

Identify **when** each failure happens. The test checks all three cases:

| Phase         | Example from this lab                                                                                        | Observation                                                                                                             |
| ------------- | ------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------- |
| Validation    | [bad-stack.wat](assets/wasm/core/bad-stack.wat) passes an `i32` and an `f32` to `i32.add`.                   | WABT rejects the type mismatch. Nothing runs.                                                                           |
| Instantiation | Pass `{ host: {} }` to the valid pipeline module.                                                            | The required function is missing. JS reports a `LinkError`.                                                             |
| Execution     | Ask the valid function to divide the total duration by the number of recorded stages using integer division. | Job A averages 3 whole seconds. A job with no recorded stages traps on division by zero, producing a JS `RuntimeError`. |

### ✅ Checkpoint

- [ ] Explain why correctly typed instructions can still trap on some inputs.
- [ ] Where could you handle a job without any samples? The host could display “no timing data” and skip the call. Wasm validation does not know the application’s rules.

## What you learned

- Wasm describes data flow on an operand stack instead of naming CPU registers. With eight-bit addition, use the carry to propagate a larger result into the next byte.
- WAT and the Wasm binary can express the same instructions. A valid binary need not finish normally on every input.
- Reuse a Module; keep internally defined mutable state separate per Instance.
- An export is the host's entry point; an import declares something the module needs from outside.
- These integer-only modules use locals and globals, not [linear memory](glossary_en.md#wasm-linear-memory). To pass a string, for example, the host could write UTF-8 bytes to the module’s exported memory and pass the byte offset and byte length to a Wasm function. Both sides must agree on the encoding and which byte range to use.
- Continue to [Run the same Wasm in a browser](wasm_browser_en.md). Keep `build/duration.wasm` if continuing. To resume, verify that `make -s test` passes in this directory.

## Troubleshooting

| Symptom                                           | Cause and fix                                                                                 |
| ------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| `wat2wasm: No such file or directory`             | WABT is unavailable. Run `make tools` in this directory and retry `make build`.               |
| Node.js reports `ENOENT`                          | The `build/*.wasm` inputs do not exist. Run `make build` before `node observe.mjs`.           |
| Disassembly shows `0` rather than `$buildSeconds` | Parameter names are not required for execution. Compare the parameter order and instructions. |

## Cleanup

After the next lab, run this in the core directory. It removes only generated output and the optional local WABT installation.

```sh
make clean
# Expected result: build/ is gone. The WAT and JS sources remain.
```

## References

- [WebAssembly Core Specification](https://webassembly.github.io/spec/core/)
- [W3C: WebAssembly JavaScript Interface](https://www.w3.org/TR/wasm-js-api-2/)
- [WebAssembly Binary Toolkit (WABT)](https://github.com/WebAssembly/wabt)
