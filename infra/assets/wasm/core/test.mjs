import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

import { execFileSync } from "node:child_process";
import { pipeline, openJob } from "./pipeline.mjs";

const run = (...args) =>
  execFileSync(process.execPath, args, { encoding: "utf8" });
assert.equal(run("sum.mjs", "6", "4"), "10\n");
assert.equal(run("sum.mjs", "255", "1"), "256\n");
assert.equal(run("sum.mjs", "2147483647", "1"), "-2147483648\n");
assert.equal(run("observe.mjs"), "A: 3\nB: 2\nA: 7\nA average: 3\n");

const bytes = await readFile("build/duration.wasm");
assert.ok(WebAssembly.validate(bytes));
const durationModule = await WebAssembly.compile(bytes);
assert.deepEqual(WebAssembly.Module.imports(durationModule), []);
assert.deepEqual(WebAssembly.Module.exports(durationModule), [
  { name: "sumSeconds", kind: "function" }
]);
const {
  exports: { sumSeconds }
} = await WebAssembly.instantiate(durationModule, {});
assert.equal(sumSeconds(3, 4), 7);
assert.equal(sumSeconds(2147483647, 1), -2147483648);
console.log("imports: none; exports: sumSeconds");
console.log(`Build 3s + Test 4s = ${sumSeconds(3, 4)}s`);

assert.deepEqual(WebAssembly.Module.imports(pipeline), [
  { module: "host", name: "onElapsed", kind: "function" }
]);
await assert.rejects(
  WebAssembly.instantiate(pipeline, { host: {} }),
  WebAssembly.LinkError
);
console.log("host.onElapsed absent: LinkError");
const a = [],
  b = [];
const jobA = await openJob((n) => a.push(n));
const jobB = await openJob((n) => b.push(n));
jobA.addStageSeconds(3);
jobB.addStageSeconds(2);
jobA.addStageSeconds(4);
assert.deepEqual(a, [3, 7]);
assert.deepEqual(b, [2]);
assert.equal(jobA.averageStageSeconds(), 3);
assert.equal(jobB.averageStageSeconds(), 2);
const empty = await openJob(() => {});
assert.throws(() => empty.averageStageSeconds(), WebAssembly.RuntimeError);
console.log("no samples (0 / 0): RuntimeError");
