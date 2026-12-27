// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A page another browser took over asks the scope nothing more: no request leaves
// it, no timer of it fires, and what it plays ends.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-161
const read = (f) => fs.readFileSync(f, 'utf8');
const app = read('app.js'), shell = read('app_shell.js'), core = read('app_core.js');
const sent = [], timers = [], ended = [];
// TRLC-LINKS: REQ-DSO-161
const timer = (fn) => timers.push(fn);
// TRLC-LINKS: REQ-DSO-161
const end = (what) => () => ended.push(what);
// TRLC-LINKS: REQ-DSO-161
const el = () => ({ style: {}, focus: String, appendChild: String, querySelector: el });
const window = { setTimeout: timer, setInterval: timer,
  // TRLC-LINKS: REQ-DSO-161
  fetch: async (u) => { sent.push(u); return new Response('{"ok":true}'); } };
const c = { window, Response, AbortController, clearTimeout: String, performance, myEpoch: 7, shell: {}, pageStreamHeld: true, snd: {}, vis: { sy: {} },
  webdec: { worker: { terminate: end('worker') } }, sndClientStop: end('sound'), synthStop: end('notes'), visAudioPlay: end('audio'),
  // TRLC-LINKS: REQ-DSO-161
  document: { getElementById: () => null, createElement: el, body: { children: [], appendChild: String } } };
vm.createContext(c);
vm.runInContext(app.slice(app.indexOf('let superseded'), app.indexOf('let lvlDragging'))
  + 'const setTimeout = window.setTimeout;'
  + shell.slice(shell.indexOf('const ANSWER_WAIT_MS'), shell.indexOf('// a frame that arrives says'))
  + /^function showSuperseded[^]*?\n}\n/m.exec(core)[0], c);
(async () => {
  let ticks = 0;
  window.setInterval(() => ticks++, 120);
  await window.fetch('/api/stream/lines?from=0');
  timers[0]();
  assert.deepEqual([sent.length, ticks], [1, 1], 'a page that has the scope asks it');
  c.showSuperseded();
  for (const u of ['/api/stream/lines?from=0', '/api/sound.bin', '/api/status']) {
    const r = await window.fetch(u);
    assert.deepEqual([r.status, (await r.json()).ok], [409, false], u);
  }
  assert.deepEqual(sent, ['/api/stream/lines?from=0'], 'a page taken over asked the scope');
  window.setTimeout(() => ticks++, 10);
  for (const fire of timers) fire();
  assert.equal(ticks, 1, 'a timer of a page taken over fired');
  assert.deepEqual(ended.sort(), ['audio', 'notes', 'sound', 'worker']);
  await window.fetch('ui.css');
  assert.equal(sent.length, 2, 'what is not the scope is still loaded');
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
