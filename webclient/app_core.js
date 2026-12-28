// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_core.js — frame/status apply, redraw dispatch, measurement/status UI updates (classic script; shares app.js globals).

"use strict";

// scheduleRender coalesces render work onto ONE requestAnimationFrame tick, so a
// burst of frame arrivals or pointer-move events collapses to a single paint at
// the display rate — and, crucially, the paint runs in a fresh task that yields
// to input between frames instead of blocking inside a network/pointer callback.
// The expensive protocol decode is throttled so it never dominates the loop.
let _renderRaf = 0, _lastDecodeMs = 0;
let _renderFull = false;   // something besides a new frame asked for the paint
let framesUndrawn = 0;     // frames applied since the last paint
let pollOnPaint = false;   // the frame poll waits for the next paint
// TRLC-LINKS: REQ-DSO-071
function scheduleRender() { _renderFull = true; renderSoon(); }
// renderSoon asks for the paint alone: a new frame does, and one that
// changes nothing of the view shown draws nothing (plotHeld).
// TRLC-LINKS: REQ-DSO-071
function renderSoon() {
  if (_renderRaf) return;
  _renderRaf = requestAnimationFrame(() => {
    _renderRaf = 0;
    const now = performance.now(), full = _renderFull;
    _renderFull = false; framesUndrawn = 0;
    if (pollOnPaint) { pollOnPaint = false; pollFrameBin(); }
    // decode is the heaviest per-frame work; refresh it at most ~8×/s (the
    // overlay a few frames stale is imperceptible). Skipped entirely when off —
    // the proto→off change clears the overlay once, so it stays clear.
    if (dcfg.proto !== "off" && now - _lastDecodeMs > 120) { _lastDecodeMs = now; layer("the decode", computeDecode); }
    if (full || !plotHeld()) layer("the plot", redraw); else layer("the status line", updateStatusLine);
    layer("the readings", updateMeas);
    layer("the cursors' readings", updateCursors);
    if (typeof wsTick === "function") layer("the workspace", () => wsTick(now)); // the shown workspace's readouts (stats, spectrum, difference)
  });
}

const layerFaults = new Set(); // the layers whose last drawing failed

// layer draws one part of the picture, what, and keeps a fault in it from the
// rest: one decoder's stood the trace, the readings and the cursors still. The
// fault is told once, until the part is drawn again.
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-219
function layer(what, draw) {
  const saved = typeof ctx !== "undefined" && ctx && ctx._sv ? ctx._sv.length : 0;
  try {
    draw();
    layerFaults.delete(what);
  } catch (e) {
    if (typeof ctx !== "undefined" && ctx && ctx._sv) while (ctx._sv.length > saved) ctx.restore(); // the scale and clip it left
    if (typeof GLR !== "undefined" && GLR && GLR.unclip) GLR.unclip();
    if (layerFaults.has(what)) return;
    layerFaults.add(what);
    console.error("drawing " + what + ":", e);
    toast("A fault in drawing " + what + ": " + (e && e.message || e) + ". The rest goes on.", "err");
  }
}

// plotHeld reports a view that a new display frame does not change: the
// spectrogram and the Bode plot, drawn from their own data, and a spectrum
// whose source record is still the one drawn (app_fft.js).
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-070
function plotHeld() { return view.mode === "SPG" || view.mode === "BODE" || (view.mode === "FFT" && fftHeld()); }

// TRLC-LINKS: REQ-DSO-071
function redraw() {
  layer("the buttons", refreshAria); // keep aria-pressed in sync with view toggles (which call redraw)
  layer("the status line", updateStatusLine); // time/div follows the zoom → keep it live, not just per status poll
  glBeginFrame(ink("plot")); // clear the scope's WebGL frame; ctx routes every draw to the GPU
  drawView();
  glEndFrame();       // flush the scope batch; #nav is its own canvas, drawn after
  if (view.mode === "FFT" || view.mode === "YT") layer("the overview", drawNav);
}

// drawView draws the shown view's layers, back to front.
// TRLC-LINKS: REQ-DSO-071
function drawView() {
  // TRLC-LINKS: REQ-DSO-071
  const box = () => layer("the zoom box", () => drawBoxZoom(ctx)),
    // TRLC-LINKS: REQ-DSO-071
    cursors = () => layer("the cursors", drawCursors);
  if (view.mode === "SPG") { layer("the waterfall", drawSpgMain); return; }   // SPECTRUM's waterfall (app_views.js)
  if (view.mode === "BODE") { layer("the Bode plot", drawBodeMain); return; } // SPECTRUM's Bode plot (app_views.js)
  if (view.mode === "XY") { layer("X-Y", drawXY); cursors(); box(); return; }
  if (view.mode === "FFT") { layer("the spectrum", drawFFT); box(); return; }
  if (view.persist && GLR && frame && !frame.is_env) {
    // Afterglow: grid + refs paint on the screen; the live traces accumulate
    // (with per-frame fade) in a GL framebuffer that is then composited over the
    // grid; channel/trigger markers sit on top. See R.persistFade/Composite.
    layer("the grid", () => { drawGrid(ctx); drawRefs(ctx); });
    GLR.persistFade(0.14);
    layer("the traces", () => {
      for (const n of chanNums().reverse()) if (view["c" + n]) drawTrace(ctx, frame["c" + n], chanColor(n), chanZoom(n), chanInv(n));
      drawMath(ctx);
    });
    GLR.persistComposite();
    layer("the markers", () => { drawChannelMarkers(ctx); drawTrigMarkers(ctx); });
  } else {
    layer("the traces", () => drawYT(ctx));
  }
  layer("the peaks", () => drawYTPeaks(ctx));
  layer("the decode's lane", () => drawDecode(ctx));
  cursors();
  layer("the gate", drawSrGate);
  if (window.zm) layer("the zones", () => drawZones(ctx));
  box();
}

// updateMeas refreshes the measurement readouts the shown workspace has: SCOPE's
// quick table (the core set, a column per channel) and MEASURE's all-values
// table. Every value cell carries data-meas="<ch>:<key>" so one reader finds
// it wherever it is shown. A reading that is unavailable is a dash with its
// reason (the cell's title); the channel heads say CLIP in text, not colour
// alone.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-217, REQ-DSO-308, REQ-DSO-311
function updateMeas() {
  if (frame && frame.sr_view && typeof srRemeasure === "function") srRemeasure(frame);
  const nums = chanNums(), clips = nums.map((n) => !!(frame && frame["clip" + n]));
  const sig = nums.join(",") + "|" + clips.join(":");
  if (sig !== measDomSig || !measCells) {
    measDomSig = sig;
    // TRLC-LINKS: REQ-DSO-204, REQ-DSO-311
    const clipTag = c => c ? ` <span class="clip" title="signal is clipping — increase V/div or probe; measurements unreliable">CLIP</span>` : "";
    const qh = `<thead><tr><th>Metric</th>` + nums.map((n, i) => `<th class="cc${n}">${chanName(n)}${clipTag(clips[i])}</th>`).join("") + `</tr></thead>`;
    $("quickBody").innerHTML = qh + "<tbody>" + MEAS_CORE.map((k) => `<tr><th>${k}</th>` + nums.map((n) => `<td class="cc${n}" data-meas="${n}:${k}"></td>`).join("") + "</tr>").join("") + "</tbody>";
    // all values: every parameter in two columns side by side, nine and nine as
    // on the scope, so every value shows without scrolling and the channels sit
    // close to their names
    // TRLC-LINKS: REQ-DSO-217
    const cell = (k) => k ? `<th>${k}</th>` + nums.map((n) => `<td class="cc${n}" data-meas="${n}:${k}"></td>`).join("") : "<th></th>" + nums.map(() => "<td></td>").join("");
    const hd = `<th>Metric</th>` + nums.map((n, i) => `<td class="cc${n}">${chanName(n)}${clipTag(clips[i])}</td>`).join("");
    let html = `<tr class="hd">${hd}<td></td>${hd}</tr>`;
    const rows = Math.ceil(MEAS_ALL.length / 2);
    for (let i = 0; i < rows; i++) html += `<tr>${cell(MEAS_ALL[i])}<td></td>${cell(MEAS_ALL[rows + i])}</tr>`;
    $("measBody").innerHTML = html;
    const cols = `<col class="c-k">` + "<col>".repeat(nums.length);
    $("valuesTable").querySelector("colgroup").innerHTML = cols + `<col class="c-gap">` + cols;
    measCells = [...document.querySelectorAll("#quickBody [data-meas], #measBody [data-meas]")].map((el) => {
      const [ch, k] = el.dataset.meas.split(":");
      return { el, ch: +ch, k, text: "", why: "" };
    });
  }
  for (const c of measCells) {
    const m = readsNow(frame) ? frame["m" + c.ch] : undefined;
    const t = view["c" + c.ch] ? fmtMeas(c.k, m) : "—"; // a hidden channel has no reading
    if (c.text === t && t !== "—") continue; // the cells are written only here: what was written is what shows
    if (c.text !== t) { c.text = t; c.el.textContent = t; }
    const why = t === "—" ? measWhy(c.k, m, c.ch) : "";
    if (c.why !== why) { c.why = why; c.el.title = why; c.el.classList.toggle("na", !!why); }
  }
}

