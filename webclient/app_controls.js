// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_controls.js — control wiring: acquisition/trigger/timebase/vertical + view/channel/export (classic script; loaded after app.js state).

// ---- acquisition, trigger, timebase, vertical + view/channel/export controls ----
"use strict";
$("autoset").onclick = autoset;
// Run/Stop is a toggle at the scope: one press sends one, and another press
// before the scope has answered is not a second one (it would undo the first).
let runAsked = false;
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-301
$("run").onclick = async () => {
  if (runAsked) return;
  runAsked = true;
  try {
    const r = await send("runtoggle", 0);
    if (r.ok && st) { st.running = !!r.applied; st.single = false; applyStatus(); }
  } finally { runAsked = false; }
};
// runStops: Run/Stop stops something: the captures, or the scope's bus stream,
// for which the captures are stopped.
// TRLC-LINKS: REQ-DSO-204
function runStops(s) { return !!s.running || !!s.stream && (s.stream.state === "STREAM" || s.stream.state === "START"); }
// TRLC-LINKS: REQ-DSO-204
$("single").onclick = async () => {
  if (!(await send("single", 1)).ok) return;
  if (st) { st.norm = st.running = st.single = true; applyStatus(); }
  // A one-shot self-stops on capture. Poll fast to update its indicator.
  // Run/Stop toggles at the device, independently of this display refresh.
  // Bounded; the steady 1 s poll takes over after.
  let n = 0;
  // TRLC-LINKS: REQ-DSO-204
  const chk = async () => {
    if (superseded) return;
    const seq = setWrites.seq;
    // one asked for before a setting made meanwhile still has the old value
    try { const got = await readStatus(); if (seq === setWrites.seq) { st = got; applyStatus(); } } catch (e) {}
    if (st && st.running && st.single && n++ < 50) setTimeout(chk, 200);
  };
  setTimeout(chk, 200);
};
// TRLC-LINKS: REQ-DSO-204
$("tpos").oninput = () => { $("tposv").textContent = Math.round(+$("tpos").value * 100) + " %"; send("trigpos", +$("tpos").value); };
// TRLC-LINKS: REQ-DSO-204
$("tposCentre").onclick = () => { $("tpos").value = 0.5; $("tpos").dispatchEvent(new Event("input")); };
// stTake shows a setting the scope took before the next status read brings it.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-301
function stTake(r, key, v) { if (r && r.ok && st) { st[key] = v; applyStatus(); } }
// The strip's trigger controls are segmented choices (they fire "change").
// TRLC-LINKS: REQ-DSO-204
$("mode").onchange = () => { const on = $("mode").value === "1"; send("norm", on ? 1 : 0).then((r) => stTake(r, "norm", on)); };
// TRLC-LINKS: REQ-DSO-204
$("slope").onchange = () => { const up = $("slope").value === "1"; send("trigslope", up ? 1 : 0).then((r) => stTake(r, "trig_rising", up)); };
// TRLC-LINKS: REQ-DSO-204
$("source").onchange = () => { const c = +$("source").value || 0; send("trigsource", c).then((r) => { stTake(r, "trig_source", c); if (r && r.ok && typeof sr !== "undefined" && !sr.showing && typeof srUpdateCompInfo === "function") { sr.compInfo = null; srUpdateCompInfo(); } }); };
// TRLC-LINKS: REQ-DSO-204
$("rollStream").onchange = () => { const on = $("rollStream").value === "1"; send("rollstream", on ? 1 : 0).then((r) => stTake(r, "roll_stream", on)); };
// TRLC-LINKS: REQ-DSO-204
// TRLC-LINKS: REQ-DSO-204
$("tdiv").onchange = () => { $("tdiv")._userAt = performance.now(); send("tdiv", +$("tdiv").value); };
// −/+ steppers and the knob wheel rule: up (or −) = a bigger trace. The ladders
// are in ascending order, so "faster / more sensitive" is the previous option.
// TRLC-LINKS: REQ-DSO-204
function wireStepper(id, step) {
  $(id)._knob = step;
  knobWheel($(id), step);
  // TRLC-LINKS: REQ-DSO-204
  $(id + "Dn").onclick = () => step(-1);
  // TRLC-LINKS: REQ-DSO-204
  $(id + "Up").onclick = () => step(1);
}
// TRLC-LINKS: REQ-DSO-204
wireStepper("tdiv", (dir) => stepSelect($("tdiv"), dir));
// 50 % and Force are the front panel's keys: one implementation, on the device.
// panelAsk presses a front panel key: none tells a scope without that key. A
// refusal, a lost answer and a scope not connected are said here, as a
// setting's are, and are no missing key.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-301, REQ-DSO-302
async function panelAsk(name) {
  const el = pendRecent();
  if (shell.stale) { shellRefuse(el, NOT_SENT); return { ok: false }; }
  let j = null, status = 0;
  try {
    const r = await fetch("/api/panel", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ button: name }), ...within(WRITE_WAIT_MS) });
    status = r.status;
    j = await r.json();
  } catch (e) { j = null; }
  kickStatus();
  if (j && j.ok) return { ok: true };
  const why = j && (j.err || j.error);
  if (status === 404 || (j && (!why || why === "no panel"))) return { ok: false, none: true };
  if (why) shellRefuse(el, why); else shellLost(el);
  return { ok: false };
}
// TRLC-LINKS: REQ-DSO-204
$("set50").onclick = async () => {
  if (!(await panelAsk("set50")).none) return;
  // No panel (bench server): place the level at the source's mid-swing here.
  const m = frame && frame["m" + trigChan()];
  if (!m || !(m.vmax > m.vmin)) { toast("50 %: no signal on the trigger source", "warn"); return; }
  const mid = (m.vmax + m.vmin) / 2;
  st.trig_volts = mid; $("lvl").value = mid; $("lvlv").textContent = eng(mid, "V");
  sendTrigLevel(mid); redraw();
};
// TRLC-LINKS: REQ-DSO-204
$("force").onclick = async () => { if ((await panelAsk("force")).none) toast("Force trigger is not available on this server", "warn"); };
// Zoom about the trigger: the client-side window, the same one wheel and box
// zoom move (the hardware timebase is untouched).
// TRLC-LINKS: REQ-DSO-202
$("zoomSeg").onchange = () => {
  const z = +$("zoomSeg").value || 1;
  if (!frame) return;
  if (z === 1) { goHome(); return; }
  const h = homeWindow(frame), span = (h.b - h.a) / z;
  const c = frame.edge_frac >= 0 ? frame.edge_frac : (h.a + h.b) / 2;
  const pf = (st && Number.isFinite(st.trig_pos_frac)) ? st.trig_pos_frac : 0.5;
  view.win.a = c - span * pf; view.win.b = view.win.a + span; userZoomed = true;
  clearPersist(); redraw();
};
// TRLC-LINKS: REQ-DSO-203
$("refSaveA").onclick = () => saveRef("A");
// TRLC-LINKS: REQ-DSO-203
$("refSaveB").onclick = () => saveRef("B");
// TRLC-LINKS: REQ-DSO-204
$("holdoff").onchange = () => { const v = numTyped("holdoff", "Holdoff", st && st.holdoff_s); if (v !== null) send("holdoff", v); };

