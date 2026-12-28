// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Per-channel probe-response compensation and the measure/progress UI flow in
// app_superres.js: C1 uses channel 1's table, C2 uses channel 2's, an
// unmeasured channel stays uncompensated, the info line reports the aligned
// channel's figures, no table hides the BW comp row in favour of a one-line
// hint with a "Measure" button, and measuring POSTs /api/usercal/response,
// follows /api/usercal/progress, handles refusals, and re-fetches /api/caps on
// success. Run by TestNodeJS (node_test.go).
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs"), path = require("node:path"), vm = require("node:vm");

// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
const read = (f) => fs.readFileSync(path.join(__dirname, f), "utf8");
const compLib = require("./superres_comp.js");
const measLib = require("./superres_measure.js");

// ---- 1. ui.html & app_allset.js catalogue consistency ----
{
  const html = read("ui.html");
  for (const id of ["srCompRow", "srCompHint", "srCompMeasure", "srCompRemeasure", "srMeasBox", "srMeasGuide", "srMeasCh", "srMeasStart", "srMeasCancel", "srMeasStat"]) {
    assert.ok(html.includes(`id="${id}"`), "ui.html contains #" + id);
  }
  const allset = read("app_allset.js");
  assert.ok(allset.includes('"srCompMeasure"'), "srCompMeasure is in All settings catalogue");
  for (const id of ["srCompRemeasure", "srMeasCh", "srMeasStart", "srMeasCancel"]) {
    assert.ok(allset.includes(`"${id}"`), id + " is listed in app_allset.js");
  }
  assert.ok(allset.includes('"#srCompRow"') && allset.includes('"#srCompHint"'), "ALL_WHEN covers #srCompRow and #srCompHint");
}

// mkEl creates a minimal DOM element stand-in.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function mkEl(id, extra = {}) {
  const listeners = {};
  return Object.assign({
    id, hidden: false, disabled: false, checked: false, value: "", textContent: "", className: "", title: "",
    isConnected: true,
    classList: {
      // TRLC-LINKS: REQ-DSO-019
      add() {},
      // TRLC-LINKS: REQ-DSO-019
      remove() {},
      // TRLC-LINKS: REQ-DSO-019
      toggle() {},
      // TRLC-LINKS: REQ-DSO-019
      contains() { return false; },
    },
    // TRLC-LINKS: REQ-DSO-019
    addEventListener(ev, fn) { (listeners[ev] ||= []).push(fn); },
    // TRLC-LINKS: REQ-DSO-019
    dispatch(ev, obj = {}) { for (const fn of listeners[ev] || []) fn(obj); },
    // TRLC-LINKS: REQ-DSO-019
    querySelectorAll() { return []; },
    // TRLC-LINKS: REQ-DSO-019
    focus() { this._focused = true; },
    // TRLC-LINKS: REQ-DSO-019
    getClientRects() { return this.hidden ? [] : [{}]; },
  }, extra);
}

