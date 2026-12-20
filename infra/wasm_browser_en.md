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

- Open two terminals at the repository root. Use Python 3.9+, Make, curl and a recent Chrome or Firefox.
- Starting here? Use Node.js 22+ with npm and run `make -C infra/assets/wasm/core tools` in terminal A. Skip this if you kept the build from Part 1.
- [index.html](assets/wasm/browser/index.html) supplies the form. [host.js](assets/wasm/browser/host.js) connects it to Wasm and storage.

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

On the same machine, open [http://127.0.0.1:8765/browser/](http://127.0.0.1:8765/browser/) in a browser. The page passes the HTTP response to `WebAssembly.instantiateStreaming(response, {})`. The engine can start compiling before the download finishes. The result contains a compiled `module` and its `instance`. Call exported functions through `instance.exports`. The correct file extension alone is insufficient: the server must send the right MIME type.

### ✅ Checkpoint

- [ ] The page shows `Ready · imports: 0 · export: sumSeconds`.
- [ ] Why is an empty import object (`{}`) enough? (Hint: [duration.wat](assets/wasm/core/duration.wat) only adds two numbers and does not call a host function.)

### STEP 2: Get under budget without changing the total

Keep Test at **4**. Set Build and Budget for each row, then press **Calculate**. Predict what will change in the last row.

| Build | Budget | Total | Verdict       |
| ----- | ------ | ----- | ------------- |
| 3     | 10     | 7 s   | Within budget |
| 6     | 10     | 10 s  | Within budget |
| 7     | 10     | 11 s  | Over budget   |
| 8     | 10     | 12 s  | Over budget   |
| 8     | 12     | 12 s  | Within budget |

In `draw` in `host.js`, `$` looks up a page element by ID and `sumSeconds` refers to `instance.exports.sumSeconds`.

```js
const budgetSeconds = Number($("limit").value);
const total = sumSeconds(build, test);
$("total").textContent = `${total} s`;
$("budget").textContent =
  total > budgetSeconds ? "Over budget" : "Within budget";
```

Only Build and Test reach Wasm. JS converts the selected budget to a number and compares with `>`, so equality passes.

### ✅ Checkpoint

- [ ] Enter **3.5** for Build. The result clears and calculation is blocked. In `index.html`, `min="0" max="99" step="1"` requires whole seconds.
- [ ] Reset Build to **8** and Budget to **10**. What will the dashboard save for this 12-second run?

### STEP 3: Compare saved state across reloads and origins

1. Click **Forget saved inputs**, **Calculate**, then **Restore inputs**. You still see `No saved inputs.`
2. Click **Save inputs**, change Build to **1** and reload. Select Budget **12**, then click **Restore inputs**. Build returns to **8** and you get **12 s**, **Within budget**. Only `[8,4]` was saved. The current budget decides the verdict.
3. Run this in terminal B. Open [port 8766](http://127.0.0.1:8766/browser/) in another tab of the same browser. On a fresh origin **Restore inputs** reports `No saved inputs.` The tab on 8765 can still restore the values.

```sh
python3 -m http.server 8766 --bind 127.0.0.1 --directory infra/assets/wasm
# Expected output: the same assets are now also served on port 8766
```

No file is written to the server. Host JS writes the string `[8,4]` under the browser's `localStorage` key `workshop.wasm.ci-timing.v1`. For top-level pages in the same browser profile, the saved value remains available across reloads at the same scheme, hostname, and port. Clearing site data removes it, and browser settings can prevent storage. The browser did not automatically persist Wasm memory or files.

### ✅ Checkpoint

- [ ] The first tab restored **12 s**; the identical page on another port did not see the save.
- [ ] How would you move the inputs to another device? (Example: add a JSON download and a restore-from-file action in the host; neither is needed for this lab.)

## What you learned

- Wasm returns the sum. JS handles the verdict and storage. Changing the budget requires no Wasm rebuild.
- In [Part 3](wasi_en.md), save to a file and discover why the same command can sometimes read it and sometimes fail.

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
