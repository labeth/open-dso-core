// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Taps on the phone: "Stack master?" starts on the first tap after it opened, and
// keep-awake turned off while it starts stays off.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const app = fs.readFileSync('remote_app.js', 'utf8'), ui = fs.readFileSync('remote_ui.js', 'utf8');
// TRLC-LINKS: REQ-DSO-220
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };
(async () => {
  // ---- COMPARE again: opened by a click, whose touch is over
  {
    const els = [], timers = [], sent = [], opened = [];
    // TRLC-LINKS: REQ-DSO-220
    const body = { append() {}, textContent: '' };
    const c = { document: {
      // TRLC-LINKS: REQ-DSO-220
      addEventListener() {},
      // TRLC-LINKS: REQ-DSO-220
      removeEventListener() {} },
      // TRLC-LINKS: REQ-DSO-220
      setTimeout: (f, ms) => timers.push({ f, ms }), S: {}, sh: { body,
      // TRLC-LINKS: REQ-DSO-220
      open: (t) => opened.push(t),
      // TRLC-LINKS: REQ-DSO-220
      close() {} },
      // TRLC-LINKS: REQ-DSO-220
      sheetOpen: (kind, t) => { opened.push('back:' + t); return body; },
        // TRLC-LINKS: REQ-DSO-220
        h: (tag, a, text) => { const e = Object.assign({ tag, text,
        // TRLC-LINKS: REQ-DSO-220
        focus() {},
        // TRLC-LINKS: REQ-DSO-220
        addEventListener() {} }, a); els.push(e); return e; },
      // TRLC-LINKS: REQ-DSO-220
      press: (e, o) => { e.tap = o.onTap; },
        // TRLC-LINKS: REQ-DSO-220
        actRow: (id, a) => sent.push(id + ' ' + a) };
    vm.createContext(c);
    const i = app.indexOf('  function masterReview()');
    vm.runInContext(app.slice(i, app.indexOf('\n  }\n', i) + 5), c);
    c.masterReview();
    const start = els.find((e) => e.text === 'Start');
    start.tap(); assert.deepEqual(sent, [], 'at once: not yet');
    timers.filter((t) => t.ms <= 300).forEach((t) => t.f());
    assert.equal(start.disabled, false, 'Start after 300 ms');
    start.tap(); start.tap();
    assert.deepEqual(sent, ['cmp.stack_master stack'], 'one request');
    assert.deepEqual(opened, ['back:Stack master?'], "the phone's Back closes it");
  }
  // ---- keep awake, turned off during its start
  for (const lock of [true, false]) {
    const waits = [], held = { lock: 0, video: 0 };
    // TRLC-LINKS: REQ-DSO-220
    const start = () => new Promise((r) => waits.push(r));
    const c = { performance: {
      // TRLC-LINKS: REQ-DSO-220
      now: () => c.now }, now: 1e6, window: { isSecureContext: true }, doc: {},
      // TRLC-LINKS: REQ-DSO-220
      store() {},
      // TRLC-LINKS: REQ-DSO-220
      toast() {},
      // TRLC-LINKS: REQ-DSO-220
      haptic() {},
      // TRLC-LINKS: REQ-DSO-220
      isWebKit: () => false,
      // TRLC-LINKS: REQ-DSO-220
      load: (k, d) => d,
      navigator: lock ? { wakeLock: {
        // TRLC-LINKS: REQ-DSO-220
        request: async () => { await start(); held.lock++; return {
        // TRLC-LINKS: REQ-DSO-220
        addEventListener() {},
        // TRLC-LINKS: REQ-DSO-220
        release: async () => { held.lock--; } }; } } } : {} };
    vm.createContext(c);
    const i = ui.indexOf('  const Wake = {'), k = ui.indexOf('  const kick = ');
    vm.runInContext(ui.slice(i, ui.indexOf('\n  };\n', i) + 6) + ui.slice(k, ui.indexOf('\n', k)) + '\nglobalThis.Wake = Wake; globalThis.kick = kick;', c);
    const W = c.Wake;
    W.video = {
      // TRLC-LINKS: REQ-DSO-220
      play: async () => { await start(); held.video = 1; },
      // TRLC-LINKS: REQ-DSO-220
      pause() { held.video = 0; } };
    const p = W.enable(); await settle();
    W.disable(); waits.shift()(); await p; await settle();
    assert.deepEqual([W.state().on, W.want, held.lock, held.video], [false, false, 0, 0], 'off while it starts, lock ' + lock);
    // off and on again while it starts: on, once
    const q = W.enable(); await settle(); W.disable(); W.enable();
    while (waits.length) { waits.shift()(); await settle(); }
    await q;
    assert.deepEqual([W.state().on, held.lock + held.video], [true, 1], 'wanted again, lock ' + lock);
    // the touch on the eye that starts it is not the click that stops it
    W.disable(); c.kick(); await settle(); waits.shift()(); await settle();
    // TRLC-LINKS: REQ-DSO-220
    c.refreshAll = () => {};
    const t = app.indexOf('  function toggleAwake()');
    vm.runInContext(app.slice(t, app.indexOf('\n  }\n', t) + 5), c);
    c.toggleAwake(); await settle();
    assert.equal(W.state().on, true, 'the same tap');
    c.now += 1000; c.toggleAwake();
    assert.equal(W.state().on, false, 'the next tap');
  }
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