// buildHarness loads the chain/comp/measure section of app_superres.js +
// caps.js + ask.js in an isolated VM context.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function buildHarness(fetchImpl) {
  const segBtns = [mkEl("", { dataset: { value: "1" } }), mkEl("", { dataset: { value: "2" } })];
  const els = {
    srCompRow: mkEl("srCompRow", { hidden: true }),
    srCompHint: mkEl("srCompHint", { hidden: false }),
    srComp: mkEl("srComp", { disabled: true }),
    srCompBw: mkEl("srCompBw", { value: "auto", disabled: true }),
    srCompInfo: mkEl("srCompInfo"),
    srCompMeasure: mkEl("srCompMeasure", { title: "Measure" }),
    srCompRemeasure: mkEl("srCompRemeasure", { title: "Measure again" }),
    srMeasBox: mkEl("srMeasBox", { hidden: true }),
    srMeasGuide: mkEl("srMeasGuide"),
    srMeasCh: mkEl("srMeasCh", {
      value: "1",
      // TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
      querySelectorAll: () => segBtns,
    }),
    srMeasStart: mkEl("srMeasStart"),
    srMeasCancel: mkEl("srMeasCancel"),
    srMeasStat: mkEl("srMeasStat", { hidden: true }),
    srShow: mkEl("srShow"),
    srK: mkEl("srK", { value: "32" }),
    srKernel: mkEl("srKernel", { value: "interp" }),
    srStopMode: mkEl("srStopMode", { value: "bits" }),
    srStopVal: mkEl("srStopVal", { value: "4" }),
    srDither: mkEl("srDither"),
    srCh: mkEl("srCh", { value: "0" }),
    srPreset: mkEl("srPreset", { value: "custom", selectedOptions: [{ textContent: "custom" }] }),
    freeze: mkEl("freeze"),
  };
  let kicked = 0, redrawn = 0, mirrorsKicked = 0, revealed = [], statuses = [], srStopped = [], ejStopped = [];
  const src = read("app_superres.js");
  const lanesCode = src.slice(src.indexOf("// sr.lanes are the channels"), src.indexOf("// ==== ETS: phase-coherent"));
  const exitViewCode = src.slice(src.indexOf("function srExitView()"), src.indexOf("// ==== wiring ===="));
  const resetLine = src.split("\n").find((l) => l.startsWith('$("srReset").onclick'));
  const compCode = src.slice(src.indexOf("// srChainList returns"), src.indexOf("// TRLC-LINKS: REQ-DSO-019\n$(\"srFit\").onclick"));
  const fpgaViewCode = src.slice(src.indexOf("function srMakeFpgaViewFrame()"), src.indexOf("// TRLC-LINKS: REQ-DSO-141\nfunction srFpgaShow()"));

  const c = {
    ...compLib, ...measLib,
    // TRLC-LINKS: REQ-DSO-019
    $: (id) => els[id] || null,
    CAPS_HOOKS: [],
    st: { trig_source: 0 },
    frame: null,
    frozen: false,
    userZoomed: false,
    lastSig: "",
    view: { win: { a: 0, b: 1 } },
    sr: {
      lanes: [1, 2], alignCh: 0, showing: false, armed: false, comp: false, compFbw: "auto", compSpend: 0.8,
      compInfo: null, ets: false, fpgaView: false, st: null, etsSt: null, fpga: null,
      cpl: [0, 0], meta: { tdiv_s: 1e-6 }, measBusy: false, measAbort: null, measOpener: null,
    },
    ej: { armed: false, optStop: false },
    srModel: null,
    FPGA_WINDOW: 32,
    STATUS_WAIT_MS: 5000,
    // TRLC-LINKS: REQ-DSO-019
    probeOf: (ch) => (c.st && c.st["probe" + (ch > 1 ? ch : 1)]) || 1,
    // TRLC-LINKS: REQ-DSO-019
    within: () => ({}),
    // TRLC-LINKS: REQ-DSO-019
    eng: (x, u, d) => (x / 1e6).toPrecision(d || 3) + " M" + u,
    // TRLC-LINKS: REQ-DSO-019
    numPut: (id, v) => { if (els[id]) els[id].value = String(v); },
    // TRLC-LINKS: REQ-DSO-019
    srResult: (s) => s._res,
    // TRLC-LINKS: REQ-DSO-019
    srEtsResult: (s) => s._res,
    // TRLC-LINKS: REQ-DSO-019
    srStatus(m) { statuses.push(m); },
    // TRLC-LINKS: REQ-DSO-019
    srStop(w) { c.sr.armed = false; if (w) srStopped.push(w); },
    // TRLC-LINKS: REQ-DSO-019
    ejStop(w) { c.ej.armed = false; if (w) ejStopped.push(w); },
    // TRLC-LINKS: REQ-DSO-019
    srUpdateStats() {},
    // TRLC-LINKS: REQ-DSO-019
    srEtsUpdateStats() {},
    // TRLC-LINKS: REQ-DSO-019
    computeDecode() {},
    // TRLC-LINKS: REQ-DSO-019
    redraw() { redrawn++; },
    // TRLC-LINKS: REQ-DSO-019
    updateMeas() {},
    // TRLC-LINKS: REQ-DSO-019
    updateCursors() {},
    // TRLC-LINKS: REQ-DSO-019
    kickStatus() { kicked++; },
    // TRLC-LINKS: REQ-DSO-019
    kickMirrors() { mirrorsKicked++; },
    // TRLC-LINKS: REQ-DSO-019
    revealControl(el) { revealed.push(el && el.id); return true; },
    // TRLC-LINKS: REQ-DSO-019
    fetch: (...a) => fetchImpl(...a),
    // TRLC-LINKS: REQ-DSO-019
    capsApply() { for (const h of c.CAPS_HOOKS) h(); },
    AbortController, setTimeout, clearTimeout, Float32Array, Float64Array, Math, Promise, Array, Object,
  };
  els.srReset = mkEl("srReset");
  vm.createContext(c);
  vm.runInContext(read("ask.js"), c);
  vm.runInContext(read("caps.js").slice(0, read("caps.js").indexOf("// CAPS_HOOKS are")), c);
  vm.runInContext(lanesCode, c);
  vm.runInContext(exitViewCode, c);
  vm.runInContext(resetLine, c);
  vm.runInContext(compCode, c);
  vm.runInContext(fpgaViewCode, c);
  vm.runInContext("srMeasPollMs = 5; function setCaps(v) { caps = capsNormalize(v); capsApply(); }", c);
  return {
    c, els, segBtns,
    // TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
    getKicked: () => kicked,
    // TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
    getRedrawn: () => redrawn,
    // TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
    getMirrorsKicked: () => mirrorsKicked,
    revealed, statuses, srStopped, ejStopped,
  };
}

// Alternate table for CH2: 5 MHz grid, 0..100 MHz, 40 MHz single-pole rolloff.
const CH1_WIRE = { ch: 1, probe: 10, df_hz: compLib.SRCOMP_EXAMPLE.df, h: Array.from(compLib.SRCOMP_EXAMPLE.h), f3_hz: compLib.SRCOMP_EXAMPLE.f3 };
const CH2_H = Array.from({ length: 21 }, (_, i) => 1 / Math.hypot(1, (i * 5e6) / 40e6));
const CH2_WIRE = { ch: 2, probe: 1, df_hz: 5e6, h: CH2_H, f3_hz: 40e6 };