// sendChan sets channel n's control (WEB-API-DESIGN §2.5): {control, ch,
// value} with ch the channel's index (C3 is 2) and the control's unit — vdiv
// (V/div at the tip), offset (V at the tip), probe (a vertical.probes
// entry), coupling (0 DC, 1 AC, 2 GND), bwlimit (0 full, 1 the limit) and
// invert (0/1).
// TRLC-LINKS: REQ-DSO-204
async function sendChan(control, n, value) { return sendBody({ control, ch: n - 1, value }); }

// sendBody posts one /api/set body as it is.
// TRLC-LINKS: REQ-DSO-204
async function sendBody(body) {
  await autosetAsked;
  return postSet(body);
}

// sendTrigLevel sets the trigger level, tipVolts at the source's probe tip.
// A scope whose caps list the "triglevel" control takes the volts as the
// body {control: "triglevel", ch, value_v} (WEB-API-DESIGN §2.5: ch the
// source channel's index; the scope converts with its own calibration); one
// that keeps its level as a DAC code takes "triglevelcode", which the page
// works out from the status's trig_zero/trig_cpv.
// TRLC-LINKS: REQ-DSO-204
function sendTrigLevel(tipVolts) {
  if (capsControl("triglevel")) return sendBody({ control: "triglevel", ch: trigChan() - 1, value_v: tipVolts });
  return send("triglevelcode", trigCodeFor(tipVolts));
}

