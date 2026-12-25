// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// What the hand does on the plot and in the tools: a badge held still keeps
// the hand's value while the scope's old one is polled, a trackpad's gesture is
// a few steps and not dozens, a magnified edge is still drawn, a trace is
// found with C1 off, and small settings read as they are.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-202
const read = (f) => fs.readFileSync(f, 'utf8');
// fn is a function of a page file, from its declaration to its closing brace.
// TRLC-LINKS: REQ-DSO-202
function fn(f, name) {
  const s = read(f), i = s.indexOf(`function ${name}(`);
  assert.ok(i >= 0, `${f}: ${name}`);
  const line = s.slice(i, s.indexOf('\n', i));
  return /\}\s*(\/\/.*)?$/.test(line) && !/\{\s*$/.test(line) ? line + '\n' : s.slice(i, s.indexOf('\n}\n', i) + 3);
}
// ctx is a context holding the named functions of the page's files.
// TRLC-LINKS: REQ-DSO-202
function ctx(have, ...from) {
  const c = vm.createContext({ Math, Number, String, ...have });
  for (const [f, ...names] of from) for (const n of names) vm.runInContext(fn(f, n), c);
  return c;
}

{ // a badge dragged, then held while a status with the old value arrives
  const els = {}, sent = [];
  const c = ctx({ st: { trig_volts: 0, off2_v: 0 }, mk: { kind: "level" }, at: 0,
    // TRLC-LINKS: REQ-DSO-202
    $: (id) => els[id] || (els[id] = {}),
    // TRLC-LINKS: REQ-DSO-202
    eng: (v, u) => v + u,
    // TRLC-LINKS: REQ-DSO-202
    scheduleRender() {},
    // TRLC-LINKS: REQ-DSO-202
    ptToNorm: (ev) => ({ x: 0, y: ev.y }),
    // TRLC-LINKS: REQ-DSO-202
    levelAt: (y) => 1 - y,
    // TRLC-LINKS: REQ-DSO-202
    probeOf: () => 10,
    // TRLC-LINKS: REQ-DSO-202
    sendTrigLevel: (v) => sent.push(["level", v]),
    // TRLC-LINKS: REQ-DSO-202
    sendChan: (k, ch, v) => sent.push([k, ch, v]) }, ["app_geom.js", "markShow", "moveMarker", "commitMarker"]);
  c.moveMarker({ y: 0.25 });
  c.st = { trig_volts: 0, off2_v: 0 }; // the poll's answer
  c.markShow();
  assert.equal(c.st.trig_volts, 0.75, "the level stays where the hand is");
  c.st = { trig_volts: 0 }; // and one just before letting go
  c.commitMarker();
  assert.deepEqual(sent.pop(), ["level", 0.75], "the hand's level is set");
  c.mk = { kind: "off2", v: 2 };
  c.commitMarker();
  assert.deepEqual(sent.pop(), ["offset", 2, 0.2], "an offset at the input");
  c.mk = { kind: "level" };
  c.commitMarker();
  assert.equal(sent.length, 0, "taken hold of and let go: nothing is set");
}

{ // the wheel
  const c = ctx({}, ["app_ui.js", "wheelSteps", "stepWheel"]);
  vm.runInContext('const WHEEL_PX = 80;', c);
  const el = {};
  let at = 0, n = 0;
  // TRLC-LINKS: REQ-DSO-219
  const turn = (deltaY, dt, deltaMode) => { at += dt; c.stepWheel(el, { deltaY, deltaX: 0, deltaMode: deltaMode || 0, timeStamp: at }, (d) => { n += d; }); };
  for (const d of [100, 120, 100]) turn(d, 5);
  assert.equal(n, 3, "a mouse's notch is a step");
  n = 0; turn(3, 500, 1);
  assert.equal(n, 1, "a notch counted in lines too");
  n = 0; at += 1000; for (let i = 0; i < 40; i++) turn(-8, 8);
  assert.equal(n, -4, "a trackpad's 40 events of 320 px are four steps");
  n = 0; turn(-60, 8); turn(60, 8);
  assert.equal(n, 0, "turned back: begun again");
}