// READ_BY is every setting that changes what a reading means, the one list the
// page's outdated readings are found by (a field of the instrument's state that
// is in no entry fails TestEverySettingAReadingDependsOn). set: its control's
// name, row its sheet row's where that is another. A setting with was is worked
// out on the record shown: was is what trace t's numbers were worked out with,
// now what channel n is set to. One a capture is taken at moves the scope's
// scale_gen, which the frame carries: capture. The coupling is both.
// st: its status field, # the channel's number, where it has one: MEASURE's
// statistics begin anew with each (measAccumulate).
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
const READ_BY = [
  { set: "probe", st: "probe#",
    // TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
    was: (t) => t.probe,
    // TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
    now: (n) => st["probe" + n] || 1 },
  { set: "invert", st: "inv#",
    // TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
    was: (t) => !!t.invert,
    // TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
    now: (n) => !!st["inv" + n] },
  { set: "coupling", st: "cpl#", capture: true,
    // TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
    was: (t) => t.coupling,
    // TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
    now: (n) => ["DC", "AC", "GND"][st["cpl" + n]] },
  { set: "vdiv", st: "vdiv#", capture: true },
  { set: "offset", st: "off#_v", capture: true },
  { set: "impedance", capture: true },
  { set: "skew", capture: true },
  { set: "bwlimit", st: "bwl#", row: "bwl", capture: true },
  { set: "tdiv", st: "tdiv_s", capture: true },
  { set: "acqmode", st: "acq_mode", row: "mode", capture: true },
  { set: "eres", st: "eres_len", capture: true },
];
// readsNow reports that frame f's values are readings at the scope's settings:
// a running scope's picture stays up after a change until the next capture, its
// numbers do not. What is worked out on the record shown (readAsNow) counts for a
// stopped one too; what a capture is taken at does not: the stopped record's volts
// and seconds stay what they were. A frozen picture keeps its own.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
function readsNow(f) {
  if (!f) return false;
  if (frozen || !st) return true;
  if (asSent || !readAsNow(f)) return false;
  if (!st.running || !st.scale_gen || !f.scale_gen) return true;
  return f.scale_gen >= st.scale_gen && !(f.scale_gen <= scaleSent);
}
// readAsNow reports that f's values were worked out with the settings of the
// status (READ_BY; one that either does not name is no difference). With others
// the same record is asked for again (pollStatus): stopped, or in Normal without a
// trigger, no other one comes.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
function readAsNow(f) {
  return !f.traces || f.traces.every((t) => !t.probe || READ_BY.every((b) => {
    const was = b.was && b.was(t), now = b.was && b.now(t.ch + 1);
    return was === undefined || now === undefined || was === now || typeof now === "number" && Math.abs(was / now - 1) < 1e-6;
  }));
}
// readsAlike reports that f's and g's values are readings at the same settings.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
function readsAlike(f, g) {
  const a = f.traces || [], b = g.traces || [];
  return f.scale_gen === g.scale_gen && a.length === b.length && a.every((t, i) => READ_BY.every((r) => !r.was || r.was(t) === r.was(b[i])));
}
// asSent: this page sent a setting worked out on the record, and no status has told since.
let asSent = false;
// scaleSent is the newest scale_gen known when this page last sent a setting that
// a capture is taken at; -1 once a status asked for after the answer tells.
let scaleSent = -1;
// scaleAsked blanks the readings as a setting of READ_BY is sent (body of /api/set
// or /api/sheets/set): the status that names it comes 50 to 160 ms later, and the
// numbers of before stood under the new scale until then.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
function scaleAsked(body) {
  const what = body.control || (/^(?:ch\d|time|acq)\.(\w+)$/.exec(body.row || "") || [])[1];
  const by = what && READ_BY.find((b) => b.set === what || b.row === what);
  if (!by) return;
  if (by.was) asSent = true;
  if (by.capture) scaleSent = Math.max(st && st.scale_gen || 0, frame && frame.scale_gen || 0);
  updateMeas();
}

// measWhy is the reason a reading shows a dash.
// TRLC-LINKS: REQ-DSO-311
function measWhy(key, m, ch) {
  if (!frame) return "No capture yet";
  if (!readsNow(frame)) return "Waiting for a capture at the new settings";
  if (!view["c" + ch]) return chanName(ch) + " is hidden";
  if (!m && frame.sr_view) return frame["why" + ch] || "The scope is measuring the stack";
  if (!m) return "No reading for " + chanName(ch) + " in this capture";
  const b = measSaid(key, m) || { why: "" };
  if (b.why === "Clipped") return "The signal goes past the converter's range: increase V/div or move it back";
  if (b.why === "Envelope") return st && st.running && !st.roll ? "The live picture holds the record's extremes, which do not tell a mean or RMS: stop to measure every sample"
    : "Each point of this record holds only the extremes of its time, which do not tell a mean or RMS of a signal this fast: use a faster time/div";
  if (b.why === "No levels") return "The signal settles at no top and base, or its edge is too slow to see one";
  if (b.why === "Gaps") return "No stretch between the roll's gaps holds a whole period: Roll mode Stream has no gaps";
  if (/Freq|Period|Duty|Width|Rise|Fall/.test(key)) return "No complete period or edge in the record";
  return "Unavailable for this capture";
}

let lastCurHTML = "";

// ---- cursors anchored to the signal ----
// In Y-T the cursors keep the signal's time (s from the trigger) and volts
// (at the probe tip, on cur.at.ch), as the scope's own do: a zoom, a
// timebase, a V/div or an offset change moves them on the screen to the same
// instants and levels. cur.t1..v2 are their screen fractions now (beyond
// 0..1 when off the screen), recomputed per draw.

// curTimeAt is the time from the trigger (s) at screen fraction x.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curTimeAt(x) {
  const edge = frame.edge_frac >= 0 ? frame.edge_frac : 0.5;
  return ((view.win.a + x * (view.win.b - view.win.a)) - edge) * (frame.col_span_s || 0);
}

// curXAt is the screen fraction of time t from the trigger.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curXAt(t) {
  const edge = frame.edge_frac >= 0 ? frame.edge_frac : 0.5;
  return (edge + t / frame.col_span_s - view.win.a) / (view.win.b - view.win.a);
}

// curScale is channel ch's volts per code (at the tip), detent zoom and offset.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curScale(ch) {
  const n = ch > 1 ? ch : 1;
  return { vpc: frame["vpc" + n] || 1 / 25, z: chanZoom(n), off: frame["off" + n + "_v"] || 0 };
}

// curTip is channel ch's volts at its tip at canvas fraction y, on its trace as
// drawn: what a cursor is kept at, so it stays on a trace that is inverted.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curTip(y, ch) {
  const k = curScale(ch);
  return (chanCode(ch > 1 ? ch : 1, codeAtY(y, k.z)) - 128) * k.vpc - k.off;
}

// curVolts is volts v at channel ch's tip as the screen shows them: of the other
// sign when it is inverted, as the measurements'.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curVolts(v, ch) { return chanInv(ch > 1 ? ch : 1) ? 0 - v : v; }

// curYAt is the canvas fraction of channel ch's volts v.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curYAt(v, ch) {
  const k = curScale(ch);
  return yFor(chanCode(ch > 1 ? ch : 1, 128 + (v + k.off) / k.vpc), k.z) / CH;
}

// curAnchored reports whether the cursors map to the signal now (Y-T, a
// frame with a known record span).
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curAnchored() {
  return view.mode === "YT" && !!frame && frame.col_span_s > 0 && view.win.b > view.win.a;
}

// curSync places the cursors on their signal times and levels; the first
// time, it takes them from where they are on the screen.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curSync() {
  if (!curAnchored()) return;
  if (!cur.at) {
    const ch = chanNums().find((n) => view["c" + n]) || 1;
    cur.at = { t1: curTimeAt(cur.t1), t2: curTimeAt(cur.t2), v1: curTip(cur.v1, ch), v2: curTip(cur.v2, ch), ch };
    return;
  }
  cur.t1 = curXAt(cur.at.t1); cur.t2 = curXAt(cur.at.t2);
  cur.v1 = curYAt(cur.at.v1, cur.at.ch); cur.v2 = curYAt(cur.at.v2, cur.at.ch);
}

// curAnchor takes cursor k's (t1, t2, v1, v2) signal value from its screen
// place, after a drag.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217
function curAnchor(k) {
  if (!curAnchored() || !cur.at) return;
  cur.at[k] = k[0] === "t" ? curTimeAt(cur[k]) : curTip(cur[k], cur.at.ch);
}

// curShows reports whether the cursors of kind "t" (time) or "v" (voltage)
// are the ones on: one kind at a time, as on the scope; X-Y has both.
// TRLC-LINKS: REQ-DSO-319
function curShows(kind) { return view.mode === "XY" || (cur.mode || "t") === kind; }

// eng34 is a value to four digits, or three where the fourth is a zero.
// TRLC-LINKS: REQ-DSO-311
function eng34(v, unit) { const t = eng(v, unit, 4); return /0(?= )/.test(t.slice(0, t.indexOf(" ") + 1)) && /\./.test(t) ? eng(v, unit, 3) : t; }

