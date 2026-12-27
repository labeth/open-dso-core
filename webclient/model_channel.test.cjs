// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The super-resolution's Model stands on the channel it was fitted to, at that
// channel's volts.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_superres.js', 'utf8'), at = src.indexOf('$("srFit").onclick');
const cmp = fs.readFileSync('app_compare.js', 'utf8'), rc = cmp.indexOf('function refChans');
for (const align of [0, 1]) {
  const lanes = [{ vpc: 0.04, offV: 0.1 }, { vpc: 0.2, offV: -0.5 }], btn = {};
  const c = { srModel: null,
    // TRLC-LINKS: REQ-DSO-019
    $: () => btn,
    // TRLC-LINKS: REQ-DSO-019
    srResult: () => ({ mean: [1, 2] }), spectrum: null, detectPeaks: null, eng: String,
    // TRLC-LINKS: REQ-DSO-019
    redraw() {},
    // TRLC-LINKS: REQ-DSO-019
    srStatus() {},
    // TRLC-LINKS: REQ-DSO-019
    srCouple: (x) => x,
    // TRLC-LINKS: REQ-DSO-019
    srModelFit: () => ({
      // TRLC-LINKS: REQ-DSO-019
      synth: (n) => Array(n).fill(7), freqs: [1] }), sr: { cpl: [0, 0], st: { frames: 1, align, c: lanes, K: 2, sampleS: 1e-9, n: 10 } } };
  vm.createContext(c);
  vm.runInContext(src.slice(at, src.indexOf('\n};', at) + 3) + cmp.slice(rc, cmp.indexOf('\n}', rc) + 2), c);
  btn.onclick();
  const k = align + 1, m = c.srModel;
  assert.deepEqual([...c.refChans(m)], [k], 'the channel');
  assert.deepEqual([[...m['c' + k]], m['vpc' + k], m['off' + k]], [[7, 7], lanes[align].vpc, lanes[align].offV]);
}
console.log('ALL PASS');
