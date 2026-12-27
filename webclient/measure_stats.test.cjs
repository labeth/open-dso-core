// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// MEASURE's statistics count a reading once: by the frame measured (meas_seq;
// the server reuses a reading for the frames of the next 100 ms while
// running), the edge shape by its edge-window read (edge_read; carried to the
// frames between reads).
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const { RunStats } = require('./wsmath.js');
const src = fs.readFileSync('app_measure.js', 'utf8');
const code = src.slice(src.indexOf('const MEAS_UNIT'), src.indexOf('// measFmt is one'));
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312
const c = { RunStats, readsNow: () => c.reads, reads: true, ws: { cur: "measure" }, st: { tdiv_s: 2e-4 }, frame: null,
  MEAS_ALL: ["Vpp", "Vmax", "Vmin", "Vmean", "Vrms", "Freq", "Period", "Duty", "ACrms", "Vtop", "Vbase", "Vampl", "Rise", "Fall", "+Width", "-Width", "Overshoot", "Preshoot"] };
vm.createContext(c);
vm.runInContext(fs.readFileSync('caps.js', 'utf8'), c);
const core = fs.readFileSync('app_core.js', 'utf8'), by = core.indexOf('const READ_BY');
vm.runInContext(core.slice(by, core.indexOf('\n];', by) + 3) + '\nthis.READ_BY = READ_BY;', c);
vm.runInContext(code + '\nthis.count = (id) => (measStats.get(id) || { n: 0 }).n; this.bounds = (id) => measStats.get(id).bounds;', c);
// TRLC-LINKS: REQ-DSO-217
const m = (rise) => ({ vpp: 3.3, rise_s: rise, edge_shape: true, has_timing: true, window_timing: true, freq: 1e6, period: 1e-6, duty: 50 });
const feed = [
  { seq: 1, meas_seq: 1, edge_read: 1, m1: m(25e-9) },
  { seq: 2, meas_seq: 1, edge_read: 1, m1: m(25e-9) }, // the same reading, a newer frame
  { seq: 3, meas_seq: 3, edge_read: 1, m1: m(25e-9) }, // a new reading, the edge carried
  { seq: 4, meas_seq: 4, edge_read: 2, m1: m(26e-9) }, // a new edge read
  { seq: 5, meas_seq: 5, m1: { vpp: 3.3, rise_s: 3e-9, has_timing: true, freq: 1e6 } }, // a raw frame: its own edges
];
for (const f of feed) { c.frame = f; c.measAccumulate(); }
assert.equal(c.count("1:Vpp"), 4, 'each reading once');
assert.equal(c.count("1:Rise"), 3, 'each edge read once, and the raw frame\'s own');
assert.equal(c.count("1:Freq"), 3, 'the timing the windows gave, once a read');
// a change that alters the readings is said for a while, however fast the
// captures come: by their number alone the note was gone before the table's
// next drawing (REQ-DSO-312: a new population, said so)
let now = 10000;
c.performance = {
  // TRLC-LINKS: REQ-DSO-312
  now: () => now };
