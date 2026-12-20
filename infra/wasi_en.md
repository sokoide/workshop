# WebAssembly 3/3: Save CI stage timings with a WASI command

> **⏱️ Estimated Time**: 20 minutes (5 to build, 15 to experiment)
> **🎯 Level**: Intermediate
> **💻 Environment**: macOS or Linux (or WSL2), Go 1.21+, Node.js 22+, Make 3.81+
>
> **💡 Glossary**: [Wasm](glossary_en.md#wasm), [WASI](glossary_en.md#wasi), [preopen](glossary_en.md#wasi-preopen)

## Goal

Build takes 3 seconds and Test takes 4, so those sequential CI stages take 7 seconds together. If the stages run in parallel, their sum is not the wall-clock duration. Can a WASI command recover the total after it exits? Save it once, then run **the same module** twice, changing only whether the host hands it a directory at startup.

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

### STEP 1: Build for the interface, not for your OS

```sh
cd infra/assets/wasm/wasi
make
printf '3 4\n' | node host.mjs sum
# Expected output: 7 (Node may also print an ExperimentalWarning on stderr)
```

`make` runs `GOOS=wasip1 GOARCH=wasm go build -trimpath -o build/duration.wasm .`. The [guest](assets/wasm/wasi/main.go) reads the Build and Test durations from stdin as two whole numbers of seconds and writes their sum to stdout. The [host](assets/wasm/wasi/host.mjs) supplies the guest's imports under `wasi_snapshot_preview1`, starts the command, and returns its exit code to your shell. No directory is needed to use these streams.

### ✅ Checkpoint

- [ ] Predict the result for inputs `0 4` before trying them. Does the module need rebuilding? (No: input is passed at run time.)

### STEP 2: Save the total to a directory the host grants

```sh
mkdir -p build/timings
printf '3 4\n' | node host.mjs --timings save
# Expected output: 7
cat build/timings/last.txt
# Expected output: 7
```

`--timings` is an option of **this host script**, not a Node or WASI flag. It gives the guest a handle for a directory (a _preopen_): the guest calls it `/timings`, while the host maps it to `build/timings` in the current directory. The command writes only `last.txt` there; repeating `save` replaces that practice file. Grant only a dedicated directory, not your checkout or home.

### ✅ Checkpoint

- [ ] Locate the file after Node has exited. The saved number is on the host filesystem, not inside `duration.wasm` or the instance's linear memory.

### STEP 3: Restart twice with and without the directory

```sh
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

- **Portable interface, not an OS image.** A system VM boots a guest OS; a typical Linux container shares a Linux kernel. Here an engine executes Wasm and a host implements the requested imports. A Linux binary or arbitrary Linux system call won't automatically work. See [Container runtimes](container_runtime_en.md).
- **Match the ABI** (the agreement on how the binary calls its host). Go's `wasip1` produces a core module using WASI 0.1/Preview 1. WASI 0.2 describes interfaces with WIT and uses the Component Model. A file named `.wasm` alone doesn't tell you which one it is. This lab is not a component.
- **The host supplies persistence.** A preopen maps an actual directory here. In a browser, WASI alone provides neither the DOM nor `localStorage`. A web app needs host code to load/save data, for example a JavaScript bridge to IndexedDB. A WASI adapter backed only by memory would lose its files at reload. Compare [the browser host](wasm_browser_en.md).
- **Scope of this experiment:** This is normal use of a trusted guest. The Node documentation explicitly says not to rely on `node:wasi` to isolate untrusted code.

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