// wireChannel wires channel n's controls: display, V/div and its steppers,
// offset, probe, coupling, and the bandwidth limit and invert (the scope's
// channel tab rows; sheetsFollow shows their values).
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-211
function wireChannel(n) {
  const vd = $("vdiv" + n);
  // TRLC-LINKS: REQ-DSO-204
  vd.onchange = () => { vd._userAt = performance.now(); sendChan("vdiv", n, +vd.value); };
  // TRLC-LINKS: REQ-DSO-204
  wireStepper("vdiv" + n, (dir) => stepSelect(vd, dir));
  // TRLC-LINKS: REQ-DSO-204
  $("zero" + n).onclick = () => { $("off" + n).value = 0; $("off" + n + "v").textContent = eng(0, "V"); sendChan("offset", n, 0); };
  // TRLC-LINKS: REQ-DSO-204
  $("probe" + n).onchange = () => sendChan("probe", n, +$("probe" + n).value);
  // TRLC-LINKS: REQ-DSO-211
  $("bwl" + n).onchange = () => n <= 2 ? sheetSet("ch" + n + ".bwl", +$("bwl" + n).value) : sendChan("bwlimit", n, +$("bwl" + n).value);
  // TRLC-LINKS: REQ-DSO-211
  $("inv" + n).onchange = () => n <= 2 ? sheetSet("ch" + n + ".invert", +$("inv" + n).value) : sendChan("invert", n, +$("inv" + n).value);
  // TRLC-LINKS: REQ-DSO-204
  $("cpl" + n).onchange = () => sendChan("coupling", n, +$("cpl" + n).value);
  const rng = $("off" + n), lbl = $("off" + n + "v");
  // TRLC-LINKS: REQ-DSO-204
  rng.oninput = () => { offDragging = true; lbl.textContent = eng(+rng.value, "V"); };
  // TRLC-LINKS: REQ-DSO-204
  rng.onchange = () => { offDragging = false; sendChan("offset", n, +rng.value / probeOf(n)); };
  const tog = $("tC" + n);
  // A scope whose status says each channel's on/off (on1, on2, …) has the
  // toggle switch the channel itself, as its key does; otherwise the toggle
  // only shows or hides the trace on this page.
  // TRLC-LINKS: REQ-DSO-204
  tog.onclick = () => {
    const on = !view["c" + n];
    showChan(n, on);
    if (chanOnServed(n)) {
      tog._sending = (tog._sending || 0) + 1;
      // TRLC-LINKS: REQ-DSO-204
      const sent = (r) => { tog._sending--; tog._sentAt = r && r.stale ? 0 : Date.now(); }; // not sent: what the scope has shows again
      sendBody({ control: "on", ch: n - 1, value: on ? 1 : 0 }).then(sent, sent);
      readersFollow();
    }
    redraw();
  };
}

// chanOnServed reports whether the scope's status carries channel n's
// on/off, so the page's toggle follows and sets the scope's channel.
// TRLC-LINKS: REQ-DSO-204
function chanOnServed(n) { return !!st && typeof st["on" + n] === "boolean"; }

// showChan shows or hides channel n's trace and sets its toggle.
// TRLC-LINKS: REQ-DSO-204
function showChan(n, on) {
  const tog = $("tC" + n);
  view["c" + n] = on;
  if (!tog) return;
  tog.classList.toggle("on", on);
  tog.textContent = on ? "On" : "Off";
}

// chanOnFollow shows a channel switched on or off at the scope (its key, SCPI,
// another page) here too, once the scope has answered this page's own click
// and the status was asked for after that.
// TRLC-LINKS: REQ-DSO-204
function chanOnFollow(chans) {
  for (const n of chans) {
    const tog = $("tC" + n);
    if (!chanOnServed(n) || !tog || tog._sending || statusAsked < (tog._sentAt || 0)) continue;
    if (view["c" + n] !== st["on" + n]) { showChan(n, st["on" + n]); redraw(); }
  }
}

// ST_TWO_LINES are the serial trigger's protocols of two lines (the core's
// prototrig.TwoLine).
const ST_TWO_LINES = [2, 3, 27, 28, 29, 30, 31, 32, 47, 48, 49, 50, 51];

// chanSampled reports whether the scope samples channel n: it is on, or an
// armed bus trigger decodes two lines, one of them n.
// TRLC-LINKS: REQ-DSO-300
function chanSampled(n) {
  if (view["c" + n] || !chanOnServed(n)) return true;
  const p = st.serial_mode ? stScope : null;
  return !!p && ST_TWO_LINES.includes(p.proto) && (p.chA === n - 1 || p.chB === n - 1);
}

