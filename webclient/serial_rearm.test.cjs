// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The Trigger on bytes key against a scope that answers late: decoding turned
// off takes an arm back at once, so the next press arms anew though the first
// arm's answer is still out; a status read before a command is not its answer;
// and a trigger armed at the scope is the scope's, whatever this page armed or
// edited before.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const source = fs.readFileSync('app_serialtrig.js', 'utf8');
// TRLC-LINKS: REQ-DSO-206
const settle = () => new Promise((r) => setTimeout(r, 5));

// page loads the panel over a scope whose serialmode answers wait for release.
// TRLC-LINKS: REQ-DSO-206
function page() {
  const els = {}, sent = [], waiting = [];
  let tick;
  for (const id of ['stArm', 'stStats', 'stAddr', 'stRW', 'stBytes', 'dsClock', 'decThr']) {
    const on = new Set();
    els[id] = { value: '', textContent: '', classList: {
      // TRLC-LINKS: REQ-DSO-206
      contains: (k) => on.has(k),
      // TRLC-LINKS: REQ-DSO-206
      add: (k) => on.add(k),
      // TRLC-LINKS: REQ-DSO-206
      remove: (k) => on.delete(k),
      // TRLC-LINKS: REQ-DSO-206
      toggle: (k, v) => { if (v) on.add(k); else on.delete(k); } } };
  }
  els.stRW.value = '2';
  const c = {
    // TRLC-LINKS: REQ-DSO-206
    scopeSweeps: () => false,
    dcfg: { proto: 'uart', bits: 8, baud: 115200, auto: true }, st: { serial_mode: 0 }, statusAsked: Date.now(), STATUS_WAIT_MS: 1, document: {},
    // TRLC-LINKS: REQ-DSO-206
    $: (id) => els[id],
    // TRLC-LINKS: REQ-DSO-206
    within: () => ({}), STATUS_WAIT_MS: 1, WRITE_WAIT_MS: 1,
    // TRLC-LINKS: REQ-DSO-206
    send: (control, value) => { sent.push(value); return new Promise((r) => waiting.push(r)); },
    // TRLC-LINKS: REQ-DSO-206
    json: async () => ({ ok: true }),
    // TRLC-LINKS: REQ-DSO-206
    fetch: async () => ({ ok: true, json: c.json }),
    // TRLC-LINKS: REQ-DSO-206
    setInterval: (f) => { tick = f; } };
  vm.createContext(c); vm.runInContext(source, c);
  return { c, els, sent,
    // TRLC-LINKS: REQ-DSO-206
    on: () => els.stArm.classList.contains('on'),
    // TRLC-LINKS: REQ-DSO-206
    release: async (ok = true) => { while (waiting.length) { waiting.shift()({ ok }); await settle(); } },
    // TRLC-LINKS: REQ-DSO-206
    status: (mode, asked) => { c.st = { serial_mode: mode }; c.statusAsked = asked; tick(); },
    // TRLC-LINKS: REQ-DSO-206
    decode: (proto) => { c.dcfg.proto = proto; c.stOnDecodeChange(); } };
}

const tests = {
  // TRLC-LINKS: REQ-DSO-206
  'a press after decoding went off arms, the first arm still unanswered': async () => {
    const p = page(); await settle();
    p.els.stArm.onclick(); await settle();
    assert.ok(p.on());
    p.decode('off'); assert.ok(!p.on());
    p.decode('usb');
    p.els.stArm.onclick(); await settle();
    assert.deepEqual(p.sent, [1, 0, 1], 'the press was taken as a cancel: ' + p.els.stStats.textContent);
    assert.ok(p.on());
    await p.release();
    assert.deepEqual(p.sent, [1, 0, 1], 'the first arm\'s end takes nothing back');
    assert.ok(p.on());
  },
  // TRLC-LINKS: REQ-DSO-206
  'that second arm is cancelled by a press as the first is': async () => {
    const p = page(); await settle();
    p.els.stArm.onclick(); await settle();
    p.decode('off'); p.decode('usb');
    p.els.stArm.onclick(); await settle();
    p.els.stArm.onclick(); await settle();
    p.release(); await settle(); await settle(); await p.release();
    await settle(); await p.release();
    assert.equal(p.sent.at(-1), 0, 'taken back: ' + p.sent);
    assert.ok(!p.on());
  },
  // TRLC-LINKS: REQ-DSO-206
  'a status read before the disarm is not its answer': async () => {
    const p = page(); await settle();
    p.els.stArm.onclick(); await settle();
    p.decode('off'); p.decode('usb'); // the page's status still says off, from before the arm
    p.status(0, Date.now() - 1000);
    p.status(1, Date.now() - 500); // read between the arm and the disarm
    assert.ok(!p.on(), 'the arm just taken back shows armed again');
    await p.release();
    p.status(0, Date.now() + 1);
    p.status(1, Date.now() + 2000);
    assert.ok(p.on(), 'an arm made at the scope since is followed');
  },
  // TRLC-LINKS: REQ-DSO-206
  'the same match armed at the scope, decoding off here since, stays armed': async () => {
    const p = page(); await settle();
    p.els.stArm.onclick(); await settle(); await p.release();
    p.status(1, Date.now() + 1);
    p.decode('off'); await p.release();
    p.status(0, Date.now() + 1); // off, as this page asked
    p.status(1, Date.now() + 5000); await settle(); // armed at the scope
    p.status(1, Date.now() + 6000); await settle();
    assert.deepEqual(p.sent, [1, 0], 'the page disarmed the scope\'s own trigger');
    assert.ok(p.on(), 'shown as the scope has it');
    p.decode('uart'); p.decode('off'); await settle();
    assert.deepEqual(p.sent, [1, 0], 'nor does decoding turned on and off here');
  },
  // TRLC-LINKS: REQ-DSO-206
  'a match only edited here does not make the scope\'s trigger this page\'s': async () => {
    const p = page(); p.c.dcfg.proto = 'off'; await settle();
    p.els.stBytes.value = '55'; p.els.stBytes.onchange();
    p.status(1, Date.now() + 1); await settle();
    p.status(1, Date.now() + 1000); await settle();
    assert.deepEqual(p.sent, [], 'the page disarmed the scope\'s own trigger');
    assert.ok(p.on());
  },
  // TRLC-LINKS: REQ-DSO-206
  'a disarm the scope did not take is sent again': async () => {
    const p = page(); await settle();
    p.els.stArm.onclick(); await settle(); await p.release();
    p.status(1, Date.now() + 1);
    p.decode('off'); await p.release(false);
    p.status(1, Date.now() + 1000); await settle();
    assert.deepEqual(p.sent, [1, 0, 0]);
    await p.release(); p.status(0, Date.now() + 1);
    assert.ok(!p.on());
  },
};
(async () => {
  let bad = 0;
  for (const [name, f] of Object.entries(tests)) try { await f(); console.log('ok  - ' + name); } catch (e) { bad++; console.log('FAIL- ' + name + ': ' + e.message.split('\n')[0]); }
  if (bad) process.exit(1);
  console.log('ALL PASS');
})();
