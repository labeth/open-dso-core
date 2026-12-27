// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A fault in one layer of the picture, or in the decode, is told once and keeps
// none of the others from being drawn (app_core.js layer). Run by TestNodeJS.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs"), vm = require("node:vm");
const core = fs.readFileSync("app_core.js", "utf8");
const part = core.slice(core.indexOf("let _renderRaf"), core.indexOf("// updateMeas refreshes"));
const DRAWS = ["computeDecode", "refreshAria", "updateStatusLine", "drawYT", "drawYTPeaks", "drawDecode", "drawCursors", "drawSrGate", "drawZones",
  "drawBoxZoom", "drawNav", "glEndFrame", "updateMeas", "updateCursors", "wsTick"];

// page is a page whose drawing functions note their call, and the one named
// bad throws after it scaled the canvas.
// TRLC-LINKS: REQ-DSO-071
function page(bad, mode) {
  const p = { drawn: [], told: [], next: null };
  const _sv = [];
  const ctx = { _sv,
    // TRLC-LINKS: REQ-DSO-071
    save: () => _sv.push(1),
    // TRLC-LINKS: REQ-DSO-071
    restore: () => _sv.pop() };
  p.c = { view: { mode, c1: true }, dcfg: { proto: "uart" }, ctx, GLR: null, frame: {}, performance: {
    // TRLC-LINKS: REQ-DSO-071
    now: () => (p.now += 200) }, console: {
    // TRLC-LINKS: REQ-DSO-071
    error() {} },
    // TRLC-LINKS: REQ-DSO-071
    requestAnimationFrame: (f) => { p.next = f; return 1; },
    // TRLC-LINKS: REQ-DSO-071
    toast: (m) => p.told.push(m),
      // TRLC-LINKS: REQ-DSO-071
      ink: () => 0,
      // TRLC-LINKS: REQ-DSO-071
      glBeginFrame() {},
      // TRLC-LINKS: REQ-DSO-071
      fftHeld: () => false };
  p.now = 1000;
  p.c.window = { zm: {} };
  for (const f of [...DRAWS, "drawXY", "drawFFT", "drawSpgMain", "drawBodeMain"])
    // TRLC-LINKS: REQ-DSO-071
    p.c[f] = () => { assert.equal(_sv.length, 0, f + " starts on a canvas left scaled"); p.drawn.push(f); if (f === bad) { ctx.save(); throw Error("no codes"); } };
  vm.createContext(p.c);
  vm.runInContext(part, p.c);
  // TRLC-LINKS: REQ-DSO-071
  p.paint = () => { p.drawn = []; p.c.scheduleRender(); const f = p.next; p.next = null; f(); return [...p.drawn].sort(); };
  return p;
}
const all = [...DRAWS].sort();
assert.deepEqual(page("", "YT").paint(), all, "every layer without a fault");
for (const bad of DRAWS.filter((f) => f !== "glEndFrame")) {
  const p = page(bad, "YT");
  assert.deepEqual(p.paint(), all, bad + " failing keeps others from the picture");
  p.paint();
  assert.equal(p.told.length, 1, bad + ": told once, not at every paint");
  assert.match(p.told[0], /no codes/);
}
for (const [mode, f] of [["XY", "drawXY"], ["FFT", "drawFFT"], ["SPG", "drawSpgMain"], ["BODE", "drawBodeMain"]]) {
  const got = page(f, mode).paint();
  for (const g of [f, "glEndFrame", "updateMeas", "wsTick"]) assert.ok(got.includes(g), mode + ": " + g);
}
console.log("paint layers ok");
