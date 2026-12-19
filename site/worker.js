// Runs the Go checker (check.wasm) off the main thread, so a big board
// cannot freeze the page.
"use strict";
importScripts("wasm_exec.js");

const ready = (async () => {
  const go = new Go();
  const res = await fetch("check.wasm");
  if (!res.ok) throw new Error("could not load the checker (" + res.status + ")");
  let inst;
  try {
    inst = (await WebAssembly.instantiateStreaming(res.clone(), go.importObject)).instance;
  } catch {
    inst = (await WebAssembly.instantiate(await res.arrayBuffer(), go.importObject)).instance;
  }
  go.run(inst);
  return self.stackwatchTechCount;
})();

self.onmessage = async ({ data }) => {
  try {
    const techs = await ready;
    if (data.warm) { postMessage({ id: data.id, techs }); return; }
    const out = JSON.parse(self.stackwatchReport(data.ats, data.board, data.company, data.body));
    postMessage({ id: data.id, techs, ...out });
  } catch (e) {
    postMessage({ id: data.id, error: String(e && e.message || e) });
  }
};
