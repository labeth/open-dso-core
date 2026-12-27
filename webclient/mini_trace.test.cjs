// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// SPECTRUM's small time trace shows the signal as the plot does: an inverted
// channel turned over, and nothing where the record does not reach.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_spectrum.js', 'utf8'), draw = fs.readFileSync('app_draw.js', 'utf8');
const W = 100, H = 200;
let pts = [], home = { a: 0, b: 1 }, inv = false;
const g = {
  // TRLC-LINKS: REQ-DSO-216
  beginPath() {},
  // TRLC-LINKS: REQ-DSO-216
  stroke() {},
  // TRLC-LINKS: REQ-DSO-216
  moveTo: (x, y) => pts.push([x, y]),
  // TRLC-LINKS: REQ-DSO-216
  lineTo: (x, y) => pts.push([x, y]),
  // TRLC-LINKS: REQ-DSO-216
  fillRect: (x, y, w, h) => pts.push([x, y], [x, y + h]) };
const c = { window: { devicePixelRatio: 1 }, frame: null,
  // TRLC-LINKS: REQ-DSO-216
  $: () => ({ width: W, height: H }),
  // TRLC-LINKS: REQ-DSO-216
  fitCanvas: () => true,
  // TRLC-LINKS: REQ-DSO-216
  glCardCtx: () => g,
  // TRLC-LINKS: REQ-DSO-216
  glCardEnd() {},
  // TRLC-LINKS: REQ-DSO-216
  ink: () => '',
  // TRLC-LINKS: REQ-DSO-216
  homeWindow: () => { pts = []; return home; }, // the graticule is drawn before it
  // TRLC-LINKS: REQ-DSO-216
  chanNums: () => [1],
    // TRLC-LINKS: REQ-DSO-216
    chanShown: () => true,
    // TRLC-LINKS: REQ-DSO-216
    chanColor: () => '',
    // TRLC-LINKS: REQ-DSO-216
    chanZoom: () => 1,
    // TRLC-LINKS: REQ-DSO-216
    chanDisp: () => inv,
    // TRLC-LINKS: REQ-DSO-216
    chanArr: (f, n) => f['c' + n] };
vm.createContext(c);
vm.runInContext(draw.slice(draw.indexOf('function chanInv'), draw.indexOf('// TRLC-LINKS', draw.indexOf('function chanCode'))) +
  src.slice(src.indexOf('function drawMiniTrace'), src.indexOf('\n}\n', src.indexOf('function drawMiniTrace')) + 2), c);
// TRLC-LINKS: REQ-DSO-216
const drawn = (frame, h, i) => { c.frame = frame; home = h; inv = i; c.drawMiniTrace(); return pts; };
const ramp = Float32Array.from({ length: 1000 }, (_, i) => 28 + i / 5), whole = { a: 0, b: 1 };
for (const f of [{ c1: ramp }, { is_env: true, e1min: ramp, e1max: ramp.map((v) => v + 10) }]) {
  const up = drawn(f, whole, false), down = drawn(f, whole, true);
  // TRLC-LINKS: REQ-DSO-216
  const at = (p, x, m) => m(...p.filter((q) => q[0] === x).map((q) => q[1]));
  for (const x of [5, 50, 95]) assert.ok(Math.abs(at(up, x, Math.min) + at(down, x, Math.max) - H - 1) < 1.5, 'inverted: not mirrored at ' + x);
}
const late = drawn({ c1: ramp }, { a: -0.5, b: 0.5 }, false);
assert.ok(late.every((p) => p[0] >= W / 2 - 1), 'a line before the record: ' + late.slice(0, 3));
assert.ok(late.length > 40);
console.log('ALL PASS');
