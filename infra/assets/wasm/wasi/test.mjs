// The test workspace never touches the reader's save file.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const host = fileURLToPath(new URL("./host.mjs", import.meta.url));
const cwd = mkdtempSync(join(tmpdir(), "wasi-duration-"));
function run(args, input = "") {
  const result = spawnSync(process.execPath, [host, ...args], { cwd, input, encoding: "utf8" });
  if (result.error) throw result.error;
  return result;
}
function success(args, input, expected) {
  const res = run(args, input);
  assert.equal(res.status, 0, res.stderr);
  assert.equal(res.stdout, expected);
}
function failure(args, input, pattern) {
  const res = run(args, input);
  assert.equal(res.status, 1, res.stderr);
  assert.equal(res.stdout, "");
  assert.match(res.stderr, pattern);
}

try {
  mkdirSync(join(cwd, "build", "timings"), { recursive: true });
  success(["sum"], "3 4\n", "7\n");
  success(["sum"], "65535 65535", "131070\n");
  for (const input of ["1 x", "3", "1 2 3", "-1 4", "65536 1", "1 2" + " ".repeat(126)]) {
    failure(["sum"], input, /expected two durations in whole seconds/);
  }
  failure(["save"], "3 4\n", /cannot save \/timings\/last\.txt/);
  success(["--timings", "save"], "3 4\n", "7\n");
  assert.equal(readFileSync(join(cwd, "build", "timings", "last.txt"), "utf8"), "7\n");
  success(["sum"], "6 4", "10\n");
  failure(["load"], "", /cannot load \/timings\/last\.txt/);
  success(["--timings", "load"], "", "7\n");
  console.log("PASS: stdin, save, preopen off/on, and reload in a fresh instance");
} finally {
  rmSync(cwd, { recursive: true, force: true });
}
