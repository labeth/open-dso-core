// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Listen and the takes of the browser's SOUND (sound_client.js): a take plays
// without a gap or an overrun at the phone's slow tick and at quarter speed, a
// start that failed can be tried again, one stopped meanwhile stays off, and an
// answer for the stream or the take before is not taken.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-265
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

// TRLC-LINKS: REQ-DSO-265
function client(more) {
  // TRLC-LINKS: REQ-DSO-265
  const c = Object.assign({ window: {}, performance: { now: () => c.now }, now: 0, setTimeout, clearTimeout, TextDecoder, ASK_FILE_MS: 1, ASK_LONG_MS: 1 }, more);
  vm.createContext(c);
  vm.runInContext(['sound.js', 'sound_client.js', 'sound_worklet.js'].map((f) => fs.readFileSync(f, 'utf8')).join('\n') + ';Object.assign(globalThis, { SoundPlayerCore });', c);
  c.snd = c.sndClient();
  return c;
}
// TRLC-LINKS: REQ-DSO-275
const reply = (hdr, n) => {
  const h = Buffer.from(JSON.stringify(Object.assign({ n, first: 0, next: n, rate: 61035.15625, scales: [{ from: 0, vpc: [.04, .04], off: [0, 0] }] }, hdr)));
  const b = Buffer.alloc(8 + h.length + 4 * n);
  b.write('SB'); b.writeUInt32LE(h.length, 4); h.copy(b, 8);
  // TRLC-LINKS: REQ-DSO-265
  return { ok: true, arrayBuffer: async () => b.buffer.slice(b.byteOffset, b.byteOffset + b.length) };
};

(async () => {
  // ---- a take of ten seconds, its window looped, ticks as far apart as the pages'
  for (const [tick, speed] of [[100, 1], [120, 1], [120, .5], [120, .25]]) {
    const c = client(), s = c.snd, n = Math.round(10 * s.rate), out = 48000, block = 1024, o = new Float32Array(block);
    const core = new c.SoundPlayerCore({ srcRate: s.rate, targetMs: 160 }, out, (m) => c.sndWorkletMsg(s, { data: m }));
    // TRLC-LINKS: REQ-DSO-265
    s.audio.on = true; s.audio.node = { port: { postMessage: (m) => core.onMsg(m) } };
    s.take = { id: 1, n, first: 0, rate: s.rate, c1: new Float32Array(n).fill(.1), c2: new Float32Array(n) }; s.takeOn = true;
    s.tview = { from: 0, span: n }; s.play.speed = speed;
    let next = 0, quiet = 0;
    for (let b = 0; b * block / out < 20; b++) {
      c.now = 1000 * b * block / out;
      while (next <= c.now) { c.sndTakeFeed(s); next += tick; }
      core.render(o, o, c.now / 1000);
      if (c.now > 1000 && !core.primed) quiet++;
    }
    assert.deepEqual([core.under, core.over, quiet], [0, 0, 0], `tick ${tick} ms, speed ${speed}: underruns, overruns, silent blocks`);
  }

  // ---- a start that fails, and one stopped or doubled while it waits
  {
    let fail = true, made = 0, open = [], wait = false;
    // TRLC-LINKS: REQ-DSO-265
    class AC {
      // TRLC-LINKS: REQ-DSO-265
      constructor() { made++; this.audioWorklet = {
      // TRLC-LINKS: REQ-DSO-265
      addModule: async () => { if (wait) await new Promise((r) => open.push(r)); if (fail) throw new Error('no module'); } }; }
      // TRLC-LINKS: REQ-DSO-265
      resume() { this.runs = true; }
      // TRLC-LINKS: REQ-DSO-265
      suspend() { this.runs = false; }
      // TRLC-LINKS: REQ-DSO-265
      close() {} }
    const c = client({ window: { AudioContext: AC }, AudioWorkletNode: class {
      // TRLC-LINKS: REQ-DSO-265
      constructor() { this.port = {
      // TRLC-LINKS: REQ-DSO-265
      postMessage() {} }; }
      // TRLC-LINKS: REQ-DSO-265
      connect() {} } }), s = c.snd;
    s.shown = true;
    await assert.rejects(c.sndClientListen(s, true), /no module/);
    fail = false;
    assert.equal(await c.sndClientListen(s, true), true, 'the next start');
    c.sndClientStop(s);
    s.audio.ctx = s.audio.node = null; wait = true; made = 0;
    let p = c.sndClientListen(s, true);
    c.sndClientStop(s); // SOUND left
    await settle(); open.forEach((r) => r()); await p;
    assert.deepEqual([s.audio.on, !!s.audio.ctx.runs], [false, false], 'left during the start');
    s.audio.ctx = s.audio.node = null; open = []; made = 0;
    p = [c.sndClientListen(s, true), c.sndClientListen(s, true)];
    await settle(); open.forEach((r) => r()); await Promise.all(p);
    assert.deepEqual([s.audio.on, made], [true, 1], 'two taps, one player');
  }

  // ---- late answers of the stream and of the takes
  {
    // TRLC-LINKS: REQ-DSO-265
    const asked = [], c = client({ ask: (url) => new Promise((ok) => asked.push({ url, ok })) }), s = c.snd;
    c.sndClientStart(s); c.sndClientStop(s); c.sndClientStart(s);
    asked[0].ok(reply({ active: true }, 1000)); await settle();
    assert.equal(s.next, 0, 'the answer for the stream that was left');
    asked[1].ok(reply({ active: true }, 500)); await settle();
    assert.equal(s.next, 500);
    c.sndClientStop(s); asked.length = 0;
    // TRLC-LINKS: REQ-DSO-265
    const take = (id) => c.sndClientSync(s, { mode: 'stopped', take: id });
    take(1); take(2); take(3); take(3);
    assert.equal(asked.length, 1, 'one download on its way');
    asked[0].ok(reply({ id: 1 }, 100)); await settle();
    assert.equal(asked.length, 2, 'then the newest wanted');
    asked[1].ok(reply({ id: 3 }, 100)); await settle();
    assert.deepEqual([asked.length, s.take.id, s.takeBusy], [2, 3, 0]);
    // its error stands beside a stream that goes on
    take(4); asked[2].ok({ ok: false, status: 503 }); await settle();
    c.sndClientStart(s); asked[3].ok(reply({ active: true, first: 500, next: 510 }, 10)); await settle();
    assert.match(s.takeErr + s.err, /HTTP 503/);
  }

  // ---- the meters of a take read its window, wherever the cursor stands
  {
    const c = client(), s = c.snd, n = 100000;
    s.take = { id: 1, n, c1: Float32Array.from({ length: n }, (_, i) => i), c2: new Float32Array(n) }; s.takeOn = true;
    s.tview = { from: 5000, span: 1000 }; s.focus = 5999;
    const x = c.sndLevelSamples(s, 0);
    assert.deepEqual([x[0], x.length], [5000, 1000]);
  }

  // ---- what a stream lost is not gap-free
  const c = client();
  assert.equal(c.sndStreamText({ rate: 61035, losses: 0 }), 'gap-free 61.0 kSa/s');
  assert.equal(c.sndStreamText({ rate: 61035, losses: 3 }), '61.0 kSa/s · 3 losses');
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