// updateCursors fills MEASURE's Cursors panel: the time cursors' A, B, Δt and
// 1/Δt, or the voltage cursors' A, B and ΔV for each channel at its own scale.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-217, REQ-DSO-319
function updateCursors() {
  if (ws.cur !== "measure") return;
  const body = $("curBody");
  const kind = view.cursors ? cur.mode || "t" : "";
  for (const [id, k] of [["curTime", "t"], ["curVolt", "v"]]) {
    const b = $(id), on = kind === k;
    if (b.classList.contains("on") !== on) { b.classList.toggle("on", on); b.setAttribute("aria-pressed", String(on)); }
  }
  let html;
  if (!view.cursors) html = `<div class="info">Cursors are off. Press C or choose Time or Voltage to show the rulers, then drag A and B.</div>`;
  else if (!frame) html = `<div class="sub">Waiting for a capture.</div>`;
  else {
    curSync();
    // TRLC-LINKS: REQ-DSO-319
    const fact = (k, v, cls) => `<div class="fact"><span>${k}</span><b${cls ? ` class="${cls}"` : ""}>${v}</b></div>`;
    if (kind === "t") {
      // from the trigger (0 at the edge): the anchored values themselves
      const ta = curTimeAt(cur.t1), tb = curTimeAt(cur.t2), d = Math.abs(tb - ta), dt = d < 1e-15 ? 0 : d;
      html = fact("A", eng34(ta, "s")) + fact("B", eng34(tb, "s")) + fact("Δt", eng34(dt, "s"), "acc") + fact("1/Δt", dt > 0 ? eng34(1 / dt, "Hz") : "—", "acc");
    } else {
      // TRLC-LINKS: REQ-DSO-217
      const v = (y, ch) => curVolts(cur.at && ch === cur.at.ch && curAnchored() ? cur.at[y] : curTip(cur[y], ch), ch);
      const nums = chanNums().filter((n) => view["c" + n]);
      // TRLC-LINKS: REQ-DSO-319
      const row = (k, f) => `<tr><th>${k}</th>` + nums.map((n) => `<td class="cc${n}">${eng34(f(n), "V")}</td>`).join("") + "</tr>";
      html = `<table class="grid curv${nums.length > 2 ? " is-n" : ""}"><thead><tr><th></th>${nums.map((n) => `<th class="cc${n}">${chanName(n)}</th>`).join("")}</tr></thead><tbody>` +
        row("A", (n) => v("v1", n)) + row("B", (n) => v("v2", n)) + row("ΔV", (n) => Math.abs(v("v2", n) - v("v1", n))) + "</tbody></table>";
    }
  }
  if (lastCurHTML !== html) { lastCurHTML = html; body.innerHTML = html; }
}

// curSet turns the cursors of a kind on ("t" time, "v" voltage), or all off
// ("").
// TRLC-LINKS: REQ-DSO-319
function curSet(kind) {
  view.cursors = !!kind;
  if (kind) cur.mode = kind;
  if (kind && curAnchored()) { // a cursor a zoom left off the plot comes back onto it
    curSync();
    const axis = kind === "t" ? ["t1", "t2"] : ["v1", "v2"];
    axis.forEach((k, i) => { if (!(cur[k] >= 0 && cur[k] <= 1)) { cur[k] = (i + 1) / 3; curAnchor(k); } });
  }
  $("tCursors").classList.toggle("on", view.cursors);
  updateCursors(); redraw();
  if (ws.cur === "measure" && typeof measCurSub === "function") measCurSub();
}

// TRLC-LINKS: REQ-DSO-023, REQ-DSO-202
function applyFrame(f) {
  if (sr.showing) { // unfrozen behind our back (freeze button): leave stack view cleanly
    sr.savedWin = { a: view.win.a, b: view.win.b, zoomed: userZoomed };
    sr.showing = false;
    sr.compInfo = null;
    $("srShow").classList.remove("on");
    if (typeof srUpdateCompInfo === "function") srUpdateCompInfo();
  }
  const was = frame;
  frame = f; lastSeq = f.seq;
  if (was && !readsAlike(was, f)) updateMeas(); // the numbers change with the scale they are read at, not a paint later
  zm.failMark = null; // the ring marks the failed capture reviewed, not this one
  dispKeep();
 if (typeof updatePrecisionLimits === "function") updatePrecisionLimits(f);
  const sig = acqSig(f);
  if (sig !== lastSig) { userZoomed = false; lastSig = sig; } // band/depth/run change → re-home
  // Keep the display TRIGGER-LOCKED every frame: the raw record is NOT phase-stable
  // (the trigger lands at a different sample each acquisition), so the edge — not a
  // fixed sample — is the anchor. At home, homeWindow re-centres the edge at posFrac
  // WITHOUT clamping the deep window into the record. When the user has ZOOMED, the
  // window is frozen — but the edge still wanders, so without following it the trace
  // slides ("frame-locked, not trigger-locked"). EDGE-FOLLOW shifts the frozen window
  // by the frame-to-frame edge delta so the trigger stays put at any zoom.
  if (!userZoomed) {
    const h = homeWindow(f); view.win.a = h.a; view.win.b = h.b; view.vwin.a = 0; view.vwin.b = 1;
  } else if (f.edge_frac >= 0 && lastEdgeFrac != null && lastEdgeFrac >= 0) {
    const d = f.edge_frac - lastEdgeFrac;
    view.win.a += d; view.win.b += d;
  }
  lastEdgeFrac = f.edge_frac;
  framesUndrawn++;
  renderSoon(); // coalesced paint on the next rAF — never block the poll callback
}

// trigState mirrors the LCD state machine (render.go) so a glance between the
// bench screen and the browser shows the same word.
// TRLC-LINKS: REQ-DSO-204
function trigState() {
  if (!st) return "—";
  if (!st.running) return "STOP";
  if (st.single) return "SNGL";
  if (st.roll) return "ROLL"; // untriggered scrolling view at slow timebases
  if (trigWaits()) return st.wait_s >= 2 ? "WAIT " + st.wait_s + " s" : "WAIT"; // the held frame's T'D is stale; the trigger has waited this long
  if (frame && frame.trigd) return "T'D";
  if (st.norm) return "WAIT";
  return "AUTO";
}

// TRLC-LINKS: REQ-DSO-204
function refreshAria() {
  for (const id of PRESSED) {
    const b = $(id);
    if (!b) continue;
    const v = b.classList.contains("on") ? "true" : "false";
    if (b.getAttribute("aria-pressed") !== v) b.setAttribute("aria-pressed", v);
  }
}

// upd sets o[k] to v only when it differs (loosely: a number and the string
// an input's min reads back are the same value): a DOM write is a mutation
// the browser restyles for, and the status rewrote the same values a poll.
// TRLC-LINKS: REQ-DSO-204
function upd(o, k, v) { if (o[k] != v) o[k] = v; } // eslint-disable-line eqeqeq

