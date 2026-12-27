// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The requests to a scope that never answers: each ends after its time, a control
// has one open at a time and then sends its newest value, and the phone's SOUND
// poll starts none on top of the one still open.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs"), vm = require("node:vm");
// TRLC-LINKS: REQ-DSO-303
const read = (f) => fs.readFileSync(f, "utf8");
// TRLC-LINKS: REQ-DSO-303
const cut = (f, from, to) => { const s = read(f), i = s.indexOf(from), j = s.indexOf(to, i); assert.ok(i >= 0 && j > i, `${f}: ${from}`); return s.slice(i, j); };
// TRLC-LINKS: REQ-DSO-303
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

// silent is a context over a scope that takes requests and answers none. Its time
// is the test's: pass(ms) lets it go by.
// TRLC-LINKS: REQ-DSO-303
function silent(more) {
  const r = { open: 0, most: 0, asked: [], now: 0, timers: [] };
  const c = { console, AbortController, Map, Promise, JSON, Object, Error,
    // TRLC-LINKS: REQ-DSO-303
    setTimeout: (f, ms) => { r.timers.push({ at: r.now + ms, f }); return 0; },
    // TRLC-LINKS: REQ-DSO-303
    performance: { now: () => r.now },
    // TRLC-LINKS: REQ-DSO-303
    fetch: (url, o) => {
      r.open++; r.most = Math.max(r.most, r.open);
      r.asked.push({ url, body: o && o.body ? JSON.parse(o.body) : null });
      return new Promise((ok, no) => { if (o && o.signal) o.signal.addEventListener("abort", () => { r.open--; no(o.signal.reason); }); });
    }, ...more };
  // TRLC-LINKS: REQ-DSO-303
  r.pass = async (ms) => {
    r.now += ms;
    const due = r.timers.filter((t) => t.at <= r.now);
    r.timers = r.timers.filter((t) => t.at > r.now);
    for (const t of due) t.f();
    await settle();
  };
  vm.createContext(c);
  vm.runInContext(read("ask.js") + ";this.T = { ASK_READ_MS, ASK_WRITE_MS };", c);
  r.c = c;
  return r;
}

(async () => {
  // ---- a request ends after its time, or by its caller
  let r = silent(), why = "";
  r.c.ask("/api/status").catch((e) => { why = e.message; });
  await r.pass(r.c.T.ASK_READ_MS - 1); assert.equal(why, "");
  await r.pass(1); assert.match(why, /no answer/); assert.equal(r.open, 0);
  const own = new AbortController();
  why = "";
  r.c.ask("/api/status", { signal: own.signal }).catch((e) => { why = e.message; });
  own.abort(new Error("left")); await settle(); assert.equal(why, "left", "the caller's own end");
  r.c.ask("/api/decoded/events.bin", {}, 0).catch(() => {});
  await r.pass(1e9); assert.equal(r.open, 1, "a stream has no end but its own");

  // ---- the trigger's qualifiers: one open, then only the newest (a write's
  // time: it may load an FPGA image)
  r = silent();
  vm.runInContext(cut("app_controls.js", "let qualifierPending", 'for (const id of ["p-lvl"'), r.c);
  const got = [1, 2, 3, 4].map((min) => r.c.sendParams("pulseparams", { min }));
  r.c.sendParams("slopeparams", { min: 9 });
  await settle();
  assert.deepEqual(r.asked.map((a) => a.body.min), [1, 9], "each control has one on its way");
  await r.pass(r.c.T.ASK_WRITE_MS);
  assert.deepEqual(r.asked.map((a) => a.body.min), [1, 9, 4], "the newest goes out once the silent one ended");
  assert.equal(r.most, 2);
  await r.pass(r.c.T.ASK_WRITE_MS);
  assert.deepEqual((await Promise.all(got)).map((a) => a.ok), [false, false, false, false], "all are told");
  assert.equal(vm.runInContext("qualifierPending", r.c), 0);
  r.c.sendParams("pulseparams", { min: 5 }); await settle();
  assert.equal(r.asked.at(-1).body.min, 5, "and the control works on");

  // ---- the phone's SOUND: the poll every 500 ms waits for the one open
  const said = [];
  r = silent({ window: { RU: { toast: said.push.bind(said) } }, sndClient: Object, sndTuner: Object, WeakMap });
  vm.runInContext(read("remote_sound.js").replace("window.RSOUND = {", "window.RSOUND = { poll, ctl,"), r.c);
  const S = r.c.window.RSOUND;
  for (let i = 0; i < 14; i++) { S.poll(); await r.pass(500); }
  assert.equal(r.most, 2, "one poll open, of its two reads");
  await r.pass(r.c.T.ASK_READ_MS); assert.equal(r.open, 0);
  S.poll(); await settle(); assert.equal(r.open, 2, "asked again once it ended");
  await r.pass(r.c.T.ASK_READ_MS);
  r.asked.length = 0; said.length = 0;
  S.ctl("runtoggle", 0); S.ctl("runtoggle", 0); await settle();
  assert.equal(r.asked.length, 1, "a second press while the first is unanswered");
  await r.pass(r.c.T.ASK_WRITE_MS); assert.match(said.join(" "), /no answer/);

  // ---- every request of the pages has an end
  for (const f of fs.readdirSync(".").filter((n) => n.endsWith(".js") && n !== "ask.js")) {
    const s = read(f);
    for (const m of s.matchAll(/\bfetch\(/g)) {
      let i = m.index + 6, depth = 1;
      while (depth && i < s.length) { const ch = s[i++]; depth += ch === "(" ? 1 : ch === ")" ? -1 : 0; }
      const line = s.slice(s.lastIndexOf("\n", m.index) + 1, m.index);
      if (/^\s*(\/\/|\*)|\/\/.*$/.test(line)) continue;
      assert.match(s.slice(m.index, i), /within\(|signal|keepalive/, `${f}: a request without an end (ask.js): ${s.slice(m.index, m.index + 90)}`);
    }
  }
  console.log("ALL PASS");
})().catch((e) => { console.error(e); process.exit(1); });
