// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Zones and masks lie on their channel's trace, and a zone drawn tests the
// codes under the pointer, on a step that is a zoom (2 and 5 mV/div) and on an
// inverted channel too.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-014
const read = (f) => fs.readFileSync(f, 'utf8');
const draw = read('app_draw.js'), at = draw.indexOf('function yFor(');
assert.ok(at > 0);
const CH = 400;
for (const zoom of [1, 5]) for (const inv of [false, true]) {
  const c = { console, st: { zoom2: zoom, inv2: inv }, frozen: false, CW: 800, CH, view: { mode: "YT", win: { a: 0, b: 1 }, vwin: { a: 0, b: 1 } },
    frame: { cols: 1000, col_span_s: 1, edge_frac: 0.5 }, document: {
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
  // the trace draws code 136 here
  const y = c.yFor(inv ? 255 - 136 : 136, zoom);
  const r = c.zmZoneToRect({ ch: 1, dt_lo_s: -0.1, dt_hi_s: 0.1, code_lo: 130, code_hi: 136 });
  assert.ok(r.y0 < r.y1, what);
  assert.ok(Math.abs((inv ? r.y1 : r.y0) - y) < 1e-9, `${what}: the zone's edge at ${r.y0}..${r.y1}, the trace at ${y}`);
  const p = c.zmPointToZone({ x: 0.5, y: y / CH }, 2);
  assert.ok(Math.abs(p.code - 136) < 1e-9, `${what}: a zone drawn on code 136 tests ${p.code}`);
}
