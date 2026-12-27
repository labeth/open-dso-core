// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Every word or frame lost between the scope's stream and its transcript is
// said, once, with its size and between the frames it lay between: frames a
// failed post carried are sent again, words the scope's ring gave up or the
// stream lost come back as a loss of that many words, and a page that starts
// behind the ring says what nobody decoded.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const posts = [], says = [];
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
let answer = () => ({ ok: true, status: 204 });
const c = { console, performance, TextDecoder, TextEncoder, URL, setTimeout, clearTimeout,
  // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
  postMessage: (m) => says.push(m),
  // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
  importScripts: (...fs_) => fs_.forEach((f) => vm.runInContext(fs.readFileSync(f, 'utf8'), c, { filename: f })),
  // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
  fetch: async (url, o) => { posts.push(o.body); return answer(); } };
c.self = c;
c.globalThis = c;
vm.createContext(c);
vm.runInContext(fs.readFileSync('webdec_worker.js', 'utf8'), c, { filename: 'webdec_worker.js' });

const hdr = { session: 5, proto: "lin", params: { chA: 0, baud: 19200 }, periodS: 1e-6, lines: 1, closeN: 100, maxN: 10000, leadN: 0,
  pushN: 1 << 20, keepWords: 20, leadWords: 2, decoded: 1600, lag: 0 };
c.hdr = hdr;
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
const run = (s) => vm.runInContext(s, c);
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
const start = () => run('wd.sess = new WebDecSession(hdr, self); wd.stat = wdNewStat(hdr); wd.retryAt = 0; wd.sess');
// frame is a decoded frame at stream sample i0.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
const frame = (i0) => ({ i0, i1: i0 + 10, spans: [{ i0, i1: i0 + 10, kind: "data", val: 0x55, text: "55" }] });
// chunk is words of a quiet line from stream sample index on.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
const chunk = (index, words, brk) => ({ index, words, brk: !!brk, check: false, bytes: 8, toks: new Uint32Array([0x80000000 + words, 0xffff]) });
// sent is a post's frames: a frame's first sample, or "lost words @ sample".
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
function sent(b) {
  const v = new DataView(b), out = [];
  for (let k = 0, o = 20; k < v.getUint32(16, true); k++) {
    const i0 = v.getUint32(o, true), spans = v.getUint16(o + 16, true), text = v.getUint8(o + 18);
    o += 20 + text;
    out.push(v.getUint8(o + 12) === 6 ? `lost ${v.getUint32(o + 8, true)} @ ${i0}` : i0);
    o += 13 * spans;
  }
  return out;
}
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
const through = (b) => new DataView(b).getUint32(8, true);

