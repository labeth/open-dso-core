// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// What the page keeps does not outlive the scope's, and an answer asked for
// before a change is not taken as the one after it: the zone trigger's toggle,
// a mask cleared while it is built, Bode's points cleared, the stream's lines
// of the bus before, the timebase the audio view puts back, and the FPGA
// stack's channel.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-204
const read = (f) => fs.readFileSync(f, 'utf8');
// TRLC-LINKS: REQ-DSO-204
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };
const bad = [];
// TRLC-LINKS: REQ-DSO-204
const eq = (got, want, what) => { try { assert.deepEqual(JSON.parse(JSON.stringify(got)), want); } catch (e) { bad.push(`${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
// el is a stand-in for an element, with its classes.
// TRLC-LINKS: REQ-DSO-204
function el() {
  const cls = new Set();
  return { value: "0", textContent: "", innerHTML: "", dataset: {}, classList: {
    // TRLC-LINKS: REQ-DSO-204
    add: (c) => cls.add(c),
    // TRLC-LINKS: REQ-DSO-204
    remove: (c) => cls.delete(c),
    // TRLC-LINKS: REQ-DSO-204
    contains: (c) => cls.has(c),
    // TRLC-LINKS: REQ-DSO-204
    toggle: (c, on) => (on === undefined ? !cls.has(c) : on) ? cls.add(c) : cls.delete(c) } };
}
// page is a context with elements, sends and fetches that answer when told.
// TRLC-LINKS: REQ-DSO-204
function page(more) {
  const els = {}, p = { sent: [], asked: [], now: 1e6, ticks: [] };
  p.c = { console, Math, JSON, Map, Set, Number, Promise, btoa, document: {
      // TRLC-LINKS: REQ-DSO-204
      querySelectorAll: () => [] },
    performance: {
      // TRLC-LINKS: REQ-DSO-204
      now: () => p.now },
    // TRLC-LINKS: REQ-DSO-204
    $: (id) => els[id] || (els[id] = el()),
    // TRLC-LINKS: REQ-DSO-204
    setInterval: (f) => p.ticks.push(f),
    // TRLC-LINKS: REQ-DSO-204
    setTimeout: (f) => setImmediate(f),
    // TRLC-LINKS: REQ-DSO-204
    send: async (k, v) => { p.sent.push([k, v]); return { ok: true }; },
    // TRLC-LINKS: REQ-DSO-204
    sendBody: async (b) => { p.sent.push([b.control, b.value]); return { ok: true }; },
    // TRLC-LINKS: REQ-DSO-204
    postOrdered: async () => ({ ok: true }),
    // TRLC-LINKS: REQ-DSO-204
    fetch: (url, o) => new Promise((ok) => p.asked.push({ url, body: o && o.body,
      // TRLC-LINKS: REQ-DSO-204
      answer: (j) => ok({ ok: true,
        // TRLC-LINKS: REQ-DSO-204
        json: async () => j }) })),
    // TRLC-LINKS: REQ-DSO-204
    redraw() {},
    // TRLC-LINKS: REQ-DSO-204
    feature: () => ({ ok: true }),
    // TRLC-LINKS: REQ-DSO-204
    pressedIn: () => false,
    // TRLC-LINKS: REQ-DSO-204
    scheduleRender() {},
    // TRLC-LINKS: REQ-DSO-303
    within: () => ({}), STATUS_WAIT_MS: 1, WRITE_WAIT_MS: 1, view: { mode: "YT" }, statusAsked: 0, ...more };
  p.c.window = p.c;
  vm.createContext(p.c);
  p.$ = p.c.$;
  return p;
}
// zones is the page's zone and mask pane.
// TRLC-LINKS: REQ-DSO-014
function zones(st) {
  // TRLC-LINKS: REQ-DSO-014
  const p = page({ st, frame: null, chanArr: (f) => f.c1,
    // TRLC-LINKS: REQ-DSO-014
    maskDilate: (lo, hi) => ({ lo, hi }) });
  vm.runInContext(read('app_zonemask.js'), p.c);
  // TRLC-LINKS: REQ-DSO-014
  p.c.zmCplOK = () => true;
  return p;
}
(async () => {
  // ---- the zone trigger's toggle is the scope's
  let p = zones({ zone_mode: 1, win_cols: 4 });
  for (const f of p.ticks) f();
  eq(p.$("zmTrig").classList.contains("on"), true, "a zone trigger on at the scope shows on");
  p.$("zmTrig").onclick(); await settle();
  eq(p.sent, [["zonemode", 0]], "one press turns it off");
  for (const f of p.ticks) f();
  eq(p.$("zmTrig").classList.contains("on"), false, "the status before the press does not turn it back");
  p.now += 60000; p.c.st.zone_mode = 1; for (const f of p.ticks) f();
  p.c.st.zone_mode = 0; for (const f of p.ticks) f();
  eq(p.$("zmTrig").classList.contains("on"), false, "Default setup on the scope turns it off here");

  // ---- a probe factor changed while a picture is held
  p = zones({ zone_mode: 1, win_cols: 4, probe1: 1 });
  let posted = null;
  // TRLC-LINKS: REQ-DSO-014
  p.c.postOrdered = async (url, key, body) => { posted = JSON.parse(JSON.stringify(body)); return { ok: true, json: async () => ({ ok: true, zones: 1 }) }; };
  // TRLC-LINKS: REQ-DSO-014
  p.c.chanDisp = () => 1; // the held picture's
  // TRLC-LINKS: REQ-DSO-014
  p.c.eng = (v, u) => v + u;
  p.c.zm.zones.push({ dt_lo_s: 0, dt_hi_s: 1, v_lo: 1, v_hi: 2, avoid: false, ch: 0, probe: 1 });
  p.c.st.probe1 = 10; for (const f of p.ticks) f();
  eq(/10V\.\.20V/.test(p.$("zmZoneList").innerHTML), true, "the zone list reads the volts of now");
  p.c.zmPushZones(); await settle();
  eq([posted[0].v_lo, posted[0].v_hi, posted[0].probe], [1, 2, 1], "a zone is posted with the factor its volts are behind");

  // ---- a mask cleared while it is built stays cleared
  p = zones({ win_cols: 4, trig_pos_frac: 0.5 });
  let seq = 0;
  // TRLC-LINKS: REQ-DSO-014
  p.c.rawFrame = async () => { if (++seq === 3) { p.$("zmClearMask").onclick(); await settle(); } return { seq, edge_x: 2, sample_s: 1e-6, win_cols: 4, cols: 4, tdiv_s: 1e-3, c1: [1, 2, 3, 4] }; };
  p.$("zmN").value = "8";
  const built = p.$("zmBuild").onclick();
  for (let i = 0; i < 5; i++) { await settle(); for (const a of p.asked) a.answer({ ok: true, gen: 1 }); }
  await built;
  eq(p.asked.map((a) => JSON.parse(a.body).win), [0], "only the clear is sent");
  eq(p.c.zm.mask, null, "the page holds no mask");

  // ---- Bode's points: an answer asked for before the clear is not shown after
  p = page({ bode: { armed: true, ch: [0, 1], pts: null }, st: { bode_mode: 1, bode_points: 5 },
    // TRLC-LINKS: REQ-DSO-125
    bodeDraw() {} });
  const views = read('app_views.js');
  vm.runInContext(views.slice(views.indexOf('// bodeRenderNow fetches'), views.indexOf('// The channels are the scope')) + 'function bodeStatus() {}', p.c);
  const old = p.c.bodeRenderNow();
  p.$("bodeClear").onclick(); await settle();
  eq(p.sent, [["bodeclear", 0]], "the clear is sent");
  p.asked[1].answer({ ok: true, n: 0, freq: [] }); await settle();
  p.asked[0].answer({ ok: true, n: 5, freq: [1, 2, 3, 4, 5] }); await old;
  eq(p.c.bode.pts.n, 0, "the points cleared stay cleared");

  // ---- the stream's lines asked for before the bus changed
  const vis = read('app_visual.js');
  p = page({ vis: { proto: "midi", s: { proto: "midi", out: [], got: 0 }, stream: { next: 7, base: 0, lastS: 0, lag: 0, anchor: {}, busy: false } }, VIS_KINDS: {} });
  // TRLC-LINKS: REQ-DSO-303
  p.c.within = () => ({}); p.c.STATUS_WAIT_MS = 1;
  p.c.document.hidden = false;
  vm.runInContext(vis.slice(vis.indexOf('const VIS_ORD_HZ'), vis.indexOf('// visAskStream puts')) + `
    function busScopeStreaming() { return true; } function visStreamed() { return true; } function visShown() { return false; }
    function visAnchor() { return 0; } function visStreamLine(S, l, t, frames) { frames.push({ units: [l], t }); } function visStreamFlush() {} function visSound() {}
    function visIngestUnits(s) { s.got++; }`, p.c);
  const tick = p.c.visStreamTick();
  p.c.vis.proto = "dmx"; p.c.vis.s = { proto: "dmx", out: [], got: 0 }; p.c.vis.stream.next = -1;
  p.asked[0].answer({ next: 9, lines: [{ s: 1 }, { s: 2 }] }); await tick;
  eq([p.c.vis.s.got, p.c.vis.stream.next], [0, -1], "MIDI's lines are no DMX, which starts at its newest");

  // ---- the timebase the audio view puts back
  const au = read('app_visual_audio.js');
  for (const [now, want] of [[1e-3, [["tdiv", 5e-3]]], [5e-3, [["tdiv", 5e-3]]], [2e-2, []]]) {
    p = page({ vis: { audio: { on: true, play: null, prevTdiv: 5e-3, setTdiv: 1e-3 } }, st: { tdiv_s: now },
      // TRLC-LINKS: REQ-DSO-280
      visSide() {},
      // TRLC-LINKS: REQ-DSO-280
      visDraw() {} });
    vm.runInContext(au.slice(au.indexOf('// visAudioPlay plays'), au.indexOf('// visAudioFigures are')), p.c);
    p.c.visAudioOff();
    eq(p.sent, want, now < 2e-2 ? "as the view left it, or a status from before it: put back" : "turned at the scope since: it stays");
  }

  // ---- the FPGA stack aligns on C1 or C2 only
  const sr = read('app_superres.js'), at = sr.indexOf('$("srFpga").onclick');
  p = page({ sr: {}, frame: { c1: [1], c2: [1], c3: [1] }, said: [],
    // TRLC-LINKS: REQ-DSO-141
    srStatus(m) { p.c.said.push(m); },
    // TRLC-LINKS: REQ-DSO-141
    srFpgaLevel: () => ({ level: 1, hysteresis: 1 }),
    // TRLC-LINKS: REQ-DSO-141
    chanName: (n) => "C" + n, FPGA_WINDOW: 4, AbortController });
  vm.runInContext(sr.slice(at, sr.indexOf('\n};', at) + 3), p.c);
  p.$("srCh").value = "3";
  p.$("srFpga").onclick(); await settle();
  eq(p.asked.length, 0, "C3 is not stacked as C1");
  eq(/C3/.test(p.c.said.join()), true, "and it says so");
  for (const [v, ch] of [["0", 0], ["1", 0], ["2", 1]]) {
    p.asked.length = 0; p.c.sr = {}; p.$("srCh").value = v; p.$("srFpga").onclick(); await settle();
    eq(p.asked.map((a) => JSON.parse(a.body).stack.channel), [ch], "srCh " + v);
  }
  // ---- the dither's offset: one turned at the scope stops the stack and stays
  // TRLC-LINKS: REQ-DSO-019
  const dith = (off) => {
    const q = page({ st: { off1_v: off }, sr: { ch: 0, alignCh: 0, lanes: [1, 2], armed: true, stopVal: 0, dither: { on: true, base: 1, idx: 1, steps: 4, pending: 0, framesAtStep: 1 },
      st: { align: 0, c: [{ vpc: 0.04 }, { vpc: 0.04 }] }, meta: { cols: 4, sample_s: 1, vpc1: 0.04, vpc2: 0.04 } },
      // TRLC-LINKS: REQ-DSO-019
      srL: () => [1],
      // TRLC-LINKS: REQ-DSO-019
      srVpc: () => 0.04,
      // TRLC-LINKS: REQ-DSO-019
      srFeed() {},
      // TRLC-LINKS: REQ-DSO-019
      srUpdateStats() {},
      // TRLC-LINKS: REQ-DSO-019
      srEvtRestore() {},
      // TRLC-LINKS: REQ-DSO-019
      probeOf: () => 1,
      // TRLC-LINKS: REQ-DSO-019
      srStatus() {},
      // TRLC-LINKS: REQ-DSO-019
      sendChan(k, n, v) { q.sent.push(v); } });
    vm.runInContext(sr.slice(sr.indexOf('// TRLC-LINKS: REQ-DSO-019\nfunction srIngest'), sr.indexOf('// The stack view is a first-class')), q.c);
    q.c.srIngest({ cols: 4, sample_s: 1 });
    return q;
  };
  p = dith(0.98); eq([p.sent, p.c.sr.armed], [[0.98], true], "the dither steps within a code");
  p = dith(3); eq([p.sent, p.c.sr.armed], [[], false], "an offset turned at the scope is not taken back");

  // ---- super-res ARM: pressed twice, or its gate refused, the serial trigger comes back
  for (const gate of [false, true]) {
    let arms = 0, restored = 0;
    p = page({ st: { band: "sram", running: true }, sr: { dither: {} }, srGate: { on: gate }, frame: null,
      // TRLC-LINKS: REQ-DSO-019
      srNew() {},
      // TRLC-LINKS: REQ-DSO-019
      srStop() {},
      // TRLC-LINKS: REQ-DSO-019
      srStatus() {},
      // TRLC-LINKS: REQ-DSO-019
      srUpdateStats() {},
      // TRLC-LINKS: REQ-DSO-019
      srLoop() {},
      // TRLC-LINKS: REQ-DSO-019
      trigChan: () => 1,
      parseFloat,
      // TRLC-LINKS: REQ-DSO-019
      srEvtParseByte: () => 0x48,
      // TRLC-LINKS: REQ-DSO-019
      srEvtArm: async () => { arms++; await settle(); return true; },
      // TRLC-LINKS: REQ-DSO-019
      srEvtRestore() { restored++; } });
    const from = sr.indexOf('$("srArm").onclick');
    vm.runInContext(sr.slice(from, sr.indexOf('\n};', from) + 3), p.c);
    p.$("srEvt").checked = true;
    const one = p.$("srArm").onclick(), two = p.$("srArm").onclick();
    await one; await two;
    eq(arms, 1, "two presses arm it once" + (gate ? ", with a gate" : ""));
    if (gate) eq(restored, 1, "a gate refused puts the serial trigger back");
  }
  // ---- Clear captures ends a capture's review, not a picture frozen by hand
  for (const [idx, live] of [[-1, 0], [0, 1]]) {
    let lives = 0;
    // TRLC-LINKS: REQ-DSO-207
    p = page({ dcfg: { captures: [{}], reviewIdx: idx }, frozen: true, reviewLive() { lives++; },
      // TRLC-LINKS: REQ-DSO-207
      updateCaptureList() {} });
    const dec = read('app_decode.js'), at = dec.indexOf('$("capClear").onclick');
    vm.runInContext(dec.slice(at, dec.indexOf('\n  // TRLC', at)), p.c);
    p.$("capClear").onclick();
    eq(lives, live, idx < 0 ? "a picture frozen by hand stays" : "the review ends");
  }
  // ---- a step turned during Autoset ends it, and goes from the value that is back
  for (const what of ["tdiv", "wheel", "vdiv3"]) {
    let done;
    p = page({ autosetBusy: true, autosetDone: new Promise((r) => { done = r; }), autosetAsked: Promise.resolve(),
      // TRLC-LINKS: REQ-DSO-219
      kickMirrors() {} });
    const src = read('app_ui.js') + read('app_core.js') + read('app_geom.js') + read('app_controls.js');
    // TRLC-LINKS: REQ-DSO-219
    const fn = (name) => { const at = src.indexOf('\nfunction ' + name + '('); return at < 0 ? "" : src.slice(at, src.indexOf('\n}', at) + 2); };
    vm.runInContext(["stepSelect", "stepTdiv", "stepAfterAutoset"].map(fn).join("\n"), p.c);
    const sel = Object.assign(p.$(what === "wheel" ? "tdiv" : what), { options: [1, 2, 3, 4, 5, 6], selectedIndex: 1 });
    Object.defineProperty(sel, "value", {
      // TRLC-LINKS: REQ-DSO-219
      get: () => sel.options[sel.selectedIndex] });
    // TRLC-LINKS: REQ-DSO-219
    sel.onchange = () => p.sent.push([what, sel.value]);
    // TRLC-LINKS: REQ-DSO-219
    const step = () => what === "wheel" ? p.c.stepTdiv(1) : p.c.stepSelect(sel, 1);
    step(); step(); await settle();
    eq(p.sent, [], what + ": no step goes from a value of the sweep");
    eq(p.asked.map((x) => [x.url, x.body]), [["/api/panel", '{"end":true}'], ["/api/panel", '{"end":true}']], what + ": the sweep is asked to end");
    for (const x of p.asked) x.answer({ ok: true });
    sel.selectedIndex = 3; p.c.autosetBusy = false; done(true); await settle(); // back at 4
    eq(p.sent.map((x) => x[1]), [5, 6], what + ": two steps from the value that is back");
    p.c.autosetBusy = true; p.c.autosetDone = Promise.resolve(false); p.sent.length = 0;
    sel.selectedIndex = 1; p.asked.length = 0; step(); await settle(); p.asked[0].answer({ ok: true }); await settle();
    eq(p.sent, [], what + ": none after an Autoset that did not answer");
  }
  // ---- SOUND opened before the scope said it has no audio stream: it says why
  // once told, and stops asking; and another view starts with nothing of the last
  let have = { ok: true }, starts = 0, stops = 0;
  p = page({ snd: { audio: { on: false }, view: "spec", err: "HTTP 404" }, ws: { cur: "sound" }, WS_HOOKS: [], CAPS_HOOKS: [], SND_PREF: "",
    // TRLC-LINKS: REQ-DSO-274
    feature: () => have,
    // TRLC-LINKS: REQ-DSO-274
    sndRender() {},
    // TRLC-LINKS: REQ-DSO-274
    sndPoll() {},
    // TRLC-LINKS: REQ-DSO-274
    sndTick() {},
    // TRLC-LINKS: REQ-DSO-274
    clearInterval() {},
    // TRLC-LINKS: REQ-DSO-274
    sndTakeScope: async () => {},
    // TRLC-LINKS: REQ-DSO-274
    sndClientStart() { starts++; },
    // TRLC-LINKS: REQ-DSO-274
    sndClientStop() { stops++; } });
  const so = read('app_sound.js');
  vm.runInContext(so.slice(so.indexOf('// TRLC-LINKS: REQ-DSO-274\nfunction sndSetView'), so.indexOf('// sndPref reads')), p.c);
  p.c.WS_HOOKS[0].enter("sound");
  for (const f of p.c.CAPS_HOOKS) f();
  eq([starts, stops], [1, 0], "a scope with an audio stream: started once");
  have = { ok: false, why: "no gap-free stream" };
  for (const f of p.c.CAPS_HOOKS) f();
  eq([p.c.snd.unavailable, stops], ["no gap-free stream", 1], "the reason shows, and nothing more is asked");
  for (const f of p.c.CAPS_HOOKS) f();
  eq([starts, stops], [1, 1], "nothing again while it stays so");
  Object.assign(p.c.snd, { modAt: 5, specAt: 6, abAt: 7, spec: [1, 2] });
  p.c.sndSetView("mod");
  eq([p.c.snd.modAt, p.c.snd.specAt, p.c.snd.abAt, p.c.snd.spec], [0, 0, 0, [null, null]], "a view starts anew");
  // ---- a bus picked here and put back at the scope before the page looked again
  p = page({ st: { panel: { Display: { p: "off" } } }, dcfg: { proto: "off" },
    // TRLC-LINKS: REQ-DSO-207
    decScopeSettings: (d) => ({ proto: d.p }),
    // TRLC-LINKS: REQ-DSO-207
    syncDecodeControls() {},
    // TRLC-LINKS: REQ-DSO-207
    updateDecodePanel() {},
    // TRLC-LINKS: REQ-DSO-207
    recompute() {},
    // TRLC-LINKS: REQ-DSO-207
    sheetSet: async () => ({ ok: true }) });
  const de = read('app_decode.js');
  vm.runInContext(de.slice(de.indexOf('// DEC_PUSH_HOLD_MS is'), de.indexOf('// decPushRate sets')), p.c);
  p.c.decFollowScope();
  p.c.dcfg.proto = "i2c"; await p.c.decPush("bus.protocol", 4);
  p.now += 5000; p.c.decFollowScope();
  eq(p.c.dcfg.proto, "off", "the scope decodes nothing: neither does the page");
  // the same settings again, after a set here, are no change: an arm under way
  // with decoding off (its bus search) is not cancelled by them
  let panels = 0;
  // TRLC-LINKS: REQ-DSO-207
  p.c.updateDecodePanel = () => { panels++; };
  await p.c.decPush("bus.protocol", 0);
  p.now += 5000; p.c.decFollowScope();
  eq(panels, 0, "what the page has already is not followed again");
  // ---- the memory depth back at the scope's own choice (Auto, reported as 0)
  const depth = { value: "20480", options: [{ value: "2048" }, { value: "20480" }],
    // TRLC-LINKS: REQ-DSO-204
    appendChild(o) { this.options.push(o); } };
  p = page({ fmtDepth: String, document: {
    // TRLC-LINKS: REQ-DSO-204
    createElement: () => ({}) } });
  const cj = read('caps.js');
  vm.runInContext(cj.slice(cj.indexOf('// memDepthShow'), cj.indexOf('// End of memDepthShow')), p.c);
  if (p.c.memDepthShow) p.c.memDepthShow(depth, 0);
  eq([depth.value, depth.options.map((o) => o.textContent).pop()], ["0", "Auto"], "the depth in use, not the last one shown");
  // ---- a channel switched off is not sampled: what the page draws from it ends,
  // as the scope's readers do, unless an armed bus trigger of two lines keeps it;
  // and a status from before the page's own click does not undo the click
  const says = [];
  p = page({ view: { c1: true, c2: true, mode: "YT" }, st: { on1: true, on2: true, serial_mode: 0 }, stScope: null, statusAsked: 0, mathFn: "c1-c2", sr: { armed: false }, xyPair: [1, 2],
    // TRLC-LINKS: REQ-DSO-300
    chanNums: () => [1, 2],
    // TRLC-LINKS: REQ-DSO-300
    chanName: (n) => "C" + n,
    // TRLC-LINKS: REQ-DSO-300
    toast: (t) => says.push(t),
    // TRLC-LINKS: REQ-DSO-300
    setWsView: (v) => { p.c.view.mode = v; },
    // TRLC-LINKS: REQ-DSO-300
    updateMathHint() {},
    // TRLC-LINKS: REQ-DSO-300
    redraw() {} });
  vm.runInContext(((s, a, b) => s.slice(s.indexOf(a), s.indexOf(b, s.indexOf(a))))(read('app_draw.js'), '// TRLC-LINKS: REQ-DSO-203\nfunction mathParse', '// TRLC-LINKS: REQ-DSO-203\nfunction computeMath()') + ((s) => s.slice(s.indexOf('// chanOnServed reports'), s.indexOf('for (const n of [1, 2]) wireChannel(n)')))(read('app_controls.js')) +
    "function served(on2, asked) { st.on2 = on2; statusAsked = asked; chanOnFollow([1, 2]); readersFollow(); }", p.c);
  if (!p.c.readersFollow) p.c.readersFollow = p.c.chanOnFollow = Object; // the page as it was
  p.c.served(false, 1);
  eq([p.c.mathFn, says], ["off", ["C2 is off: math off"]], "math on a channel switched off ends, and says so");
  p.c.served(true, 2); p.c.view.mode = "XY"; p.c.served(false, 3);
  eq([p.c.view.mode, says.pop()], ["YT", "C2 is off: X-Y off"], "X-Y on it goes back to Y-T");
  p.c.served(true, 4); p.c.mathFn = "c1-c2"; p.c.st.serial_mode = 1; p.c.stScope = { proto: 2, chA: 0, chB: 1 }; p.c.served(false, 5);
  eq(p.c.mathFn, "c1-c2", "an I2C trigger keeps the channel sampled, and math on it runs on");
  p.c.stScope = { proto: 1, chA: 0, chB: 1 }; p.c.served(false, 6);
  eq(p.c.mathFn, "off", "a UART trigger has one line and keeps nothing");
  const tog = p.c.$("tC2");
  tog._sending = 1; p.c.view.c2 = true; p.c.served(false, 7);
  eq(p.c.view.c2, true, "the page's own click is on its way");
  tog._sending = 0; tog._sentAt = 9; p.c.served(false, 8);
  eq(p.c.view.c2, true, "a status asked for before the click's answer");
  p.c.served(false, 10);
  eq(p.c.view.c2, false, "one asked for after it");
  // a request that a busy flag or a queue waits for ends by itself: one answer
  // lost with the link stopped what it feeds until the page was loaded again
  for (const [file, call] of [["app_serialtrig.js", 'fetch("/api/serial"'], ["app_bus.js", 'fetch("/api/stream/window'],
    ["app_compare.js", 'const j = await (await fetch("/api/refs", '], ["app_touch.js", 'fetch("/api/drawers'], ["app_visual.js", 'fetch("/api/stream/lines']]) {
    const calls = read(file).split("\n").filter((l) => l.includes(call));
    eq(calls.length > 0 && calls.every((l) => l.includes("within(")), true, file + ": " + call + " has an end");
  }
  // ---- a status asked for before a setting was sent, back after it, with the
  // last one shown over 5 s old: not taken; settings sent without a pause still
  // let one through every 5 s
  const reads = [];
  p = page({ superseded: false, pollTimer: 0, pollBusy: false, pollKick: false, lastLineHTML: "", setWrites: { seq: 0 }, st: { v: "own" }, Date: {
      // TRLC-LINKS: REQ-DSO-023
      now: () => p.now },
    // TRLC-LINKS: REQ-DSO-023
    readStatus: () => new Promise((ok) => reads.push(ok)),
    // TRLC-LINKS: REQ-DSO-023
    clearTimeout() {},
    // TRLC-LINKS: REQ-DSO-023
    setTimeout() {},
    // TRLC-LINKS: REQ-DSO-023
    capsFollow() {},
    // TRLC-LINKS: REQ-DSO-023
    skinFollow() {},
    // TRLC-LINKS: REQ-DSO-023
    applyStatus() {},
    // TRLC-LINKS: REQ-DSO-023
    sheetsFollow() {} });
  const co = read('app_core.js'), from = co.indexOf('let statusAsked = 0');
  vm.runInContext(co.slice(from, co.indexOf('// sheetSet sets one of', from)), p.c);
  // TRLC-LINKS: REQ-DSO-023
  const late = async (v) => { p.c.pollStatus(); p.c.setWrites.seq++; p.now += 3000; reads.pop()({ v }); await settle(); return vm.runInContext("st.v", p.c); };
  eq(await late("old"), "own", "a status from before the setting, the last one long ago");
  eq([await late("old"), await late("old")], ["own", "old"], "settings sent all the time: one status after 5 s");
  // ---- the trigger's type while a serial trigger decides
  const tg = read('app_trigger.js');
  // TRLC-LINKS: REQ-DSO-011
  const node = (tag) => ({ tag, kids: [], dataset: {}, options: [],
    // TRLC-LINKS: REQ-DSO-011
    append(...k) { this.kids.push(...k); },
    // TRLC-LINKS: REQ-DSO-011
    appendChild(k) { this.kids.push(k); },
    // TRLC-LINKS: REQ-DSO-011
    replaceChildren(...k) { this.kids = k; },
    // TRLC-LINKS: REQ-DSO-011
    setAttribute() {} });
  const tbox = node("div");
  p = page({ caps: { channels: [1, 2] }, module: undefined, document: {
    // TRLC-LINKS: REQ-DSO-011
    createElement: node,
    // TRLC-LINKS: REQ-DSO-011
    getElementById: (id) => id === "trigTypeBox" ? tbox : null } });
  vm.runInContext(tg, p.c);
  p.c.trigBuild(node("div"), { type_avail: [{ id: "edge", ok: true }], params: {} }, "serial");
  const list = tbox.kids[0].kids[1];
  eq([list.kids.map((o) => [o.value, !!o.disabled]), list.value], [[["edge", false], ["serial", true]], "serial"], "the armed serial trigger is named, not a blank");
  // ---- the waterfall's rows of another span
  const { sgNew, sgPushRow } = require('./spectrogram.js'), sg = sgNew(10, 4), mags = new Float32Array(10);
  mags[5] = 1;
  sgPushRow(sg, mags, 10, 1, 100); sgPushRow(sg, mags, 10, 1, 100); sgPushRow(sg, mags, 10, 1, 500);
  eq([sg.rows, sg.nyq, sg.data.slice(40).some((v) => v)], [1, 500, false], "rows of a fifth of the span do not stay under the new axis");
  if (bad.length) { console.log(bad.join("\n")); process.exit(1); }
  console.log('ALL PASS');
})().catch((e) => { console.log(e); process.exit(1); });
