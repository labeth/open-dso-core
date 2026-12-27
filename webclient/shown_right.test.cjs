// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Faults of the page found by reading: each section holds one, in the page's own
// functions run on a small stand-in for the rest.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const text = {};
// TRLC-LINKS: REQ-DSO-023
const src = (f) => text[f] || (text[f] = fs.readFileSync(f, 'utf8'));
// between is a file's source from one text up to another.
// TRLC-LINKS: REQ-DSO-023
const between = (f, a, b) => { const s = src(f), i = s.indexOf(a), j = s.indexOf(b, i + 1); assert.ok(i >= 0 && j > i, `${f}: ${a} … ${b}`); return s.slice(i, j); };
// func is one top-level function's source.
// TRLC-LINKS: REQ-DSO-023
const func = (f, name) => { const m = new RegExp(`^(?:async )?function ${name}\\([^]*?(?:\\n}\\n|}\\n(?=\\n|//|function))`, 'm').exec(src(f)); assert.ok(m, `${f}: ${name}`); return m[0]; };
// page is a context with the files loaded and globals set.
// TRLC-LINKS: REQ-DSO-023
const page = (globals, ...code) => { const c = vm.createContext({ performance, Date, setTimeout, clearTimeout, AbortSignal, AbortController, console, ...globals }); for (const s of code) vm.runInContext(s, c); return c; };

// frameOf is a stopped record of one channel's volts, taken at perCode volts a
// code and drawn on divisions of cpd codes.
// TRLC-LINKS: REQ-DSO-069
function frameOf(volts, perCode, cpd, more = {}) {
  const codes = Uint8Array.from(volts, (v) => Math.round(128 + v / perCode));
  return { cols: codes.length, sample_s: 1e-6, dt_s: 1e-6, seq: 1, edge_frac: -1,
    traces: [{ ch: 0, head: 0, tail: 0, codes, fmt: { storage: 'u8', frac: 0, min: 0, max: 255 }, scale: { zero: 128, codes_per_div: cpd, per_code_v: perCode, off_v: 0 } }], ...more };
}

// ---- the files of a stopped record hold it whole, also past the screen's edge
{
  const volts = Array.from({ length: 200 }, (_, i) => (i % 2 ? 2 : -2));
  const { frameDisplay } = require('./binframe.js');
  const f = frameDisplay(frameOf(volts, 0.04, 5)); // 1 V/div, now shown at 0.2 V/div
  assert.ok(f.c1.every((v) => v >= 0 && v <= 256), 'the picture stops at the screen');
  const { sigrokSeries } = require('./sigrok_export.js');
  const s = sigrokSeries(f, [false]);
  assert.deepEqual([Math.min(...s.ch[0].v), Math.max(...s.ch[0].v)].map((v) => +v.toFixed(6)), [-2, 2], 'sigrok, VCD and WAV');
  const held = frameDisplay({ ...frameOf(volts, 0.04, 5), held: [[10, 20]] });
  const g = sigrokSeries(held, [true]);
  assert.ok(Number.isNaN(g.ch[0].v[10]) && Number.isNaN(g.ch[0].v[19]) && Math.abs(g.ch[0].v[20] - 2) < 1e-6, 'a gap stays one, inverted');
  let out = '';
  const h = {};
  const c = page({ st: {}, frame: f, frozen: false,
    // TRLC-LINKS: REQ-DSO-069
    $: (id) => (h[id] = h[id] || {}), scopeName: () => 'x', chanNums: () => [1], exportInvert: () => [false], exportName: () => 'x', chanDisp: () => 1, exportFile: (n, t, d) => { out = d; }, frameLen: require('./decode.js').frameLen, toast() {} },
  src('binframe.js'), 'function chanVpc(f,n){return f["vpc"+n];} function chanOff(){return 0;}', func('app_controls.js', 'expCsvPlan'), between('app_controls.js', '$("eCSV").onclick', '// ---- sigrok exports'));
  c.frame = c.frameDisplay(frameOf(volts, 0.04, 5));
  h.eCSV.onclick();
  assert.deepEqual(out.trim().split('\n').slice(2, 4), ['0.000000e+0,-2.000000e+0', '1.000000e-6,2.000000e+0'], 'CSV');
  // the spectrum and math of it, too
  const m = page({ frame: c.frame, st: {}, view: {}, mathFn: 'c1+c1', mathMemo: {}, fftCh: {}, chanVpc: (x, n) => x['vpc' + n], chanOff: () => 0, chanArr: (x, n) => x['c' + n], chanInv: () => false, frameLen: (x) => x.c1.length },
    src('binframe.js'), func('app_fft.js', 'gapFill'), func('app_draw.js', 'computeMathRaw'), 'function mathScale(){return 2;}');
  m.frame = m.frameDisplay(frameOf(volts, 0.04, 5));
  const filled = m.gapFill(m.frame.c1);
  assert.equal(Math.max(...filled) - Math.min(...filled), 4 / 0.04 * 5, 'the spectrum');
  assert.deepEqual(Array.from(m.computeMathRaw({ op: '+', a: 1, b: 1 })).slice(0, 2), [78, 178], 'math');
}