// TRLC-LINKS: REQ-DSO-204
function applyStatus() {
  dispKeep();
  const counter = $("counterReadout");
  if (counter) {
    counter.hidden = !st.counter;
    $("top")?.classList.toggle("has-counter", !!st.counter);
    if (st.counter) upd(counter, "textContent", st.counter_text || "Counter --");
  }
  markShow(); // a marker being dragged stays where the hand is
  // The button shows the ACTION you can take: running → press to STOP, stopped →
  // press to RUN (green run / red stop). Redundant glyph + word.
  upd($("run"), "textContent", runStops(st) ? "Stop" : "Run");
  $("run").classList.toggle("is-stop", runStops(st));
  $("run").classList.toggle("is-run", !runStops(st));
  setFromStatus($("mode"), st.norm ? 1 : 0);
  setFromStatus($("slope"), st.trig_rising ? 1 : 0);
  setFromStatus($("source"), st.trig_source || 0);
  upd($("decStream"), "disabled", st.band === "sram");
  upd($("decStream"), "title", st.band === "sram" ? "Use Stream + trigger (Trigger on bytes pane) for continuous FPGA decoding and a retained capture" : "Stitch back-to-back captures into a continuous history");
  $("single").classList.toggle("on", !!st.single);
  setFromStatus($("rollStream"), st.roll_stream ? 1 : 0);
  if (tposDrag === null && !held($("tpos")) && Number.isFinite(st.trig_pos_frac) && st.trig_pos_frac >= 0 && st.trig_pos_frac <= 1) {
    $("tpos").value = st.trig_pos_frac;
    $("tposv").textContent = Math.round(st.trig_pos_frac * 100) + " %";
  }
  upd($("wedged").style, "display", st.wedged ? "inline" : "none");
  // Loading indicator (after a short grace so fast frames never flash it).
  const loading = !!st.busy && st.busy_ms >= 150;
  upd($("loading"), "hidden", !loading);
  if (loading) $("loading").textContent = "LOADING" + (st.busy_pct >= 0 ? " " + Math.round(st.busy_pct) + "%" : "…");
  setFromStatus($("ttype"), st.serial_mode ? TRIG_SERIAL : st.trig_type || 0);
  updateTriggerQualifiers(st.trig_qual);
  updateQualRow();
  acqPeak(st.peak_why || "");
  setFromStatus($("acq"), st.acq_mode === 3 && st.peak_why ? 0 : st.acq_mode || 0);
  updateAcqN();
  if (!held($("memdepth")) && st.mem_depth !== undefined) memDepthShow($("memdepth"), st.mem_depth);
  upd($("memdepth"), "disabled", st.band === "sram");
  upd($("memdepth"), "title", st.band === "sram" ? "Full SRAM retained; RUN transfers a preview, STOP recalls the complete record" : "Memory depth");
  if (!held($("holdoff"))) $("holdoff").value = st.holdoff_s || 0;
  upd($("holdHint"), "textContent", st.holdoff_s > 0 ? "s" : "s · Off");
  // the ladders the status carries, else the scope's caps'
  const tdivs = st.tdivs || (caps.timebase && caps.timebase.tdivs);
  const vdivs = st.vdivs || (caps.vertical && caps.vertical.vdivs);
  const chans = chanNums();
  if ($("tdiv").options.length === 0 && tdivs)
    for (const t of tdivs) { const o = document.createElement("option"); o.value = t; o.textContent = fmtTdiv(t); $("tdiv").appendChild(o); }
  if (vdivs)
    for (const ch of chans) if ($("vdiv" + ch).options.length === 0) for (const v of vdivs) { const o = document.createElement("option"); o.value = v; $("vdiv" + ch).appendChild(o); }
  // The options carry the range at the BNC (what the scope takes) and read
  // at the probe tip, as the LCD and SCPI do: 10x at the 0.2 V range is 2 V.
  for (const ch of chans) {
    const el = $("vdiv" + ch), p = probeOf(ch);
    if (el._probe !== p) { el._probe = p; for (const o of el.options) o.textContent = fmtVdiv(+(o.value * p).toPrecision(3)); }
  }
  // the control is the setting: stopped, or on a slow sweep, the picture shown
  // still has the time/div it was taken at (tdiv_s, the plot's)
  for (const [id, val] of [["tdiv", st.tdiv_set_s || st.tdiv_s]].concat(chans.map((ch) => ["vdiv" + ch, st["vdiv" + ch]]))) {
    const el = $(id);
    if (val && !held(el))
      for (const o of el.options) if (Math.abs(+o.value - val) <= val * 1e-6) { o.selected = true; break; }
  }
  chanOnFollow(chans);
  readersFollow();
  for (const ch of chans) setFromStatus($("probe" + ch), st["probe" + ch] || 1);
  for (const ch of chans) setFromStatus($("cpl" + ch), st["cpl" + ch] || 0);
  // with the numbers they change: the sheets' values come a request later
  for (const ch of chans) for (const k of ["bwl", "inv"]) if (st[k + ch] !== undefined) setFromStatus($(k + ch), +st[k + ch]);
  // The strip's trigger caption names the type (and the bytes of an armed serial trigger).
  {
    const type = (st.trig && st.trig.type) || ["edge", "pulse", "slope", "video"][st.trig_type || 0] || "edge";
    const serial = !!st.serial_mode && typeof stArmed === "function";
    const pat = serial ? ($("stBytes").value.trim() || "any") : "";
    const cap = (serial ? "Serial " + pat : trigTypeLabel(type));
    if ($("trigCap").textContent !== cap) $("trigCap").textContent = cap;
  }
  // Sliders read/emit tip-referred volts. Their span and step follow each
  // channel's V/div: a fixed ±3.8 V in 50 mV steps was 25 div a step at
  // 2 mV/div and ±0.4 div end to end at 10 V/div.
  for (const ch of chans) {
    const vd = st["vdiv" + ch] || 1, p = probeOf(ch);
    const span = Math.min(vd <= 0.2 ? 1.6 : 40, 10 * vd) * p; // tier range, at most ±10 div
    const o = $("off" + ch); upd(o, "min", -span); upd(o, "max", span); upd(o, "step", vd * p / 25);
  }
  {
    const src = trigChan(), vd = st["vdiv" + src] || 1, p = trigProbe();
    // the volts at the screen's centre, as shown
    const mid = -(Number.isFinite(st["off" + src + "_v"]) ? st["off" + src + "_v"] : 0) * (st["inv" + src] ? -1 : 1);
    // ±5 div of screen, its ends on whole steps of one code from 0 V: a range snaps to min + n·step, and an
    // offset-shifted min (-4.56 mV after Default setup) would leave 0 V off the grid (back at the centre the
    // level would read 4.39 mV)
    const step = vd * p / 25;
    upd($("lvl"), "step", step);
    upd($("lvl"), "min", Math.floor((mid - 5 * vd * p) / step) * step); upd($("lvl"), "max", Math.ceil((mid + 5 * vd * p) / step) * step);
    // in its range: set before, it stood at the end of the old one
    if (!lvlDragging && levelKnown()) { $("lvl").value = st.trig_volts; $("lvlv").textContent = eng(st.trig_volts, "V"); }
  }
  if (!offDragging) {
    for (const ch of chans) {
      const v = st["off" + ch + "_v"];
      upd($("off" + ch + "v"), "textContent", Number.isFinite(v) ? eng(v, "V") : "—");
    }
    for (const ch of chans) if (Number.isFinite(st["off" + ch + "_v"])) $("off" + ch).value = st["off" + ch + "_v"];
  }
  updateStatusLine();
  if (typeof shellStatus === "function") shellStatus();
  if (typeof srStatusFollow === "function") srStatusFollow();
  refreshAria();
  syncMirrors();
}

// The on-screen time/div — and its scale — FOLLOW the view zoom. The grid is
// always DIVX divisions, so when view.win is narrower/wider than the home 10-div
// screen (win_frac of the served record), the effective time/div scales by
// win_span/win_frac. Rebuilt on every redraw so it tracks zoom/pan live, not just
// on the 1s status poll. (Cursor Δt already scales by win_span.)
// TRLC-LINKS: REQ-DSO-204
function updateStatusLine() {
  if (!st) return;
  // the line's text once a status read or a change of the view, not a frame
  // (but one of another time/div, span or state: a Stop's record)
  const vk = (view.win.b - view.win.a) * 1e3 + (view.vwin.b - view.vwin.a) + (view.mode === "YT" ? 0 : 7);
  const fk = frame ? (frame.tdiv_s || frame.displayed_sdiv_s) + "|" + (frame.col_span_s > 0 ? homeSpan(frame).toPrecision(5) : 0) + "|" + !!frame.degraded : "";
  if (lastLineSt === st && lastLineFrame === fk && Math.abs(vk - lastLineView) < 1e-4 && lastLineHTML) { if (typeof shellFrame === "function") shellFrame(); return; }
  lastLineSt = st; lastLineView = vk; lastLineFrame = fk;
  // Time/div is ALWAYS the HARDWARE timebase — zoom NEVER changes it. Zoom instead
  // spreads/compresses the on-screen grid dividers (drawGrid), and a "zoom ×N" tag
  // reports the factor.
  let b = frame ? (frame.tdiv_s || frame.displayed_sdiv_s) : (st.tdiv_s || st.displayed_sdiv_s);
  let zoomTxt = "";
  if (frame && view.mode === "YT" && frame.col_span_s > 0) {
    const winSpan = view.win.b - view.win.a;
    const hs = homeSpan(frame), zoom = (hs > 0 && winSpan > 0) ? hs / winSpan : 1;
    if (Math.abs(zoom - 1) > 0.02)
      zoomTxt = zoom >= 1 ? " · zoom ×" + (zoom < 10 ? zoom.toFixed(1) : String(Math.round(zoom)))
                          : " · zoom ÷" + (1 / zoom).toFixed(1);
  }
  const vspanZ = view.vwin.b - view.vwin.a;
  if (vspanZ < 0.999) {
    const vz = 1 / vspanZ;
    zoomTxt += " · vzoom ×" + (vz < 10 ? vz.toFixed(1) : String(Math.round(vz)));
  }
  // Capture-integrity badge: a degraded frame is a TRIGGERED capture that kept
  // its dead tail through the retries (untriggered half-records are published
  // honestly as free-run views and are not degraded); a long run of them means
  // captures are persistently incomplete.
  const degradedTxt = st.stuck_suspect
    ? ' · <b style="color:var(--stale,#e66)">⚠ ACQ DEGRADED — CAPTURES INCOMPLETE</b>'
    : ((frame && frame.degraded) || st.degraded ? ' · <b style="color:var(--stale,#e66)">⚠ DEGRADED</b>' : "");
  // Converters left not converting after the scope's recoveries: the LCD's
  // notice, here too (every capture carries a fake pattern until a restart).
  const adcTxt = st.adc_fault ? ' · <b style="color:var(--stale,#e66)">⚠ ' + escHTML(st.adc_fault) + "</b>" : "";
  // Another page (a phone, another browser) holds the audio stream: the
  // captures wait here too, and AUTO on this page takes the scope back. On
  // this page's own SOUND tab the holder is this page.
  const heldTxt = st.sound_held && !(typeof ws !== "undefined" && ws.cur === "sound") ? ' · <b style="color:var(--stale,#e66)">⚠ ' + escHTML(st.sound_held) + "</b>" : "";
  const html =
    "<b>" + fmtTdiv(b) + "/div</b>" + zoomTxt + " · " + escHTML(st.band) + " · " + st.fps.toFixed(0) + " fps · seq <b>" + st.seq + "</b>" +
    " · cols " + reqCols + (st.mmap_drain ? "" : " (ioctl)") + (st.dead_runs ? " · DEAD " + st.dead_runs : "") +
    degradedTxt + adcTxt + heldTxt +
    " · cal:" + escHTML(st.cal_source || "?") + " · " + escHTML(st.version);
  if (html !== lastLineHTML) { lastLineHTML = html; $("line").innerHTML = html; }
  const aria = "oscilloscope — trigger " + trigState() + ", " + fmtTdiv(b) + "/div";
  if (aria !== lastAria) { lastAria = aria; $("scope").setAttribute("aria-label", aria); }
  if (typeof shellFrame === "function") shellFrame();
}

// trigNoisy reports that the scope drops its edge triggers as noise: the level
// only touches the signal.
// TRLC-LINKS: REQ-DSO-204
function trigNoisy() { return !!st && !st.trig_type && !st.serial_mode && st.noise_triggers > 0.25; }

