// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The numbers beside a live picture are of the settings of now (app_core.js
// readsNow): none once the scope's status names later ones than the frame's.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_core.js', 'utf8');
const code = src.slice(src.indexOf('function readsNow'), src.indexOf('// measWhy is the reason'));
const c = { frozen: false, st: { running: true, scale_gen: 4 } };
vm.createContext(c);
vm.runInContext(code + '\nthis.readsNow = readsNow;', c);
assert.equal(c.readsNow({ scale_gen: 4 }), true);
assert.equal(c.readsNow({ scale_gen: 3 }), false, 'a V/div was set since');
assert.equal(c.readsNow({ scale_gen: 5 }), true, 'the status is the older one');
assert.equal(c.readsNow({}), true, 'a scope that names none');
assert.equal(c.readsNow(null), false);
c.st.running = false;
assert.equal(c.readsNow({ scale_gen: 3 }), true, 'a stopped record keeps its own');
c.st.running = true; c.frozen = true;
assert.equal(c.readsNow({ scale_gen: 3 }), true, 'so does a frozen picture');
