// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// TRLC-LINKS: REQ-DSO-202
// The page's zoom into a live envelope: the poll leases the shown stretch at
// full detail (view=a,b,cols, screen widths from the trigger), the frame
// carries it beside its trace, and the trace is drawn from it while it
// covers the shown window.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const { decodeFrameReply } = require('./binframe.js');

// msg builds a frame of two 8-bit channels from header and u8 segments.
// TRLC-LINKS: REQ-DSO-202
function msg(header, segs) {
  let at = 0;
  header.traces = [0, 1].map((ch) => ({ ch, fmt: { bits: 8, storage: "u8" }, scale: { zero: 128, per_code_v: 0.04, off_v: 0, codes_per_div: 25 } }));
  header.segs = segs.map(([ch, role, words]) => { const s = { ch, role, storage: "u8", n: words.length, at }; at += (words.length + 7) & ~7; return s; });
  const hj = new TextEncoder().encode(JSON.stringify(header)), start = (8 + hj.length + 7) & ~7;
  const buf = new Uint8Array(start + at);
  buf.set(new TextEncoder().encode("DSF2")); buf.set(hj, 8);
  new DataView(buf.buffer).setUint32(4, hj.length, true);
  segs.forEach(([, , words], i) => buf.set(words, start + header.segs[i].at));
  return buf.buffer;
}

// decode: a deep frame of 4 values a channel and a view of 3
{
  const segs = [[0, "codes", [1, 2, 3, 4]], [0, "view", [10, 11, 12]], [1, "codes", [5, 6, 7, 8]], [1, "view", [20, 21, 22]]];
  const whole = msg({ seq: 2, cols: 4, depth: 4, view_n: 3, view_a: 0.25, view_b: 0.5 }, segs);
  const f = decodeFrameReply(whole);
  assert.ok(f, 'decodes');
  assert.deepEqual([...f.c1], [1, 2, 3, 4]); assert.deepEqual([...f.c2], [5, 6, 7, 8]);
  assert.deepEqual([...f.vc1], [10, 11, 12]); assert.deepEqual([...f.vc2], [20, 21, 22]);
  assert.deepEqual([f.view_a, f.view_b], [0.25, 0.5]);
  assert.equal(decodeFrameReply(whole.slice(0, whole.byteLength - 8)), null, 'a view longer than the payload');
}

// draw: the view is used while it covers the window, drawn in its own fractions
{
  const src = fs.readFileSync('app_draw.js', 'utf8');
  const code = src.slice(src.indexOf('// viewCovers is whether'), src.indexOf('// TRLC-LINKS: REQ-DSO-071\nfunction drawEnv('));
  const calls = [];
  const c = { view: { win: { a: 0.49, b: 0.51 } } };
  // TRLC-LINKS: REQ-DSO-202
  c.drawTrace = (g, vals, color) => calls.push({ n: vals.length, a: c.view.win.a, b: c.view.win.b, color });
  c.frameLen = require('./decode.js').frameLen; vm.createContext(c); vm.runInContext(code, c);
  const f = { vc1: new Int16Array(770), vc2: new Int16Array(770), view_a: 0.488, view_b: 0.512 };
  assert.equal(c.viewCovers(f), true);
  assert.equal(c.viewCovers(Object.assign({}, f, { view_a: 0.495 })), false, 'starts after the window');
  assert.equal(c.viewCovers(Object.assign({}, f, { vc1: null })), false, 'no view');
  c.drawViewTrace({}, f.vc1, f.view_a, f.view_b, '#ff0', 1, false);
  assert.equal(calls.length, 1);
  assert.ok(Math.abs(calls[0].a - (0.49 - 0.488) / 0.024) < 1e-12 && Math.abs(calls[0].b - (0.51 - 0.488) / 0.024) < 1e-12, 'the window in the view\'s fractions');
  assert.deepEqual(c.view.win, { a: 0.49, b: 0.51 }, 'the window put back');
}

// poll: the lease while zoomed into a running envelope, view=off once after
{
  const src = fs.readFileSync('app_core.js', 'utf8');
  const code = src.slice(src.indexOf('let viewLeased'), src.indexOf('// TRLC-LINKS: REQ-DSO-023\nasync function pollFrameBin'));
  const c = {
    // TRLC-LINKS: REQ-DSO-023
    frameLen: (f) => f.c1.length,
    view: { mode: "YT", win: { a: 0.45, b: 0.55 } }, userZoomed: true, st: { running: true }, CW: 1200,
    frame: { peak_detect: true, win_frac: 4065 / 4096, edge_frac: 0.5, c1: { length: 4096 } } };
  c.frameLen = require('./decode.js').frameLen; vm.createContext(c); vm.runInContext(code + '\nthis.viewParam = viewParam;', c);
  const q = c.viewParam();
  const m = /^&view=(-?[\d.]+),(-?[\d.]+),(\d+)$/.exec(q);
  assert.ok(m, q);
  const n = 4096, anchor = 0.5 * n, screen = 4065, pad = 0.1 * 0.02;
  assert.ok(Math.abs(+m[1] - ((0.45 - pad) * (n - 1) - anchor) / screen) < 1e-6, 'a: screen widths from the trigger');
  assert.ok(Math.abs(+m[2] - ((0.55 + pad) * (n - 1) - anchor) / screen) < 1e-6, 'b');
  assert.equal(+m[3], 1200, 'the canvas columns');
  c.userZoomed = false;
  assert.equal(c.viewParam(), '&view=off');
  assert.equal(c.viewParam(), '', 'ended once');
  c.userZoomed = true; c.st.running = false;
  assert.equal(c.viewParam(), '', 'stopped: the full record is shown, no lease');
  // X-Y shows no zoomed stretch: a zoom made in Y-T leases nothing there
  c.st.running = true;
  assert.ok(/^&view=-?[\d.]+,/.test(c.viewParam()), 'leased again in Y-T');
  c.view.mode = "XY";
  assert.equal(c.viewParam(), '&view=off', 'X-Y ends the lease');
  assert.equal(c.viewParam(), '', 'and asks for none');
}
console.log('ALL PASS');