// readersFollow ends what this page itself draws from a channel no longer
// sampled, whose samples are none: math, X-Y and a running stack. The scope
// ends its own readers (the decoder, Bode, SOUND, the mask), which the page follows.
// TRLC-LINKS: REQ-DSO-300
function readersFollow() {
  // TRLC-LINKS: REQ-DSO-300
  const gone = (chans) => chans.find((n) => !chanSampled(n));
  const p = mathParse(mathFn), m = p ? gone(p.op === "res" ? [p.a] : [p.a, p.b]) : 0;
  if (m) { mathFn = "off"; $("mathFn").value = "off"; updateMathHint(); toast(chanName(m) + " is off: math off"); redraw(); }
  const x = view.mode === "XY" ? gone(xyPair) : 0;
  if (x) { $("viewScope").value = "YT"; setWsView("YT"); toast(chanName(x) + " is off: X-Y off"); }
  const s = sr.armed && sr.ch ? gone([sr.ch]) : 0;
  if (s) srStop(chanName(s) + " is off");
}

// readersShow switches the channels on that something here was just put on.
// TRLC-LINKS: REQ-DSO-300
function readersShow(chans) { for (const n of chans) if (!chanSampled(n)) $("tC" + n).click(); }

for (const n of [1, 2]) wireChannel(n);
// TRLC-LINKS: REQ-DSO-204
$("lvl").oninput = () => { lvlDragging = true; $("lvlv").textContent = eng(+$("lvl").value, "V"); };
// TRLC-LINKS: REQ-DSO-204
$("lvl").onchange = () => { lvlDragging = false; sendTrigLevel(+$("lvl").value); };
// A slider brought back to where it began has no change event: let go, it
// follows the scope again. After the events of the release itself, so that one
// that did change is sent first.
for (const ev of ["pointerup", "pointercancel"]) document.addEventListener(ev, () => {
  if (lvlDragging || offDragging) setTimeout(() => { if (!mk) lvlDragging = offDragging = false; }, 0); // not a badge still held (app_shell.js)
}, true);

// TRLC-LINKS: REQ-DSO-204
$("ttype").onchange = () => { send("trigtype", +$("ttype").value); if (st) { st.trig_type = +$("ttype").value; st.serial_mode = 0; } updateQualRow(); };
let qualifierPending = 0;
// TRLC-LINKS: REQ-DSO-023
function sendParams(control, extra) {
  qualifierPending++;
  // Each edit contains the entire qualifier group: of those made while one is on
  // its way the last is sent, and no earlier one can overwrite it.
  return askLatest("set " + control, () => askPost("/api/set", { control, value: 0, ...extra }).then((r) => r.json()))
    .catch(() => ({ ok: false })).finally(() => { qualifierPending--; });
}
for (const id of ["p-lvl", "p-min", "p-max", "p-cond"]) $(id).onchange = sendPulse;
for (const id of ["s-lo", "s-hi", "s-min", "s-max", "s-cond"]) $(id).onchange = sendSlope;
for (const id of ["v-std", "v-line", "v-neg"]) $(id).onchange = sendVideo;

// TRLC-LINKS: REQ-DSO-204
$("acq").onchange = () => { send("acqmode", +$("acq").value); if (+$("acq").value === 1 && st && acqCounted("avgcount") && !(st.avg_count > 1)) send("avgcount", 16); /* one capture is no average */ if (st) st.acq_mode = +$("acq").value; updateAcqN(); };
// TRLC-LINKS: REQ-DSO-204
$("acqn").onchange = () => send([1,4].includes(+$("acq").value) ? "avgcount" : "eres", +$("acqn").value);
// TRLC-LINKS: REQ-DSO-204
$("memdepth").onchange = async () => { // deeper = more to scroll, fewer fps
  const md = $("memdepth"), want = md.value;
  userZoomed = false;
  const r = await send("memdepth", +want);
  if (r && r.ok) return;
  // refused: the depth in use shows again
  if (md.value === want && st && st.mem_depth !== undefined) memDepthShow(md, st.mem_depth);
};

