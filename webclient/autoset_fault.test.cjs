// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Auto tells a scope that does not answer from a fault in the page's own code: after
// a sweep that did end the page said "no answer from the scope".
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const source = fs.readFileSync('app_core.js', 'utf8');
const code = /^async function readStatus[^]*?\n}\n/m.exec(source)[0] + /^async function autoset\([^]*?\n}\n/m.exec(source)[0];
// press presses Auto on a page whose applyStatus is apply and whose scope answers
// the n-th status read with answer(n): what the page says and logs, and whether the
// sweep counts as done.
// TRLC-LINKS: REQ-DSO-204
async function press(apply, answer) {
  let now = 0, reads = 0;
  const told = [], logged = [];
  const c = { autosetBusy: false, autosetDone: null, autosetAsked: null, st: {}, stServed: null, STATUS_WAIT_MS: 1000, WRITE_WAIT_MS: 1, ASK_WRITE_MS: 1, AUTOSET_WAIT_MS: 60000,
    // TRLC-LINKS: REQ-DSO-204
    $: () => ({ classList: { add: String, remove: String } }),
    // TRLC-LINKS: REQ-DSO-204
    goHome() {},
    applyStatus: apply, scopeText: String,
    // TRLC-LINKS: REQ-DSO-204
    within: () => ({}),
    // TRLC-LINKS: REQ-DSO-204
    toast: (t) => told.push(t),
    // TRLC-LINKS: REQ-DSO-204
    console: { error: (e) => logged.push(e.message) },
    // TRLC-LINKS: REQ-DSO-204
    Date: { now: () => now },
    // TRLC-LINKS: REQ-DSO-204
    setTimeout: (fn) => setImmediate(() => { now += 100; fn(); }),
    // TRLC-LINKS: REQ-DSO-204
    fetch: async (url) => {
      // TRLC-LINKS: REQ-DSO-204
      const json = async () => url === '/api/status' ? answer(reads++) : { ok: true };
      return { ok: true, json };
    } };
  c.ask = c.fetch;
  vm.createContext(c); vm.runInContext(code, c);
  await c.autoset('scope');
  return { told, logged, done: await c.autosetDone, busy: c.autosetBusy };
}
// TRLC-LINKS: REQ-DSO-204
const ends = (n) => ({ panel: { AutosetDone: n > 3 ? 1 : 0, AutosetBusy: n > 0 && n <= 3 } });
(async () => {
  let r = await press(() => { throw Error('chips is null'); }, ends);
  assert.deepEqual(r, { told: ['Autoset is done, but not all of it is shown: a fault in this page (chips is null): load it again'], logged: ['chips is null'], done: true, busy: false });
  // TRLC-LINKS: REQ-DSO-204
  r = await press(() => {}, (n) => { if (n) throw Error('gone'); return ends(0); });
  assert.deepEqual(r, { told: ['Autoset did not finish: no answer from the scope'], logged: [], done: false, busy: false });
  r = await press(() => {}, ends);
  assert.deepEqual(r, { told: [], logged: [], done: true, busy: false });
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
