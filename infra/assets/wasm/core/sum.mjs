import { readFile } from "node:fs/promises";

const args = process.argv
  .slice(2)
  .map((s) => (/^\d+$/.test(s) ? Number(s) : NaN));
if (args.length !== 2 || !args.every((n) => n <= 2147483647)) {
  console.error(
    "Usage: node sum.mjs BUILD TEST (whole seconds, 0..2147483647)"
  );
  process.exit(1);
}

const bytes = await readFile("build/duration.wasm");
const { instance } = await WebAssembly.instantiate(bytes, {});
console.log(instance.exports.sumSeconds(...args));