// TRLC-LINKS: REQ-DSO-204
$("tPersist").onclick = () => { view.persist = !view.persist; $("tPersist").classList.toggle("on", view.persist); clearPersist(); redraw(); };
// TRLC-LINKS: REQ-DSO-204
$("tCursors").onclick = () => curSet(view.cursors ? "" : cur.mode || "t");
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-319
$("curTime").onclick = () => curSet("t");
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-319
$("curVolt").onclick = () => curSet("v");
// TRLC-LINKS: REQ-DSO-204
$("freeze").onclick = () => {
  if (frozen && dcfg.reviewIdx >= 0) reviewLive(); // a captured window was held: Watch goes on
  else { frozen = !frozen; $("freeze").classList.toggle("on", frozen); }
  pollWake();
};

// plotPicture is the plot as shown: the traces, and the axes' numbers and the
// badges in its margins, which are page elements over and beside the canvas.
// TRLC-LINKS: REQ-DSO-314
function plotPicture() {
  // The scope is a WebGL canvas without preserveDrawingBuffer, so its buffer is
  // cleared after compositing — repaint synchronously in THIS tick so drawImage
  // reads a live frame instead of a blank buffer.
  redraw();
  const wrap = $("plotwrap").getBoundingClientRect(), r = scope.getBoundingClientRect(), k = CW / r.width;
  const cv = document.createElement("canvas"), g = cv.getContext("2d");
  cv.width = Math.round(wrap.width * k); cv.height = Math.round(wrap.height * k);
  g.fillStyle = getComputedStyle($("plotwrap")).backgroundColor;
  g.fillRect(0, 0, cv.width, cv.height);
  g.drawImage(scope, Math.round((r.left - wrap.left) * k), Math.round((r.top - wrap.top) * k));
  g.textBaseline = "middle"; g.textAlign = "center";
  for (const e of document.querySelectorAll("#rulers .ru, #rulers i, #marks > .mk")) {
    const b = e.getBoundingClientRect();
    if (!b.width || !e.textContent) continue;
    const c = getComputedStyle(e), x = (b.left - wrap.left) * k, y = (b.top - wrap.top) * k, w = b.width * k, h = b.height * k;
    if (c.visibility === "hidden") continue;
    if (e.classList.contains("mk")) { g.fillStyle = c.backgroundColor; g.fillRect(x, y, w, h); }
    g.fillStyle = c.color;
    g.font = `${c.fontWeight} ${parseFloat(c.fontSize) * k}px ${c.fontFamily}`;
    g.fillText(e.textContent, x + w / 2, y + h / 2);
  }
  return cv;
}
// TRLC-LINKS: REQ-DSO-069
$("ePNG").onclick = () => {
  const a = document.createElement("a");
  a.download = "scope-" + (frame ? frame.seq : 0) + ".png";
  a.href = plotPicture().toDataURL("image/png"); a.click();
};
// TRLC-LINKS: REQ-DSO-069
$("eCSV").onclick = () => {
  const plan = expCsvPlan(frame);
  if (plan.why) { toast("CSV is unavailable: " + plan.why, "warn"); return; }
  // dt_s is the true capture pitch; col_span_s is a display nominal on the
  // 1–200 ns/div bands (2 ns/sample shown at 1 ns — see frameReply.DtS).
  // Fall back for client-synthesized frames and captures saved before dt_s.
  const dt = frame.dt_s > 0 ? frame.dt_s : (frame.col_span_s || 0) / frameLen(frame);
  // a column per channel of the scope, in volts at the probe tip: (unit −
  // 128)·vpc − off, whatever the scope's code format (a channel the frame
  // does not carry leaves its column empty)
  const nums = chanNums(), inv = exportInvert();
  const cols = nums.map((k) => ({ k, a: wholeUnits(frame["c" + k]), vpc: chanVpc(frame, k), off: chanOff(frame, k), inv: inv[k - 1] }));
  // TRLC-LINKS: REQ-DSO-069
  const toV = (code, vpc, off, inv) => (code === undefined || Number.isNaN(code) ? "" : ((inv ? -1 : 1) * ((code - 128) * vpc - off)).toExponential(6));
  // Decimate huge arrays: a superres stack's K× fine grid is interpolation,
  // so exporting every point (>1M) means ~0.5 s of number-formatting for
  // sub-sample rows that carry no new data. Cap at ~131072 rows — beyond the
  // raw record's real content — and note it in the header.
  const N = frameLen(frame), CAP = 131072;
  const step = N > CAP ? Math.ceil(N / CAP) : 1;
  const rowsN = Math.ceil(N / step);
  const rows = new Array(rowsN + 1);
  // Time is relative to the trigger (t = 0 at the trigger, pre-trigger
  // negative) when the frame places one; it started at the left edge.
  const t0 = frame.edge_frac >= 0 ? frame.edge_frac * N * dt : 0;
  const invd = cols.filter((c) => c.inv).map((c) => "c" + c.k);
  rows[0] = "# " + scopeName() + " capture seq=" + frame.seq +
    " tdiv_s=" + (frame.tdiv_s || 0) + " sample_interval_s=" + (dt * step) + " extent_s=" + (N * dt) + " stride=" + step + (frozen ? " held=1" : "") + cols.map((c) => " probe_c" + c.k + "=" + (chanDisp("probe" + c.k) || 1)).join("") +
    (frame.edge_frac >= 0 ? " t0=trigger" : " t0=first_point") +
    (frame.peak_detect ? " peak_detect=1_rows_alternate_bucket_min_max" : "") +
    (step > 1 ? " decimated=" + step + "x_of_" + N + "_pts" : "") +
    (invd.length ? " inverted=" + invd.join("+") + "_as_displayed" : "") + "\nt_s" + cols.map((c) => ",c" + c.k + "_v").join("");
  let r = 1;
  for (let i = 0; i < N; i += step) {
    let row = (i * dt - t0).toExponential(6);
    for (const c of cols) row += "," + toV(c.a ? c.a[i] : undefined, c.vpc, c.off, c.inv);
    rows[r++] = row;
  }
  exportFile(exportName(frame.seq, "csv"), "text/csv", rows.join("\n") + "\n");
};
// ---- sigrok exports (encoders in sigrok_export.js) ----
// Same contract as eCSV: export the frame on screen — live, frozen, a capture
// under review, or a superres view — as calibrated volts. Envelope/roll frames
// have no per-sample record, so the click is a silent no-op like eCSV.
// exportName — superres view frames REUSE the live frame's seq (they have no
// publish seq), so their files get a "-superres" marker instead of silently
// overwriting the live frame's export of the same seq.
// exportInvert is which channels the scope displays inverted (Cn:INVS): the
// files export what the screen shows; SCPI WF? keeps the acquired volts.
// TRLC-LINKS: REQ-DSO-069
function exportInvert() {
  return chanNums().map(chanInv);
}
// TRLC-LINKS: REQ-DSO-069
function exportName(seq, ext) {
  return "scope-" + seq + (frame && frame.sr_view ? "-superres" : "") + "." + ext;
}
// TRLC-LINKS: REQ-DSO-069
function exportFile(name, type, data) {
  const a = document.createElement("a");
  a.download = name;
  a.href = URL.createObjectURL(new Blob([data], { type })); a.click();
  // Revoke once the download has surely started — otherwise every exported
  // blob (10 MB for a superres .sr) stays pinned until the page unloads.
  setTimeout(() => URL.revokeObjectURL(a.href), 60000);
}
// TRLC-LINKS: REQ-DSO-069
$("eSR").onclick = () => {
  const s = sigrokSeries(frame, exportInvert());
  if (s) exportFile(exportName(s.seq, "sr"), "application/zip", sigrokSR(s));
};
// TRLC-LINKS: REQ-DSO-069
$("eVCD").onclick = () => {
  const s = sigrokSeries(frame, exportInvert());
  if (s) exportFile(exportName(s.seq, "vcd"), "text/plain", sigrokVCD(s, scopeName()));
};
// TRLC-LINKS: REQ-DSO-069
$("eWAV").onclick = () => {
  const s = sigrokSeries(frame, exportInvert());
  const wav = s && sigrokWAV(s); // null when the rate exceeds WAV's uint32 Hz
  if (wav) exportFile(exportName(s.seq, "wav"), "audio/wav", wav);
};
// The device's own screenshot: the PRINT key saves the LCD on the scope.
// TRLC-LINKS: REQ-DSO-069
$("ePrint").onclick = async () => {
  popClose();
  // TRLC-LINKS: REQ-DSO-069
  const notice = async () => { try { return ((await readStatus()).panel || {}).Notice || ""; } catch (e) { return null; } };
  const before = await notice();
  const asked = await panelAsk("print");
  if (asked.none) toast("Device screenshot is not available on this server", "warn");
  if (!asked.ok) return;
  toast("The scope is saving a screenshot of its screen (PRINT)");
  // The scope names the file it saved, or says why not, on its own screen:
  // say it here too, not just "saving".
  for (let i = 0; i < 24; i++) {
    await new Promise((r) => setTimeout(r, 250));
    const n = await notice();
    if (n === null || n === before) continue;
    const saved = /^(?:SAVED |Print · screenshot saved to USB · )(.+)$/.exec(n);
    if (saved) { toast("Saved on the scope's USB stick as " + saved[1]); return; }
    if (/^PRINT/i.test(n)) { toast("The scope could not save its screenshot (" + n + ")", "warn"); return; }
  }
};
// ---- the Export editor -----------------------------------------------------------
// Export opens at the top of the inspector and holds the picture (Freeze: this
// page only, nothing is sent), so the file is of the frame it names: PNG of
// the plot as rendered, CSV of the held frame's arrays at their actual sample
// interval, or the sigrok/VCD/WAV files and the scope's own Print.
const expo = { froze: false, t: 0 };

