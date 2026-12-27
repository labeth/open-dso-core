// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Visual's digital audio ends when its view is left, for another BUS view or
// another workspace: the sound and Live stop, the time/div it borrowed goes back,
// and a record still on its way is not taken.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const bus = fs.readFileSync('app_bus.js', 'utf8'), vis = fs.readFileSync('app_visual.js', 'utf8');
// TRLC-LINKS: REQ-DSO-280
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

// TRLC-LINKS: REQ-DSO-280
async function leave(how) {
  const els = {}, sent = [], timers = new Set(), hooks = [];
  let answer, stopped = 0;
  // TRLC-LINKS: REQ-DSO-280
  const c = { document: { querySelectorAll: () => [], hidden: false }, dcfg: { proto: 'spdif', line: 1 }, st: { tdiv_s: 1e-3, tdivs: [1e-6, 1e-5, 1e-4, 1e-3] }, ws: { cur: 'bus', busView: 'visual' }, WS_HOOKS: hooks,
    busResume: '', pageStreamHeld: false, busStreamAsk: null, busScopeWas: false, performance,
      // TRLC-LINKS: REQ-DSO-280
      clearTimeout: (t) => timers.delete(t),
      // TRLC-LINKS: REQ-DSO-280
      setTimeout: (f) => { timers.add(f); return f; },
    // TRLC-LINKS: REQ-DSO-280
    $: (id) => els[id] || (els[id] = { classList: {
      // TRLC-LINKS: REQ-DSO-280
      toggle() {},
      // TRLC-LINKS: REQ-DSO-280
      remove() {} } }),
      // TRLC-LINKS: REQ-DSO-280
      send: async (k, v) => { sent.push([k, v]); c.st.tdiv_s = v; },
      // TRLC-LINKS: REQ-DSO-280
      recordMax: () => 0, eng: String,
      // TRLC-LINKS: REQ-DSO-280
      within: () => ({}),
    // TRLC-LINKS: REQ-DSO-280
    busEyeOn() {},
      // TRLC-LINKS: REQ-DSO-280
      busEyeOff() {},
      // TRLC-LINKS: REQ-DSO-280
      busRoom() {},
      // TRLC-LINKS: REQ-DSO-280
      busRenderTable() {},
      // TRLC-LINKS: REQ-DSO-280
      busStreamNA() {},
      // TRLC-LINKS: REQ-DSO-280
      busScopeStream() {},
      // TRLC-LINKS: REQ-DSO-280
      busScopeStreaming: () => false,
      // TRLC-LINKS: REQ-DSO-280
      busStreamOk: () => false,
      // TRLC-LINKS: REQ-DSO-280
      visStreamed: () => false,
      // TRLC-LINKS: REQ-DSO-280
      pageStreamRelease() {},
    // TRLC-LINKS: REQ-DSO-280
    visSide() {},
      // TRLC-LINKS: REQ-DSO-280
      visDraw() {},
      // TRLC-LINKS: REQ-DSO-280
      visReset() {},
      // TRLC-LINKS: REQ-DSO-280
      fetch: () => new Promise((r) => { answer = r; }) };
  vm.createContext(c);
  // TRLC-LINKS: REQ-DSO-280
  const cut = (s, from, to) => { const i = s.indexOf(from), j = s.indexOf(to, i); assert.ok(i >= 0 && j > i, from); return s.slice(i, j); };
  vm.runInContext(cut(vis, 'const vis = {', '\n};') + '\n};\n' + cut(vis, 'function visShown', '\n') + '\n' + fs.readFileSync('app_visual_audio.js', 'utf8') +
    cut(bus, 'function busSetView', '// busAskStream puts') + (bus.includes('function busAudioOff') ? cut(bus, 'function busAudioOff', '\n') + '\n' : '') + cut(bus, 'WS_HOOKS.push', '\n});') + '\n});', c);
  // TRLC-LINKS: REQ-DSO-280
  c.stop = () => { stopped++; };
  vm.runInContext('vis.audio.on = vis.audio.live = true; vis.audio.play = { src: { stop }, g: {} }; vis.s = {}; vis.proto = "spdif"; visAudioCapture();', c);
  await settle();
  assert.equal(sent.length, 1, 'the time/div is borrowed');
  how(c, hooks[0]);
  assert.deepEqual([sent.at(-1), stopped], [['tdiv', 1e-3], 1], 'the time/div and the sound after leaving');
  // TRLC-LINKS: REQ-DSO-280
  answer({ ok: false, status: 503, json: async () => ({ err: 'late' }) });
  await settle();
  const a = vm.runInContext('vis.audio', c);
  assert.deepEqual([a.on, a.live, a.busy, a.res, a.msg.includes('late'), timers.size], [false, false, false, null, false, 0], 'after the late record');
}
(async () => {
  await leave((c) => c.busSetView('packets'));
  await leave((c, hook) => { c.ws.cur = 'scope'; hook.leave('bus'); });
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
