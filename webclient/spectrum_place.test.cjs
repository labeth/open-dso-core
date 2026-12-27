// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The FFT's curve has its top where the grid, the markers and the list put the
// tone, also in a short band and in the zoomed curve between the bins.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const peaks = require('./peaks.js'), src = fs.readFileSync('app_fft.js', 'utf8');
// TRLC-LINKS: REQ-DSO-070
const pick = (name) => { const i = src.indexOf('function ' + name + '('); return src.slice(i, src.indexOf('\n}\n', i) + 3); };
const dt = 1e-6, n = 256, bin = 1 / (n * dt), tone = 12 * bin, x = Float64Array.from({ length: n }, (_, i) => 128 + 40 * Math.sin(2 * Math.PI * tone * i * dt));
const spec = peaks.fftReduce(x, .5 / dt, 16 * bin, 8192); // a filter's band: 16 bins
let pts = [];
const g = new Proxy({
  // TRLC-LINKS: REQ-DSO-070
  moveTo: (a, b) => pts.push([a, b]),
  // TRLC-LINKS: REQ-DSO-070
  lineTo: (a, b) => pts.push([a, b]) }, {
  // TRLC-LINKS: REQ-DSO-070
  get: (t, k) => t[k] || (() => ({ width: 1 })),
  // TRLC-LINKS: REQ-DSO-070
  set: () => true });
const c = Object.assign({ ctx: g, CW: 1001, CH: 400, dpr: 1, view: { fwin: { a: 0, b: 1 } }, frame: {}, specMemo: { 1: {} }, fftCh: { 1: { sel: [], peaks: [], selIdx: new Set() } }, FFTCUR: '', FFTMARK: '' }, peaks, {
  // TRLC-LINKS: REQ-DSO-070
  chanNums: () => [1],
    // TRLC-LINKS: REQ-DSO-070
    computePeaksCh: () => spec,
    // TRLC-LINKS: REQ-DSO-070
    chOn: () => true,
    // TRLC-LINKS: REQ-DSO-070
    chHas: () => true,
    // TRLC-LINKS: REQ-DSO-070
    chanVpc: () => 1,
    // TRLC-LINKS: REQ-DSO-070
    chanColor: () => '',
    // TRLC-LINKS: REQ-DSO-070
    displayNyq: () => spec.nyq, sr: { showing: false }, fftHover: {}, boxZoom: {} });
// TRLC-LINKS: REQ-DSO-070
for (const f of ['fftOpenView', 'drawGrid', 'updateFFTListCh', 'fftSayNone', 'selColorCh', 'drawFFTHover']) c[f] = () => {};
vm.createContext(c);
vm.runInContext(pick('specFine') + pick('drawFFT').split("  fftSayNone(ctx);")[0] + '\n}', c);
for (const w of [{ a: 0, b: 1 }, { a: .5, b: 1 }]) for (const wide of [21, 1001]) { // bins joined, and the curve between them
  pts = []; c.view.fwin = w; c.CW = wide;
  c.drawFFT();
  const top = pts.reduce((m, p) => p[1] < m[1] ? p : m), want = (tone / spec.nyq - w.a) / (w.b - w.a) * (wide - 1);
  assert.ok(Math.abs(top[0] - want) <= Math.max(1.01, wide / 500), `the top at ${top[0].toFixed(1)}, its tone at ${want.toFixed(1)} of ${wide}`);
}
console.log('ALL PASS');