// updateQualRow shows the qualifier block of the chosen trigger type (Edge has none).
// TRLC-LINKS: REQ-DSO-204
function updateQualRow() {
  const t = +$("ttype").value;
  $("qualrow").style.display = t >= 1 && t <= 3 ? "block" : "none";
  $("qp-pulse").style.display = t === 1 ? "block" : "none";
  $("qp-slope").style.display = t === 2 ? "block" : "none";
  $("qp-video").style.display = t === 3 ? "block" : "none";
  // The FPGA decides these triggers: say so, or why it cannot yet.
  const b = (st && st.trigger_backend) || "";
  $("qualStat").textContent = b.startsWith("none: ") ? "No hardware trigger yet: " + b.slice(6) : b.startsWith("hardware-") ? "Decided in the FPGA" : "";
  // edge triggers the FPGA fired with no edge at the level, dropped: say so
  const noise = t === 0 && trigNoisy();
  $("trigNoise").hidden = !noise;
  if (noise) $("trigNoise").textContent = `${Math.round(100 * st.noise_triggers)}% of triggers dropped as noise: raise the gain or move the level`;
}

// acqCounted reports whether this scope has a settable count for the
// averages ("avgcount") or the ERes length ("eres"): one whose caps list its
// controls without it, and whose status gives none, averages as it does.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-313
function acqCounted(control) {
  if (st && (control === "eres" ? st.eres_len : st.avg_count) !== undefined) return true;
  return !Array.isArray(caps.controls) || !!capsControl(control);
}

// TRLC-LINKS: REQ-DSO-204
function updateAcqN() {
  const rate=$("precisionRate");
  const base = caps.timebase && caps.timebase.full_rate_s > 0 ? Math.round(1 / caps.timebase.full_rate_s) : 500e6;
  if (rate._base !== base) { rate._base = base; rate.replaceChildren(); }
  if (!rate.options.length) for(let log=4;log<=20;log++) {
    const hz=base/2**log,o=document.createElement("option");o.value=hz;o.textContent=hz.toLocaleString(undefined,{maximumFractionDigits:6})+" S/s";rate.appendChild(o);
  }
  $("precisionRateLabel").hidden = +$("acq").value !== 4;
  // the scope takes the next slower rate it has
  const asked = (st && st.precision_rate_hz) || 31250000, has = [...rate.options].find((o) => +o.value <= asked * (1 + 1e-9));
  if (!held(rate) && has) rate.value = has.value;

  const m = +$("acq").value, row = $("acqnRow");
  const counted = acqCounted(m === 2 ? "eres" : "avgcount");
  if (!counted) row.hidden = true;
  else if (m === 1 || m === 4) { fillAcqN([1, 4, 16, 32, 64, 128, 256], st ? st.avg_count : 16); row.hidden = false; $("acqnLbl").textContent = "Averages"; }
  else if (m === 2) { fillAcqN([3, 7, 15, 31, 63], st ? st.eres_len : 15); row.hidden = false; $("acqnLbl").textContent = "ERes length"; }
  else row.hidden = true;
  const names = ["normal", "average", "ERes", "peak detect", "precision"];
  // the header: the model's memory class (DL+), the rate each channel samples
  // at, or the reduction a mode does
  const dl = typeof capsNote === "function" && capsNote(), perCh = frame && frame.sample_s > 0 ? engTrim(1 / (frame.capture_sample_s || frame.sample_s), "S/s") + "/ch" : "";
  const red = m === 1 || m === 4 ? names[m] + (counted ? " ×" + $("acqn").value : "") : m === 2 ? "ERes " + (counted ? $("acqn").value : "") : m === 3 ? "peak detect" : "";
  const sub = red ? red.charAt(0).toUpperCase() + red.slice(1).trim() : dl ? "DL+" : perCh;
  const rowOff = !dl; // the DL+ names its rate here
  if ($("rateRow").hidden !== rowOff) $("rateRow").hidden = rowOff;
  let an = m === 1 ? "Use a repeatable, stable trigger for averaging: the captures' mean, then a running mean. Return to Normal to inspect individual captures." : "";
  const left = (m === 1 || m === 2) && frame && /average|ERES/.test(frame.filter || "") ? frame.bandwidth_hz : 0;
  if (left > 0) an += (an ? " " : "") + "At this time/div it keeps the signal up to " + engTrim(+left.toPrecision(2), "Hz") + ".";
  if (!an && st && st.acq_mode === 3 && st.peak_why) an = "Normal records: peak detect is " + st.peak_why;
  if (!an && st && st.acq_mode === 3 && st.peak_note) an = "In peak detect " + st.peak_note + ".";
  if ($("avgNote").textContent !== an) { $("avgNote").textContent = an; $("avgNote").hidden = !an; }
  if ($("acqSub").textContent !== sub) $("acqSub").textContent = sub;
}

// TRLC-LINKS: REQ-DSO-204
function fillAcqN(opts, sel) {
  const n = $("acqn");
  if (n.dataset.opts !== opts.join()) { n.innerHTML = ""; for (const v of opts) { const o = document.createElement("option"); o.value = v; o.textContent = v; n.appendChild(o); } n.dataset.opts = opts.join(); }
  if (!held(n) && sel) n.value = sel;
}

// ---- view ----
// setMode switches what the scope canvas draws: Y-T, X-Y, FFT, or SPECTRUM's
// spectrogram ("SPG") and Bode ("BODE") views. The workspaces own which view
// is shown (app_ws.js setWsView); this only applies it.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-219
function setMode(m) {
  view.mode = m;
  // Mode-dependent panels must be synced HERE, not only inside their drawer.
  updateFFTLists();
  // The navigator lives in Y-T (record overview) and FFT (spectrum
  // overview); toggling it changes the scope height, so re-measure
  // (resize() ends with redraw()).
  nav.style.display = (m === "YT" || m === "FFT") ? "" : "none";
  clearPersist(); resize();
  specPoll();
}

// TRLC-LINKS: REQ-DSO-071
function recompute() { computeDecode(); redraw(); }

// TRLC-LINKS: REQ-DSO-203
function updateMathHint() {
  const h = $("mathHint");
  const mp = mathParse(mathFn);
  if (mp && mp.op === "res")
    h.textContent = "pick the carrier peak(s) of " + chanName(mp.a) + " in SPECTRUM's peak table; the residual (minor waves) shows in purple";
  else h.textContent = "";
}

// ==== wiring ====

// ---- frame + status polling / transport / send ----


// showSuperseded stops this view and puts up a full-screen "refresh to reclaim"
// overlay. The device serves ONE live client at a time (to keep the engine's
// drain fast); a newer browser's /api/claim supersedes this one. Multiple tabs
// can stay open — refreshing any one reclaims control and supersedes the rest.
// TRLC-LINKS: REQ-DSO-023
function showSuperseded() {
  if (superseded) return;
  superseded = true;
  let o = document.getElementById("supersededOverlay");
  if (!o) {
    o = document.createElement("div");
    o.id = "supersededOverlay";
    o.style.cssText = "position:fixed;inset:0;z-index:99999;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:1.2em;background:rgba(0,0,0,.86);color:#eee;font:16px system-ui,-apple-system,sans-serif;text-align:center;padding:2em;backdrop-filter:blur(2px)";
    o.innerHTML = '<div style="font-size:1.5em;font-weight:600">Disconnected</div>' +
      '<div style="max-width:22em;line-height:1.5;opacity:.85">Another browser took control of the scope. Only one live view runs at a time so the acquisition stays fast.</div>';
    const b = document.createElement("button");
    b.textContent = "Refresh to reclaim";
    b.style.cssText = "font:inherit;padding:.6em 1.3em;cursor:pointer;border-radius:7px;border:1px solid #6a9;background:#183028;color:#cfe;font-weight:600";
    // TRLC-LINKS: REQ-DSO-023
    b.onclick = () => location.reload();
    o.appendChild(b);
    document.body.appendChild(o);
  }
  o.style.display = "flex";
  // nothing behind it takes a key or a pointer, and what the page still asked for ends
  for (const c of document.body.children) if (c !== o) c.inert = true;
  o.querySelector("button").focus();
  pageStreamHeld = false;
  if (webdec.worker) { webdec.worker.terminate(); webdec.worker = null; }
  // and what it plays: SOUND's Listen, a bus's notes and its audio
  sndClientStop(snd);
  if (vis.sy) synthStop(vis.sy);
  visAudioPlay(false);
}

let pollIdleT = 0; // the frame poll's idle tick (frozen, or a hidden tab)
// pollWake ends the idle tick: Unfreeze and a tab shown again ask for the
// newest frame now.
// TRLC-LINKS: REQ-DSO-023
function pollWake() { if (pollIdleT && !frozen && !document.hidden) { clearTimeout(pollIdleT); pollFrameBin(); } }
document.addEventListener("visibilitychange", pollWake);

let viewLeased = false; // the last poll asked for a view window

// viewZoomed: the page shows a stretch of a running live envelope.
// TRLC-LINKS: REQ-DSO-202
function viewZoomed() {
  const f = frame;
  return userZoomed && view.mode === "YT" && !!f && !!f.peak_detect && f.win_frac > 0 && frameLen(f) > 1 && !!st && st.running;
}