(async () => {
  // ---- 2. No table vs with table visibility & preset gating ----
  {
    const { c, els } = buildHarness(async () => ({ ok: false, status: 404 }));
    // Even if legacy chain_f3_hz is non-zero without vertical.chain, no table exists.
    c.setCaps({ vertical: { chain_f3_hz: 72.8e6 } });
    assert.equal(els.srCompRow.hidden, true, "BW comp row hidden with no chain table");
    assert.equal(els.srCompHint.hidden, false, "not-measured hint shown with no chain table");
    assert.equal(els.srComp.disabled, true, "checkbox disabled with no chain table");
    c.srApplyPreset("hibw");
    assert.equal(c.sr.comp, false, "hibw preset does not turn comp on without tables");

    // Capabilities publish CH1's table: row appears, hint hides, summary names CH1.
    c.setCaps({ vertical: { chain_f3_hz: 72.8e6, chain: [CH1_WIRE] } });
    assert.equal(els.srCompRow.hidden, false, "BW comp row shown once a table exists");
    assert.equal(els.srCompHint.hidden, true, "hint hidden once a table exists");
    assert.equal(els.srComp.disabled, false, "checkbox enabled once a table exists");
    assert.match(els.srCompInfo.textContent, /CH1.*73 MHz/, "off-state info names measured channel");
    c.srApplyPreset("hibw");
    assert.equal(c.sr.comp, true, "hibw preset turns comp on when a table exists");

    // Tables removed again -> comp forced off, row hidden.
    c.setCaps({ vertical: {} });
    assert.equal(els.srCompRow.hidden, true);
    assert.equal(els.srCompHint.hidden, false);
    assert.equal(c.sr.comp, false);
    assert.equal(els.srComp.checked, false);

    // Explicit user_cal ok:false disables Measure / Measure again / Start with reason.
    c.setCaps({ features: { user_cal: { ok: false, why: "no front end" } } });
    assert.equal(els.srCompMeasure.disabled, true);
    assert.match(els.srCompMeasure.title, /no front end/);
  }

  // ---- 3. Per-channel compensation: distinct tables, unmeasured channel untouched, aligned info ----
  {
    const { c, els } = buildHarness(async () => ({ ok: false, status: 404 }));
    const M = 256, dt = 0.5e-9;
    const sig1 = Float32Array.from({ length: M }, (_, i) => 128 + 30 * Math.cos(2 * Math.PI * 10 * i / M));
    const sig2 = Float32Array.from({ length: M }, (_, i) => 128 + 30 * Math.sin(2 * Math.PI * 14 * i / M));

    // Both CH1 and CH2 have DIFFERENT tables.
    c.setCaps({ vertical: { chain_f3_hz: 40e6, chain: [CH1_WIRE, CH2_WIRE] } });
    c.sr.comp = true;
    c.sr.compFbw = 100e6;
    c.sr.st = {
      n: M / 4, K: 4, sampleS: dt * 4, align: 0, edgeX: 0, gated: false, rail: null,
      c: [{ vpc: 0.04, offV: 0 }, { vpc: 0.04, offV: 0 }],
      _res: { mean: sig1, mean2: sig2, bitsGained: 2.3 },
    };
    c.srMakeViewFrame();
    const want1 = compLib.srCompensate(sig1, dt, { fbw: 100e6 }, { df: CH1_WIRE.df_hz, h: CH1_WIRE.h, f3: CH1_WIRE.f3_hz }).comp;
    const want2 = compLib.srCompensate(sig2, dt, { fbw: 100e6 }, { df: CH2_WIRE.df_hz, h: CH2_WIRE.h, f3: CH2_WIRE.f3_hz }).comp;
    assert.deepEqual(Array.from(c.frame.c1), Array.from(want1), "C1 compensated with CH1 table");
    assert.deepEqual(Array.from(c.frame.c2), Array.from(want2), "C2 compensated with CH2 table");
    assert.deepEqual(Array.from(c.frame.sr, (s) => s.comp), [true, true], "both lanes marked compensated");
    assert.equal(c.sr.compInfo.ch, 1, "aligned on CH1: compInfo is CH1's");
    assert.equal(c.sr.compInfo.measF3, 72.8e6);
    assert.match(els.srCompInfo.textContent, /^CH1 · −3 dB 73 MHz/, "info line reports CH1");

    // Align on CH2 -> compInfo switches to CH2's table (40 MHz).
    c.sr.st.align = 1;
    c.sr.st._res = { mean: sig2, mean2: sig1, bitsGained: 2.3 };
    c.srMakeViewFrame();
    assert.deepEqual(Array.from(c.frame.c1), Array.from(want1), "C1 still uses CH1 table when aligned on C2");
    assert.deepEqual(Array.from(c.frame.c2), Array.from(want2), "C2 still uses CH2 table when aligned on C2");
    assert.equal(c.sr.compInfo.ch, 2, "aligned on CH2: compInfo is CH2's");
    assert.equal(c.sr.compInfo.measF3, 40e6);
    assert.match(els.srCompInfo.textContent, /^CH2 · −3 dB 40 MHz/, "info line reports CH2");

    // Only CH1 has a table; CH2 has none -> C1 compensated, C2 left UNCOMPENSATED.
    c.setCaps({ vertical: { chain_f3_hz: 72.8e6, chain: [CH1_WIRE] } });
    c.sr.st.align = 1; // aligned on unmeasured CH2
    c.srMakeViewFrame();
    assert.deepEqual(Array.from(c.frame.c1), Array.from(want1), "C1 compensated with CH1 table");
    assert.strictEqual(c.frame.c2, sig2, "unmeasured C2 left completely uncompensated");
    assert.deepEqual(Array.from(c.frame.sr, (s) => s.comp), [true, false], "srShows marks only C1 compensated");
    assert.equal(c.sr.compInfo.missing, true);
    assert.match(els.srCompInfo.textContent, /CH2 not measured/, "info line notes aligned CH2 is unmeasured");
    assert.equal(c.srChainF3(1), 72.8e6);
    assert.equal(c.srChainF3(2), 0);

    // ETS view frame applies the same per-channel split.
    c.sr.ets = true;
    c.sr.etsSt = {
      nbins: M, align: 0, rail: null, c: [{ vpc: 0.04, offV: 0 }, { vpc: 0.04, offV: 0 }],
      _res: { periodS: M * dt, bitsGained: 2.3, c1: { mean: sig1 }, c2: { mean: sig2 } },
    };
    c.srMakeEtsViewFrame();
    assert.deepEqual(Array.from(c.frame.c1.slice(0, M)), Array.from(want1), "ETS C1 compensated");
    assert.deepEqual(Array.from(c.frame.c2.slice(0, M)), Array.from(sig2), "ETS unmeasured C2 uncompensated");
    assert.deepEqual(Array.from(c.frame.sr, (s) => s.comp), [true, false]);
    c.sr.ets = false;

    // FPGA view frame applies the same per-channel split.
    c.sr.fpga = {
      align: 0, cpl: [0, 0], rail: null, tdiv_s: 1e-6, vpc1: 0.04, vpc2: 0.04, off1: 0, off2: 0,
      res: { factor: 4, sample_s: dt * 4, result: { Mean: sig1, Mean2: sig2, BitsGained: 2.3 } },
    };
    c.srMakeFpgaViewFrame();
    assert.deepEqual(Array.from(c.frame.c1), Array.from(want1), "FPGA C1 compensated");
    assert.strictEqual(c.frame.c2, sig2, "FPGA unmeasured C2 uncompensated");
    assert.deepEqual(Array.from(c.frame.sr, (s) => s.comp), [true, false]);
  }

  // ---- 4. Measure flow: prompt, POST /api/usercal/response, progress polling, caps refetch ----
  {
    let postResolve;
    const seen = [], progressSeq = [
      { running: true, text: "Response calibration: CH2, settling", done: 0 },
      { running: true, text: "Response calibration: CH2 (30/60)", done: 0.5 },
      { running: false, text: "Response calibration done: CH2 (1x probe)\n-3 dB: 40.0 MHz", done: 1 },
    ];
    let progIdx = 0;
    const h = buildHarness(async (url, opts) => {
      seen.push((opts && opts.method || "GET") + " " + url);
      if (url.startsWith("/api/usercal/response")) {
        return new Promise((res) => { postResolve = res; });
      }
      if (url === "/api/usercal/progress") {
        const p = progressSeq[Math.min(progIdx++, progressSeq.length - 1)];
        if (progIdx === 2 && postResolve) {
          const done = postResolve; postResolve = null;
          setTimeout(() => done({
            ok: true, status: 200,
            // TRLC-LINKS: REQ-DSO-019
            json: async () => ({ response: CH2_WIRE, summary: progressSeq[2].text }),
          }), 10);
        }
        return {
          ok: true, status: 200,
          // TRLC-LINKS: REQ-DSO-019
          json: async () => p,
        };
      }
      if (url === "/api/caps") {
        return {
          ok: true, status: 200,
          // TRLC-LINKS: REQ-DSO-019
          json: async () => ({ caps_gen: 2, vertical: { chain_f3_hz: 40e6, chain: [CH2_WIRE] } }),
        };
      }
      return { ok: false, status: 404 };
    });

    // Click "Measure" -> opens box with 1-sentence guide for CH1; switch to CH2 updates guide.
    h.els.srCompMeasure.onclick();
    assert.equal(h.els.srMeasBox.hidden, false, "Measure opens channel prompt");
    assert.match(h.els.srMeasGuide.textContent, /fast-edged square.*1 MHz.*CH1/, "guide explains what to connect to CH1");
    h.els.srMeasCh.value = "2";
    h.els.srMeasCh.onchange();
    assert.match(h.els.srMeasGuide.textContent, /CH2/, "guide updates for CH2");

    // Click Start -> POSTs /api/usercal/response?ch=2, polls progress, refetches /api/caps.
    const runP = h.c.srMeasRun();
    assert.equal(h.c.sr.measBusy, true);
    assert.equal(h.els.srMeasStart.disabled, true, "Start disabled while running");
    assert.equal(h.segBtns[0].disabled, true, "channel selector disabled while running");
    await runP;

    assert.equal(h.c.sr.measBusy, false);
    assert.equal(h.els.srMeasBox.hidden, true, "prompt closes after success");
    assert.equal(h.els.srMeasStat.hidden, false);
    assert.equal(h.els.srMeasStat.className, "sub", "success is not warn-styled");
    assert.match(h.els.srMeasStat.textContent, /Response calibration done: CH2/, "result summary shown");
    assert.ok(seen.includes("POST /api/usercal/response?ch=2"), "POSTed /api/usercal/response?ch=2");
    assert.ok(seen.filter((u) => u === "GET /api/usercal/progress").length >= 2, "polled /api/usercal/progress");
    assert.ok(seen.includes("GET /api/caps"), "re-fetched /api/caps after success");
    assert.equal(h.els.srCompRow.hidden, false, "BW comp row now visible after caps reload");
    assert.equal(h.els.srCompHint.hidden, true, "hint now hidden after caps reload");
    assert.equal(h.getKicked(), 1, "status kicked after success");

    // "Measure again" reopens the prompt when tables exist.
    h.els.srCompRemeasure.onclick();
    assert.equal(h.els.srMeasBox.hidden, false, "Measure again reopens prompt");
    h.els.srMeasCancel.onclick();
    assert.equal(h.els.srMeasBox.hidden, true, "Cancel hides prompt");
  }

  // ---- 5. Refusal (HTTP 409) stops polling, shows warning, keeps prompt open, skips /api/caps ----
  {
    const seen = [];
    const h = buildHarness(async (url, opts) => {
      seen.push((opts && opts.method || "GET") + " " + url);
      if (url.startsWith("/api/usercal/response")) {
        return {
          ok: false, status: 409,
          // TRLC-LINKS: REQ-DSO-019
          json: async () => ({ error: "the trace clips: increase V/div or adjust offset so the square stays on screen. Nothing was changed" }),
        };
      }
      // Even if progress reports another calibration running, refusal must return immediately.
      if (url === "/api/usercal/progress") {
        return {
          ok: true, status: 200,
          // TRLC-LINKS: REQ-DSO-019
          json: async () => ({ running: true, text: "other cal", done: 0.2 }),
        };
      }
      return { ok: false, status: 500 };
    });
    h.els.srCompMeasure.onclick();
    await h.c.srMeasRun();
    assert.equal(h.c.sr.measBusy, false);
    assert.equal(h.els.srMeasStart.disabled, false, "Start re-enabled after refusal");
    assert.equal(h.els.srMeasBox.hidden, false, "prompt stays open to retry after refusal");
    assert.equal(h.els.srMeasStat.className, "sub warn", "refusal styled as warning");
    assert.match(h.els.srMeasStat.textContent, /the trace clips/, "refusal reason shown");
    assert.ok(!seen.includes("GET /api/caps"), "caps not refetched on refusal");
  }

  // ---- 6. Cancel while running aborts the POST ----
  {
    let aborted = false;
    const h = buildHarness(async (url, opts) => {
      if (url.startsWith("/api/usercal/response")) {
        return new Promise((_res, rej) => {
          opts.signal.addEventListener("abort", () => { aborted = true; rej(new Error("aborted")); });
        });
      }
      return {
        ok: true, status: 200,
        // TRLC-LINKS: REQ-DSO-019
        json: async () => ({ running: true, text: "Response calibration: CH1 (5/60)", done: 0.08 }),
      };
    });
    h.els.srCompMeasure.onclick();
    const p = h.c.srMeasRun();
    await new Promise((r) => setTimeout(r, 15));
    assert.match(h.els.srMeasStat.textContent, /CH1 \(5\/60\)/, "progress text shown while running");
    h.els.srMeasCancel.onclick();
    await p;
    assert.equal(aborted, true, "Cancel aborted in-flight POST");
    assert.equal(h.els.srMeasBox.hidden, true);
    assert.match(h.els.srMeasStat.textContent, /cancelled/i);
  }

  // ---- 7. Finding 3: probe factor mismatch leaves lane uncompensated and warns ----
  {
    const { c, els } = buildHarness(async () => ({ ok: false, status: 404 }));
    const M = 256, dt = 0.5e-9;
    const sig1 = Float32Array.from({ length: M }, (_, i) => 128 + 30 * Math.cos(2 * Math.PI * 10 * i / M));
    const sig2 = Float32Array.from({ length: M }, (_, i) => 128 + 30 * Math.sin(2 * Math.PI * 14 * i / M));
    c.st = { trig_source: 0, probe1: 10, probe2: 1 };
    c.setCaps({ vertical: { chain_f3_hz: 40e6, chain: [CH1_WIRE, CH2_WIRE] } });
    c.sr.comp = true;
    c.sr.compFbw = 100e6;
    c.sr.showing = true;
    c.sr.st = {
      n: M / 4, K: 4, sampleS: dt * 4, align: 0, edgeX: 0, gated: false, rail: null,
      c: [{ vpc: 0.04, offV: 0 }, { vpc: 0.04, offV: 0 }],
      _res: { mean: sig1, mean2: sig2, bitsGained: 2.3 },
    };
    c.srMakeViewFrame();
    assert.deepEqual(Array.from(c.frame.sr, (s) => s.comp), [true, true], "matching probes compensate both lanes");

    // Switch CH1 probe from 10x to 1x: status follow re-renders CH1 uncompensated, CH2 still compensated.
    c.st.probe1 = 1;
    assert.equal(typeof c.srStatusFollow, "function", "srStatusFollow helper exists");
    c.srStatusFollow();
    assert.strictEqual(c.frame.c1, sig1, "mismatched CH1 lane stays uncompensated");
    assert.deepEqual(Array.from(c.frame.sr, (s) => s.comp), [false, true], "only matching CH2 lane compensated");
    assert.match(els.srCompInfo.textContent, /CH1.*10×.*1×/i, "info line names CH1 probe mismatch in plain words");
    assert.match(els.srCompInfo.textContent, /uncompensated|measure again/i, "info line advises re-measuring");

    // Off-state readout also flags the probe mismatch.
    c.sr.comp = false; c.sr.showing = false; c.sr.compInfo = null;
    c.srUpdateCompInfo();
    assert.match(els.srCompInfo.textContent, /CH1.*10×.*1×/, "off-state info also shows CH1 probe mismatch");

    // applyStatus in app_core.js invokes srStatusFollow.
    assert.ok(read("app_core.js").includes("srStatusFollow"), "applyStatus calls srStatusFollow");
  }

  // ---- 8. Finding 6 (page): hostile chain tables rejected by srChainList ----
  {
    const { c, els } = buildHarness(async () => ({ ok: false, status: 404 }));
    c.setCaps({
      vertical: {
        chain: [
          { ch: 1, probe: 10, df_hz: Infinity, h: [1, 0.5], f3_hz: 0 },
          { ch: 2, probe: 1, df_hz: 4e6, h: [1, NaN, 0.8], f3_hz: 0 },
        ],
      },
    });
    assert.equal(c.srHasChain(), false, "Infinity df and NaN h rejected");
    assert.equal(els.srCompRow.hidden, true);
    c.setCaps({ vertical: { chain: [{ ch: 1, probe: 10, df_hz: 4e6, h: [1, -0.06, 0.8], f3_hz: 0 }] } });
    assert.equal(c.srHasChain(), false, "negative h rejected");
  }

  // ---- 9. Finding 8: manual BW targets capped at table end and 0.8*rawNyq ----
  {
    const { c, els } = buildHarness(async () => ({ ok: false, status: 404 }));
    const M = 256, dt = 0.5e-9;
    const sig1 = Float32Array.from({ length: M }, (_, i) => 128 + 30 * Math.cos(2 * Math.PI * 10 * i / M));
    const tab96H = Array.from({ length: 25 }, (_, i) => 1 / Math.hypot(1, (i * 4e6) / 70e6)); // 0..96 MHz
    const tab96Wire = { ch: 1, probe: 10, df_hz: 4e6, h: tab96H, f3_hz: 70e6 };
    c.st = { trig_source: 0, probe1: 10 };
    c.setCaps({ vertical: { chain_f3_hz: 70e6, chain: [tab96Wire] } });
    c.sr.comp = true;
    c.sr.compFbw = 200e6;
    c.sr.st = {
      n: M / 4, K: 4, sampleS: 2e-9, align: 0, edgeX: 0, gated: false, rail: null,
      c: [{ vpc: 0.04, offV: 0 }, { vpc: 0.04, offV: 0 }],
      _res: { mean: sig1, mean2: null, bitsGained: 2.3 },
    };
    c.srMakeViewFrame();
    const want96 = compLib.srCompensate(sig1, dt, { fbw: 96e6 }, { df: 4e6, h: tab96H, f3: 70e6 }).comp;
    assert.deepEqual(Array.from(c.frame.c1), Array.from(want96), "200 MHz manual target capped to 96 MHz table end");
    assert.ok(els.srCompInfo.textContent.includes("target 200 MHz capped to 96 MHz: end of the measured table"),
      "info line names table-end cap: " + els.srCompInfo.textContent);

    // Non-view preview also shows table-end cap.
    c.sr.showing = false; c.sr.compInfo = null;
    c.srUpdateCompInfo();
    assert.ok(els.srCompInfo.textContent.includes("target 200 MHz capped to 96 MHz: end of the measured table"),
      "preview info names table-end cap: " + els.srCompInfo.textContent);

    // Decimated stack (12.5 MS/s -> rawNyq = 6.25 MHz -> 0.8*rawNyq = 5 MHz): capped by sample rate.
    c.setCaps({ vertical: { chain_f3_hz: 72.8e6, chain: [CH1_WIRE] } });
    c.sr.compFbw = 150e6;
    c.sr.st.sampleS = 80e-9; // 12.5 MS/s
    c.sr.st.K = 32;          // fine grid 400 MS/s (dt = 2.5 ns)
    c.srMakeViewFrame();
    const want5 = compLib.srCompensate(sig1, 80e-9 / 32, { fbw: 5e6 }, { df: CH1_WIRE.df_hz, h: CH1_WIRE.h, f3: CH1_WIRE.f3_hz }).comp;
    assert.deepEqual(Array.from(c.frame.c1), Array.from(want5), "150 MHz manual target capped to 5 MHz (0.8*rawNyq)");
    assert.ok(els.srCompInfo.textContent.includes("target 150 MHz capped to 5 MHz: half the sample rate"),
      "info line names sample-rate cap: " + els.srCompInfo.textContent);
  }

  // ---- 10. Finding 9: deleting usercal while viewing compensated stack re-renders uncompensated ----
  {
    const h = buildHarness(async () => ({ ok: false, status: 404 }));
    const { c, els } = h;
    const M = 256, dt = 0.5e-9;
    const sig1 = Float32Array.from({ length: M }, (_, i) => 128 + 30 * Math.cos(2 * Math.PI * 10 * i / M));
    c.st = { trig_source: 0, probe1: 10 };
    c.setCaps({ vertical: { chain_f3_hz: 72.8e6, chain: [CH1_WIRE] } });
    c.sr.comp = true;
    c.sr.compFbw = 100e6;
    c.sr.st = {
      n: M / 4, K: 4, sampleS: 2e-9, align: 0, edgeX: 0, gated: false, rail: null,
      c: [{ vpc: 0.04, offV: 0 }, { vpc: 0.04, offV: 0 }],
      _res: { mean: sig1, mean2: null, bitsGained: 2.3 },
    };
    c.srMakeViewFrame();
    c.sr.showing = true;
    assert.equal(c.frame.sr[0].comp, true, "stack starts compensated");
    const drawsBefore = h.getRedrawn();

    // User calibration deleted -> caps no longer contain chain.
    c.setCaps({ vertical: {} });
    assert.equal(c.sr.comp, false);
    assert.equal(els.srCompRow.hidden, true);
    assert.strictEqual(c.frame.c1, sig1, "displayed stack re-rendered uncompensated after usercal delete");
    assert.equal(c.frame.sr[0].comp, false, "frame.sr marks lane uncompensated");
    assert.ok(h.getRedrawn() > drawsBefore, "redraw called after usercal delete");
  }

  // ---- 11. Finding 10: stale sr.compInfo cleared on exit view, applyFrame, reset, and caps update ----
  {
    const { c, els } = buildHarness(async () => ({ ok: false, status: 404 }));
    const M = 256;
    const sig1 = Float32Array.from({ length: M }, (_, i) => 128 + 30 * Math.cos(2 * Math.PI * 10 * i / M));
    c.st = { trig_source: 0, probe1: 10 };
    c.setCaps({ vertical: { chain_f3_hz: 72.8e6, chain: [CH1_WIRE] } });
    c.sr.comp = true;
    c.sr.compFbw = "auto";
    c.sr.st = {
      n: M / 4, K: 4, sampleS: 2e-9, align: 0, edgeX: 0, gated: false, rail: null,
      c: [{ vpc: 0.04, offV: 0 }, { vpc: 0.04, offV: 0 }],
      _res: { mean: sig1, mean2: null, bitsGained: 2.3 },
    };
    c.srMakeViewFrame();
    c.sr.showing = true;
    assert.ok(c.sr.compInfo && c.sr.compInfo.measF3 === 72.8e6, "compInfo populated while viewing");

    // 11a. srExitView clears sr.compInfo and updates readout.
    c.srExitView();
    assert.equal(c.sr.compInfo, null, "srExitView clears sr.compInfo");
    assert.match(els.srCompInfo.textContent, /view the stack/, "readout returns to non-view text after srExitView");

    // 11b. Else branch of srApplyChainCaps clears stale sr.compInfo when re-measured while not viewing.
    c.sr.compFbw = 100e6;
    c.sr.compInfo = { ch: 1, measF3: 72.8e6, recoveredF3: 88.5e6, peakBoostDb: 4.4 };
    c.st.probe1 = 1;
    const ch1New40 = { ch: 1, probe: 1, df_hz: 5e6, h: CH2_H, f3_hz: 40e6 };
    c.setCaps({ vertical: { chain_f3_hz: 40e6, chain: [ch1New40] } });
    assert.equal(c.sr.compInfo, null, "srApplyChainCaps clears cached compInfo when not viewing");
    assert.match(els.srCompInfo.textContent, /CH1 · −3 dB 40 MHz/, "readout reflects newly measured 40 MHz table");

    // 11c. srReset clears sr.compInfo even when not viewing.
    c.sr.compInfo = { ch: 1, measF3: 72.8e6, recoveredF3: 88.5e6, peakBoostDb: 4.4 };
    els.srReset.onclick();
    assert.equal(c.sr.compInfo, null, "srReset clears sr.compInfo");

    // 11d. app_core.js applyFrame clears sr.compInfo when exiting sr.showing.
    const coreSrc = read("app_core.js");
    const afFn = /function applyFrame\(f\)\s*\{[^]*?\n}\n/.exec(coreSrc)[0];
    let updated = 0;
    const afCtx = {
      sr: { showing: true, compInfo: { ch: 1, measF3: 72.8e6 }, savedWin: null },
      view: { win: { a: 0.2, b: 0.8 }, vwin: { a: 0, b: 1 } },
      userZoomed: true, frame: null, lastSeq: 0, lastSig: "", lastEdgeFrac: null, framesUndrawn: 0,
      zm: { failMark: null },
      // TRLC-LINKS: REQ-DSO-019
      $: () => mkEl("srShow"),
      // TRLC-LINKS: REQ-DSO-019
      srUpdateCompInfo() { updated++; },
      // TRLC-LINKS: REQ-DSO-019
      dispKeep() {},
      // TRLC-LINKS: REQ-DSO-019
      acqSig: () => "sig",
      // TRLC-LINKS: REQ-DSO-019
      homeWindow: () => ({ a: 0, b: 1 }),
      // TRLC-LINKS: REQ-DSO-019
      renderSoon() {},
    };
    vm.createContext(afCtx);
    vm.runInContext(afFn, afCtx);
    afCtx.applyFrame({ seq: 5, edge_frac: 0.5 });
    assert.equal(afCtx.sr.showing, false);
    assert.equal(afCtx.sr.compInfo, null, "applyFrame clears sr.compInfo when exiting stack view");
    assert.equal(updated, 1, "applyFrame refreshes comp info when exiting stack view");
  }

  // ---- 12. Finding 13 (page): f3_hz == 0 displays > <tabEnd> instead of fabricated tail ----
  {
    const { c, els } = buildHarness(async () => ({ ok: false, status: 404 }));
    const highBwH = Array.from({ length: 25 }, (_, i) => 1 - 0.2 * (i / 24)); // 0..96 MHz, h[last]=0.80
    const highBwWire = { ch: 1, probe: 10, df_hz: 4e6, h: highBwH, f3_hz: 0 };
    c.st = { trig_source: 0, probe1: 10 };
    c.setCaps({ vertical: { chain: [highBwWire] } });
    assert.match(els.srCompInfo.textContent, /CH1 > 96 MHz/, "off-state info shows > 96 MHz when f3_hz == 0");
    c.sr.comp = true;
    c.sr.compFbw = 80e6;
    c.sr.compInfo = null;
    c.srUpdateCompInfo();
    assert.match(els.srCompInfo.textContent, /−3 dB > 96 MHz →/, "on-state info shows > 96 MHz instead of fabricated tail or 0 Hz");
  }

  // ---- 13. Finding 16 (page): srMeasRun stops armed super-res and eye loops ----
  {
    const h = buildHarness(async (url) => {
      if (url.startsWith("/api/usercal/response")) {
        return {
          ok: true, status: 200,
          // TRLC-LINKS: REQ-DSO-019
          json: async () => ({ response: CH1_WIRE, summary: "Response calibration done: CH1" }),
        };
      }
      if (url === "/api/usercal/progress") {
        return {
          ok: true, status: 200,
          // TRLC-LINKS: REQ-DSO-019
          json: async () => ({ running: false, text: "done", done: 1 }),
        };
      }
      if (url === "/api/caps") {
        return {
          ok: true, status: 200,
          // TRLC-LINKS: REQ-DSO-019
          json: async () => ({ caps_gen: 2, vertical: { chain: [CH1_WIRE] } }),
        };
      }
      return { ok: false, status: 404 };
    });
    h.c.sr.armed = true;
    h.c.ej.armed = true;
    await h.c.srMeasRun();
    assert.equal(h.c.sr.armed, false, "super-res disarmed when measurement starts");
    assert.equal(h.c.ej.armed, false, "eye diagram disarmed when measurement starts");
    assert.equal(h.srStopped.length, 1, "srStop called with reason");
    assert.match(h.srStopped[0], /probe response/i);
    assert.equal(h.ejStopped.length, 1, "ejStop called with reason");
    assert.match(h.ejStopped[0], /probe response/i);
  }

  // ---- 14. Finding 17: cancel aborts in-flight progress poll immediately and restores focus ----
  {
    let progAborted = false, progStarted;
    const progWait = new Promise((res) => { progStarted = res; });
    const h = buildHarness(async (url, opts) => {
      if (url.startsWith("/api/usercal/response")) {
        return new Promise((_res, rej) => {
          opts.signal.addEventListener("abort", () => rej(new Error("aborted")));
        });
      }
      if (url === "/api/usercal/progress") {
        progStarted();
        return new Promise((_res, rej) => {
          if (opts && opts.signal) {
            opts.signal.addEventListener("abort", () => { progAborted = true; rej(new Error("prog aborted")); });
          }
        });
      }
      return { ok: false, status: 404 };
    });
    h.c.STATUS_WAIT_MS = 400;
    let focusedWhileDisabled = null;
    // TRLC-LINKS: REQ-DSO-019
    h.els.srCompMeasure.focus = function () { focusedWhileDisabled = this.disabled; this._focused = true; };

    h.els.srCompMeasure.onclick();
    const runP = h.c.srMeasRun();
    await progWait;
    const t0 = Date.now();
    h.els.srMeasCancel.onclick();
    await runP;
    const elapsed = Date.now() - t0;

    assert.equal(progAborted, true, "Cancel aborted in-flight /api/usercal/progress fetch");
    assert.ok(elapsed < 150, `Cancel finished promptly without waiting for STATUS_WAIT_MS (${elapsed} ms)`);
    assert.equal(h.c.sr.measBusy, false);
    assert.equal(h.c.sr.measOpener, null, "measOpener cleared on cancel");
    assert.equal(h.els.srCompMeasure._focused, true, "opener button refocused on cancel");
    assert.equal(focusedWhileDisabled, false, "opener refocused only after being re-enabled");
  }

  // ---- 15. Finding 20: preset state does not drift when picked before measuring ----
  {
    const h = buildHarness(async () => ({ ok: false, status: 404 }));
    const { c, els } = h;
    c.setCaps({ vertical: {} });
    els.srPreset.value = "hibw";
    els.srPreset.selectedOptions = [{ textContent: "max bandwidth" }];
    els.srPreset.onchange();
    assert.equal(c.sr.comp, false);
    assert.equal(els.srPreset.value, "custom", "preset drops to custom when BW comp cannot be enabled");
    assert.match(h.statuses[h.statuses.length - 1], /BW comp.*not measured|probe response/i,
      "srStatus notes BW comp was skipped because no probe response is measured");

    // Deleting usercal while hibw preset is active also resets preset to custom.
    c.setCaps({ vertical: { chain_f3_hz: 72.8e6, chain: [CH1_WIRE] } });
    els.srPreset.value = "hibw";
    els.srPreset.selectedOptions = [{ textContent: "max bandwidth" }];
    els.srPreset.onchange();
    assert.equal(c.sr.comp, true);
    assert.equal(els.srPreset.value, "hibw");
    c.setCaps({ vertical: {} });
    assert.equal(c.sr.comp, false);
    assert.equal(els.srPreset.value, "custom", "preset resets to custom when tables are removed");
  }

  // ---- 16. Finding 23: All settings jump arrow and mirror sync after srMeasControls ----
  {
    // 16a. allGo("srCompMeasure") jumps to #srCompRemeasure when #srCompHint is hidden.
    const allSrc = read("app_allset.js");
    const allGoFn = /function allGo\(id\)\s*\{[^]*?\n}\n/.exec(allSrc)[0];
    const pane = mkEl("p-sr");
    const hint = mkEl("srCompHint", { hidden: true });
    const measBtn = mkEl("srCompMeasure", {
      hidden: false,
      // TRLC-LINKS: REQ-DSO-219
      getClientRects: () => [],
      // TRLC-LINKS: REQ-DSO-219
      closest: () => pane,
    });
    const remeasBtn = mkEl("srCompRemeasure", {
      hidden: false,
      // TRLC-LINKS: REQ-DSO-219
      getClientRects: () => [{}],
      // TRLC-LINKS: REQ-DSO-219
      closest: () => pane,
    });
    const toasts = [];
    const goCtx = {
      // TRLC-LINKS: REQ-DSO-219
      $: (id) => ({ srCompHint: hint, srCompMeasure: measBtn, srCompRemeasure: remeasBtn })[id] || null,
      // TRLC-LINKS: REQ-DSO-219
      allEntries: () => [{ id: "srCompMeasure", label: "Measure probe response" }],
      ALL_WHEN: [["#srCompHint", "when no probe response is measured"]],
      // TRLC-LINKS: REQ-DSO-219
      revealControl: () => true,
      // TRLC-LINKS: REQ-DSO-219
      flash: () => {},
      // TRLC-LINKS: REQ-DSO-219
      toast: (m) => toasts.push(m),
    };
    vm.createContext(goCtx);
    vm.runInContext(allGoFn, goCtx);
    goCtx.allGo("srCompMeasure");
    assert.equal(remeasBtn._focused, true, "allGo jumps to #srCompRemeasure when #srCompHint is hidden");
    assert.deepEqual(toasts, [], "no 'shows when no probe response is measured' toast when a table exists");

    // 16b. srMeasControls kicks mirrors so All settings button updates immediately after refusal/cancel.
    const h = buildHarness(async () => ({
      ok: false, status: 409,
      // TRLC-LINKS: REQ-DSO-019
      json: async () => ({ error: "clipped" }),
    }));
    const before = h.getMirrorsKicked();
    h.els.srCompMeasure.onclick();
    await h.c.srMeasRun();
    assert.ok(h.getMirrorsKicked() > before, "srMeasControls calls kickMirrors()");
  }

  // ---- 17. Finding 24 (page): trigger-source change refreshes #srCompInfo when #srCh is 'both' ----
  {
    const { c, els } = buildHarness(async () => ({ ok: false, status: 404 }));
    c.st = { trig_source: 0, probe1: 10, probe2: 1 };
    c.setCaps({ vertical: { chain_f3_hz: 40e6, chain: [CH1_WIRE, CH2_WIRE] } });
    c.sr.comp = true;
    c.sr.compFbw = 100e6;
    els.srCh.value = "0";
    c.srUpdateCompInfo();
    assert.match(els.srCompInfo.textContent, /^CH1 · −3 dB 73 MHz/, "starts on CH1");

    // Change trigger source via status follow (as applyStatus/stTake does).
    c.st.trig_source = 1;
    c.srStatusFollow();
    assert.match(els.srCompInfo.textContent, /^CH2 · −3 dB 40 MHz/, "updates to CH2 when trigger source changes");

    // Also verify app_controls.js #source.onchange refreshes comp info on success.
    const ctlSrc = read("app_controls.js");
    const srcLine = ctlSrc.split("\n").find((l) => l.includes('$("source").onchange'));
    let refreshed = 0;
    const scCtx = {
      st: { trig_source: 0 },
      sr: { showing: false, compInfo: { ch: 1 } },
      // TRLC-LINKS: REQ-DSO-204
      $: (id) => id === "source" ? (scCtx._src ||= mkEl("source", { value: "1" })) : null,
      // TRLC-LINKS: REQ-DSO-204
      send: async () => ({ ok: true }),
      // TRLC-LINKS: REQ-DSO-204
      stTake(r, k, v) { if (r && r.ok && scCtx.st) scCtx.st[k] = v; },
      // TRLC-LINKS: REQ-DSO-019
      srUpdateCompInfo() { refreshed++; },
    };
    vm.createContext(scCtx);
    vm.runInContext(srcLine, scCtx);
    scCtx._src.onchange();
    await new Promise((r) => setTimeout(r, 10));
    assert.equal(refreshed, 1, "#source.onchange refreshes srUpdateCompInfo when !sr.showing");
    assert.equal(scCtx.sr.compInfo, null, "#source.onchange clears cached sr.compInfo");
  }

  console.log("ALL PASS");
})().catch((e) => { console.error(e); process.exit(1); });