{ // a square of 0 and 200 codes, magnified until neither level shows
  const c = ctx({
    // TRLC-LINKS: REQ-DSO-071
    plotH: () => 100 }, ["app_draw.js", "plotLine"]);
  // TRLC-LINKS: REQ-DSO-071
  const draw = (pts) => { const ops = []; let pen = false; const g = {
    // TRLC-LINKS: REQ-DSO-071
    moveTo: (x, y) => ops.push(["M", x, y]),
    // TRLC-LINKS: REQ-DSO-071
    lineTo: (x, y) => ops.push(["L", x, y]) }; for (const [x, y] of pts) pen = c.plotLine(g, pen, x, y); return ops; };
  assert.deepEqual(draw([[0, -946], [10, 1054], [20, 1054]]), [["M", 4.71, -4], ["L", 5.25, 104]], "the edge crosses the plot, the level below is not drawn");
  assert.deepEqual(draw([[0, 50], [10, 60]]), [["M", 0, 50], ["L", 10, 60]], "on the plot: as it is");
  assert.deepEqual(draw([[0, 50], [10, -58], [20, 50]]), [["M", 0, 50], ["L", 5, -4], ["M", 15, -4], ["L", 20, 50]], "out over the top and back");
}

{ // a frame's length is its first trace's
  // TRLC-LINKS: REQ-DSO-202
  const c = ctx({ chanNums: () => [1, 2, 3, 4] }, ["app_geom.js", "frameLen"]);
  assert.deepEqual([c.frameLen({ c1: null, c3: [1, 2, 3] }), c.frameLen({ c1: [1, 2] }), c.frameLen({}), c.frameLen(null)], [3, 2, 0, 0]);
}

{ // texts
  const c = ctx({}, ["app_views.js", "fmtVdiv"], ["app_shell.js", "ruNum"], ["app_controls.js", "nth"], ["app_superres.js", "srFpgaLevel"]);
  assert.deepEqual([0.0005, 0.001, 0.0025, 0.2, 1, 2.5, 1000].map((v) => c.fmtVdiv(v)), ["500 µV", "1 mV", "2.5 mV", "200 mV", "1 V", "2.5 V", "1 kV"]);
  assert.deepEqual([[1e-3, 1e-3, 1e-4], [1.00002e-3, 1e-3, 1e-8], [0, 1, 1], [1 / 3, 1, 1 / 3]].map((a) => c.ruNum(...a)), ["1", "1.00002", "0", "0.3333"], "labels apart are told apart");
  assert.deepEqual([2, 3, 11, 21, 112].map((n) => c.nth(n)), ["2nd", "3rd", "11th", "21st", "112th"]);
  assert.equal(c.srFpgaLevel([-1, 100, 100, 140, 140, 100, -1, 140]).level, 120, "a missing sample is not the low level");
  assert.equal(c.srFpgaLevel([-1, -1, -1, -1, -1, -1, -1, -1]), null);
}

(async () => { // a held knob button of the phone remote: one call out at a time, and nothing after the finger lifts
  const src = fs.readFileSync("remote_net.js", "utf8"), sent = [], out = [];
  let tail = Promise.resolve();
  const c = vm.createContext({ Map, Math, Promise, api: {
    // TRLC-LINKS: REQ-DSO-220
    knob: (...a) => { sent.push(a.slice(0, 3)); return new Promise((ok) => out.push(ok)); } },
    // TRLC-LINKS: REQ-DSO-220
    call: (m, fn) => { const p = tail.then(fn); tail = p; return p; } });
  vm.runInContext(src.slice(src.indexOf("  const turns = new Map()"), src.indexOf("  // workspace switches the scope")), c);
  // TRLC-LINKS: REQ-DSO-220
  const settle = async () => { for (let i = 0; i < 20; i++) await null; };
  c.knob("adjust", 1); await settle();
  for (let i = 0; i < 5; i++) c.knob("adjust", 1, true);
  out.shift()({ ok: true }); await settle();
  assert.deepEqual(sent, [["adjust", 1, 1], ["adjust", 1, 5]], "the detents while a call is out go in one");
  for (let i = 0; i < 9; i++) c.knob("adjust", 1, true);
  c.knobStop("adjust"); out.shift()({ ok: true }); await settle();
  assert.equal(sent.length, 2, "let go: what was not sent is not");
  c.knob("adjust", -1); await settle();
  assert.deepEqual(sent[2], ["adjust", -1, 1], "a tap after it counts");
  console.log("ALL PASS");
})().catch((e) => { console.log(e); process.exit(1); });
