// Trusted workshop module only; node:wasi is not an isolation boundary.
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";
import { WASI } from "node:wasi";

const args = process.argv.slice(2);
const withTimings = args[0] === "--timings";
if (withTimings) args.shift();

const wasi = new WASI({
  version: "preview1",
  args: ["duration", ...args],
  env: {},
  preopens: withTimings ? { "/timings": resolve("build/timings") } : {},
  returnOnExit: true,
});
const bytes = await readFile(new URL("./build/duration.wasm", import.meta.url));
const { instance } = await WebAssembly.instantiate(bytes, wasi.getImportObject());
process.exitCode = wasi.start(instance);