(async () => {
  // a full queue, a scope that fails and one that is away: the frames go again
  for (const a of [() => ({ ok: false, status: 503 }), () => ({ ok: false, status: 500 }), () => { throw new Error("away"); }]) {
    posts.length = 0;
    const s = start();
    s.started = true;
    s.frames.push(frame(2000), frame(2100));
    answer = a;
    assert.equal(await run('wdPost(false)'), true, "a post that failed does not end the session");
    s.frames.push(frame(2200));
    assert.match(run('wd.stat.err'), /sending again/);
    assert.equal(run('wd.stat.frames'), 0, "frames counted that the scope never had");
    // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
    answer = () => ({ ok: true, status: 204 });
    await run('wdPost(true)');
    assert.deepEqual(sent(posts[1]), [2000, 2100, 2200]);
    assert.equal(run('wd.stat.frames'), 3);
    assert.equal(s.frames.length, 0);
    assert.equal(run('wd.stat.err'), "");
  }
  // the scope took the decode back: it counts the rest itself
  // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
  answer = () => ({ ok: false, status: 409 });
  start().frames.push(frame(2000));
  assert.equal(await run('wdPost(true)'), false);
  // a queue's worth in parts, each saying how far it runs
  // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
  answer = () => ({ ok: true, status: 204 });
  posts.length = 0;
  let s = start();
  for (let k = 0; k < 10000; k++) s.frames.push(frame(2000 + 20 * k));
  s.losses.push({ at: 2005, words: 3 }, { at: 2000 + 20 * 9000 + 5, words: 4 });
  await run('wdPost(true)');
  await run('wdPost(true)');
  assert.equal(sent(posts[0]).length, 8193);
  assert.equal(through(posts[0]), 2000 + 20 * 8192);
  assert.deepEqual(sent(posts[0]).slice(0, 3), [2000, "lost 3 @ 2005", 2020]);
  assert.equal(sent(posts[1]).length, 10000 - 8192 + 1);
  assert.equal(run('wd.stat.lost'), 7);
  // a scope that takes none for long: the oldest go, counted
  s = start();
  for (let k = 0; k < 100; k++) s.frames.push(frame(1600 * (k + 1)));
  s.trim(10);
  assert.equal(s.frames.length, 5);
  assert.equal(s.losses.length, 1);
  assert.equal(s.losses[0].words, 95 * 100);
  assert.ok(s.losses[0].at < s.frames[0].i0 && s.losses[0].at > 1600 * 95);
  // words missing between two chunks, the scope knowing of it or not
  s = start();
  s.feedChunk(chunk(1600, 10));
  s.feedChunk(chunk(1600 + 160 + 16 * 7, 10));
  s.feedChunk(chunk(1600 + 320 + 16 * 7 + 16 * 30, 10, true));
  s.feedChunk(chunk(1600, 10)); // read before
  assert.deepEqual(JSON.parse(JSON.stringify(s.losses)), [{ at: 1872, words: 7 }, { at: 2512, words: 30 }]);
  // a page that starts behind the ring: what no page decoded; at the place the last one got to, nothing
  s = start();
  s.feedChunk(chunk(1600 + 16 * 12, 10));
  assert.deepEqual(JSON.parse(JSON.stringify(s.losses)), [{ at: 1792, words: 12 }]);
  s = start();
  s.feedChunk(chunk(1600 - 160, 10));
  assert.equal(s.losses.length, 0);
  // a body the scope cannot read is not sent for ever
  // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
  answer = () => ({ ok: false, status: 400 });
  s = start();
  s.frames.push(frame(2000), frame(2160));
  await run('wdPost(true)');
  assert.equal(s.frames.length, 0);
  assert.equal(s.losses.length, 1);
  // the refusal of the session before, come late, ends none of the next one
  let refuse;
  // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
  answer = () => (refuse ? { ok: true, status: 204 } : new Promise((r) => {
    // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
    refuse = () => r({ ok: false, status: 409 }); }));
  c.replies = [5, 6, 6].map((session, k) => ({ buf: { hdr: { ...hdr, session, active: true, next: k, lag: 0 }, chunks: [chunk(1600 + 160 * k, 10)] } }));
  c.asked = 0;
  // TRLC-LINKS: REQ-DSO-018, REQ-DSO-240
  c.late = () => { if (refuse) refuse(); };
  run(`webdecParse = (b) => b; wd.sess = null; wd.stat = null; wd.on = true; wd.posting = false; wd.refused = false; wd.postAt = -1e6; wd.retryAt = 0;
    wdFetchWords = async () => { if (++asked === 3) setTimeout(late, 20); return replies.shift() || new Promise(() => { wd.on = false; }); }`);
  const loop = run('wdLoop(++wd.gen)');
  for (let k = 0; k < 200 && run('asked') < 4; k++) await new Promise((r) => setTimeout(r, 5));
  await new Promise((r) => setTimeout(r, 20));
  assert.deepEqual([run('wd.stat.session'), run('wd.stat.words')], [6, 20], "the new session began again after its first words");
  void loop;
  console.log("ok");
})().catch((e) => { console.error(e); process.exit(1); });
