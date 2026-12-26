// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The numbers beside a live picture are of the settings of now (app_core.js
// readsNow): none once the scope's status names later ones than the frame's.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_core.js', 'utf8');
const code = src.slice(src.indexOf('function readsNow'), src.indexOf('// measWhy is the reason'));
let written = 0;
const c = { frozen: false, frame: null, st: { running: true, scale_gen: 4 },
  // TRLC-LINKS: REQ-DSO-311
  updateMeas() { written++; } };
vm.createContext(c);
vm.runInContext(code + '\nthis.readsNow = readsNow; this.told = () => { scaleSent = -1; };', c);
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
for (const body of [{ control: 'vdiv', ch: 0, value: 1 }, { control: 'tdiv', value: 1e-3 }, { row: 'ch1.bwl', value: 1 }]) {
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
