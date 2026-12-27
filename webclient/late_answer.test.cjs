// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// An answer that comes late or never: the failed capture picked first does not
// replace the one picked after it, a mask on its way does not undo Clear mask,
// a lost answer does not hold Stack master, the setup slots read first do not
// replace those read after a save, and the phone does not wait for the sheet
// count of an app that was restarted.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-303
const read = (f) => fs.readFileSync(f, 'utf8');
// TRLC-LINKS: REQ-DSO-303
const cut = (f, from, to) => { const s = read(f), i = s.indexOf(from), j = s.indexOf(to, i); assert.ok(i >= 0 && j > i, `${f}: ${from}`); return s.slice(i, j); };
// TRLC-LINKS: REQ-DSO-303
const settle = async () => { for (let i = 0; i < 30; i++) await new Promise((r) => setImmediate(r)); };
const bad = [];
// TRLC-LINKS: REQ-DSO-303
const eq = (got, want, what) => { if (JSON.stringify(got) !== JSON.stringify(want)) bad.push(`${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); };
const within = cut('app_core.js', 'function within(ms)', 'const WRITE_WAIT_MS');
// page is a context whose fetches answer when told, or end with their signal.
// TRLC-LINKS: REQ-DSO-303
function page(more) {
  const els = {}, p = { asked: [], ticks: [], els };
  // TRLC-LINKS: REQ-DSO-303
  const el = () => ({ value: "0", textContent: "", innerHTML: "", dataset: {}, classList: {
    // TRLC-LINKS: REQ-DSO-303
    add() {},
    // TRLC-LINKS: REQ-DSO-303
    remove() {},
    // TRLC-LINKS: REQ-DSO-303
    contains: () => false,
    // TRLC-LINKS: REQ-DSO-303
    toggle() {} } });
  p.c = { console, Date, performance, AbortSignal, btoa, setTimeout, clearTimeout, STATUS_WAIT_MS: 30, WRITE_WAIT_MS: 30,
    // TRLC-LINKS: REQ-DSO-303
    $: (id) => els[id] || (els[id] = el()),
    // TRLC-LINKS: REQ-DSO-301
    numTyped: (id) => +p.c.$(id).value || 0,
    // TRLC-LINKS: REQ-DSO-303
    setInterval: (f) => p.ticks.push(f),
    // TRLC-LINKS: REQ-DSO-303
    redraw() {},
    // TRLC-LINKS: REQ-DSO-303
    feature: () => ({ ok: true }),
    // TRLC-LINKS: REQ-DSO-303
    pressedIn: () => false,
    // TRLC-LINKS: REQ-DSO-303
    send: async () => ({ ok: true }),
    // TRLC-LINKS: REQ-DSO-303
    fetch: (url, o) => new Promise((ok, no) => {
      if (o && o.signal) o.signal.addEventListener("abort", () => no(o.signal.reason));
      p.asked.push({ url, body: o && o.body,
        // TRLC-LINKS: REQ-DSO-303
        answer: (j) => ok({ ok: true,
          // TRLC-LINKS: REQ-DSO-303
          json: async () => j }) });
    }), statusAsked: 0, ...more };
  p.c.window = p.c;
  vm.createContext(p.c);
  vm.runInContext(within + read('ask.js'), p.c);
  return p;
}
// ended is what f came to in 300 ms, or "still waiting".
// TRLC-LINKS: REQ-DSO-303
const ended = (f) => Promise.race([f.then((v) => v, () => "an error"), new Promise((r) => setTimeout(r, 300, "still waiting"))]);

(async () => {
  // ---- failed captures: the one picked last shows
  const picks = [0, 1].map((i) => ({ dataset: { i: String(i) } }));
  let p = page({ st: { mask_ring: 2, mask_gen: 1, tdiv_s: 1e-3 }, view: { win: {} }, frame: null, document: {
      // TRLC-LINKS: REQ-DSO-014
      querySelectorAll: () => picks },
    // TRLC-LINKS: REQ-DSO-014
    homeWindow: () => ({ a: 0, b: 1 }) });
  vm.runInContext(read('app_zonemask.js'), p.c);
  for (const f of p.ticks) f();
  // TRLC-LINKS: REQ-DSO-014
  const fail = (seq) => ({ ok: true, seq, c1: [1, 2], valid: 2, sample_s: 1, edge_x: 0, win_cols: 2, fail_sample: 0, fail_code: 1 });
  const first = picks[0].onclick(), second = picks[1].onclick();
  p.asked[1].answer(fail(20)); await second;
  p.asked[0].answer(fail(10)); await first;
  eq(p.c.frame && p.c.frame.seq, 20, "the failed capture picked last");

  // ---- Clear mask while the mask built is on its way to the scope
  p = page({ st: { win_cols: 4, trig_pos_frac: 0.5 }, document: {
      // TRLC-LINKS: REQ-DSO-014
      querySelectorAll: () => [] },
    // TRLC-LINKS: REQ-DSO-014
    chanArr: (f) => f.c1,
    // TRLC-LINKS: REQ-DSO-014
    maskDilate: (lo, hi) => ({ lo, hi }), WRITE_WAIT_MS: 5000 });
  vm.runInContext(read('app_zonemask.js'), p.c);
  // TRLC-LINKS: REQ-DSO-014
  p.c.zmCplOK = () => true;
  let seq = 0;
  // TRLC-LINKS: REQ-DSO-014
  p.c.rawFrame = async () => ({ seq: ++seq, edge_x: 2, sample_s: 1e-6, win_cols: 4, cols: 4, tdiv_s: 1e-3, c1: [1, 2, 3, 4] });
  p.c.$("zmN").value = "4";
  const built = p.c.$("zmBuild").onclick(); await settle();
  const cleared = p.c.$("zmClearMask").onclick(); await settle();
  eq(p.asked.length, 1, "the clear waits for the install before it: the scope takes them in that order");
  p.asked[0].answer({ ok: true, gen: 1 }); await settle();
  if (p.asked[1]) p.asked[1].answer({ ok: true, gen: 2 });
  await built; await ended(cleared);
  eq([p.c.zm.mask, /cleared/.test(p.c.$("zmStats").textContent)], [null, true], "the mask stays cleared");

  // ---- Stack master: a lost answer ends
  p = page({});
  vm.runInContext(cut('app_compare.js', '// masterAct runs', '// loadScopeRef makes'), p.c);
  eq([await ended(p.c.masterRow()), (await ended(p.c.masterAct("cancel"))).ok], [null, false], "the master's look and its cancel, both lost");

  // ---- setup slots: the read asked for last counts
  p = page({ setups: { slots: null, err: "" } });
  vm.runInContext(cut('app_allset.js', 'async function setupsRead', '// setupsRefresh reads'), p.c);
  const before = p.c.setupsRead(), after = p.c.setupsRead();
  p.asked[1].answer({ ok: true, slots: [{ slot: 1, used: true }] }); await after;
  p.asked[0].answer({ ok: true, slots: [{ slot: 1, used: false }] }); await before;
  eq(p.c.setups.slots, [{ slot: 1, used: true }], "the slots read after the save");

  // ---- the phone: the app restarted while a read for its count was asked for
  let reads = 0;
  const c = { S: { sheetsSeq: 400 },
    // TRLC-LINKS: REQ-DSO-220
    now: () => 0,
    // TRLC-LINKS: REQ-DSO-220
    book() {},
    // TRLC-LINKS: REQ-DSO-220
    emit() {}, api: {
      // TRLC-LINKS: REQ-DSO-220
      sheets: async () => { if (++reads > 50) throw new Error("reads without end"); return { SheetsSeq: reads === 1 ? 400 : 3 }; } } };
  // TRLC-LINKS: REQ-DSO-220
  c.applySheets = (sh) => { c.S.sheetsSeq = sh.SheetsSeq; };
  vm.createContext(c);
  vm.runInContext(cut('remote_net.js', 'let reading = null', '// applySheets takes a read'), c);
  const r = c.refresh(0); c.refresh(500);
  await r.catch(() => {});
  eq(reads, 2, "one more read for the count asked for, and no more");

  // ---- BUS's stream asked for, the answer lost: the page follows the scope again
  p = page({ st: {}, pageStreamHeld: false,
    // TRLC-LINKS: REQ-DSO-228
    kickStatus() {} });
  vm.runInContext(cut('app_core.js', 'async function pageStream(on)', '// pageStreamHeld: this page'), p.c);
  eq(await ended(p.c.pageStream(true)), null, "the stream asked for, no answer");

  // ---- the audio's record that never comes: Capture works again
  p = page({ TextDecoder });
  vm.runInContext(cut('app_visual_audio.js', 'async function visFetchRecord', '// visAudioDecode decodes').replace("AUDIO_WAIT_MS", "30"), p.c);
  eq((await ended(p.c.visFetchRecord(1e-6))).ok, false, "the record lost");

  // ---- Detect goes on past one lost status
  let polls = 0;
  p = page({ decPushT: 0, dcfg: { proto: "off" }, msg: "", document: {},
    // TRLC-LINKS: REQ-DSO-207
    sheetSet: async () => ({ ok: true }),
    // TRLC-LINKS: REQ-DSO-207
    setDetectMsg: (m) => { p.c.msg = m; },
    // TRLC-LINKS: REQ-DSO-207
    applyStatus() {},
    // TRLC-LINKS: REQ-DSO-207
    decFollowScope: () => { p.c.dcfg.proto = "uart"; },
    // TRLC-LINKS: REQ-DSO-207
    readStatus: async () => { if (++polls === 1) throw new Error("lost"); return { panel: { Display: { DecDetecting: false, DecFound: true, DecNote: "UART 9600" } } }; } });
  vm.runInContext(cut('app_decode.js', 'async function decDetect', '// ==== wiring'), p.c);
  eq([await p.c.decDetect(), p.c.msg], [true, "detected UART 9600"], "one status lost while the scope detects");
  // a search that ended without a bus is no find, whatever the page decodes
  // TRLC-LINKS: REQ-DSO-207
  p.c.readStatus = async () => ({ panel: { Display: { DecDetecting: false, DecNote: "the search was stopped" } } });
  eq([await p.c.decDetect(), p.c.msg], [true, "the search was stopped"], "a search stopped on the scope");
  // ---- a rate set on the page goes to the row the bus has
  p.c.decPushed = [];
  vm.runInContext(cut('app_decode.js', 'function decPushRate', '// decPageEdit gives') + "\ndecPush = (row, v) => decPushed.push(row + ' ' + v);", p.c);
  for (const proto of ["uart", "lin", "modbus", "can"]) { p.c.dcfg.proto = proto; p.c.dcfg.baud = 600; p.c.decPushRate(); }
  eq(p.c.decPushed, ["bus.baud 600", "bus.baud 600", "bus.baud 600", "bus.bit_rate 600"], "the row of the rate");

  // ---- Bode keeps its points past one lost answer
  p = page({ bode: { pts: { n: 5 } }, view: { mode: "BODE" },
    // TRLC-LINKS: REQ-DSO-125
    bodeDraw() {},
    // TRLC-LINKS: REQ-DSO-125
    scheduleRender() {},
    // TRLC-LINKS: REQ-DSO-125
    fetch: async () => { throw new Error("lost"); } });
  vm.runInContext(cut('app_views.js', 'async function bodeRenderNow', '// bodeSend sends'), p.c);
  eq([await p.c.bodeRenderNow(), p.c.bode.pts.n], [5, 5], "the points after one lost answer");

  // ---- Autoset goes on past one lost status while the scope sweeps
  let asks = 0; const said = [];
  p = page({ autosetBusy: false, autosetDone: null, AUTOSET_WAIT_MS: 3000, STATUS_WAIT_MS: 5000,
    // TRLC-LINKS: REQ-DSO-226
    applyStatus() {},
    // TRLC-LINKS: REQ-DSO-226
    goHome() {},
    // TRLC-LINKS: REQ-DSO-226
    toast: (m) => said.push(m),
    // TRLC-LINKS: REQ-DSO-226
    readStatus: async () => { if (++asks === 3) throw new Error("lost"); return { panel: { AutosetBusy: asks === 2, AutosetDone: asks > 3 ? 1 : 0 } }; },
    // TRLC-LINKS: REQ-DSO-226
    fetch: async () => ({ ok: true,
      // TRLC-LINKS: REQ-DSO-226
      json: async () => ({ ok: true }) }) });
  vm.runInContext("var st = {};" + cut('app_core.js', 'async function autoset(', '\n}\n') + "\n}", p.c);
  await p.c.autoset("scope");
  eq(said, [], "one status lost while the scope sweeps");

  // ---- the retained capture's status lost: asked again
  p = page({ ds: { id: 1, statusBusy: false },
    // TRLC-LINKS: REQ-DSO-206
    dsQuery: () => "",
    // TRLC-LINKS: REQ-DSO-206
    dsMessage() {} });
  vm.runInContext(cut('app_decoded_capture.js', 'async function dsRequest', 'const DS_EVENT_NAMES') + cut('app_decoded_capture.js', 'async function dsPoll', '$("dsStart").onclick'), p.c);
  p.c.dsPoll(); await new Promise((r) => setTimeout(r, 100));
  eq(p.c.ds.statusBusy, false, "the retained capture's status lost");

  // ---- the FPGA stack's answer lost: Stack works again
  p = page({ sr: {}, frame: { c1: [1], c2: [1] }, AbortController, FPGA_WINDOW: 4,
    // TRLC-LINKS: REQ-DSO-141
    srNum: () => 20,
      // TRLC-LINKS: REQ-DSO-141
      srFpgaLevel: () => ({ level: 1, hysteresis: 1 }),
      // TRLC-LINKS: REQ-DSO-141
      srStatus() {}, chanName: String });
  vm.runInContext(cut('app_superres.js', '$("srFpga").onclick', '\n};') .replace(/ASK_FILE_MS \+ records \* 1000/, "30") + "\n};", p.c);
  eq(await ended(p.els.srFpga.onclick()), undefined, "the FPGA stack, no answer");
  eq(p.c.sr.fpgaBusy, false, "Stack works again");

  if (bad.length) { console.log(bad.join("\n")); process.exit(1); }
  console.log('ALL PASS');
})().catch((e) => { console.log(e); process.exit(1); });
