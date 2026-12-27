// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A stack's view shows it as its channels show, and its readings are asked of the
// scope with what they are shown with: the coupling, the invert, the converter's
// ends; anew when the invert changes.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const lib = require('./superres_measure.js');
const src = fs.readFileSync('app_superres.js', 'utf8');
const code = src.slice(src.indexOf('// srCpls are the couplings'), src.indexOf('// ==== ETS: phase-coherent'));
const asked = [], inv = { 1: true, 2: false };
let shown = 0;
const c = { ...lib, sr: { lanes: [1, 2] }, st: { cpl1: 0, cpl2: 1 }, frame: null,
  // TRLC-LINKS: REQ-DSO-019
  chanInv: (n) => inv[n],
  // TRLC-LINKS: REQ-DSO-019
  updateMeas: () => { shown++; },
  // TRLC-LINKS: REQ-DSO-019
  fetch: async (url, req) => { asked.push([url, req.body]); return { ok: true,
    // TRLC-LINKS: REQ-DSO-019
    json: async () => ({ ok: true, meas: { vmax: asked.length } }) }; } };
vm.createContext(c); vm.runInContext(fs.readFileSync('ask.js', 'utf8'), c);
vm.runInContext(code, c);
(async () => {
  const a = Float32Array.from({ length: 400 }, (_, i) => i % 100 < 50 ? 100 : 180);
  const f = { vpc1: 0.04, vpc2: 0.02, off1_v: 1, off2_v: 1 };
  c.frame = f;
  c.srShows(f, [a, a], [a, a], c.srCpls(), 1e-10, null, false);
  assert.equal(f.c1, a, 'DC: as it is');
  assert.ok(Math.abs(f.c2[0] - 88) < 1e-3 && f.off2_v === 0 && f.off1_v === 1, 'AC: about the centre');
  assert.equal(f.clip1, false);
  c.srRemeasure(f); c.srRemeasure(f);
  assert.equal(asked.length, 2, 'once a channel');
  assert.equal(asked[0][0], '/api/measure?vpc=0.04&off=1&dt=1e-10&cpl=0&inv=1&lo=1536&hi=64768');
  assert.match(asked[1][0], /cpl=1&inv=0/);
  assert.equal(asked[1][1][0], 100 * 256, 'the words before the coupling: the scope couples');
  await new Promise(setImmediate);
  assert.ok(f.m1.vmax && f.m2.vmax && shown === 2);
  inv[1] = false; c.srRemeasure(f);
  assert.ok(asked.length === 3 && /cpl=0&inv=0/.test(asked[2][0]) && f.m1 === null, 'anew, and a dash until then');
  const cut = a.map((v) => v > 150 ? 253 : v), g = { vpc1: 1, off1_v: 0 };
  c.srShows(g, [cut, null], [cut, null], [0, 0], 1, null, true);
  c.srRemeasure(g);
  assert.ok(g.clip1 && /&cut=2$/.test(asked[3][0]), 'compensated, its cut is judged before');
  // the scope refuses the first time and finds nothing the second: asked again after
  // the first only, and either says so
  const core = fs.readFileSync('app_core.js', 'utf8'), h = { vpc1: 1, off1_v: 0, sr_view: true };
  // TRLC-LINKS: REQ-DSO-311
  Object.assign(c, { readsNow: () => true, view: { c1: true }, frame: h });
  vm.runInContext(/^function measWhy[^]*?\n}\n/m.exec(core)[0], c);
  const answers = [{ ok: false, status: 400 }, { ok: true,
    // TRLC-LINKS: REQ-DSO-019
    json: async () => ({ ok: false }) }];
  let n = 0;
  // TRLC-LINKS: REQ-DSO-019
  c.fetch = async () => answers[Math.min(n++, 1)];
  // TRLC-LINKS: REQ-DSO-019
  const settle = () => new Promise((res) => setTimeout(res, 5));
  c.srShows(h, [a, null], [a, null], [0, 0], 1, null, false);
  c.srRemeasure(h); assert.match(c.measWhy("Vpp", h.m1, 1), /is measuring/); await settle();
  assert.match(c.measWhy("Vpp", h.m1, 1), /did not measure the stack \(400\)/);
  c.srRemeasure(h);
  assert.match(c.measWhy("Vpp", h.m1, 1), /did not measure/, 'the words stand while it is asked again');
  await settle();
  assert.equal(n, 2, 'a refused stack is asked again');
  assert.match(c.measWhy("Vpp", h.m1, 1), /finds nothing to measure/);
  c.srRemeasure(h); await settle();
  assert.equal(n, 2, 'one with nothing in it is not');
  console.log('ALL PASS');
})();
