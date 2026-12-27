// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// What a Copy button says of a press stands its whole time, though a press before
// it had failed and its word was still to be taken back.
"use strict";
const fs = require("node:fs"), vm = require("node:vm"), assert = require("node:assert/strict");
const src = fs.readFileSync("app_decode.js", "utf8"), from = src.indexOf("async function copySay(");
const c = { timers: [], done: false };
// TRLC-LINKS: REQ-DSO-207
c.copyText = async () => c.done;
c.toast = Function.prototype;
// TRLC-LINKS: REQ-DSO-207
c.setTimeout = (run, ms) => c.timers.push({ run, ms });
// TRLC-LINKS: REQ-DSO-207
c.clearTimeout = (id) => { if (id) c.timers[id - 1].run = Function.prototype; };
vm.createContext(c);
vm.runInContext(src.slice(from, src.indexOf("\n}\n", from) + 3), c);
// TRLC-LINKS: REQ-DSO-207
async function presses() {
  const b = { textContent: "Copy" };
  await c.copySay(b, "48 69");
  assert.equal(b.textContent, "Not copied");
  c.done = true;
  await c.copySay(b, "48 69");
  c.timers[0].run(); // the first press's time is up
  assert.equal(b.textContent, "Copied", "the second press's word stands");
  c.timers[1].run();
  assert.equal(b.textContent, "Copy", "and ends after its own time");
  console.log("ALL PASS");
}
presses().catch((e) => { console.error(e); process.exitCode = 1; });
