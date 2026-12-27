// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The page says that a part of the scope's program failed and goes on, when the
// status counts one more, and does not say it over and over.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const told = [];
let now = 1000;
const c = { shell: {}, st: null,
  // TRLC-LINKS: REQ-DSO-1101
  performance: { now: () => now },
  // TRLC-LINKS: REQ-DSO-1101
  toast: (t, kind) => told.push([t, kind]), scopeText: String };
vm.createContext(c);
vm.runInContext(/^function shellFaults[^]*?\n}\n/m.exec(fs.readFileSync('app_shell.js', 'utf8'))[0], c);
// TRLC-LINKS: REQ-DSO-1101
const status = (s) => { c.st = { run_id: 1, ...s }; c.shellFaults(); return told.splice(0); };
assert.deepEqual(status({ program_faults: 2, last_fault: 'the sound: old' }), [], 'faults from before the page');
assert.deepEqual(status({ program_faults: 2, last_fault: 'the sound: old' }), []);
const said = [['Part of the scope restarted after a fault: the sound: index out of range', 'warn']];
assert.deepEqual(status({ program_faults: 3, last_fault: 'the sound: index out of range' }), said);
now += 5000;
assert.deepEqual(status({ program_faults: 9, last_fault: 'the sound: index out of range' }), [], 'said over and over');
now += 60000;
assert.deepEqual(status({ program_faults: 10, last_fault: 'the sound: index out of range' }), said);
assert.deepEqual(status({ program_faults: 10, handler_panics: 1, last_panic: 'GET /api/refs: nil map' }), [['A request to the scope ended in a fault: GET /api/refs: nil map', 'warn']]);
assert.deepEqual(status({ run_id: 2 }), [], 'started again');
assert.equal(status({ run_id: 2, program_faults: 1, last_fault: 'x' }).length, 1);
assert.match(/^function shellNotes[^]*?\n}\n/m.exec(fs.readFileSync('app_shell.js', 'utf8'))[0], /\n  shellFaults\(\);\n/, 'each status is looked at');
console.log('ALL PASS');
