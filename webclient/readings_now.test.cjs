// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The numbers beside a live picture are of the settings of now (app_core.js
// readsNow): none once the scope's status names later ones than the frame's.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_core.js', 'utf8');
const code = src.slice(src.indexOf('const READ_BY'), src.indexOf('// measWhy is the reason'));
let written = 0;
const c = { frozen: false, frame: null, st: { running: true, scale_gen: 4 },
  // TRLC-LINKS: REQ-DSO-311
  updateMeas() { written++; } };
vm.createContext(c);
vm.runInContext(code + '\nthis.readsNow = readsNow; this.readsAlike = readsAlike; this.told = () => { scaleSent = -1; asSent = false; };', c);
assert.equal(c.readsNow({ scale_gen: 4 }), true);
assert.equal(c.readsNow({ scale_gen: 3 }), false, 'a V/div was set since');
assert.equal(c.readsNow({ scale_gen: 5 }), true, 'the status is the older one');
assert.equal(c.readsNow({}), true, 'a scope that names none');
assert.equal(c.readsNow(null), false);
c.st.running = false;
assert.equal(c.readsNow({ scale_gen: 3 }), true, 'a stopped record keeps its own');
c.st.running = true; c.frozen = true;
assert.equal(c.readsNow({ scale_gen: 3 }), true, 'so does a frozen picture');
c.frozen = false;
// This page's own setting blanks them as it is sent, before any status tells.
c.frame = { scale_gen: 4 };
c.scaleAsked({ control: 'triglevel', value: 1 });
assert.equal(c.readsNow(c.frame), true, 'a trigger level changes no reading');
for (const body of [{ control: 'vdiv', ch: 0, value: 1 }, { control: 'tdiv', value: 1e-3 }, { row: 'ch1.bwl', value: 1 },
  { row: 'time.tdiv', value: 1 }, { row: 'acq.mode', value: 1 }]) {
  c.told(); written = 0;
  c.scaleAsked(body);
  assert.equal(c.readsNow(c.frame), false, JSON.stringify(body));
  assert.equal(written, 1, 'the cells are written at once');
}
assert.equal(c.readsNow({ scale_gen: 5 }), true, 'a capture at the new setting reads');
c.told();
assert.equal(c.readsNow(c.frame), true, 'the status says that nothing changed');
c.scaleAsked({ control: 'vdiv', ch: 0, value: 1 }); c.st.running = false;
assert.equal(c.readsNow(c.frame), true, 'a stopped record keeps its own');

// The probe factor and the invert are worked out on the record: numbers of others are
// none, on a stopped scope and one that waits for a trigger too, until the same record
// comes with those of now. What was sent blanks them before the status tells.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
const of = (probe, invert) => ({ scale_gen: 4, traces: [{ ch: 0, probe, invert }, { ch: 1, probe: 1 }] });
for (const running of [true, false]) {
  c.told(); c.st = { running, scale_gen: 4, probe1: 1, probe2: 1 };
  c.frame = of(1);
  assert.equal(c.readsNow(c.frame), true);
  for (const body of [{ control: 'probe', ch: 0, value: 10 }, { row: 'ch1.invert', value: 1 }, { control: 'invert', ch: 2, value: 1 }, { control: 'coupling', ch: 0, value: 1 }, { row: 'ch2.coupling', value: 1 }, { row: 'ch1.probe', value: 1 }]) {
    c.told(); written = 0;
    c.scaleAsked(body);
    assert.equal(c.readsNow(c.frame), false, JSON.stringify(body));
    assert.equal(written, 1);
  }
  c.told(); c.st.probe1 = 10;
  assert.equal(c.readsNow(c.frame), false, 'volts of the factor before');
  assert.equal(c.readsNow(of(10)), true, 'the same record at the new factor');
  c.st.inv1 = true;
  assert.equal(c.readsNow(of(10)), false, 'the sign before the invert');
  assert.equal(c.readsNow(of(10, true)), true);
  const ac = of(10, true); ac.traces[0].coupling = "DC";
  c.st.cpl1 = 0;
  assert.equal(c.readsNow(ac), true);
  c.st.cpl1 = 1;
  assert.equal(c.readsNow(ac), false, 'the mean before the AC coupling');
  assert.equal(c.readsNow(of(10, true)), true, 'a scope that does not say its coupling');
  ac.traces[0].coupling = "AC";
  assert.equal(c.readsNow(ac), true, 'the same record under AC');
  assert.equal(c.readsAlike(ac, of(10, true)), false);
  assert.equal(c.readsAlike(ac, { ...ac, seq: 9 }), true);
  c.frozen = true;
  assert.equal(c.readsNow(of(1)), true, 'a frozen picture keeps its own');
  c.frozen = false;
}
assert.equal(c.readsNow({ scale_gen: 4, traces: [{ ch: 0 }] }), true, 'a scope that does not say');

// The status that names another factor has the record asked for again, once.
const poll = src.slice(src.indexOf('    if (!setWrites.size) {'), src.indexOf('updateMeas(); runFollow()'));
const p = { frozen: false, setWrites: new Map(), got: { running: true, scale_gen: 4, probe1: 10 }, frame: of(1), st: null, lastSeq: 7 };
vm.createContext(p);
vm.runInContext(code + '\n' + poll, p);
assert.equal(p.lastSeq, 0, 'asked for again');
p.frame = of(10); p.lastSeq = 7;
vm.runInContext(poll, p);
assert.equal(p.lastSeq, 7, 'it reads: nothing to ask');
// a mean or an RMS that is withheld says why, in the words of what is shown
const why = src.slice(src.indexOf('function measWhy('), src.indexOf('\n}\n', src.indexOf('function measWhy(')) + 3);
const w = { st: null, frame: { scale_gen: 1 }, view: { c1: true },
  // TRLC-LINKS: REQ-DSO-311
  readsNow: () => true,
  // TRLC-LINKS: REQ-DSO-311
  measBound: () => null,
  // TRLC-LINKS: REQ-DSO-311
  measUnknown: (key) => key === "Vmean",
  // TRLC-LINKS: REQ-DSO-311
  chanName: (n) => "CH" + n };
vm.createContext(w);
vm.runInContext(why, w);
for (const [st, want] of [[{ running: true }, /stop to measure every sample/], [{ running: true, roll: true }, /use a faster time\/div/], [{ running: false }, /use a faster time\/div/]]) {
  w.st = st;
  assert.match(w.measWhy("Vmean", {}, 1), want, JSON.stringify(st));
}

