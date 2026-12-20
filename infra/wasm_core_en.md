# WebAssembly lab 1: Build a Wasm function to add CI stage durations

> **⏱️ Estimated Time**: Approx. 30 minutes (5 minutes setup, 25 minutes hands-on)
> **🎯 Level**: Beginner
> **💻 Environment**: macOS or Linux, Node.js 22+, GNU Make, WABT
>
> **💡 Glossary**: [WebAssembly](glossary_en.md#wasm), [WAT](glossary_en.md#wat), [imports and exports](glossary_en.md#wasm-imports-exports)

## Goal

Build takes 3 seconds and Test takes 4. Run them back to back and you wait 7 seconds. Start both together and you wait 4. Use WebAssembly (Wasm) to compute the **sequential total**, then see whether two jobs using the same code mix up their totals.

## Prerequisites

Use Node.js 22+ with npm and GNU Make 3.81+. Start at the repository root and keep the same terminal. `make tools` installs WABT 1.0.39 under `build/tools` and needs a network connection for the first download. Skip it if you have `wat2wasm` and `wasm2wat`.

## Steps

### STEP 1: Get your first seven seconds

```sh
cd infra/assets/wasm/core
make tools
make build
node sum.mjs 3 4
# Output: 7
node sum.mjs 6 4
# Output: 10
```

`make build` runs `wat2wasm` to turn the text in [duration.wat](assets/wasm/core/duration.wat) into `build/duration.wasm`. Here is the entire function.

```wat
(module
  (func (export "sumSeconds") (param $buildSeconds i32) (param $testSeconds i32) (result i32)
    local.get $buildSeconds
    local.get $testSeconds
    i32.add))
```

`param` declares an argument, `result` the return type, and `i32` a 32-bit integer. Find the name exposed by `export` in the host script [sum.mjs](assets/wasm/core/sum.mjs).

```js
const bytes = await readFile("build/duration.wasm");
const { instance } = await WebAssembly.instantiate(bytes, {});
console.log(instance.exports.sumSeconds(...args));
```

`args` holds the two command-line values as numbers, `[3, 4]`. `readFile` reads bytes and `instantiate` creates a runnable instance. The second argument is `{}` because this module requests no external functions or other imports. `...args` passes the numbers as two arguments.

### STEP 2: Trace three instructions and find the limit

```sh
od -An -tx1 -N8 build/duration.wasm
# Output: 00 61 73 6d 01 00 00 00
make -s inspect
```

The first four bytes identify Wasm. The next four give format version 1. `inspect` runs `wasm2wat`. Parameter names can disappear, so follow their indices. For `sumSeconds(3, 4)`, follow the stack of intermediate values. Push and pop at the right end.

| Instruction   | Operand stack afterward | Explanation                                        |
| ------------- | ----------------------- | -------------------------------------------------- |
| Entry         | `[]`                    | The arguments are in locals, not yet on the stack. |
| `local.get 0` | `[3]`                   | Push the first parameter.                          |
| `local.get 1` | `[3, 4]`                | Push the second parameter.                         |
| `i32.add`     | `[7]`                   | Pop two values and push their sum.                 |

The 7 left on the stack becomes the return value. Which of these two sums will JS display as negative?

```sh
node sum.mjs 255 1
node sum.mjs 2147483647 1
```

### ✅ Checkpoint

- [ ] Did you get 256 and −2147483648? `i32.add` keeps the low 32 bits. JS interprets the second result, `0x80000000`, as a signed integer.

### STEP 3: Record stages in order A, B, A

Now [pipeline.wat](assets/wasm/core/pipeline.wat) tracks a running total and count. Will the last A in [observe.mjs](assets/wasm/core/observe.mjs) report 7 or 9?

```js
import { openJob } from "./pipeline.mjs";

const a = await openJob((n) => console.log("A:", n));
const b = await openJob((n) => console.log("B:", n));
a.addStageSeconds(3);
b.addStageSeconds(2);
a.addStageSeconds(4);
console.log("A average:", a.averageStageSeconds());
```

```sh
node observe.mjs
# Output:
# A: 3
# B: 2
# A: 7
# A average: 3
```

[pipeline.mjs](assets/wasm/core/pipeline.mjs) uses `compile(bytes)` once to create a reusable Module. Each `openJob` calls `instantiate` to get an Instance with its own `$elapsed` and `$count` starting at zero. A totals 3 + 4. Unsigned integer division (`i32.div_u`) gives a quotient of 3 for 7 ÷ 2.

JS calls the export `addStageSeconds`. Wasm calls back through the import `host.onElapsed`, passing the total. The JS callback adds the job name and prints it.

**Try it.** Change `b.addStageSeconds(2)` to `a.addStageSeconds(2)` in `observe.mjs` and rerun `node observe.mjs`. A reports 3, 5, 9. The average stays at 3 because 9 ÷ 3 also gives 3. Restore `b` before the next test.

### STEP 4: When did it fail?

```sh
make -s test
# Expected output (last line): bad-stack.wat: rejected (type mismatch)
cat build/bad-stack.log
# Expected output (excerpt): type mismatch in i32.add
```

The [tests](assets/wasm/core/test.mjs) and Makefile check for these three errors. Expect `make` to print their names and exit successfully.

| Phase         | Example from this lab                                                                                        | Observation                                                                                                             |
| ------------- | ------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------- |
| Validation    | [bad-stack.wat](assets/wasm/core/bad-stack.wat) passes an `i32` and an `f32` to `i32.add`.                   | WABT rejects the type mismatch. Nothing runs.                                                                           |
| Instantiation | Pass `{ host: {} }` to the valid pipeline module.                                                            | The required function is missing. JS reports a `LinkError`.                                                             |
| Execution     | Ask the valid function to divide the total duration by the number of recorded stages using integer division. | Job A averages 3 whole seconds. A job with no recorded stages traps on division by zero, producing a JS `RuntimeError`. |

### ✅ Checkpoint

- [ ] Explain why correctly typed instructions can still trap on some inputs.
- [ ] Where could you handle a job without any samples? The host could display “no timing data” and skip the call. Wasm validation does not know the application’s rules.

### Optional: Follow the same addition on a CPU

Read these snippets without running them. The Wasm stack describes data flow. The engine chooses physical storage. Where does each CPU snippet leave the 7?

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

`A:X = $01:$00` gives 256. Insert `CLC` after `TAX` and the high byte loses the carry, giving zero. Wasm’s `i32.add` exposes no carry flag. Try the [8086 lab](../software/8086_en.md) to work with registers.

## What you learned

- `local.get` pushes a value. `i32.add` consumes two and pushes their sum. These integer examples need no [linear memory](glossary_en.md#wasm-linear-memory).
- A Module holds code. Each Instance here has its own state. JS calls an export and Wasm calls back through an import.
- Keep `build/duration.wasm` for [the browser lab](wasm_browser_en.md). Open a new terminal at the repository root.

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
- [Intel: ADD](https://www.intel.com/content/www/us/en/developer/articles/technical/intel-sdm.html), [Motorola: MOVEQ / ADD](https://www.nxp.com/docs/en/reference-manual/M68000PRM.pdf), and [MOS Technology: ADC / CLC / CLD](https://www.bitsavers.org/components/mosTechnology/6500-50A_MCS6500pgmManJan76.pdf)
