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
    srMeasCh: mkEl("srMeasCh", { value: "1", querySelectorAll: () => segBtns }),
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
  let kicked = 0, redrawn = 0, revealed = [];
  const src = read("app_superres.js");
  const lanesCode = src.slice(src.indexOf("// sr.lanes are the channels"), src.indexOf("// ==== ETS: phase-coherent"));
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
      lanes: [1, 2], alignCh: 0, showing: false, comp: false, compFbw: "auto", compSpend: 0.8,
      compInfo: null, ets: false, fpgaView: false, st: null, etsSt: null, fpga: null,
      cpl: [0, 0], meta: { tdiv_s: 1e-6 }, measBusy: false, measAbort: null, measOpener: null,
    },
    FPGA_WINDOW: 32,
    STATUS_WAIT_MS: 5000,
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
    srStatus() {},
    // TRLC-LINKS: REQ-DSO-019
    srUpdateStats() {},
    // TRLC-LINKS: REQ-DSO-019
    srEtsUpdateStats() {},
    // TRLC-LINKS: REQ-DSO-019
    srExitView() { c.sr.showing = false; },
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
    revealControl(el) { revealed.push(el && el.id); return true; },
    // TRLC-LINKS: REQ-DSO-019
    fetch: (...a) => fetchImpl(...a),
    // TRLC-LINKS: REQ-DSO-019
    capsApply() { for (const h of c.CAPS_HOOKS) h(); },
    AbortController, setTimeout, clearTimeout, Float32Array, Float64Array, Math, Promise, Array, Object,
  };
  vm.createContext(c);
  vm.runInContext(read("ask.js"), c);
  vm.runInContext(read("caps.js").slice(0, read("caps.js").indexOf("// CAPS_HOOKS are")), c);
  vm.runInContext(lanesCode, c);
  vm.runInContext(compCode, c);
  vm.runInContext(fpgaViewCode, c);
  vm.runInContext("srMeasPollMs = 5; function setCaps(v) { caps = capsNormalize(v); capsApply(); }", c);
  return { c, els, segBtns, getKicked: () => kicked, getRedrawn: () => redrawn, revealed };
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
      n: M / 16, K: 16, sampleS: dt * 16, align: 0, edgeX: 0, gated: false, rail: null,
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
      res: { factor: 16, sample_s: dt * 16, result: { Mean: sig1, Mean2: sig2, BitsGained: 2.3 } },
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

  console.log("ALL PASS");
})().catch((e) => { console.error(e); process.exit(1); });
