// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// What marks an inverted channel's trace stands where the trace is drawn, as
// on the LCD (render asDrawn): the trigger level, the zero badge and the axis
// numbers' zero, and a drag of a mark gives back the volts under the pointer
// (REQ-DSO-071, REQ-DSO-204).
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const draw = fs.readFileSync('app_draw.js', 'utf8'), shell = fs.readFileSync('app_shell.js', 'utf8'), geom = fs.readFileSync('app_geom.js', 'utf8');
// TRLC-LINKS: REQ-DSO-071
const cut = (s, from, to) => s.slice(s.indexOf(from), s.indexOf(to, s.indexOf(from)));
const c = { view: { vwin: { a: 0, b: 1 }, win: { a: 0, b: 1 }, mode: "YT", c1: true }, CH: 1000, st: { inv1: 0, zoom1: 1, trig_code: 1 }, frozen: false,
  frame: { vpc1: 0.04, off1_v: 0.8 }, mk: null, sent: [], els: {},
  // TRLC-LINKS: REQ-DSO-071
  plotH: () => 1000,
  // TRLC-LINKS: REQ-DSO-071
  trigChan: () => 1,
  // TRLC-LINKS: REQ-DSO-071
  chanNums: () => [1],
  // TRLC-LINKS: REQ-DSO-071
  chanSide: () => 0,
  // TRLC-LINKS: REQ-DSO-071
  levelKnown: () => true,
  // TRLC-LINKS: REQ-DSO-071
  ptToNorm: (e) => e,
  // TRLC-LINKS: REQ-DSO-071
  eng: String,
  // TRLC-LINKS: REQ-DSO-071
  scheduleRender() {}, box: { h: 1000 }, DIVY: 8,
  // TRLC-LINKS: REQ-DSO-071
  gridSubV: () => 1,
  // TRLC-LINKS: REQ-DSO-071
  ruUnit: () => [1, ""],
  // TRLC-LINKS: REQ-DSO-071
  ruDecimals: () => 1,
  // TRLC-LINKS: REQ-DSO-071
  badgeAt: () => 0,
  // TRLC-LINKS: REQ-DSO-071
  ruLabel: (_, k, text, x, y) => c.labels.push([text, y]),
  // TRLC-LINKS: REQ-DSO-071
  ruEnd() {},
  // TRLC-LINKS: REQ-DSO-071
  shellText() {},
  // TRLC-LINKS: REQ-DSO-071
  chanColor: () => "" };
// TRLC-LINKS: REQ-DSO-071
c.$ = (id) => c.els[id] || (c.els[id] = {});
vm.createContext(c);
vm.runInContext(cut(draw, 'function yFor(', '// dispKeep notes') + cut(draw, '// chanDisp is', '// inv (optional)') + cut(shell, '// ruSide labels', '// TRLC-LINKS: REQ-DSO-308, REQ-DSO-310, REQ-DSO-320\nfunction shellRulers') +
  cut(geom, 'function markerHit(', '// TRLC-LINKS: REQ-DSO-202\nfunction commitMarker'), c);
