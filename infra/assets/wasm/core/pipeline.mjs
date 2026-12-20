import { readFile } from "node:fs/promises";

const bytes = await readFile("build/pipeline.wasm");
export const pipeline = await WebAssembly.compile(bytes);

export async function openJob(onElapsed) {
  const instance = await WebAssembly.instantiate(pipeline, {
    host: { onElapsed }
  });
  return instance.exports;
}