// expCsvPlan is the CSV the held frame gives: rows, stride and extent, or the
// reason there is none.
// TRLC-LINKS: REQ-DSO-314
function expCsvPlan(f) {
  if (!f) return { why: "There is no frame yet." };
  const N = frameLen(f);
  if (!N) return { why: "This frame carries no sampled data." };
  if (f.is_env) return { why: "This frame is a min/max envelope, not samples. Use a faster timebase or Stop, then export." };
  const CAP = 131072, step = N > CAP ? Math.ceil(N / CAP) : 1;
  const dt = f.dt_s > 0 ? f.dt_s : (f.col_span_s || 0) / N;
  return { N, step, rows: Math.ceil(N / step), dt, span: N * dt, trig: f.edge_frac >= 0 };
}

// nth is n as an ordinal: 2nd, 3rd, 11th, 21st.
// TRLC-LINKS: REQ-DSO-314
function nth(n) { return n + (n % 100 >= 11 && n % 100 <= 13 ? "th" : ["th", "st", "nd", "rd"][n % 10] || "th"); }

// expFact is one label/value line of the editor.
// TRLC-LINKS: REQ-DSO-314
function expFact(k, v) { return `<div class="fact"><span>${k}</span><b>${v}</b></div>`; }

// expShow writes the editor for the chosen format and the held frame.
// TRLC-LINKS: REQ-DSO-314
function expShow() {
  const fmt = $("expFmt").value || "png", f = frame;
  $("expSub").textContent = f ? (frozen ? "Held frame " : "Frame ") + f.seq : "No frame";
  $("expMore").hidden = fmt !== "more";
  $("expGo").hidden = fmt === "more";
  let facts = "", info = "", ok = !!f, warn = false;
  const zoomed = f && view.mode === "YT" && typeof shellZoom === "function" && Math.abs(shellZoom() - 1) > 0.02;
  if (fmt === "png") {
    const vis = f && f.col_span_s > 0 && view.mode === "YT" ? eng((view.win.b - view.win.a) * f.col_span_s, "s") : (VIEW_NAMES[view.mode] || view.mode);
    facts = expFact("Source", "Visible plot") + expFact(view.mode === "YT" ? "Time span" : "View", vis);
    info = "PNG includes the plotted traces and markers as shown. Use Print (More) for the device screen.";
    $("expGo").textContent = "Download PNG";
  } else if (fmt === "csv") {
    const p = expCsvPlan(f);
    if (p.why) { ok = false; warn = true; info = "CSV is unavailable: " + p.why; facts = expFact("Source", "Frame arrays"); }
    else {
      facts = expFact("Source", "Frame arrays") + expFact("Time span", eng(p.span, "s")) + expFact("Rows", p.rows.toLocaleString("en").replace(/,/g, " ")) +
        expFact("Stride", p.step > 1 ? p.step + " · every " + nth(p.step) + " sample" : "1 · every sample") +
        expFact("Interval", eng(p.dt * p.step, "s")) + expFact("Time origin", p.trig ? "Trigger at 0 s" : "First sample");
      if (p.step > 1) { warn = true; info = "Large record: " + p.N.toLocaleString("en") + " points. Every " + nth(p.step) + " sample is written; the file header says so."; }
      else if (zoomed) info = "The " + eng((view.win.b - view.win.a) * f.col_span_s, "s") + " view is part of this frame. CSV includes samples outside the view.";
      else info = "Calibrated volts at the probe tip, one column per channel, at the frame's actual sample interval.";
    }
    $("expGo").textContent = "Download CSV";
  } else {
    facts = expFact("Source", "Frame arrays");
    info = "sigrok, VCD and WAV hold the frame's samples in volts. Print saves the scope's own screen to its USB stick.";
    const p = expCsvPlan(f);
    for (const id of ["eSR", "eVCD", "eWAV"]) { $(id).disabled = !!p.why; $(id).title = p.why ? "Unavailable: " + p.why : $(id).title.replace(/^Unavailable: .*$/, ""); }
  }
  if ($("expFacts").innerHTML !== facts) $("expFacts").innerHTML = facts;
  if ($("expInfo").textContent !== info) $("expInfo").textContent = info;
  $("expInfo").classList.toggle("o", warn);
  $("expGo").disabled = !ok;
}