// ---- the trigger level's slider covers the screen and stands at the level
{
  // slider is a range input as a browser keeps it: the value inside min and max.
  // TRLC-LINKS: REQ-DSO-204
  const slider = () => { let v = 0, lo = -4, hi = 4; const lim = () => { v = Math.min(Math.max(v, lo), hi); };
    return { get min() { return lo; }, set min(x) { lo = +x; lim(); }, get max() { return hi; }, set max(x) { hi = +x; lim(); }, get value() { return v; }, set value(x) { v = +x; lim(); } }; };
  const el = { lvl: slider(), lvlv: {} };
  const body = between('app_core.js', '  {\n    const src = trigChan(), vd', '  if (!offDragging) {');
  const c = page({ $: (id) => el[id], st: { vdiv1: 1, off1_v: 6, inv1: true, trig_volts: 6 }, lvlDragging: false, trigChan: () => 1, trigProbe: () => 1, levelKnown: () => true, eng: String, chanInv: () => true, upd: (e, k, v) => { e[k] = v; } });
  vm.runInContext(body, c);
  assert.deepEqual([el.lvl.min, el.lvl.max, el.lvl.value].map((v) => +v.toFixed(6)), [1, 11, 6], 'inverted, 6 V of offset');
  assert.ok(!/\$\("lvl"\)\.value = st\.trig_volts/.test(between('app_core.js', 'function applyStatus', body.slice(0, 40))), 'not set before its range');
}

// ---- a peak-detect frame's spectrum has its own frequencies, live or held
{
  const f = { peak_detect: true, seq: 1, c1: new Float32Array(4096) };
  for (let i = 0; i < 2048; i++) { const v = 128 + 50 * Math.sin(2 * Math.PI * 1000 * i * 2e-5); f.c1[2 * i] = v - 1; f.c1[2 * i + 1] = v + 1; } // a bucket of 20 us
  for (const raw of [false, true]) {
    const c = page({ ...require('./peaks.js'), frame: f, fftRaw: { ...f, sample_s: 1e-5 }, specMemo: { 1: {} }, fftWin: 0, frameDtS: () => 1e-5, chanNums: () => [1], fftUseRaw: () => raw, capturedPart: (x, n) => x['c' + n] },
      src('binframe.js'), ...['peakSrcCh', 'peakNyq', 'gapFill', 'pairMids', 'fftBandHz', 'fftDroopHz', 'spectrumFor'].map((n) => func('app_fft.js', n)), 'const FFT_MAX = 8192;');
    assert.equal(Math.round(c.peakNyq()), 25e3, `raw ${raw}: two values a bucket, one point of the spectrum`);
    const s = c.spectrumFor(1), p = require('./peaks.js').detectPeaks(s, { maxPeaks: 1 })[0];
    assert.ok(Math.abs(p.freq - 1000) < 20, `raw ${raw}: a tone of 1 kHz at ${p.freq} Hz`);
  }
}

