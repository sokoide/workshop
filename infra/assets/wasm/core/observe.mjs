import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const load = async name => {
  const bytes = await readFile(new URL(`./build/${name}.wasm`, import.meta.url));
  assert.ok(WebAssembly.validate(bytes));
  return WebAssembly.compile(bytes);
};

const durationModule = await load('duration');
assert.deepEqual(WebAssembly.Module.imports(durationModule), []);
assert.deepEqual(WebAssembly.Module.exports(durationModule), [{ name: 'sumSeconds', kind: 'function' }]);
const { exports: { sumSeconds } } = await WebAssembly.instantiate(durationModule, {});
assert.equal(sumSeconds(3, 4), 7);
assert.equal(sumSeconds(2147483647, 1), -2147483648);
console.log('imports: none; exports: sumSeconds');
console.log(`Build 3s + Test 4s = ${sumSeconds(3, 4)}s`);

const pipeline = await load('pipeline');
assert.deepEqual(WebAssembly.Module.imports(pipeline), [{ module: 'host', name: 'onElapsed', kind: 'function' }]);
await assert.rejects(WebAssembly.instantiate(pipeline, { host: {} }), WebAssembly.LinkError);
console.log('host.onElapsed absent: LinkError');
async function openJob() {
  const elapsed = [];
  const imports = { host: { onElapsed: n => elapsed.push(n) } };
  const { exports: api } = await WebAssembly.instantiate(pipeline, imports);
  return { api, elapsed };
}
const jobA = await openJob();
const jobB = await openJob();
jobA.api.addStageSeconds(3);
jobA.api.addStageSeconds(4);
jobB.api.addStageSeconds(2);
assert.deepEqual(jobA.elapsed, [3, 7]);
assert.deepEqual(jobB.elapsed, [2]);
console.log(`host observed: job A=${jobA.elapsed.join(',')} job B=${jobB.elapsed.join(',')}`);
assert.equal(jobA.api.averageStageSeconds(), 3);
assert.equal(jobB.api.averageStageSeconds(), 2);
const emptyJob = await openJob();
assert.throws(() => emptyJob.api.averageStageSeconds(), WebAssembly.RuntimeError);
console.log('7 / 2 = 3 (whole seconds); no samples (0 / 0): RuntimeError');
