// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-214, REQ-DSO-308
// The page names what the shown record went through and the bandwidth that
// leaves, and the packet list says what stretch of the record it is of.
"use strict";
const fs = require('node:fs'), vm = require('node:vm'), assert = require('node:assert/strict');
// TRLC-LINKS: REQ-DSO-308
const whole = (file, name) => { const src = fs.readFileSync(file, 'utf8'), at = src.indexOf('function ' + name + '('), end = src.indexOf('\n}\n', at); assert.ok(at >= 0, name); return src.slice(at, end + 3); };
const c = { frozen: false, st: { running: true, band: "sram" }, frame: null,
  // TRLC-LINKS: REQ-DSO-308
  frameLen: () => 1000,
  // TRLC-LINKS: REQ-DSO-308
  frameDtS: () => 1e-6 };
vm.createContext(c);
vm.runInContext(fs.readFileSync('app.js', 'utf8').split('\n').find((l) => l.startsWith('const ENG_PFX')) + '\n' + whole('app.js', 'eng') + whole('app_shell.js', 'engTrim') + whole('app_shell.js', 'acqName') + whole('caps.js', 'capturedRange') + whole('app_bus.js', 'busCovers') +
  fs.readFileSync('app_bus.js', 'utf8').split('\n').find((l) => l.startsWith('function busPreview')), c);
for (const [f, s, want] of [
  [{ filter: "average 3/16", bandwidth_hz: 398000 }, { acq_mode: 1, running: true, avg_count: 16 }, "Avg 16 · 400 kHz"],
  [{ filter: "CIC3; ERES 63-point boxcar", bandwidth_hz: 13734 }, { acq_mode: 0, running: false }, "ERes 63 · 14 kHz"],
  [{}, { acq_mode: 1, running: true, avg_count: 4 }, "Avg 4"],
  [{}, { acq_mode: 1, running: false, avg_count: 4 }, ""], // stopped on before it was set
  [{}, { acq_mode: 3, running: true }, "Peak"],
  [{}, { acq_mode: 3, running: true, peak_why: "no" }, ""],
  [{ bandwidth_hz: 1e6 }, { acq_mode: 0, running: true }, ""],
]) assert.equal(c.acqName(f, s), want, JSON.stringify([f, s]));
c.frame = {};
assert.equal(c.busCovers(), " Rows are of the 1.00 ms shown while running.");
c.st.running = false;
assert.equal(c.busCovers(), " Rows are of the whole record, 1.00 ms.");
c.frame.held = [[250, 300]];
assert.match(c.busCovers(), /longest stretch without a gap, 700 .s of 1.00 ms/);
console.log('ALL PASS');
