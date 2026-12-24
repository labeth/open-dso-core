// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Bode's reference and DUT on a four-channel scope: every channel can be
// picked and is followed from the scope, and picking the other selector's
// channel swaps the two (REQ-DSO-125).
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const source = fs.readFileSync('app_views.js', 'utf8');
const els = {}, sent = [];
let tick = null;
// TRLC-LINKS: REQ-DSO-125
const el = (id) => els[id] || (els[id] = { value: "", textContent: "", classList: {
  // TRLC-LINKS: REQ-DSO-125
  toggle() {} } });
const c = { st: { bode_mode: 0, bode_ref: 0, bode_dut: 1 }, statusAsked: 0, view: { mode: "YT" }, $: el,
  // TRLC-LINKS: REQ-DSO-125
  held: () => false,
  // TRLC-LINKS: REQ-DSO-125
  send: async () => ({ ok: true }),
  // TRLC-LINKS: REQ-DSO-125
  sendBody: async (b) => { sent.push([b.value, b.lo, b.hi]); return { ok: true }; },
  // TRLC-LINKS: REQ-DSO-125
  bodeStatus() {},
  // TRLC-LINKS: REQ-DSO-125
  setInterval: (f) => { tick = f; } };
el("bodeRef").value = "0"; el("bodeDut").value = "1";
vm.createContext(c);
vm.runInContext(/^const bode = .*$/m.exec(fs.readFileSync('app.js', 'utf8'))[0] + '\n' + source.slice(source.indexOf('function bodeSend('), source.indexOf('// 1 Hz: refresh the curve')), c);
// TRLC-LINKS: REQ-DSO-125
const shown = () => [el("bodeRef").value, el("bodeDut").value].join();
// TRLC-LINKS: REQ-DSO-125
const scope = (ref, dut) => { c.st.bode_ref = ref; c.st.bode_dut = dut; c.statusAsked = Date.now() + 1e6; c.bodeFollow(); };
// TRLC-LINKS: REQ-DSO-125
const pick = (id, v) => { el(id).value = String(v); el(id).onchange(); return sent.at(-1).slice(1).join(); };

scope(2, 3); assert.equal(shown(), "2,3", "C3 and C4 set on the scope are shown");
assert.equal(pick("bodeRef", 0), "0,3", "C1 against C4");
scope(0, 3);
assert.equal(pick("bodeDut", 2), "0,2", "the DUT on C3");
c.statusAsked = 0; c.st.bode_ref = 0; c.st.bode_dut = 0; c.bodeFollow();
assert.equal(shown(), "0,2", "an older status does not undo the pick");
scope(0, 2);
assert.equal(pick("bodeRef", 2), "2,0", "picking the DUT's channel swaps the two"); assert.equal(shown(), "2,0");
scope(2, 0);
assert.equal(pick("bodeDut", 2), "0,2", "and the other way");
console.log('ALL PASS');