// expGo writes the chosen file of the held frame, says which, and closes.
// TRLC-LINKS: REQ-DSO-314
function expDownload() {
  const fmt = $("expFmt").value, f = frame;
  if (!f) return;
  if (fmt === "csv") {
    const p = expCsvPlan(f);
    if (p.why) { toast("CSV is unavailable: " + p.why, "warn"); return; }
    $("eCSV").click();
    toast("CSV of " + (frozen ? "held " : "") + "frame " + f.seq + ": " + p.rows + " rows over " + eng(p.span, "s") + (p.step > 1 ? ", every " + nth(p.step) + " sample" : ""));
  } else {
    $("ePNG").click();
    toast("PNG of " + (frozen ? "held " : "") + "frame " + f.seq + " as shown");
  }
  closeEditor();
}

// TRLC-LINKS: REQ-DSO-314
$("exportBtn").dataset.editor = "p-export";
// TRLC-LINKS: REQ-DSO-314
$("exportBtn").onclick = () => toggleEditor("p-export", $("exportBtn"));
// TRLC-LINKS: REQ-DSO-314
$("expGo").onclick = expDownload;
$("expFmt").addEventListener("change", expShow);
// app_ws.js (WS_HOOKS) loads after this script: register once the page is parsed
document.addEventListener("DOMContentLoaded", () => WS_HOOKS.push({
  // TRLC-LINKS: REQ-DSO-314, REQ-DSO-305
  editor(id, open) {
    if (id !== "p-export") return;
    clearInterval(expo.t);
    if (open) {
      // hold the picture the file is of; Freeze sends nothing to the scope
      expo.froze = !frozen;
      if (!frozen) $("freeze").click();
      expShow();
      expo.t = setInterval(expShow, 500); // the frame can be released meanwhile
    } else if (expo.froze) {
      expo.froze = false;
      if (frozen) $("freeze").click(); // Unfreeze sends no Run
    }
  },
}));
for (const id of ["eSR", "eVCD", "eWAV", "ePrint"]) $(id).addEventListener("click", () => { if (id !== "ePrint") closeEditor(); });
// TRLC-LINKS: REQ-DSO-203
$("mathFn").onchange = () => {
  mathFn = $("mathFn").value;
  const p = mathParse(mathFn);
  if (p) readersShow(p.op === "res" ? [p.a] : [p.a, p.b]);
  updateMathHint(); redraw();
};

