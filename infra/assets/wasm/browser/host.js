// This key belongs only to this workshop. Never clear all storage for an origin.
const key = "workshop.wasm.ci-timing.v1";
const $ = (id) => document.getElementById(id);
const valid = (n) => Number.isInteger(n) && n >= 0 && n <= 99;

const inputs = () => [$("build").valueAsNumber, $("test").valueAsNumber];

async function start() {
  const response = await fetch("../core/build/duration.wasm");
  if (!response.ok) throw new Error(`HTTP ${response.status} for duration.wasm`);
  const type = response.headers.get("Content-Type");
  if (type?.toLowerCase() !== "application/wasm") {
    throw new Error(`duration.wasm needs Content-Type: application/wasm; received ${type}`);
  }
  const { module, instance } = await WebAssembly.instantiateStreaming(response, {});
  const sumSeconds = instance.exports.sumSeconds;
  if (typeof sumSeconds !== "function") throw new Error("Expected function export: sumSeconds");
  $("module").textContent = `Ready · imports: ${WebAssembly.Module.imports(module).length} · export: sumSeconds`;
  const draw = ([build, test]) => {
    const budgetSeconds = Number($("limit").value);
    const total = sumSeconds(build, test);
    $("total").textContent = `${total} s`;
    $("budget").textContent = total > budgetSeconds ? "Over budget" : "Within budget";
  };
  $("timing").onsubmit = (event) => {
    event.preventDefault();
    draw(inputs());
    $("notice").textContent = "Calculated; no save performed.";
  };
  $("timing").oninput = () => {
    $("total").textContent = "—";
    $("budget").textContent = "—";
    $("notice").textContent = "";
  };
  bindStorage(draw);
  $("controls").disabled = false;
}

function bindStorage(draw) {
  // Browser policy/quota and invalid saved data should not disable Calculate.
  const storageAction = (action) => () => {
    try { action(); }
    catch (err) { $("notice").textContent = `Storage: ${err.message}`; }
  };
  $("save").onclick = storageAction(() => {
    if (!$("timing").reportValidity()) return;
    localStorage.setItem(key, JSON.stringify(inputs()));
    $("notice").textContent = "Saved inputs.";
  });
  $("restore").onclick = storageAction(() => {
    const raw = localStorage.getItem(key);
    if (raw === null) { $("notice").textContent = "No saved inputs."; return; }
    const values = JSON.parse(raw);
    if (!Array.isArray(values) || values.length !== 2 || !values.every(valid)) {
      throw new Error("Invalid saved inputs. Use Forget saved inputs.");
    }
    [$("build").value, $("test").value] = values;
    draw(values);
    $("notice").textContent = "Restored inputs; total recalculated.";
  });
  $("forget").onclick = storageAction(() => {
    localStorage.removeItem(key);
    $("notice").textContent = "Removed this lab’s saved inputs.";
  });
}

start().catch((err) => { $("module").textContent = `Cannot start: ${err.message}`; });
