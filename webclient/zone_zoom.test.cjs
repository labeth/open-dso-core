// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Zones and masks lie on their channel's trace, and a zone drawn is the
// volts under the pointer, on a step that is a zoom (2 and 5 mV/div) and on an
// inverted channel too; at another V/div, position or probe factor both stay on
// their volts.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-014
const read = (f) => fs.readFileSync(f, 'utf8');
const draw = read('app_draw.js'), at = draw.indexOf('function yFor(');
assert.ok(at > 0);
const CH = 400;
for (const zoom of [1, 5]) for (const inv of [false, true]) {
  const c = { console, st: { zoom2: zoom, inv2: inv, probe2: 1 }, frozen: false, CW: 800, CH, view: { mode: "YT", win: { a: 0, b: 1 }, vwin: { a: 0, b: 1 } },
    frame: { cols: 1000, col_span_s: 1, edge_frac: 0.5, vpc2: 0.02, off2_v: 0.1 }, document: {
      // TRLC-LINKS: REQ-DSO-014
      querySelectorAll: () => [] },
    // TRLC-LINKS: REQ-DSO-014
    $: () => ({ value: "0", dataset: {}, classList: {
      // TRLC-LINKS: REQ-DSO-014
      add() {},
      // TRLC-LINKS: REQ-DSO-014
      remove() {} } }),
    // TRLC-LINKS: REQ-DSO-014
    plotH: () => CH,
    // TRLC-LINKS: REQ-DSO-014
    setInterval() {} };
  c.window = c;
  vm.createContext(c);
  vm.runInContext(draw.slice(at, draw.indexOf('// levelY is')), c);
  const zm = read('app_zonemask.js');
  vm.runInContext(zm.slice(0, zm.indexOf('// ==== wiring')), c);
  const what = `zoom ${zoom}, inverted ${inv}`;
  // volts(code) reads the trace; it draws code 136 here
  // TRLC-LINKS: REQ-DSO-014
  const volts = (code) => (code - 128) * 0.02 - 0.1;
  // TRLC-LINKS: REQ-DSO-014
  const drawn = (code) => c.yFor(inv ? 255 - code : code, zoom);
  const y = drawn(136), z = { ch: 1, dt_lo_s: -0.1, dt_hi_s: 0.1, v_lo: volts(130), v_hi: volts(136), probe: 1 };
  let r = c.zmZoneToRect(z);
  assert.ok(r.y0 < r.y1, what);
  assert.ok(Math.abs((inv ? r.y1 : r.y0) - y) < 1e-9, `${what}: the zone's edge at ${r.y0}..${r.y1}, the trace at ${y}`);
  const p = c.zmPointToZone({ x: 0.5, y: y / CH }, 2);
  assert.ok(Math.abs(p.v - volts(136)) < 1e-9, `${what}: a zone drawn at ${volts(136)} V tests ${p.v}`);
  const m = { vpc: 0.02, off: 0.1, probe: 1 };
  assert.ok(Math.abs(c.zmMaskRows(m, 2)[136] - y) < 1e-9, `${what}: the mask`);
  // twice the V/div, another position, behind 10x: the signal at 136 reads ten times the volts
  c.frame.vpc2 = 0.4; c.frame.off2_v = 2; c.st.probe2 = 10;
  const now = 128 + (volts(136) * 10 + 2) / 0.4;
  r = c.zmZoneToRect(z);
  assert.ok(Math.abs((inv ? r.y1 : r.y0) - drawn(now)) < 1e-9, `${what}: the zone at another scale`);
  const rows = c.zmMaskRows(m, 2);
  assert.ok(Math.abs(rows[136] - drawn(now)) < 1e-9, `${what}: the mask at another scale`);
  assert.deepEqual([rows[0], rows[255]], [drawn(0), drawn(255)], `${what}: the open ends`);
}