// near compares to a millionth: the codes are floats.
// TRLC-LINKS: REQ-DSO-071
const near = (a, b, m) => assert.ok(Math.abs(a - b) < 1e-6, m + ": " + a + ", want " + b);
for (const inv of [0, 1]) {
  c.st.inv1 = inv;
  const what = inv ? "inverted" : "upright";
  for (const volts of [0, 0.5, -1.2]) {
    const code = 128 + ((inv ? -volts : volts) + 0.8) / 0.04, y = c.yFor(inv ? 255 - code : code, 1); // where drawTrace puts a sample shown at these volts
    near(c.levelY(volts), y, what + ": the level's line is on the trace");
    near(c.levelAt(y / 1000), volts, what + ": the level under the pointer");
  }
  c.labels = []; c.ruSide(null, { style: {} }, 1, false, 1000); // eight lines of 1 V, 125 px apart
  const v0 = c.labels.map(([v, y]) => [+v, y + 6]).reduce((a, b) => Math.abs(b[0]) < Math.abs(a[0]) ? b : a); // the number nearest 0
  assert.ok(Math.abs((v0[1] + v0[0] * 125) - c.yFor(inv ? 107 : 148, 1)) < 6, what + ": the axis numbers' zero is the trace's: " + v0);
  c.st.trig_volts = 99; // the level far off: the zero is what is taken hold of
  const zero = c.yFor(inv ? 255 - 148 : 148, 1) / 1000;
  const hit = c.markerHit({ x: 0.05, y: zero });
  assert.equal(hit && hit.kind, "off1", what + ": the zero badge is taken hold of where it stands");
  c.mk = hit; c.moveMarker({ y: zero });
  near(c.st.off1_v, 0.8, what + ": not moved, its offset stays");
}
// The voltage cursors stand on the trace of their volts: inverted, mirrored
// about the centre, their volts as they were (as the LCD's).
Object.assign(c.frame, { col_span_s: 1, edge_frac: 0.5 });
c.cur = { v1: 0.25, v2: 0.6, t1: 0, t2: 1 };
vm.runInContext(cut(fs.readFileSync('app_core.js', 'utf8'), '// curTimeAt is', '// curShows reports'), c);
c.view.c1 = true; c.st.inv1 = 0; c.curSync();
const upright = { ...c.cur.at };
c.curSync(); c.st.inv1 = 1; c.curSync();
assert.deepEqual([c.cur.at.v1, c.cur.at.v2], [upright.v1, upright.v2], "a cursor's volts do not change with the invert");
near(c.cur.v1, c.yFor(255 - (128 + (upright.v1 + 0.8) / 0.04), 1) / 1000, "inverted: cursor A is on the trace at its volts");
c.cur.v1 = 0.3; c.curAnchor("v1"); c.curSync();
near(c.cur.v1, 0.3, "inverted: a dragged cursor stays where it was put");
// The navigator's overview is turned over with the trace, and drawn again when
// the invert changes on a held record.
const nav = fs.readFileSync('app_nav.js', 'utf8');
Object.assign(c, { NW: 4, NH: 255, frame: { c1: [100, 200, -1, 128] }, rects: [], skinNow: "", dcfg: {}, navWas: [], specMemo: {},
  // TRLC-LINKS: REQ-DSO-071
  chanShown: () => true,
  // TRLC-LINKS: REQ-DSO-071
  ink: () => "",
  // TRLC-LINKS: REQ-DSO-071
  drawNavDecode() {},
  // TRLC-LINKS: REQ-DSO-071
  navWindow() {},
  navCtx: {
    // TRLC-LINKS: REQ-DSO-071
    fillRect: (x, y, w, h) => c.rects.push([x, y, h]),
    // TRLC-LINKS: REQ-DSO-071
    beginPath() {},
    // TRLC-LINKS: REQ-DSO-071
    moveTo() {},
    // TRLC-LINKS: REQ-DSO-071
    lineTo() {},
    // TRLC-LINKS: REQ-DSO-071
    stroke() {},
  } });
vm.runInContext(cut(geom, 'function navY(', '// TRLC-LINKS: REQ-DSO-202\nfunction setWin(') + cut(nav, 'function drawNavTrace(', '// navWindow marks') +
  cut(nav, 'function drawNavYT(', '// navWas is') + cut(nav, 'function navSame(', '// TRLC-LINKS: REQ-DSO-071\nfunction drawNav('), c);
for (const inv of [0, 1]) {
  c.st.inv1 = inv; c.rects = [];
  assert.equal(c.navSame(), false, "the overview is drawn again when the invert changes");
  assert.equal(c.navSame(), true, "and not when nothing did");
  c.drawNavYT();
  assert.deepEqual(c.rects.map(([x, y]) => [x, Math.round(y)]), [[0, 100], [1, 200], [3, 128]].map(([x, v]) => [x, 255 - (inv ? 255 - v : v)]),
    (inv ? "inverted" : "upright") + ": the overview stands as the trace");
}
console.log('ALL PASS');