assert.equal(c.measNote(), "", 'nothing changed yet');
c.st = { tdiv_s: 1e-4 };
for (let k = 0; k < 20; k++) { c.frame = { seq: 10 + k, meas_seq: 10 + k, m1: m(25e-9) }; c.measAccumulate(); now += 10; }
assert.equal(c.count("1:Vpp"), 20, 'counted from zero');
assert.equal(c.measNote(), "settings changed", 'still said after 20 captures in 0.2 s');
now += 4000;
assert.equal(c.measNote(), "", 'and gone after 4 s');
// another bandwidth limit, or anything else a reading depends on, is a new population
const changes = c.READ_BY.filter((b) => b.st).map((b) => ({ [b.st.replace("#", 1)]: 7 })).concat({ scale_gen: 9 });
assert.ok(changes.length >= 10, "the settings of READ_BY");
for (const change of changes) {
  c.st = { tdiv_s: 1e-4, ...change };
  c.frame = { seq: c.frame.seq + 1, meas_seq: c.frame.seq + 1, m1: m(25e-9) }; c.measAccumulate();
  assert.equal(c.count("1:Vpp"), 1, JSON.stringify(change));
}
// TRLC-LINKS: REQ-DSO-217
c.measRender = () => {};
// zeroed on the scope or another page: this page begins anew with it
c.st = { ...c.st, panel: {} }; c.measFollowZero();
assert.equal(c.count("1:Vpp"), 1, 'the first status is no zeroing');
c.st = { ...c.st, panel: { StatsZeroed: 1 } }; c.measFollowZero();
assert.equal(c.count("1:Vpp"), 0, 'zeroed on the scope');
// this page's own reset, which the scope counts too, begins one population, not two
{
  const button = {};
  // TRLC-LINKS: REQ-DSO-312
  Object.assign(c, { $: () => button, toast: String, within: Object, WRITE_WAIT_MS: 1 });
  // TRLC-LINKS: REQ-DSO-312
  c.fetch = async () => ({ ok: true });
  vm.runInContext(/^\$\("statsReset"\)[^]*?\n};\n/m.exec(src)[0], c);
  // TRLC-LINKS: REQ-DSO-312
  const status = (n) => { c.st = { ...c.st, panel: { StatsZeroed: n } }; c.measFollowZero(); };
  // TRLC-LINKS: REQ-DSO-312
  const three = () => { for (let k = 0; k < 3; k++) { c.frame = { seq: c.frame.seq + 1, meas_seq: c.frame.seq + 1, m1: m(25e-9) }; c.measAccumulate(); } };
  button.onclick(); status(1); three(); status(2);
  assert.equal(c.count("1:Vpp"), 3, 'the scope\'s count of the page\'s own reset began a second population');
  status(3);
  assert.equal(c.count("1:Vpp"), 0, 'another\'s reset still does');
  button.onclick(); three(); status(5);
  assert.equal(c.count("1:Vpp"), 0, 'its own and another\'s together too');
  button.onclick(); status(0); three(); status(1);
  assert.equal(c.count("1:Vpp"), 0, 'after a restart of the scope no old reset is waited for');
}
// a clipped record's peaks and a rise the samples do not resolve are bounds:
// marked, counted, and no mean of them (REQ-DSO-311)
const cut = { id: "pkpk", mark: ">", why: "Clipped" };
assert.equal(c.measBound("Vpp", { vpp: 1, said: [cut] }), cut);
assert.equal(c.measBound("Vmin", { vmin: 1, said: [{ ...cut, id: "max" }] }), null, 'the scope says nothing of it: it stands');
assert.equal(c.measBound("Vmean", { said: [{ id: "mean", mark: "", why: "Envelope" }] }), null);
assert.ok(Number.isNaN(c.measValue("Vmean", { vmean: 1, said: [{ id: "mean", mark: "", why: "Envelope" }] })), 'no reading, no value');
assert.ok(Number.isNaN(c.measValue("Overshoot", { overshoot: 0, said: [{ id: "ovsh", mark: "", why: "No levels" }] })));
assert.equal(c.measValue("Overshoot", { overshoot: 12 }), 12, 'of a single step too, where the scope says no word against it');
assert.equal(c.measValue("Rise", { rise_s: 1e-9, rise_lim_s: 2e-9, said: [{ id: "rise", mark: "<", why: "Too fast" }] }), 2e-9);
// TRLC-LINKS: REQ-DSO-217
c.measRender = () => {};
c.measReset("");
for (let k = 0; k < 3; k++) { c.frame = { seq: 50 + k, meas_seq: 50 + k, m1: { vpp: 1.6, said: [cut], freq: 1e3, has_timing: true } }; c.measAccumulate(); }
assert.equal(c.count("1:Vpp"), 0, 'a bound is no value to average');
assert.equal(c.bounds("1:Vpp"), 3, 'and counted');
assert.equal(c.count("1:Freq"), 3);
// a stopped record read anew at another probe factor is a new population of one,
// once its numbers are of that factor
c.st = { tdiv_s: 1e-4, probe1: 1 }; c.frame = { seq: 90, meas_seq: 90, m1: { vpp: 1 } }; c.measAccumulate();
c.st = { tdiv_s: 1e-4, probe1: 10 }; c.reads = false; c.measAccumulate();
assert.equal(c.count("1:Vpp"), 0, 'the numbers of the factor before are gone');
c.frame = { seq: 90, meas_seq: 90, m1: { vpp: 10 } }; c.reads = true; c.measAccumulate();
assert.equal(c.count("1:Vpp"), 1, 'the same record counts at the new factor');
console.log('ALL PASS');
