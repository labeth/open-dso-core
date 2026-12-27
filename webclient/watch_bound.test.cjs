// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// WATCH's list is bounded by the memory of its records: long ones push out the
// oldest early, short ones only past the count, and the list says how many went.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs"), vm = require("node:vm");
const src = fs.readFileSync("app_decode.js", "utf8");
// TRLC-LINKS: REQ-DSO-207
const cut = (from, to) => { const i = src.indexOf(from), j = src.indexOf(to, i); assert.ok(i >= 0 && j > i, from); return src.slice(i, j); };

// page is WATCH's list with nothing in it.
// TRLC-LINKS: REQ-DSO-207
function page() {
  const els = {};
  // TRLC-LINKS: REQ-DSO-207
  const el = () => ({ style: {}, textContent: "", innerHTML: "", hidden: false,
    // TRLC-LINKS: REQ-DSO-207
    querySelectorAll: () => [] });
  const c = { dcfg: { proto: "uart", watch: true, captures: [], capDropped: 0, reviewIdx: -1 },
    // TRLC-LINKS: REQ-DSO-207
    $: (id) => els[id] || (els[id] = el()),
    // TRLC-LINKS: REQ-DSO-207
    pressedIn: () => false,
    // TRLC-LINKS: REQ-DSO-207
    escHTML: (s) => s };
  vm.createContext(c);
  vm.runInContext(cut("const WATCH_MAX", "// watchReason returns") + cut("function updateCaptureList", "// Review a captured") + ";this.B = { WATCH_MAX, WATCH_BYTES };", c);
  // window n of the bus, a record of len samples a channel, both in one reply's buffer
  // TRLC-LINKS: REQ-DSO-207
  c.hit = (n, len) => {
    const b = new ArrayBuffer(2 * len);
    c.watchKeep({ seq: n, reason: "error", text: "55", t: 0, snap: { seq: n, c1: new Uint8Array(b, 0, len), c2: new Uint8Array(b, len, len), dt_s: 1e-9 } });
    c.updateCaptureList();
  };
  // TRLC-LINKS: REQ-DSO-207
  c.held = () => c.dcfg.captures.reduce((s, x) => s + x.snap.c1.buffer.byteLength, 0);
  c.els = els;
  return c;
}

let p = page();
for (let n = 0; n < 40; n++) {
  p.hit(n, 1 << 20); // 2 MB a window
  assert.ok(p.held() <= p.B.WATCH_BYTES, `${p.held()} bytes held after ${n + 1} windows`);
}
assert.equal(p.dcfg.captures.length, 16, "as many as the bytes allow");
assert.deepEqual([p.dcfg.captures[0].seq, p.dcfg.captures.at(-1).seq], [24, 39], "the newest ones");
assert.match(p.els.captureList.innerHTML, /24 older dropped/);
p.hit(40, 40 << 20);
assert.deepEqual(Array.from(p.dcfg.captures, (c) => c.seq), [40], "one larger than the bound is kept, alone");

p = page();
for (let n = 0; n < p.B.WATCH_MAX; n++) p.hit(n, 1000);
assert.equal(p.dcfg.captures.length, p.B.WATCH_MAX);
assert.doesNotMatch(p.els.captureList.innerHTML, /dropped/);
p.hit(99, 1000);
assert.equal(p.dcfg.captures.length, p.B.WATCH_MAX);
assert.match(p.els.captureList.innerHTML, /1 older dropped/);
console.log("ALL PASS");
