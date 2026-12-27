// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The phone's Sound tab (remote_sound.js) follows the range and the smoothing
// chosen, says what the stream lost, and says why a scope has no audio stream
// without asking for it; the page's SOUND starts the tuner over when they change.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-265
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };
// TRLC-LINKS: REQ-DSO-274
const el = () => ({ children: [], style: {}, dataset: {}, classList: {
  // TRLC-LINKS: REQ-DSO-274
  toggle() {},
  // TRLC-LINKS: REQ-DSO-274
  remove() {},
  // TRLC-LINKS: REQ-DSO-274
  add() {} },
  // TRLC-LINKS: REQ-DSO-274
  setAttribute() {},
  // TRLC-LINKS: REQ-DSO-274
  addEventListener() {},
  // TRLC-LINKS: REQ-DSO-274
  appendChild(x) { this.children.push(x); },
  // TRLC-LINKS: REQ-DSO-274
  append() {},
  // TRLC-LINKS: REQ-DSO-274
  setLabel() {},
  // TRLC-LINKS: REQ-DSO-274
  setSub() {} });

// TRLC-LINKS: REQ-DSO-274
function phone(sound, settings) {
  const asked = [], ticks = [], c = { window: { RU: { h: el, button: el,
    // TRLC-LINKS: REQ-DSO-274
    toast() {} } }, performance: {
    // TRLC-LINKS: REQ-DSO-274
    now: () => 1e4 },
    // TRLC-LINKS: REQ-DSO-274
    clearInterval() {},
    // TRLC-LINKS: REQ-DSO-274
    setInterval: (f) => { ticks.push(f); return 1; }, setTimeout, TextDecoder, asked, ticks,
    // TRLC-LINKS: REQ-DSO-274
    ask: (url) => { asked.push(url); return url.startsWith('/api/sound.bin') ? new Promise(() => {}) : Promise.resolve({ ok: true,
      // TRLC-LINKS: REQ-DSO-274
      json: async () => url.startsWith('/api/caps') ? { features: { sound } } : { report: { settings } } }); },
    // TRLC-LINKS: REQ-DSO-274
    askPost: async () => ({
      // TRLC-LINKS: REQ-DSO-274
      json: async () => ({}) }),
      // TRLC-LINKS: REQ-DSO-274
      askOnce: (k, f) => f(), ASK_LONG_MS: 1, ASK_FILE_MS: 1 };
  vm.createContext(c);
  vm.runInContext(['sound.js', 'sound_client.js', 'remote_sound.js'].map((f) => fs.readFileSync(f, 'utf8')).join('\n').replace('window.RSOUND = {', 'window.RSOUND = { E, '), c);
  return c;
}
(async () => {
  // TRLC-LINKS: REQ-DSO-274
  const root = { hidden: false, append() {} };
  // ---- 22 Hz on the bass range
  let c = phone({ ok: true }, { ch: 0, range: 'bass', slow: true, a4: 440, ref: 'dbu' }), R = c.window.RSOUND;
  await R.show(root); await settle();
  const s = R.client, n = 1 << 16;
  for (let i = 0; i < n; i++) s.c1[i] = Math.sin(2 * Math.PI * 22 * i / s.rate);
  s.next = n; s.hdr = { active: true, rate: s.rate, losses: 2 };
  c.ticks[0]();
  assert.ok(Math.abs(R.state.hz - 22) < .2, 'the bass range: ' + R.state.hz + ' Hz');
  assert.equal(R.state.tuner.slow, true, 'the smoothing');
  assert.match(R.E.status.textContent, /2 losses/);
  assert.doesNotMatch(R.E.status.textContent, /gap-free/);
  R.hide();
  // ---- a scope with no audio stream
  c = phone({ ok: false, why: 'its FPGA has none' }, {}); R = c.window.RSOUND;
  await R.show(root); await settle();
  assert.deepEqual([...c.asked], ['/api/caps'], 'nothing else is asked');
  assert.match(R.E.status.textContent, /its FPGA has none/);
  await R.show(root); await settle();
  assert.equal(c.asked.length, 1);

  // ---- the page: another channel, set there or on the scope, starts over
  const src = fs.readFileSync('app_sound.js', 'utf8');
  // TRLC-LINKS: REQ-DSO-274
  const pick = (name) => { const i = src.indexOf('function ' + name + '('); return i < 0 ? '' : src.slice(i, src.indexOf('}\n', src.indexOf(name === 'sndCyclesNew' ? '{' : '\n}', i)) + 2); };
  for (const how of ['page', 'scope']) {
    const old = [{}], p = { snd: { settings: { ch: 0, range: '', slow: false, cycles: 8 }, cycles: old, cycleHist: old, cycleRange: { lo: 0 }, steady: { a: 1 }, strip: [1] },
      // TRLC-LINKS: REQ-DSO-274
      sndTuner: (slow) => ({ slow }), performance, sndWait: null,
      // TRLC-LINKS: REQ-DSO-274
      sndPostSettings() {},
      // TRLC-LINKS: REQ-DSO-274
      sndClientSync() {},
      // TRLC-LINKS: REQ-DSO-274
      held: () => true,
      // TRLC-LINKS: REQ-DSO-274
      $: () => ({}) };
    vm.createContext(p);
    vm.runInContext(pick('sndTuned') + pick('sndCyclesNew') + pick('sndSet') + pick('sndTakeReport'), p);
    if (how === 'page') p.sndSet({ ch: 1 }); else p.sndTakeReport({ settings: { ch: 1 } });
    assert.deepEqual([p.snd.cycleHist.length, p.snd.cycles.length, p.snd.cycleRange, Object.keys(p.snd.steady).length], [0, 0, null, 0], how);
    const kept = p.snd.tuner;
    p.sndTakeReport({ settings: { ch: 1 } });
    assert.equal(p.snd.tuner, kept, 'the same settings again change nothing');
  }
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