// viewParam is the poll's view-window lease: zoomed into a running live
// envelope (whose buckets spread over the whole screen) in Y-T, the scope
// reads the shown stretch again at full detail (view=a,b,cols: screen widths
// from the trigger, a little wider than shown, and the canvas columns);
// view=off once it is not (X-Y draws no zoomed stretch), so the reads, which
// cost frames, stop at once.
// TRLC-LINKS: REQ-DSO-202
function viewParam() {
  const f = frame, w = view.win, n = frameLen(f);
  if (viewZoomed()) {
    // value indices: the page draws value i at i/(n-1); edge_frac and
    // win_frac are fractions of n
    const anchor = f.edge_frac >= 0 ? f.edge_frac * n : n / 2, screen = f.win_frac * n;
    const m = (w.b - w.a) * 0.02;
    const a = ((w.a - m) * (n - 1) - anchor) / screen, b = ((w.b + m) * (n - 1) - anchor) / screen;
    viewLeased = true;
    return "&view=" + a.toFixed(6) + "," + b.toFixed(6) + "," + Math.round(CW);
  }
  if (!viewLeased) return "";
  viewLeased = false;
  return "&view=off";
}

// measParam asks the scope for the mean and RMS of a live picture's samples
// while the page shows one: the reads take the scope's capture time.
// TRLC-LINKS: REQ-DSO-217
function measParam() {
  return ws.cur === "measure" || [$("quickBody"), $("measBody")].some((el) => el && el.getClientRects().length) ? "&meas=1" : "";
}

let figLeased = false; // the last poll asked for samples
// figureParam asks for sampled records while the page shows a math trace or an
// X-Y figure, which a live picture's extremes do not give (app_draw.js), and
// gives them back at once after.
// TRLC-LINKS: REQ-DSO-203, REQ-DSO-071
function figureParam() {
  const on = figureShown();
  if (!on && figLeased && !fftLeased) ask("/api/frame.bin?lease=spectrum&end=1").catch(() => {});
  figLeased = on;
  return on ? "&lease=spectrum" : "";
}

// readFrames hands each frame of a reply to got: the one of a plain reply, or
// each of a stream's (stream=ms), which come after their length (u32, then four
// zeros). It leaves a stream the page can no longer use: frozen, hidden, or
// zoomed in, whose stretch is leased by a request of its own (viewParam).
// TRLC-LINKS: REQ-DSO-023
async function readFrames(r, got) {
  if (!r.body || !(r.headers.get("Content-Type") || "").includes("x-dso-frames")) { got(await r.arrayBuffer()); return; }
  const rd = r.body.getReader();
  let held = new Uint8Array(0);
  for (;;) {
    const { done, value } = await rd.read();
    if (done) break;
    if (held.length) { const all = new Uint8Array(held.length + value.length); all.set(held); all.set(value, held.length); held = all; } else held = value;
    for (;;) {
      if (held.length < 8) break;
      const n = new DataView(held.buffer, held.byteOffset, 4).getUint32(0, true);
      if (held.length < 8 + n) break;
      got(held.slice(8, 8 + n).buffer);
      held = held.subarray(8 + n);
      if (frozen || document.hidden || viewZoomed()) { rd.cancel().catch(() => {}); return; }
    }
  }
  if (held.length) throw new Error("a frame cut short");
}

// keepMeas gives frame f the measurements of was, the reply's frame before it,
// where the scope left them out as the same (one meas_seq, one edge_read).
// TRLC-LINKS: REQ-DSO-023
function keepMeas(f, was) {
  if (!was || f.unchanged || !f.meas_seq || f.meas_seq !== was.meas_seq || f.edge_read !== was.edge_read) return f;
  for (const t of f.traces) if (!t.meas && was["m" + (t.ch + 1)]) f["m" + (t.ch + 1)] = was["m" + (t.ch + 1)];
  return f;
}

// TRLC-LINKS: REQ-DSO-023
async function pollFrameBin() {
  if (superseded) return; // another browser took control; wait for a manual refresh
  pollIdleT = 0;
  if (frozen || document.hidden) { pollIdleT = setTimeout(pollFrameBin, 90); return; } // idle tick; hidden tabs stop hitting the device
  const asked = performance.now();
  try {
    const zoom = viewParam();
    // a zoom's stretch is leased by each request: one frame a reply; else the
    // reply brings the frames of a second (readFrames)
    const r = await fetch("/api/frame.bin?since=" + lastSeq + "&cols=" + reqCols + "&full=1&waitms=1000&epoch=" + myEpoch + measParam() + figureParam() + (zoom || "&stream=1000"), within(FRAME_WAIT_MS));
    if (r.status === 409) { showSuperseded(); return; } // a newer browser claimed the device — stop loading it
    if (!r.ok) throw new Error("http " + r.status);
    let f = null;
    // TRLC-LINKS: REQ-DSO-023
    await readFrames(r, (buf) => {
      const got = decodeFrameReply(buf);
      if (got === null) throw new Error("bad frame"); // never render a reply that failed validation
      f = keepMeas(got, f);
      binFailures = 0;
      // Re-check frozen AFTER the await: the request parks server-side for up
      // to 1 s, and a freeze/capture-review click mid-flight must not have its
      // snapshot clobbered by the late reply. lastSeq stays put, so unfreezing
      // immediately long-polls the newest frame.
      if (!f.unchanged && !frozen) applyFrame(f);
      specPoll(); // a reply brings the frames of a second
    });
    if (!f) throw new Error("no frame");
    // In FFT and spectrogram mode, keep a fresh spectrum frame for the source
    // (the display frame is the live envelope's extremes). Throttled;
    // fire-and-forget so it never paces the display loop.
    specPoll();
    // Ask again at once: the request parks at the scope until the next frame,
    // which is the pacing, and a frame published while none is parked waits
    // for the next one. Two frames with no paint between them are faster than
    // the display: the next is asked for at the paint. A reply that neither
    // waited nor brought a frame must not spin.
    if (framesUndrawn > 1) pollOnPaint = true;
    else if (f.unchanged && performance.now() - asked < 100) setTimeout(pollFrameBin, 10);
    else pollFrameBin();
  } catch (e) {
    // Bad reply or network error (OTA app restart) — retry the SAME transport
    // with jittered backoff; the endpoint comes back at full speed.
    binFailures++;
    setTimeout(pollFrameBin, Math.min(2000, 250 * binFailures) + 250 * Math.random());
  }
}

// specPoll asks for the spectrum frame while a spectrum is shown, and gives its
// lease back once none is: its decimated frames are filtered, and MEASURE's
// statistics would take them for 3 s (the scope's SPECTRUM does too).
// TRLC-LINKS: REQ-DSO-070
function specPoll() {
  const specView = (view.mode === "FFT" || view.mode === "SPG") && !frozen && !(typeof sr !== "undefined" && sr.showing);
  if (specView) { if (performance.now() - fftRawT > 150) fetchFftRaw(); } else if (fftLeased) {
    fftLeased = false;
    ask("/api/frame.bin?lease=spectrum&end=1").catch(() => {});
  }
}

// fetchFftRaw pulls one spectrum frame (lease=spectrum, as the LCD's SPECTRUM
// asks: the full-rate record on short screens, else the filtered decimated one,
// which carries its bandwidth) to source the FFT and the spectrogram.
// Fire-and-forget + throttled by the caller; sets fftRaw + fftRawT, then a
// redraw picks it up. While the scope runs it asks for a record newer than the
// one held, so none is transformed twice.
// TRLC-LINKS: REQ-DSO-023
async function fetchFftRaw() {
  if (fftRawBusy) return;
  fftRawBusy = true; fftRawT = performance.now();
  try {
    fftLeased = true;
    const since = fftRaw && st && st.running ? "&since=" + fftRaw.seq : "";
    const r = await fetch("/api/frame.bin?raw=1&lease=spectrum&waitms=300" + since, within(FRAME_WAIT_MS));
    if (r.ok) { const f = decodeFrameReply(await r.arrayBuffer()); if (f && !f.unchanged && frameLen(f) && f.sample_s > 0) { fftRaw = f; if (view.mode === "FFT") scheduleRender(); } }
  } catch (e) { /* transient — the next tick retries */ } finally { fftRawBusy = false; }
}

// The page's waits for a status and a frame (within): a scope whose power or
// network went answers nothing at all, and a request without an end would hold
// the polls, and the page's claim that the scope runs, for good.
const STATUS_WAIT_MS = ASK_READ_MS;
const FRAME_WAIT_MS = 12000;

// readStatus reads the scope's status; an error reply is no status, whatever
// its body holds.
// TRLC-LINKS: REQ-DSO-303
async function readStatus() {
  const r = await fetch("/api/status", within(STATUS_WAIT_MS));
  if (!r.ok) throw new Error("http " + r.status);
  return r.json();
}

let pollTimer = 0, pollBusy = false, pollKick = false;
let statusAsked = 0; // when the status shown was asked for (Date.now)
let statusPassed = 0; // since when statuses were passed over (pollStatus), 0: none
let stServed = null; // that status as it came: st takes a control's new value at once
// TRLC-LINKS: REQ-DSO-023
async function pollStatus() {
  if (superseded) return; // taken over by another browser; stop loading the device
  clearTimeout(pollTimer);
  pollBusy = true; pollKick = false;
  const seq = setWrites.seq, asked = Date.now();
  try {
    const got = await readStatus();
    // It may have left the scope before a setting sent meanwhile and would put
    // the old value back until the next read: read again (5 s after the first
    // one passed over one is taken, whatever is being dragged).
    const stale = seq !== setWrites.seq && !!st;
    if (stale && !statusPassed) statusPassed = performance.now();
    if (stale && performance.now() - statusPassed < 5000) { pollBusy = false; pollTimer = setTimeout(pollStatus, 100); return; }
    statusAsked = asked; statusPassed = 0;
    stServed = { ...got };
    if (!setWrites.size) { scaleSent = -1; asSent = false; }
    st = got;
    if (frame && !frozen && !readAsNow(frame)) lastSeq = 0; // the picture again, its numbers worked out anew
    updateMeas(); runFollow(); capsFollow(); skinFollow(); applyStatus(); sheetsFollow(); if (typeof decFollowScope === "function") decFollowScope(); if (typeof cmpRepeat === "function") cmpRepeat(); if (typeof refsFollow === "function") refsFollow(); if (typeof srScopeLine === "function") srScopeLine(); if (typeof trigFollow === "function") trigFollow();
  }
  catch (e) { $("line").textContent = "no connection"; lastLineHTML = ""; } // reset the diff guard or a static status keeps "no connection" stuck
  pollBusy = false;
  // While a SINGLE is armed or the device is loading, poll fast so the self-stop
  // and the loading indicator reach the UI promptly. Steady state stays 1 s.
  pollTimer = setTimeout(pollStatus, pollKick ? 150 : st && (st.single || st.busy) ? 250 : 1000);
}

