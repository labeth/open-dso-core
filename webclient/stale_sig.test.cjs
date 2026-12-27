// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// What a list or a readout checks before it is written again names all it
// shows: the packets' times follow the record they are read from, a mask is
// built at one V/div and offset, the picture of the bus starts over with the
// decoder's settings, a badge's tip follows its value where the badge stands
// still, and a copy of a list has the list's texts.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const pk = require('./packets.js');
// TRLC-LINKS: REQ-DSO-214
const read = (f) => fs.readFileSync(f, 'utf8');
// TRLC-LINKS: REQ-DSO-214
const cut = (f, from, to) => { const s = read(f), i = s.indexOf(from), j = s.indexOf(to, i); assert.ok(i >= 0 && j > i, `${f}: ${from}`); return s.slice(i, j); };
const bad = [];
// TRLC-LINKS: REQ-DSO-214
const eq = (got, want, what) => { if (JSON.stringify(got) !== JSON.stringify(want)) bad.push(`${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); };

// ---- the packet table ----
// bus is the packet table on a page of stubs; times() and rows() read it.
// TRLC-LINKS: REQ-DSO-214
function bus() {
  const els = {}, timers = [];
  // body holds rows as the browser would make them of the table's HTML
  const body = { trs: [], writes: 0, dataset: {},
    // TRLC-LINKS: REQ-DSO-214
    set innerHTML(h) {
      this.writes++;
      this.trs = [...h.matchAll(/<tr([^>]*)>(.*?)<\/tr>/g)].map((m) => {
        const cells = [...m[2].matchAll(/<td[^>]*>(.*?)<\/td>/g)].map((c) => ({ textContent: c[1] }));
        return { cells, dataset: { id: (/data-id="(\d+)"/.exec(m[1]) || [])[1] } };
      });
    },
    // TRLC-LINKS: REQ-DSO-214
    get rows() { return this.trs; },
    // TRLC-LINKS: REQ-DSO-214
    querySelector: () => null,
    // TRLC-LINKS: REQ-DSO-214
    addEventListener() {} };
  // TRLC-LINKS: REQ-DSO-214
  const el = () => ({ value: "", textContent: "", hidden: false, dataset: {}, classList: {
    // TRLC-LINKS: REQ-DSO-214
    toggle() {},
    // TRLC-LINKS: REQ-DSO-214
    add() {} },
  // TRLC-LINKS: REQ-DSO-214
  addEventListener(ev, f) { this["on" + ev] = f; } });
  const c = { console, performance, PacketList: pk.PacketList, decodePackets: pk.decodePackets, pkBad: pk.pkBad, pkBytesBad: pk.pkBytesBad, pkKey: pk.pkKey, pkHex: pk.pkHex, pkString: pk.pkString, pkMatch: pk.pkMatch, pkAddrText: pk.pkAddrText, DEC_CLOCKED: [], DEC_PHYS_TWO: {},
    dcfg: { proto: "uart", line: 1, baud: 115200, layer: "", reviewIdx: -1, result: null }, st: { running: true, band: "fast" }, frame: null, frozen: false, press: false,
    document: { activeElement: null },
    // TRLC-LINKS: REQ-DSO-214
    $: (id) => (id === "pkBody" ? body : els[id] || (els[id] = el())),
    // TRLC-LINKS: REQ-DSO-214
    pressedIn: () => c.press,
    // TRLC-LINKS: REQ-DSO-214
    setTimeout: (f) => timers.push(f),
    // TRLC-LINKS: REQ-DSO-214
    eng: (v) => (v * 1e6).toFixed(0) + " us" };
  c.frameLen = require('./decode.js').frameLen; vm.createContext(c);
  const src = read('app_bus.js'), dec = read('app_decode.js');
  vm.runInContext(cut('caps.js', 'function capturedRange', '// capturedPart is') + cut('decode.js', 'function frameDtS', '// TRLC-LINKS') + dec.slice(dec.indexOf('// decKey names the bus'), dec.indexOf('// TRLC-LINKS: REQ-DSO-207\nfunction computeDecode')) +
    src.slice(src.indexOf('const busPk'), src.indexOf('// busZoom selects a packet')) + src.slice(src.indexOf('// Unfreezing clears'), src.indexOf('// busStreamOk reports')) +
    '\nfunction busPacketPanel() {}\nfunction redraw() {}', c);
  return { c, els, body, timers,
    // capture shows a record of n samples dt apart with a message at each place
    // TRLC-LINKS: REQ-DSO-214
    capture(n, dt, edge, places, more) {
      const spans = [];
      for (const at of places) {
        spans.push({ kind: "start", i0: at, i1: at + 10 });
        for (let k = 0; k < 2; k++) spans.push({ kind: "data", i0: at + 100 * k, i1: at + 100 * k + 90, val: 0x48 + k }, { kind: "stop", i0: at + 100 * k + 90, i1: at + 100 * k + 100 });
      }
      c.frame = { c1: { length: n }, dt_s: dt, edge_frac: edge / (n - 1), tdiv_s: 2e-6, ...more };
      c.dcfg.result = { ok: true, proto: "uart", spans, bytes: [], text: "", meta: {} };
      c.busOnDecode();
    },
    // TRLC-LINKS: REQ-DSO-214
    times: () => body.rows.map((r) => r.cells[1] && r.cells[1].textContent),
    // TRLC-LINKS: REQ-DSO-214
    ids: () => body.rows.map((r) => r.dataset.id) };
}
{
  // two Stops at one time/div: the same messages, the second record finer
  const b = bus();
  b.c.st.running = false;
  b.capture(10001, 1e-7, 1000, [1000, 5000]);
  eq(b.times(), ["0 us", "400 us"], "the first Stop's times");
  b.capture(10001, 1e-7, 1000, [2000, 6000]);
  eq(b.times(), ["100 us", "500 us"], "after another Stop with the same messages the times are its own");
  b.capture(80001, 2.5e-8, 1000, [1000, 17000, 33000]);
  eq(b.times(), ["0 us", "400 us", "800 us"], "a record of another sample spacing lists its own packets at its own times");
}
{
  // while it runs the rows hold still, their times follow
  const b = bus();
  b.capture(10001, 1e-7, 1000, [1000, 5000]);
  const made = b.body.writes, ids = b.ids();
  b.capture(10001, 1e-7, 1000, [1500, 5500]);
  eq([b.times(), b.ids(), b.body.writes], [["50 us", "450 us"], ids, made], "repeating traffic: the rows stay, the times are the capture's");
  // a row this capture has not keeps the time of the one it was seen in
  b.capture(10001, 1e-7, 2000, [2500]);
  eq(b.times(), ["50 us", "450 us"], "a row of an earlier capture is not timed from another capture's trigger");
}
{
  // a list that changed under a press is written after it, though nothing more is captured
  const b = bus();
  b.capture(10001, 1e-7, 1000, [1000]);
  b.c.press = true; b.c.st.running = false;
  b.capture(10001, 1e-7, 1000, [1000, 5000]);
  eq(b.times().length, 1, "held under the press");
  b.c.press = false;
  for (const f of b.timers.splice(0)) f();
  eq(b.times().length, 2, "the last capture's list shows once the press is over");
}
{
  // the note names what a row does now
  const b = bus();
  b.capture(10001, 1e-7, 1000, [1000]);
  assert.match(b.els.pkNote.textContent, /no Stop is sent/);
  b.c.frozen = true; b.els.freeze.onclick();
  eq(/^Select a packet to mark it on the plot\. Unfreeze clears/.test(b.els.pkNote.textContent), true, "Freeze changes the note though the list stands: " + b.els.pkNote.textContent);
}
{
  // the line goes past the converter's end, the same messages read: marked, and again without
  const b = bus();
  // TRLC-LINKS: REQ-DSO-017, REQ-DSO-214
  const read = () => [b.body.rows[0].cells[5].textContent, /^CH1 clipped/.test(b.els.pkNote.textContent)];
  b.capture(10001, 1e-7, 1000, [1000]);
  eq(read(), ["OK", false], "a trace in range");
  b.capture(10001, 1e-7, 1000, [1000], { m1: { clip_high: true } });
  eq(read(), ["Clipped", true], "the same messages on a clipped trace");
  b.capture(10001, 1e-7, 1000, [1000]);
  eq(read(), ["OK", false], "in range again");
}
{
  // running, the page has a part of the record: Stop has the rest
  const b = bus();
  b.c.st.band = "sram";
  b.capture(200, 1e-7, 100, []);
  const text = b.body.rows[0].cells[0].textContent;
  eq(/Stop/.test(text), true, "an empty list while running says that Stop lists the whole record: " + text);
  b.c.st.running = false;
  b.capture(200, 1e-7, 100, [], { seq: 2 });
  eq(/Stop/.test(b.body.rows[0].cells[0].textContent), false, "stopped, the whole record has none: " + b.body.rows[0].cells[0].textContent);
}

// ---- the picture of the bus: other decoder settings on the frame held ----
{
  const got = [];
  const c = { performance, dcfg: { proto: "uart", line: 1, baud: 9600, layer: "", result: { ok: true } }, frame: { seq: 5, c1: { length: 100 }, dt_s: 1e-6 }, vis: { proto: "", s: null, stream: {}, layer: null },
    // TRLC-LINKS: REQ-DSO-278
    chanNums: () => [1, 2],
    // TRLC-LINKS: REQ-DSO-278
    frameDtS: () => 1e-6,
    // TRLC-LINKS: REQ-DSO-278
    visNew: (proto) => ({ proto, n: 0 }),
    // TRLC-LINKS: REQ-DSO-278
    visSide() {},
    // TRLC-LINKS: REQ-DSO-278
    visSound() {},
    // TRLC-LINKS: REQ-DSO-278
    visShown: () => false,
    // TRLC-LINKS: REQ-DSO-278
    visStreamed: () => false,
    // TRLC-LINKS: REQ-DSO-278
    visIngest: (s) => { s.n++; got.push(c.dcfg.baud); } };
  c.frameLen = require('./decode.js').frameLen; vm.createContext(c);
  const dec = read('app_decode.js'), src = read('app_bus.js'), i = src.indexOf('// busSettings');
  vm.runInContext(dec.slice(dec.indexOf('// decKey names the bus'), dec.indexOf('// TRLC-LINKS: REQ-DSO-207\nfunction computeDecode')) + (i < 0 ? '' : src.slice(i, src.indexOf('\n\n', i))) +
    cut('app_visual.js', '// visReset starts', '// visSound plays'), c);
  c.visOnDecode(); c.visOnDecode();
  eq(got, [9600], "a frame is taken once");
  c.dcfg.baud = 115200;
  c.visOnDecode();
  eq([got, c.vis.s.n], [[9600, 115200], 1], "the frame held, decoded with another rate, starts the picture over");
}

// ---- the waterfall is one channel's ----
{
  const els = { spgCh: { value: "2" } };
  const c = { spg: { ch: 1, lastSeq: 7, sg: { rows: 5 } },
    // TRLC-LINKS: REQ-DSO-068
    $: (id) => els[id],
    // TRLC-LINKS: REQ-DSO-068
    chanNums: () => [1, 2],
    // TRLC-LINKS: REQ-DSO-068
    sgClear: (s) => { s.rows = 0; },
    // TRLC-LINKS: REQ-DSO-068
    spgRender() {} };
  c.frameLen = require('./decode.js').frameLen; vm.createContext(c);
  vm.runInContext(cut('app_views.js', '$("spgCh").onchange', '// TRLC-LINKS'), c);
  els.spgCh.onchange();
  eq([c.spg.ch, c.spg.sg.rows, c.spg.lastSeq], [2, 0, -1], "another channel starts the waterfall over, on the frame held too");
}

// ---- a badge's tip where the badge stands still ----
{
  const c = {};
  c.frameLen = require('./decode.js').frameLen; vm.createContext(c);
  vm.runInContext(cut('app_shell.js', '// markPlace puts', 'const PAD'), c);
  const el = { hidden: true, style: {} };
  // TRLC-LINKS: REQ-DSO-308
  c.markPlace(el, true, 10, 20, () => "level 1 V", 1);
  // TRLC-LINKS: REQ-DSO-308
  c.markPlace(el, true, 10, 20, () => "level 10 V", 10);
  eq(el.title, "level 10 V", "a badge at the same place with another value has that value's tip");
}

// ---- a copy of a list ----
{
  // TRLC-LINKS: REQ-DSO-219
  const list = (...os) => ({ isConnected: true, value: "1", disabled: false, options: os.map(([value, textContent, disabled]) => ({ value, textContent, disabled: !!disabled })),
    // TRLC-LINKS: REQ-DSO-219
    set innerHTML(x) { this.options = []; },
    // TRLC-LINKS: REQ-DSO-219
    appendChild(o) { this.options.push(o); } });
  const c = { document: {
    // TRLC-LINKS: REQ-DSO-219
    createElement: () => ({ disabled: false }) },
  // TRLC-LINKS: REQ-DSO-219
  held: () => false };
  c.frameLen = require('./decode.js').frameLen; vm.createContext(c);
  vm.runInContext(cut('app_ui.js', 'function mirrorSync', '// TRLC-LINKS: REQ-DSO-219\nfunction syncMirrors'), c);
  const src = list(["1", "1 V"], ["2", "2 V"]), m = list(["1", "1 V"], ["2", "2 V"]);
  src.options[0].textContent = "10 V"; src.options[1].textContent = "20 V"; src.options[1].disabled = true;
  c.mirrorSync({ m, src, kind: "select" });
  eq(m.options.map((o) => [o.textContent, o.disabled]), [["10 V", false], ["20 V", true]], "a probe of 10x renames the V/div list and its copies");
}

// ---- a mask is built at one scale ----
// TRLC-LINKS: REQ-DSO-014
(async () => {
  const js = read('app_zonemask.js'), at = js.indexOf('$("zmBuild").onclick');
  let seq = 0, sent = null;
  const els = { zmBuild: {}, zmN: { value: 4 }, zmTolT: { value: 0 }, zmTolV: { value: 0 }, zmCh: { value: 0 } };
  const c = { ...require('./wsmath.js'), st: { win_cols: 4, trig_pos_frac: .5 }, zm: {}, STATUS_WAIT_MS: 1, WRITE_WAIT_MS: 1, setTimeout,
    // TRLC-LINKS: REQ-DSO-014
    $: (id) => els[id],
    // TRLC-LINKS: REQ-DSO-014
    within: () => ({}),
    // TRLC-LINKS: REQ-DSO-014
    redraw() {},
    // TRLC-LINKS: REQ-DSO-014
    chanArr: (f, n) => f["c" + n],
    // TRLC-LINKS: REQ-DSO-014
    feature: () => ({ ok: true }),
    // TRLC-LINKS: REQ-DSO-014
    btoa: (s) => Buffer.from(s, 'binary').toString('base64'),
    // V/div goes from 0.5 V to 1 V after two frames: the same signal reads half the codes from the middle
    // TRLC-LINKS: REQ-DSO-014
    rawFrame: async () => { const one = ++seq <= 2; return { seq, edge_x: 2, sample_s: 1e-6, tdiv_s: 1e-3, cols: 4, win_cols: 4, vpc1: one ? 0.02 : 0.04, off1_v: 0, c1: one ? [28, 28, 228, 228] : [78, 78, 178, 178] }; },
    // TRLC-LINKS: REQ-DSO-014
    fetch: async (url, o) => {
      sent = JSON.parse(o.body);
      return { ok: true,
        // TRLC-LINKS: REQ-DSO-014
        json: async () => ({ ok: true, gen: 1 }) };
    } };
  c.frameLen = require('./decode.js').frameLen; vm.createContext(c);
  vm.runInContext(cut('app_zonemask.js', 'function zmPackMask', '// --- mask build from') + '\nfunction numTyped(id) { return +$(id).value || 0; }\nfunction zmStatus() {}\nfunction zmCplOK() { return true; }\n' + js.slice(at, js.indexOf('\n};', at) + 3), c);
  await els.zmBuild.onclick();
  eq([...Buffer.from(sent.lo_b64, 'base64')], [78, 78, 178, 178], "a V/div changed while the mask is built starts it over: its low side");
  eq([...Buffer.from(sent.hi_b64, 'base64')], [78, 78, 178, 178], "and its high side");
  eq([sent.vpc, sent.off_v, sent.probe], [0.04, 0, 1], "the mask says the volts of its codes");
  assert.deepEqual(bad, [], bad.join("\n"));
  console.log('stale_sig: ok');
})().catch((e) => { console.error(e.message); process.exit(1); });
