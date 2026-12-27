// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The DBC file loaded for CAN stays in use when the view starts over (other
// decoder settings, another protocol and back), as its name does.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_visual.js', 'utf8'), at = src.indexOf('function visReset');
const c = Object.assign({ dcfg: { proto: 'canfd' }, vis: { dbcText: 'BO_ 291 Engine: 8 ECU\n SG_ Rpm : 0|16@1+ (0.25,0) [0|16383] "rpm" X\n', stream: {} } }, require('./visual.js'), {
  // TRLC-LINKS: REQ-DSO-278
  busSettings: () => '',
  // TRLC-LINKS: REQ-DSO-278
  visSide() {} });
vm.createContext(c);
vm.runInContext(src.slice(at, src.indexOf('\n}\n', at) + 3), c);
c.visReset();
assert.equal(c.vis.s.dbc && c.vis.s.dbc.get(291).name, 'Engine');
c.dcfg.proto = 'uart'; c.visReset();
assert.ok(!('dbc' in c.vis.s));
console.log('ALL PASS');
