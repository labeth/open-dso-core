// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The browser demo's page: a request the bench page never answers ends, a knob
// whose turn was lost turns again, and a form typed in and left applies nothing.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const sw = fs.readFileSync('../simdemo/site/sw.js', 'utf8'), demo = fs.readFileSync('../simdemo/site/demo.js', 'utf8');
// TRLC-LINKS: REQ-DSO-298
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };
(async () => {
  // ---- the service worker
  {
    const timers = [], on = {}, posted = [];
    // TRLC-LINKS: REQ-DSO-298
    const page = { url: 'http://x/', postMessage: (m) => posted.push(m) };
    const c = { self: { registration: { scope: 'http://x/' }, location: { origin: 'http://x' },
      // TRLC-LINKS: REQ-DSO-298
      addEventListener: (e, f) => { on[e] = f; }, clients: {
      // TRLC-LINKS: REQ-DSO-298
      matchAll: async () => [page] } }, URL, Response, Headers,
      // TRLC-LINKS: REQ-DSO-298
      setTimeout: (f, ms) => { timers.push({ f, ms }); return timers.length - 1; },
        // TRLC-LINKS: REQ-DSO-298
        clearTimeout: (i) => { timers[i] = null; } };
    vm.createContext(c); vm.runInContext(sw, c);
    // TRLC-LINKS: REQ-DSO-298
    const get = () => { let r; on.fetch({ request: { url: 'http://x/api/status', method: 'GET', headers: [] },
      // TRLC-LINKS: REQ-DSO-298
      respondWith: (p) => { r = p; } }); return r; };
    let got = get(); await settle();
    on.message({ data: { type: 'answer', id: posted[0].id, status: 200, headers: [], body: 'ok' } });
    assert.equal((await got).status, 200);
    got = get(); await settle();
    const t = timers.filter(Boolean);
    assert.equal(t.length, 1, 'a request has an end, and an answered one leaves no timer');
    t[0].f();
    assert.equal((await got).status, 502, 'no answer');
  }
  // ---- the knob
  {
    const i = demo.indexOf('function wireKnob'), from = demo.indexOf('let angle', i), to = demo.indexOf('// TRLC-LINKS', demo.indexOf('const flush', from));
    let fail = true; const sent = [], said = [];
    const c = { it: { knob: 'tdiv', label: 'Time' }, el: {
      // TRLC-LINKS: REQ-DSO-298
      querySelector: () => ({ style: {} }) },
      // TRLC-LINKS: REQ-DSO-298
      flash: (m) => said.push(m),
      // TRLC-LINKS: REQ-DSO-298
      api: async (p, b) => { sent.push(b.detents); if (fail) throw new Error('gone'); return { ok: true }; } };
    vm.createContext(c);
    vm.runInContext('(() => {' + demo.slice(from, to) + ' globalThis.turn = turn; })()', c);
    process.on('unhandledRejection', () => {});
    c.turn(1); await settle();
    fail = false; c.turn(2); await settle();
    assert.deepEqual(sent, [1, 2], 'a turn after a lost one');
    assert.match(said.join(), /gone/);
  }
  // ---- the form
  {
    const i = demo.indexOf("form.addEventListener('input'"), code = demo.slice(i, demo.indexOf('\n', i));
    const on = {}, timers = []; let applied = 0;
    // TRLC-LINKS: REQ-DSO-298
    const form = { isConnected: true, addEventListener: (e, f) => { on[e] = f; } };
    const c = { form, typing: 0,
      // TRLC-LINKS: REQ-DSO-298
      showRows() {},
      // TRLC-LINKS: REQ-DSO-298
      $: () => ({ checked: true }),
      // TRLC-LINKS: REQ-DSO-298
      clearTimeout() {},
      // TRLC-LINKS: REQ-DSO-298
      setTimeout: (f) => timers.push(f),
      // TRLC-LINKS: REQ-DSO-298
      applyWave: () => { applied++; } };
    vm.createContext(c); vm.runInContext('let t;' + code, c);
    on.input(); timers.pop()(); assert.equal(applied, 1);
    on.input(); form.isConnected = false; timers.pop()();
    assert.equal(applied, 1, 'the form of another tab');
  }
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