// TRLC-LINKS: REQ-DSO-204
$("precisionRate").onchange = () => send("precisionrate", +$("precisionRate").value);

// Report the engine's qualifier settings after native edits and setup restore.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-072
function updateTriggerQualifiers(q) {
  if (qualifierPending || !q || !(q.pulse_lvl > 0)) return;
  const values = {
    'p-lvl': q.pulse_lvl * 100, 'p-min': q.pulse_min_ns / 1000, 'p-max': q.pulse_max_ns / 1000, 'p-cond': q.pulse_cond,
    's-lo': q.slope_lo * 100, 's-hi': q.slope_hi * 100, 's-min': q.slope_min_ns / 1000, 's-max': q.slope_max_ns / 1000, 's-cond': q.slope_cond,
    'v-std': q.video_std, 'v-line': q.video_line, 'v-neg': q.video_neg == null ? NaN : +q.video_neg,
  };
  Object.assign(qualWas, values);
  $("v-line").max = q.video_std === 1 ? 525 : 625;
  for (const [id, value] of Object.entries(values)) {
    const el = $(id);
    // written only when it differs (loosely: the input reads back a string):
    // every status carries the qualifiers
    if (el && !held(el) && Number.isFinite(value) && el.value != value) el.value = value; // eslint-disable-line eqeqeq
  }
}
