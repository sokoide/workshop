# Wasm in the Browser: A CI Timing Dashboard (2/3)

> **⏱️ Estimated Time**: Approx. 25 minutes (5 setup, 20 hands-on)
> **🎯 Level**: Beginner
> **💻 Environment**: macOS or Linux, Python 3.9+, a modern browser
>
> **💡 Glossary**: [Wasm imports and exports](glossary_en.md#wasm-imports-exports), [web origin](glossary_en.md#web-origin)

## Goal

Build a local dashboard for continuous integration (CI) without changing the Wasm function from [Part 1](wasm_core_en.md). Calculate total time for sequential Build and Test steps, compare it with a 10-second budget, and predict what survives a reload.

```mermaid
flowchart LR
    H["HTTP server"] -->|"duration.wasm"| J["Browser JavaScript"]
    J -->|"sumSeconds(3, 4)"| W["Wasm instance"]
    W -->|"7"| J
    J -->|"total + budget verdict"| D["DOM"]
    J <-->|"explicit save and restore"| L["localStorage"]
```

## Prerequisites

- Build `duration.wasm` in Part 1, or follow its tool setup before starting here.
- Python 3.9+, Make, curl, and a browser supporting the WebAssembly streaming API and Web Storage (e.g., Chromium 158). No cloud resources or accounts.
- Run shell commands from the repository root. Complete files: [index.html](assets/wasm/browser/index.html) and [host.js](assets/wasm/browser/host.js).

## Steps

### STEP 1: Serve the module over HTTP

In terminal A, start the server and leave it running. It serves only the lab directory and listens only on the local machine.

```sh
make -C infra/assets/wasm/core build
python3 -m http.server 8765 --bind 127.0.0.1 --directory infra/assets/wasm
# Expected output: listening on 127.0.0.1, port 8765
```

In terminal B, inspect the response that the browser will receive.

```sh
curl -sI http://127.0.0.1:8765/core/build/duration.wasm
# Expected output: 200 OK and Content-type: application/wasm
```

On the same machine, open `http://127.0.0.1:8765/browser/` in a browser. The page passes the HTTP response to `WebAssembly.instantiateStreaming(response, {})`. The engine can start compiling before the download finishes. The result contains a compiled `module` and its `instance`. Call exported functions through `instance.exports`. The correct file extension alone is insufficient: the server must send the right MIME type.

### ✅ Checkpoint

- [ ] The page shows `Ready · imports: 0 · export: sumSeconds`.
- [ ] Why is an empty import object (`{}`) enough? (Hint: [duration.wat](assets/wasm/core/duration.wat) only adds two numbers and does not call a host function.)

### STEP 2: Calculate sequential CI duration and compare with the budget

Keep **Build (s)** at **3** and **Test (s)** at **4**, then press **Calculate**. The total is **7 s** and the verdict is **Within budget**. Change Build to **8**: both results clear; the next calculation shows **12 s** and **Over budget**. This excerpt shows the division between guest computation and host policy:

```js
const { instance } = await WebAssembly.instantiateStreaming(response, {});
const total = instance.exports.sumSeconds(8, 4);
document.querySelector("#total").textContent = `${total} s`;
document.querySelector("#budget").textContent =
  total > budgetSeconds ? "Over budget" : "Within budget";
```

The signature is `(i32, i32) -> i32`. JS numbers are converted to i32 arguments, and the result comes back as a number. That signature does not express this lab’s rule “whole seconds from 0 to 99 per step.” HTML and host JS validate inputs and update the page. The 10-second budget is a dashboard policy, not hard-coded into Wasm. Adding the two durations measures elapsed time only for consecutive steps with no gap or overhead; overlapping steps do not add up to wall time.

### ✅ Checkpoint

- [ ] **8 s + 4 s = 12 s** is over budget. Entering **3.5** clears both results and prevents calculation.
- [ ] If you raise the policy from 10 s to 12 s, does the Wasm file change? (No. At 12 s, the same total is now within budget.)

### STEP 3: Compare saved state across reloads and origins

1. Click **Forget saved inputs**, then **Restore inputs**: the page reports `No saved inputs.` Enter **8** in Build and **4** in Test, then press **Calculate**. There is still nothing to restore.
2. Press **Save inputs**, then change Build to **1**. Reload and press **Restore inputs**. You get the saved **8**, not the last edit, and Wasm recalculates the total of **12 s**.
3. In terminal B, start the following server. Open `http://127.0.0.1:8766/browser/` in a new tab in the same browser. On a previously unused origin, **Restore inputs** reports `No saved inputs.` The original tab on 8765 can still restore its inputs.

```sh
python3 -m http.server 8766 --bind 127.0.0.1 --directory infra/assets/wasm
# Expected output: the same assets are now also served on port 8766
```

No file is written to the server. Host JS writes the string `[8,4]` under the browser's `localStorage` key `workshop.wasm.ci-timing.v1`. For top-level pages in the same browser profile, the saved value remains available across reloads at the same scheme, hostname, and port. Clearing site data removes it, and browser settings can prevent storage. The browser did not automatically persist Wasm memory or files.

### ✅ Checkpoint

- [ ] The first tab restored **12 s**; the identical page on another port did not see the save.
- [ ] How would you move the inputs to another device? (Example: add a JSON download and a restore-from-file action in the host; neither is needed for this lab.)

## What you learned

- Wasm returns the total; the host owns the budget rule, UI, and storage. Synchronous Web Storage is enough for two input values. For a larger local history of CI runs, consider asynchronous IndexedDB.
- A `.wasm` suffix says nothing about the required host contract. For example, an ordinary Go `GOOS=js GOARCH=wasm` program uses `wasm_exec.js` from the same Go release. Typically it needs `go.importObject` and starts via `go.run(instance)`, not an empty import object and an exported `sumSeconds`.
- [Part 3: WASI](wasi_en.md) switches from a browser to a command runtime with an explicitly granted directory. Using WASI does not, by itself, provide browser storage.

## Troubleshooting

| Symptom                                | Cause and fix                                                                                                                                                    |
| -------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `HTTP 404 for duration.wasm`           | Check the Part 1 build and server root. Use the HTTP URL above, not a double-clicked HTML file.                                                                  |
| `needs Content-Type: application/wasm` | Inspect response headers and configure the server's `.wasm` MIME mapping as `application/wasm`. Check that it is not returning an HTML fallback with status 200. |
| No timing result after reloading       | Restore is explicit. Use **Restore inputs** in the same profile and origin. **Calculate** still works if storage is blocked.                                     |
| Port in use                            | Pick two free ports and replace them in both the commands and URLs.                                                                                              |

## Cleanup

Click **Forget saved inputs** on each origin you used. Only this lab's key is removed. Stop each server with **Ctrl+C**. To resume instead, keep the built module, restart on the same port, and click **Restore inputs**. When you no longer need Part 1's generated files either:

```sh
make -C infra/assets/wasm/core clean
# Expected output: only core/build/ (including locally installed tools) is removed
```

## References

- [W3C: WebAssembly Web API](https://www.w3.org/TR/wasm-web-api-2/)
- [WHATWG: Web Storage](https://html.spec.whatwg.org/multipage/webstorage.html)
- [Go Wiki: WebAssembly](https://go.dev/wiki/WebAssembly)
