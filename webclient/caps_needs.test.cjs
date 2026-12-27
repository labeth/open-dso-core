// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The controls of a part that the scope lacks are off, with the scope's reason:
// the FPGA stack, the gap-free roll, the zone trigger. Run by TestNodeJS.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs"), vm = require("node:vm");
const html = fs.readFileSync("ui.html", "utf8");
const els = {};
for (const id of ["srFpga", "srFpgaN", "srFpgaMatch", "srFpgaPts", "srFpgaTol", "zmDraw", "zmTrig", "rollStream"]) {
  assert.ok(html.includes(`id="${id}"`), id + " is on the page");
  els["#" + id] = { title: "own title", disabled: false };
}
els['#rollStream > button[data-value="1"]'] = { title: "", disabled: false };
const c = {
  // TRLC-LINKS: REQ-DSO-313
  $: (id) => els["#" + id], document: {
  // TRLC-LINKS: REQ-DSO-313
  querySelectorAll: (sel) => sel.split(", ").map((s) => { assert.ok(els[s], s); return els[s]; }) } };
vm.createContext(c);
vm.runInContext(fs.readFileSync("caps.js", "utf8") + "; globalThis.setFeatures = (f) => { caps = capsNormalize({ features: f }); capsNeeds(); };", c);
// TRLC-LINKS: REQ-DSO-313
const off = () => Object.keys(els).filter((k) => els[k].disabled).sort();
c.setFeatures({ fpga_stack: { ok: false, why: "no SRAM" }, stacker: { ok: true }, streamer: { ok: false, why: "no stream" }, zones: { ok: true } });
assert.deepEqual(off(), ["#rollStream > button[data-value=\"1\"]", "#srFpga", "#srFpgaMatch", "#srFpgaN", "#srFpgaPts", "#srFpgaTol"].sort());
assert.equal(els["#srFpga"].title, "Unavailable: no SRAM");
c.setFeatures({ stacker: { ok: false, why: "no stacker" }, zones: { ok: false, why: "no zones" } });
assert.equal(els["#srFpga"].title, "Unavailable: no stacker", "a scope that lists only the board's part");
assert.ok(els["#zmTrig"].disabled && els["#zmDraw"].disabled);
c.setFeatures({ fpga_stack: { ok: true }, streamer: { ok: true }, zones: { ok: true } });
assert.deepEqual(off(), [], "another scope has them");
assert.equal(els["#srFpga"].title, "own title");
console.log("ALL PASS");