// ---- a channel switched on the page while the scope is lost is as the scope has it
(async () => {
  const tog = {}, seen = [];
  const c = page({ $: (id) => tog[id] || (tog[id] = {}), view: { c1: true }, st: { on1: true }, statusAsked: 5, showChan: (n, on) => { c.view['c' + n] = on; seen.push(on); }, redraw() {}, readersFollow() {}, sendBody: async () => ({ ok: false, stale: true }) },
    func('app_controls.js', 'chanOnServed'), func('app_controls.js', 'chanOnFollow'), 'const n = 1;\n' + between('app_controls.js', '  const tog = $("tC" + n);\n  // A scope', '}\n\n// chanOnServed'));
  tog.tC1.onclick();
  assert.equal(c.view.c1, false);
  await new Promise((r) => setImmediate(r));
  c.chanOnFollow([1]);
  assert.equal(c.view.c1, true, 'refused: back on');

  // ---- Space on a ticked box ticks it, and stops nothing
  let ran = 0;
  const k = page({ ws: { maxed: {} }, $: () => ({ classList: { contains: () => false } }), editableFocused: () => false, KEYMAP: [{ key: ' ', run: () => { ran++; } }] }, func('app_ws.js', 'wsKeydown').replace(/^  if \(superseded\).*\n/m, ''));
  // TRLC-LINKS: REQ-DSO-219
  const press = (kind) => { let kept = true; k.wsKeydown({ key: ' ', target: { closest: (q) => (kind && q.split(', ').includes(kind) ? {} : null) }, preventDefault() { kept = false; } }); return kept; };
  assert.ok(press('input[type=checkbox]') && press('input[type=radio]') && ran === 0, 'the box keeps the key');
  assert.ok(!press('') && ran === 1, 'elsewhere it is Run/Stop');

  // ---- what the scope says of a trigger level sent as its code, and of the time/div set
  const w = page({ probeOf: () => 1, trigSourceChan: (n) => n + 1 }, func('app_core.js', 'setShown'));
  const got = w.setShown({ control: 'triglevelcode', value: 31000 }, { trig_code: 31437, trig_source: 0, vdiv1: 1, trig_cpv: 911 });
  assert.ok(got && got.now === 31437 && got.want === 31000 && got.eps < 100, JSON.stringify(got));
  assert.equal(w.setShown({ control: 'tdiv', value: 1e-3 }, { tdiv_s: 1e-6, tdiv_set_s: 1e-3 }).now, 1e-3, 'the setting, not the stopped picture');

  // ---- the page's smaller figures
  const v = page({}, func('app_views.js', 'fmtTdiv'));
  assert.deepEqual([1e-9, 2.5e-9, 5e-10, 2e-6, 0.05].map(v.fmtTdiv), ['1 ns', '2.5 ns', '500 ps', '2 µs', '50 ms']);
  const opts = { options: [], replaceChildren() { this.options = []; }, appendChild(o) { this.options.push(o); }, value: '' };
  const a = page({ $: (id) => (id === 'precisionRate' ? opts : { value: '4', hidden: false }), document: { createElement: () => ({}) }, held: () => false, acqCounted: () => false, st: {}, caps: { timebase: { full_rate_s: 4e-9 } } }, func('app_core.js', 'updateAcqN'));
  try { a.updateAcqN(); } catch (e) { /* the rest of the row */ }
  assert.equal(Math.max(...opts.options.map((o) => o.value)), 250e6 / 16, 'the DL+ has 15.6 MS/s at most');
  assert.equal(opts.value, 250e6 / 16);
  const peak = { value: '3' }, q = page({ $: (id) => (id === 'acq' ? { options: [peak] } : null), scopeModel: () => 'x', ACQ_MODES: ['n', 'a', 'h', 'peak'], caps: {}, recordMax: () => 0, st: {} }, func('caps.js', 'acqPeak'), func('caps.js', 'capsAcq'), 'var WS_LAYOUT = { scope: { side: ["p-acq"] } }, ws = {}; function capsIsDL() { return true; } function capsOnChipOnly() { return true; }');
  Object.assign(peak, { textContent: 'Peak' });
  q.acqPeak('too fast'); q.capsAcq(); q.acqPeak('too fast');
  assert.ok(peak.disabled, 'after a reconnect Peak stays refused');
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
