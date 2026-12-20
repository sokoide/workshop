# WebAssembly 3/3: Save CI stage timings with a WASI command

> **⏱️ Estimated Time**: 20 minutes (5 to build, 15 to experiment)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux (or WSL2), Go 1.21+, Node.js 22+, Make 3.81+
>
> **💡 Glossary**: [Wasm](glossary_en.md#wasm), [WASI](glossary_en.md#wasi), [preopen](glossary_en.md#wasi-preopen)

## Goal

Save the total for two sequential CI stages, Build (3 seconds) and Test (4 seconds). Why can `cat` read the file when the program that wrote it cannot? Change one launch option to find out.

```mermaid
flowchart LR
    Guest["Go guest: /timings/last.txt"] -->|WASI Preview 1 file operation| Host["Node host: preopens"]
    Host -->|no mapping| Error["load fails"]
    Host -->|map /timings| File["host file: build/timings/last.txt"]
```

## Prerequisites

- Start at the repository root in one POSIX shell. Use the same shell for all steps.
- Go 1.21 or later supports the target used here. Node.js 22+ supplies the WASI runtime; no npm modules, container, Wasmtime installation, or cloud account needed.
- [Part 1: Wasm core](wasm_core_en.md) and [Part 2: browser](wasm_browser_en.md) provide context. You don't need their build products. This time we compile a **command** with standard I/O, not a function exported for a browser.

## Steps

### STEP 1: Get seven seconds from standard input

```sh
cd infra/assets/wasm/wasi
make
printf '3 4\n' | node host.mjs sum
# Output: 7
printf '0 4\n' | node host.mjs sum
# Output: 4
```

`make` builds [main.go](assets/wasm/wasi/main.go) for WASI Preview 1 with `GOOS=wasip1 GOARCH=wasm`. This `duration.wasm` shares a filename with Part 1 but contains a separate Go command.

1. `printf` sends two integers to standard input. Each is 0–65535 seconds, with a 128-byte limit for the entire input.
2. Node’s [host.mjs](assets/wasm/wasi/host.mjs) supplies I/O functions via `wasi.getImportObject()` and runs the guest with `wasi.start(instance)`.
3. Go’s `readTotal` adds the numbers. `sum` prints the result on stdout. Node may print an `ExperimentalWarning` on stderr.

### ✅ Checkpoint

- [ ] Changing the input worked without a rebuild or directory access. Will `save` work too?

### STEP 2: Find out why the write fails

```sh
mkdir -p build/timings
printf '3 4\n' | node host.mjs save || printf 'exit=%s\n' "$?"
# Output: cannot save /timings/last.txt: ... exit=1
printf '3 4\n' | node host.mjs --timings save
# Output: 7
cat build/timings/last.txt
# Output: 7
```

The directory exists in both runs. Our host script grants the guest a directory at startup only when you pass `--timings`. This is a **preopen**.

```js
preopens: withTimings ? { "/timings": resolve("build/timings") } : {},
```

Go calls `os.WriteFile` on `/timings/last.txt`. On the host that is `build/timings/last.txt`. Every `save` overwrites this file. Use a dedicated practice directory.

### ✅ Checkpoint

- [ ] Next, use `sum` to get 10 seconds. Will `load` return 7 or 10?

### STEP 3: Restart twice with and without the directory

```sh
printf '6 4\n' | node host.mjs sum
# Output: 10
node host.mjs load || printf 'exit=%s\n' "$?"
# Expected output: cannot load /timings/last.txt: ... then exit=1
node host.mjs --timings load
# Expected output: 7
make test
# Expected output (last line): PASS: stdin, save, preopen off/on, and reload in a fresh instance
```

Each `node` invocation starts a fresh instance. The first `load` fails **although the host file exists**. The second can read that very file because the host supplied the mapping again. The test repeats this experiment in its own temporary directory, without changing your saved total.

### ✅ Checkpoint

- [ ] Which change makes the first `load` succeed: rebuilding, creating another host file, or granting the directory again? Explain the difference between a file existing and the guest being able to name it.

## What you learned

- `sum` only prints. `save` also writes. The last saved 7 lives in a host file, so a new instance with the same mapping can read it.
- The [browser lab](wasm_browser_en.md) saved two inputs per origin. This command saves one total in a file. The host supplies storage in both cases.
- Go’s `wasip1` expects WASI Preview 1 functions. Run only trusted modules here. `node:wasi` cannot safely isolate untrusted code.

## Troubleshooting

| Symptom                                                       | What to check                                                                                                                                         |
| ------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| Node prints `ExperimentalWarning` and then `7`                | This is a warning about the Node API on stderr. The duration is on stdout.                                                                            |
| `--timings load` fails                                        | Run from the asset directory. Create `build/timings`, run Step 2's `save`, then try again with `--timings` **before** `load`.                         |
| `load` without a mapping reports `Bad file number` or similar | The directory was not passed to the guest. The exact host error varies; the relevant observations are the nonzero exit and the successful mapped run. |

## Cleanup

```sh
make clean
rmdir build/timings build
# Expected output: generated duration.wasm and practice save removed; no service to stop
```

`rmdir` removes only empty directories and leaves other work intact.

## References

- [Go: WASI support and the wasip1 target](https://go.dev/blog/wasi)
- [Node.js: WASI, preopens, and implementation limitations](https://nodejs.org/api/wasi.html)
- [WASI releases: modules versus components](https://wasi.dev/releases)