// runSeen is the run of the scope's app the page talked to last (status
// run_id): it starts again after a fault, an update or a power cycle.
let runSeen;
// TRLC-LINKS: REQ-DSO-303
function runFollow() {
  const was = runSeen;
  if (!st.run_id || st.run_id === was) return;
  runSeen = st.run_id;
  if (was) scopeRestarted();
}
// scopeRestarted: the scope's app is another one than the page knew. Its
// counts begin again, so a count held here that happens to be equal says
// nothing; the mask, the zones, a stream and a decoded capture the page
// started there are gone. What the page measured itself stays.
// TRLC-LINKS: REQ-DSO-303
function scopeRestarted() {
  const gone = [];
  lastSeq = 0; sheetsSeqSeen = -1; measSeq = -1; capsGenSeen = undefined;
  dcfg.lastStreamSeq = 0;
  pageStreamHeld = false; busResume = "";
  refsTag = null; // the slots are read again, and taken whatever their number
  for (const slot of Object.keys(refs)) if (refs[slot]) refs[slot].gen = 0;
  if (zm.mask) { zmLetGo(); gone.push("its mask"); }
  if (zm.zones.length) { zm.zones = []; zm.zonesHeld = []; zm.zonesPush = (zm.zonesPush || 0) + 1; zm.zonesAt = 0; zmZoneList(); gone.push("its zones"); }
  if (ds.id) { dsGone("The scope restarted: the session and its record are gone."); gone.push("the decoded capture"); }
  sndClientReset(snd);
  const why = "The scope restarted: its settings were read again" + (gone.length ? "; gone with it: " + gone.join(", ") + "." : ".");
  if (shell.stale) shellReconnected(why); else toast(why, "warn");
}

// sheetSet sets one of the scope's sheet rows, as the phone does, and polls
// the status soon after.
// TRLC-LINKS: REQ-DSO-211
async function sheetSet(row, value) { await autosetAsked; return postOrdered("/api/sheets/set", "row " + row, { row, value }); }

// pageStream asks the scope for its stream for this page, which then reads
// it (on), or ends it: the scope ends a stream its page stopped reading.
// TRLC-LINKS: REQ-DSO-228, REQ-DSO-278
async function pageStream(on) {
  try {
    const r = await (await fetch("/api/stream/page", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ on }) })).json();
    pageStreamHeld = on && !!(r && r.ok);
    kickStatus(); // a refusal's reason is shown beside the control (app_shell.js)
    return r;
  } catch (e) { return null; }
}

// pageStreamHeld: this page asked for the scope's stream. Hidden, the page
// reads no lines, so it tells the scope it is still there now and then (a
// closed tab or a sleeping phone says nothing, and the scope ends the stream).
let pageStreamHeld = false;
let pageStreamPing = 0;
setInterval(() => {
  if (!pageStreamHeld || !document.hidden || Date.now() - pageStreamPing < 20000) return;
  pageStreamPing = Date.now();
  ask("/api/stream/lines?from=0&max=1").catch(() => {});
}, 5000);

// pageStreamRelease gives back a stream this page holds while it shows
// another workspace (the scope captures again for it); one the scope took
// over stays.
// TRLC-LINKS: REQ-DSO-228, REQ-DSO-278
async function pageStreamRelease() {
  if (!pageStreamHeld) return false;
  pageStreamHeld = false;
  try {
    await askPost("/api/stream/page", { on: false, leave: true });
  } catch (e) { /* the scope's own abandon check ends it */ }
  kickStatus();
  return true;
}

// pageStreamLeave tells the scope the page is going (closed, reloaded;
// whichever of the two events comes, once): a stream it still holds ends and
// the scope goes back to its view; one taken over on the scope stays.
// TRLC-LINKS: REQ-DSO-228, REQ-DSO-278
function pageStreamLeave() {
  if (!pageStreamHeld) return;
  pageStreamHeld = false;
  const body = JSON.stringify({ on: false, leave: true });
  try {
    // a beacon outlives the page; a keep-alive fetch where there is none
    if (!(navigator.sendBeacon && navigator.sendBeacon("/api/stream/page?epoch=" + myEpoch, new Blob([body], { type: "application/json" }))))
      fetch("/api/stream/page", { method: "POST", keepalive: true, headers: { "Content-Type": "application/json" }, body });
  } catch (e) { /* the page is going */ }
}
addEventListener("pagehide", pageStreamLeave);
addEventListener("beforeunload", pageStreamLeave);

// sheetsFollow keeps the page's controls that are the scope's own sheet rows
// showing the scope's values, whoever set them (the scope's keys, the phone,
// SCPI): when the scope's sheet changes (its SheetsSeq) the rows are fetched
// once, so Stack master never writes a stale N over the depth set on the scope.
let sheetsSeqSeen = -1, sheetsBusy = false;
let sheetsRows = null; // the rows as last read, by id
const SHEET_FOLLOW = [["masterN", "cmp.master_depth"], ["streamStops", "bus.stream_trigger"]];
// TRLC-LINKS: REQ-DSO-211
async function sheetsFollow() {
  const seq = st && st.panel ? st.panel.SheetsSeq : undefined;
  if (seq === undefined || seq === sheetsSeqSeen || sheetsBusy) return;
  sheetsBusy = true;
  try {
    const m = await (await fetch("/api/sheets", within(STATUS_WAIT_MS))).json();
    const rows = {};
    for (const t of m.Tabs || []) for (const r of t.Rows || []) rows[r.ID] = r;
    sheetsShow(sheetsRows = rows);
    // a control the user has hold of kept its own value: asked for again, or a
    // change made on the scope just after one made here never showed
    const ids = SHEET_FOLLOW.concat(SKINROWS).map(([id]) => id).concat("pkCh", "fftN", "fftWin");
    if (!ids.some((id) => $(id) && held($(id)))) sheetsSeqSeen = seq;
  } catch (e) { /* the next status poll tries again */ } finally { sheetsBusy = false; }
}
// sheetsShow shows the sheet rows, by id, on their controls.
// TRLC-LINKS: REQ-DSO-211
function sheetsShow(rows) {
  for (const [id, row] of SHEET_FOLLOW) if (rows[row] && rows[row].Value !== undefined) setFromStatus($(id), rows[row].Value);
  for (const [id, row] of SKINROWS) skinRow($(id), rows[row]);
  const fftSrc = rows["view.fft_source"];
  if (fftSrc && fftSrc.Value !== undefined && typeof pkFollow === "function") pkFollow(+fftSrc.Value + 1); // SPECTRUM's channel
  const peaks = rows["view.peaks"];
  if (peaks && peaks.Value !== undefined && typeof pkCountFollow === "function") pkCountFollow(+peaks.Value); // SPECTRUM's peak count
  const win = rows["view.fft_window"];
  if (win && win.Value !== undefined && typeof fftWinFollow === "function") fftWinFollow(+win.Value); // the spectra's window
  const clock = rows["bus.spi_clock"];
  if (clock && typeof stShowClock === "function") stShowClock(+clock.Value || 0, clock.Text); // MHz in the field, Auto's rate as its placeholder
}

// kickStatus re-polls soon after a control change, so the loading indicator
// for the frame it causes shows without waiting out the 1 s poll.
// TRLC-LINKS: REQ-DSO-023
function kickStatus() {
  if (pollBusy) { pollKick = true; return; }
  clearTimeout(pollTimer);
  pollTimer = setTimeout(pollStatus, 150);
}

