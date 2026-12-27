// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A setting changed again while its last write is on its way waits for that
// answer. If the same setting is changed at the scope meanwhile, the waiting
// one is the older: it is not sent over the scope's (REQ-DSO-023, REQ-DSO-301).
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const core = fs.readFileSync('app_core.js', 'utf8');
// TRLC-LINKS: REQ-DSO-301
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

// rig is the page's write path over a scope that answers when told.
// TRLC-LINKS: REQ-DSO-301
function rig(status) {
  const r = { status, sent: [], answers: [], now: 1e6 };
  const c = { performance: {
    // TRLC-LINKS: REQ-DSO-301
    now: () => r.now }, stServed: { ...status },
    // TRLC-LINKS: REQ-DSO-301
    kickStatus() {},
    // TRLC-LINKS: REQ-DSO-301
    scaleAsked() {},
    // TRLC-LINKS: REQ-DSO-301
    readStatus: async () => { if (!r.status) throw new Error("gone"); return r.status; },
    // TRLC-LINKS: REQ-DSO-301
    probeOf: (n) => (n === 1 ? 10 : 1),
    // TRLC-LINKS: REQ-DSO-301
    fetch: (url, o) => { r.sent.push(JSON.parse(o.body)); return new Promise((ok) => r.answers.push((a) => ok({
      // TRLC-LINKS: REQ-DSO-301
      json: async () => a }))); } };
  vm.createContext(c);
  vm.runInContext('const ASK_WRITE_MS = 20000;' + core.slice(core.indexOf('// postSet posts one'), core.indexOf('const AUTOSET_FAILED')), c);
  r.c = c;
  // two changes of a setting: the first on its way for ms, the scope then at after
  // TRLC-LINKS: REQ-DSO-301
  r.two = async (a, b, ms, after, answer = { ok: true }) => {
    r.sent = []; r.answers = [];
    c.postSet(a); const waiting = c.postSet(b);
    r.now += ms; r.status = after;
    r.answers.shift()(answer); await settle();
    if (r.answers.length) { r.answers.shift()({ ok: true }); }
    return waiting;
  };
  return r;
}
// TRLC-LINKS: REQ-DSO-301
const tdiv = (v) => ({ control: "tdiv", value: v });
(async () => {
  let r = rig({ tdiv_s: 1e-3 });
  let got = await r.two(tdiv(5e-4), tdiv(2e-4), 5000, { tdiv_s: 0.01 });
  assert.equal(r.sent.length, 1, "the scope's own newer time/div is not undone: " + JSON.stringify(r.sent));
  assert.ok(got.ok === false && /changed on the scope/.test(got.err), "the control says why: " + JSON.stringify(got));
  r = rig({ tdiv_s: 1e-3 }); await r.two(tdiv(5e-4), tdiv(2e-4), 5000, { tdiv_s: 5e-4 });
  assert.equal(r.sent.length, 2, "nothing changed there: the second goes out");
  r = rig({ tdiv_s: 1e-3 }); await r.two(tdiv(5e-4), tdiv(2e-4), 5000, { tdiv_s: 1e-3 });
  assert.equal(r.sent.length, 2, "nor does a scope still taking the first hold it back");
  r = rig({ tdiv_s: 1e-3 }); await r.two(tdiv(5e-4), tdiv(2e-4), 5000, { tdiv_s: 0.01 }, { ok: false, err: "no" });
  assert.equal(r.sent.length, 1, "refused, and changed at the scope: not sent either");
  r = rig({ tdiv_s: 1e-3 }); await r.two(tdiv(5e-4), tdiv(2e-4), 100, { tdiv_s: 0.01 });
  assert.equal(r.sent.length, 2, "a drag's quick changes are sent without a look");
  r = rig({ tdiv_s: 1e-3 }); await r.two(tdiv(5e-4), tdiv(2e-4), 5000, null);
  assert.equal(r.sent.length, 2, "a status that cannot be read holds nothing back");
  // three changes with no status between: the scope still at the first is not
  // a change made there
  r = rig({ tdiv_s: 1e-3 });
  r.c.postSet(tdiv(5e-4)); r.c.postSet(tdiv(2e-4)); r.status = { tdiv_s: 5e-4 };
  r.answers.shift()({ ok: true }); await settle();
  r.c.postSet(tdiv(1e-4)); r.now += 5000;
  r.answers.shift()({ ok: true }); await settle();
  assert.deepEqual(r.sent.map((b) => b.value), [5e-4, 2e-4, 1e-4], "a chain of changes goes out whole");
  // turned on the page again while the scope is asked: the page's is the newest
  r = rig({ tdiv_s: 1e-3 });
  // TRLC-LINKS: REQ-DSO-301
  r.c.readStatus = async () => { r.c.postSet(tdiv(1e-4)); return { tdiv_s: 0.01 }; };
  r.c.postSet(tdiv(5e-4)); r.c.postSet(tdiv(2e-4)); r.now += 5000;
  // TRLC-LINKS: REQ-DSO-301
  r.c.performance.now = () => ++r.now;
  r.answers.shift()({ ok: true }); await settle();
  assert.deepEqual(r.sent.map((b) => b.value), [5e-4, 1e-4], "one made meanwhile is sent");
  // the units of each setting: an offset is sent at the BNC and read at the tip
  r = rig({ off1_v: 0, vdiv1: 1 }); await r.two({ control: "offset", ch: 0, value: 0.1 }, { control: "offset", ch: 0, value: 0.2 }, 5000, { off1_v: 1.01, vdiv1: 1 });
  assert.equal(r.sent.length, 2, "0.1 V at the BNC is 1 V at a 10x tip");
  r = rig({ off1_v: 0, vdiv1: 1 }); await r.two({ control: "offset", ch: 0, value: 0.1 }, { control: "offset", ch: 0, value: 0.2 }, 5000, { off1_v: -3, vdiv1: 1 });
  assert.equal(r.sent.length, 1, "an offset turned at the scope stays");
  r = rig({ vdiv3: 1 }); await r.two({ control: "vdiv", ch: 2, value: 0.5 }, { control: "vdiv", ch: 2, value: 0.2 }, 5000, { vdiv3: 5 });
  assert.equal(r.sent.length, 1, "CH3's V/div");
  r = rig({ trig_volts: 0, trig_source: 0, vdiv1: 1 }); await r.two({ control: "triglevel", ch: 0, value_v: 1 }, { control: "triglevel", ch: 0, value_v: 2 }, 5000, { trig_volts: -4, trig_source: 0, vdiv1: 1 });
  assert.equal(r.sent.length, 1, "the trigger level");
  r = rig({}); await r.two({ control: "memdepth", value: 1 }, { control: "memdepth", value: 2 }, 5000, {});
  assert.equal(r.sent.length, 2, "a setting the status does not name is sent");
  console.log('ALL PASS');
})().catch((e) => { console.log(e.message); process.exit(1); });