// ---- controls ----
// TRLC-LINKS: REQ-DSO-023
async function send(control, value) {
  await autosetAsked; // the scope ends an Auto for a setting made after it
  return postSet({ control, value });
}
// postSet posts one /api/set body, in order with the control's others.
// TRLC-LINKS: REQ-DSO-023, REQ-DSO-302
function postSet(body) { return postOrdered("/api/set", body.control + "/" + (body.ch || 0), body); }
// postOrdered posts body to url. One write of a setting (key) is on its way at
// a time: requests sent together may reach the scope in any order, and an early
// one arriving last would undo the newest. A newer value waits for the answer,
// and only the newest waiting one is sent - unless the setting was changed at
// the scope since (setOvertaken).
// TRLC-LINKS: REQ-DSO-023, REQ-DSO-302
function postOrdered(url, key, body) {
  scaleAsked(body);
  const w = setWrites.get(key);
  if (!w) return postNow(url, key, body);
  w.body = body; w.bodyT = performance.now();
  if (!w.next) w.next = w.now.then(async () => {
    const made = w.bodyT;
    const newer = performance.now() - made > SET_WAITED_MS && await setOvertaken(w) && made === w.bodyT; // one made meanwhile is the newest again
    if (!newer && (typeof shell === "undefined" || !shell.stale)) return postNow(url, key, w.body);
    setWrites.delete(key);
    if (newer) { kickStatus(); return { ok: false, err: "Not sent: changed on the scope meanwhile" }; }
    return { ok: false, stale: true }; // the scope was lost meanwhile: nothing is sent when it is back
  });
  return w.next;
}
// SET_WAITED_MS: a change that waited longer is looked at before it is sent.
const SET_WAITED_MS = 1000;
// setShown is what status s says of the setting body writes, and what body
// asks for in the same units, with the difference that is none; null for a
// setting the status does not name.
// TRLC-LINKS: REQ-DSO-023, REQ-DSO-301
function setShown(body, s) {
  const m = /^(vdiv|offset|coupling)$/.exec(body.control), n = m && body.ch + 1;
  let now, want = body.value, eps = 0;
  // TRLC-LINKS: REQ-DSO-023
  const tenth = (ch) => 0.1 * (s["vdiv" + ch] || 0) * probeOf(ch); // of a division, at the tip
  if (m && m[1] === "offset") { now = s["off" + n + "_v"]; want *= probeOf(n); eps = tenth(n); }
  else if (m) now = s[(m[1] === "vdiv" ? "vdiv" : "cpl") + n];
  else if (body.control === "tdiv") now = s.tdiv_set_s || s.tdiv_s;
  else if (body.control === "trigpos") { now = s.trig_pos_frac; eps = 0.01; }
  else if (body.control === "trigsource") now = s.trig_source;
  else if (body.control === "triglevel") { now = s.trig_volts; want = body.value_v; eps = tenth(body.ch + 1); }
  else if (body.control === "triglevelcode") // a DAC code: its one-hundredth is no measure
    return Number.isFinite(s.trig_code) ? { now: s.trig_code, want, eps: Math.max(1, 0.1 * (s["vdiv" + trigSourceChan(s.trig_source)] || 0) * (s.trig_cpv || 911)) } : null;
  return Number.isFinite(now) && Number.isFinite(want) ? { now, want, eps: Math.max(eps, 0.01 * Math.abs(want)) } : null;
}
// setOvertaken: the setting of write w, answered now, is neither what w sent
// nor what the scope had before it (as served, or by the write before): it was changed at the scope, after the
// change still waiting here.
// TRLC-LINKS: REQ-DSO-023, REQ-DSO-301
async function setOvertaken(w) {
  let s;
  try { s = await readStatus(); } catch (e) { return false; }
  const got = setShown(w.sent, s), was = w.was && setShown(w.sent, w.was);
  const prev = w.prev && setShown(w.prev, s);
  if (!got || !was) return false;
  return Math.abs(got.now - got.want) > got.eps && Math.abs(got.now - was.now) > got.eps && !(prev && Math.abs(prev.now - prev.want) <= prev.eps);
}
const setSent = new Map(); // each setting's last body sent
const setWrites = new Map();
setWrites.seq = 0; // counts the settings sent and answered
// within gives a request an end after ms.
// TRLC-LINKS: REQ-DSO-303
function within(ms) {
  if (typeof AbortSignal !== "undefined" && AbortSignal.timeout) return { signal: AbortSignal.timeout(ms) };
  if (typeof AbortController === "undefined") return {};
  const c = new AbortController();
  setTimeout(() => c.abort(), ms);
  return { signal: c.signal };
}
const WRITE_WAIT_MS = ASK_WRITE_MS;
// TRLC-LINKS: REQ-DSO-023, REQ-DSO-302
function postNow(url, key, body) {
  const w = { now: null, next: null, body: null, bodyT: 0, sent: body, was: stServed, prev: setSent.get(key) };
  setWrites.set(key, w); setSent.set(key, body);
  setWrites.seq++;
  w.now = (async () => {
    let r;
    try {
      r = await (await fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), ...within(WRITE_WAIT_MS) })).json();
      kickStatus(); // a refusal's reason is shown beside the control (app_shell.js)
    } catch (e) { r = { ok: false }; }
    setWrites.seq++;
    if (!w.next) setWrites.delete(key);
    return r;
  })();
  return w.now;
}
// AUTOSET_WAIT_MS bounds the page's wait for the scope's AUTO, as the phone's
// (AUTOSET_MS): AUTO in BUS on a packet-image bus loads two FPGA images and
// runs 11 to 14 s (ARINC 429), close to the 15 s the page waited.
const AUTOSET_WAIT_MS = 30000;
// scopeSweeps reports an Auto running, this page's or one begun elsewhere.
// TRLC-LINKS: REQ-DSO-204
function scopeSweeps() { return autosetBusy || !!(st && st.panel && st.panel.AutosetBusy); }
// autosetCancel is a second press of Auto: it ends the sweep, as on the scope, once
// the scope has the first; the sweep's own wait then says that it was cancelled.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-137
async function autosetCancel() {
  await autosetAsked;
  if (!autosetBusy) return; // it ended meanwhile: no press of a new one
  try { await fetch("/api/panel", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ end: true }), ...within(WRITE_WAIT_MS) }); }
  catch (e) { toast("Autoset not cancelled: no answer from the scope", "warn"); }
}
// autosetUndo puts back what the last Auto changed.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-137
async function autosetUndo() {
  let why = "no answer from the scope";
  try {
    const r = await fetch("/api/sheets/action", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ row: "sys.autoset", action: "undo" }), ...within(WRITE_WAIT_MS) });
    const got = await r.json();
    if (got.ok) { toast("Autoset undone: the settings are as before"); return; }
    why = got.error || why;
  } catch (e) { }
  toast("Autoset not undone: " + scopeText(why), "warn");
}
// autoset runs the scope's AUTO for the workspace this page shows, or for
// workspace forWs ("scope": the eye's fit wants SCOPE's edge-triggered
// framing, not BUS's frame-start trigger).
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-226, REQ-DSO-315
async function autoset(forWs) {
  if (autosetBusy) { if (typeof forWs !== "string") autosetCancel(); return; }
  autosetBusy = true;
  let finishAutoset, completed = false, lost = false, why = "no answer from the scope";
  autosetDone = new Promise(resolve => { finishAutoset = resolve; });
  let asked;
  autosetAsked = new Promise(resolve => { asked = resolve; });
  const btn = $("autoset"); btn.classList.add("on");
  try {
    // The last sweep that ended before the press: a press that cancels a sweep
    // started elsewhere ends it before a status read may see it busy, and the
    // sweep's end is named by AutosetDone moving on.
    let doneBefore = 0, noticeBefore = "", run;
    try {
      const s = await readStatus(), p = s.panel || {};
      run = s.run_id;
      doneBefore = p.AutosetDone || 0;
      noticeBefore = p.Notice || "";
    } catch (e) { return; }
    // trigger the device autoset (the hard-button path — one implementation),
    // framed for the workspace this page shows, whichever the LCD shows
    if (typeof forWs !== "string") forWs = typeof ws !== "undefined" ? ws.cur : "";
    try {
      const response = await fetch("/api/panel", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ button: "auto", for: forWs }), ...within(WRITE_WAIT_MS) });
      const got = response.ok ? await response.json() : { err: "the scope answered " + response.status };
      if (!got.ok) { why = got.err || got.error || "the scope did not take it"; return; }
    }
    catch (e) { return; }
    asked();
    // Stable frequency can be a stale frame while the device is still
    // sweeping. Wait for the actual panel operation before releasing controls.
    const t0 = Date.now();
    let sawBusy = false, heard = t0;
    while (Date.now() - t0 < AUTOSET_WAIT_MS) {
      await new Promise(resolve => setTimeout(resolve, 100));
      let status;
      // one status lost is no end of the sweep; none for as long as one may take is
      try { status = await readStatus(); heard = Date.now(); } catch (e) { if (Date.now() - heard > STATUS_WAIT_MS) { lost = true; throw e; } continue; }
      if (status.run_id !== run) { why = "the scope restarted"; return; } // its counts begin again: no end of this sweep
      if (status.panel && status.panel.AutosetBusy) sawBusy = true;
      else if (sawBusy || (status.panel && (status.panel.AutosetDone || 0) !== doneBefore)) {
        st = status;
        completed = true;
        break;
      }
    }
    if (!completed) { why = "the scope is still busy after " + AUTOSET_WAIT_MS / 1000 + " s"; return; }
    goHome();
    applyStatus();
    // what the scope's AUTO did, as its notice says ("AUTO: 2 cycles, CH1 500mV/div");
    // BUS says what it found itself
    const p = st.panel || {};
    // TRLC-LINKS: REQ-DSO-204, REQ-DSO-137
    const undo = p.AutosetUndo ? { label: "Undo", run: autosetUndo } : null;
    if (p.Notice && p.Notice !== noticeBefore && /^AUTO/.test(p.Notice) && forWs !== "bus") toast(scopeText(p.Notice.replace(/ · Help, Autoset, .*$/, "")), "", undo);
    else if (undo) toast("Autoset is done", "", undo);
  } catch (e) {
    if (!lost) { // the page's own code, which says nothing of the scope
      console.error(e);
      why = "a fault in this page (" + (e && e.message || e) + "): load it again";
      if (completed && typeof toast === "function") toast("Autoset is done, but not all of it is shown: " + why, "warn");
    }
  } finally {
    autosetBusy = false;
    asked();
    finishAutoset(completed);
    $("autoset").classList.remove("on");
    if (!completed && typeof toast === "function") toast("Autoset did not finish: " + why, "warn");
  }
}
