// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_views.js — Bode + spectrogram view glue + small formatters (classic script; shares app.js globals).

"use strict";
// TRLC-LINKS: REQ-DSO-125
function fmtTdiv(s) {
  // TRLC-LINKS: REQ-DSO-125
  const strip = x => x.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "");
  if (s >= 1) return strip(s.toPrecision(3)) + " s";
  if (s >= 1e-3) return strip((s * 1e3).toPrecision(3)) + " ms";
  if (s >= 1e-6) return strip((s * 1e6).toPrecision(3)) + " µs";
  return Math.round(s * 1e9) + " ns";
}

// TRLC-LINKS: REQ-DSO-125
function fmtVdiv(v) {
  const [k, u] = [[1e3, "kV"], [1, "V"], [1e-3, "mV"], [0, "µV"]].find(([x]) => v >= x * 0.9995);
  return +(v / (k || 1e-6)).toPrecision(3) + " " + u;
}

// TRLC-LINKS: REQ-DSO-125
function hexA(hex, a) {
  // kept per colour and alpha: the decode strip asks once a token a frame
  let byA = HEXA_CACHE.get(hex);
  if (!byA) { byA = new Map(); HEXA_CACHE.set(hex, byA); }
  let c = byA.get(a);
  if (c === undefined) {
    const h = hex.replace("#", "");
    c = `rgba(${parseInt(h.substr(0, 2), 16)},${parseInt(h.substr(2, 2), 16)},${parseInt(h.substr(4, 2), 16)},${a})`;
    byA.set(a, c);
  }
  return c;
}

const HEXA_CACHE = new Map();

// TRLC-LINKS: REQ-DSO-125
function fitLabel(g, text, maxW) {
  if (maxW <= 6 * dpr) return "";
  if (g.measureText(text).width <= maxW) return text;
  // The longest prefix that fits, by bisection (a prefix is never narrower
  // than a shorter one), not a measure a character dropped.
  let lo = 1, hi = text.length - 1; // the full text does not fit
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (g.measureText(text.slice(0, mid)).width <= maxW) lo = mid; else hi = mid - 1;
  }
  const t = text.slice(0, Math.max(1, lo));
  return g.measureText(t).width <= maxW ? t : "";
}

// ---- measurements ----
// TRLC-LINKS: REQ-DSO-125
function fmtMeas(key, m) {
  const b = measBound(key, m);
  if (!b) return fmtExact(key, m);
  if (!b.mark) return "—";
  if (b.why === "Too fast") return b.mark + eng(key === "Rise" ? m.rise_lim_s : m.fall_lim_s, "s");
  const t = fmtExact(key, m);
  return t === "—" ? t : b.mark + t;
}

// fmtExact is fmtMeas of a figure as measured, whatever its bound.
// TRLC-LINKS: REQ-DSO-125
function fmtExact(key, m) {
  if (!m) return "—";
  switch (key) {
    case "Vpp": return eng(m.vpp, "V");
    case "Vmax": return eng(m.vmax, "V");
    case "Vmin": return eng(m.vmin, "V");
    case "Vmean": return measUnknown(key, m) ? "—" : eng(m.vmean, "V");
    case "Vrms": return measUnknown(key, m) ? "—" : eng(m.vrms, "V");
    case "ACrms": return measUnknown(key, m) ? "—" : eng(m.vrms_ac, "V");
    case "Vtop": return eng(m.vtop, "V");
    case "Vbase": return eng(m.vbase, "V");
    case "Vampl": return eng(m.vampl, "V");
    case "Freq": return m.has_timing ? eng(m.freq, "Hz") : "—";
    case "Period": return m.has_timing ? eng(m.period, "s") : "—";
    case "Duty": return m.has_timing ? m.duty.toFixed(1) + " %" : "—";
    case "Rise": return m.rise_s > 0 ? eng(m.rise_s, "s") : "—";
    case "Fall": return m.fall_s > 0 ? eng(m.fall_s, "s") : "—";
    case "+Width": return m.pos_width_s > 0 ? eng(m.pos_width_s, "s") : "—";
    case "-Width": return m.neg_width_s > 0 ? eng(m.neg_width_s, "s") : "—";
    case "Overshoot": return measShoots(m) ? m.overshoot.toFixed(1) + " %" : "—";
    case "Preshoot": return measShoots(m) ? m.preshoot.toFixed(1) + " %" : "—";
  }
  return "—";
}

// TRLC-LINKS: REQ-DSO-125
function bodeColors() {
  return { grid: GRIDCOL, axis: AXISCOL, mag: C1COL, phase: C2COL, text: DIMCOL };
}

// TRLC-LINKS: REQ-DSO-125
function bodeStatus(m) { if (m !== undefined) $("bodeStats").textContent = m; }

// TRLC-LINKS: REQ-DSO-068
function spgStatus(m) { if (m !== undefined) $("spgStats").textContent = m; }

// TRLC-LINKS: REQ-DSO-068
function spgEnsure() {
  if (!spg.sg) { spg.sg = sgNew(400, 200); spg.sg.floorDb = +$("spgFloor").value || -60; } // chosen before it was first shown
  return spg.sg;
}

// SPECTRUM draws its spectrogram and Bode views on the scope canvas itself, so
// they get the large pane (and maximize) like the FFT. The plot routines take
// CSS pixels; a dpr scale keeps their text crisp and the right size on HiDPI.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-216
function drawSpgMain() {
  ctx.save(); ctx.scale(dpr, dpr);
  sgBlit(ctx, CW / dpr, CH / dpr, spg.sg, DIMCOL);
  ctx.restore();
}
// TRLC-LINKS: REQ-DSO-125, REQ-DSO-216
function drawBodeMain() {
  ctx.save(); ctx.scale(dpr, dpr);
  bodeDraw(ctx, CW / dpr, CH / dpr, bode.pts || { freq: [], gain_db: [], phase_deg: [] }, bodeColors());
  ctx.restore();
}

// TRLC-LINKS: REQ-DSO-068
function spgPushCurrent() {
  // the FFT's source and transform (fftReduce): the spectrum frame while the
  // spectrogram is shown, as the LCD's waterfall
  const f = fftUseRaw() ? fftRaw : frame;
  if (!spg.armed || !f || typeof spectrum !== "function") return;
  if (f.seq === spg.lastSeq || f.is_env) return;
  const src = capturedPart(f, spg.ch);
  if (!src || src.length < 32) return;
  spg.lastSeq = f.seq;
  const g = gapFill(f.peak_detect ? pairMids(src) : src);
  // a row per stretch of the record, as the scope's waterfall (oldest first,
  // so the newest lands on top)
  const rows = g ? fftRows(g, peakNyq(), f.bandwidth_hz || 0, FFT_MAX, fftWin, f.droop_hz || 0) : [];
  if (!rows.length) return;
  const sg = spgEnsure();
  for (const s of rows) sgPushRow(sg, s.mags, s.half, s.peak, s.nyq);
}

// spgRender repaints the waterfall when SPECTRUM shows it (on the scope canvas).
// TRLC-LINKS: REQ-DSO-068
function spgRender() { if (view.mode === "SPG") scheduleRender(); }

// ==== wiring ====

// ---- Bode + spectrogram wiring ----


// bodeRenderNow fetches the accumulated response into bode.pts and repaints the
// Bode view when it is shown. Returns the point count.
// TRLC-LINKS: REQ-DSO-125
async function bodeRenderNow() {
  if (typeof bodeDraw !== "function") return 0;
  let pts = { freq: [], gain_db: [], phase_deg: [] };
  const asked = bode.asked = (bode.asked || 0) + 1;
  try { const r = await (await fetch("/api/bode", within(STATUS_WAIT_MS))).json(); if (r.ok) pts = r; } catch (e) { pts = bode.pts || pts; } // no answer: the points held stand
  if (asked !== bode.asked) return (bode.pts && bode.pts.n) || 0; // asked again since: that answer is the newer
  bode.pts = pts;
  if (view.mode === "BODE") scheduleRender();
  if (typeof specOnBode === "function") specOnBode(pts);
  return pts.n || 0;
}

// bodeSend sends the Bode state and channels as this page shows them; pend (what
// was picked here) is shown until the write is answered and a status asked for
// after that says what the scope has: an earlier one still has the old state,
// however long the answer took.
// TRLC-LINKS: REQ-DSO-125, REQ-DSO-301
function bodeSend(pend, ref, dut) {
  pend.until = Infinity;
  // /api/set bodemode carries ref/dut in lo/hi
  sendBody({ control: "bodemode", value: bode.armed ? 1 : 0, lo: ref, hi: dut })
    .then((r) => { pend.until = r && r.ok === false ? 0 : Date.now() + 1500; });
}
// TRLC-LINKS: REQ-DSO-125
function bodePending(p) { return statusAsked < p.until; }
// TRLC-LINKS: REQ-DSO-125
$("bodeArm").onclick = () => {
  bode.armed = !bode.armed;
  bode.pending = { armed: bode.armed };
  $("bodeArm").classList.toggle("on", bode.armed);
  $("bodeArm").textContent = bode.armed ? "Stop" : "Arm";
  const ref = +$("bodeRef").value || 0, dut = +$("bodeDut").value || 0;
  if (ref === dut) { bodeStatus("REF and DUT must be different channels"); }
  bodeSend(bode.pending, ref, dut);
  bodeStatus(bode.armed ? "armed — sweep the source frequency to add points" : "stopped");
};
// TRLC-LINKS: REQ-DSO-125
$("bodeClear").onclick = () => {
  send("bodeclear", 0).then(bodeRenderNow);
  bodeStatus(bode.armed ? "cleared — sweeping" : "cleared");
};
// The channels are the scope's (its VIEW tab's Bode REF / DUT rows show them):
// a change goes there armed or not, and picking the other's channel swaps the
// two, as on the scope.
// TRLC-LINKS: REQ-DSO-125
for (const id of ["bodeRef", "bodeDut"]) $(id).onchange = () => {
  let ref = +$("bodeRef").value || 0, dut = +$("bodeDut").value || 0;
  if (ref === dut) {
    if (id === "bodeRef") dut = bode.ch[0]; else ref = bode.ch[1];
    $("bodeRef").value = String(ref); $("bodeDut").value = String(dut);
  }
  bode.ch = [ref, dut];
  bode.pendingCh = { ref, dut };
  bodeSend(bode.pendingCh, ref, dut);
};
// bodeFollow shows the scope's own Bode state: armed (its Bode view arms it
// too) and the channels set on the scope or the phone.
// TRLC-LINKS: REQ-DSO-125
function bodeFollow() {
  const armed = st.bode_mode > 0;
  // a click is shown until the scope's status agrees with it: the status read
  // before it would undo it for a poll
  if (bode.pending) {
    if (armed !== bode.pending.armed && bodePending(bode.pending)) return;
    bode.pending = null;
  }
  if (armed !== bode.armed) {
    bode.armed = armed;
    $("bodeArm").classList.toggle("on", armed);
    $("bodeArm").textContent = armed ? "Stop" : "Arm";
  }
  // the channels picked here alike (the other selector, swapped, had no
  // focus, and ARM would send what it shows)
  const pc = bode.pendingCh;
  if (pc) {
    if (!(st.bode_ref === pc.ref && st.bode_dut === pc.dut) && bodePending(pc)) return;
    bode.pendingCh = null;
  }
  [st.bode_ref, st.bode_dut].forEach((v, i) => {
    const el = $(i ? "bodeDut" : "bodeRef");
    if (!Number.isInteger(v) || held(el)) return;
    if (el.value !== String(v)) el.value = String(v);
    bode.ch[i] = v;
  });
}
// 1 Hz: refresh the curve + the live-point readout while armed (or non-empty),
// and whenever the Bode view is shown.
setInterval(async () => {
  if (!st) return;
  bodeFollow();
  const active = st.bode_mode > 0 || (st.bode_points || 0) > 0 || bode.armed;
  if (!active && view.mode !== "BODE") return;
  const n = await bodeRenderNow();
  if (!active) return;
  let line = `${n || 0} points`;
  if (st.bode_mode > 0) {
    line = st.bode_valid
      ? `live: ${eng(st.bode_freq_hz, "Hz", 3)} · ${st.bode_gain_db.toFixed(2)} dB · ${st.bode_phase_deg.toFixed(1)}° — ${n || 0} pts`
      : `armed — ${st.bode_why || "no single-frequency lock yet"} (${n || 0} pts)`;
  }
  bodeStatus(line);
}, 1000);

// TRLC-LINKS: REQ-DSO-068
$("spgArm").onclick = () => {
  spg.armed = !spg.armed;
  $("spgArm").classList.toggle("on", spg.armed);
  $("spgArm").textContent = spg.armed ? "Stop" : "Arm";
  if (spg.armed) spgEnsure();
  spgStatus(spg.armed ? "armed — building the waterfall from each capture" : "stopped");
};
// TRLC-LINKS: REQ-DSO-068
$("spgClear").onclick = () => { if (spg.sg) sgClear(spg.sg); spgRender(); spgStatus(spg.armed ? "cleared — building" : "cleared"); };
// TRLC-LINKS: REQ-DSO-068
$("spgCh").onchange = () => { const n = +$("spgCh").value | 0; spg.ch = chanNums().includes(n) ? n : 1; spg.lastSeq = -1; if (spg.sg) sgClear(spg.sg); spgRender(); };
// TRLC-LINKS: REQ-DSO-068
$("spgFloor").onchange = () => { if (spg.sg) spg.sg.floorDb = +$("spgFloor").value || -60; };
// push + render on a fast tick so the waterfall scrolls at ~frame rate
setInterval(() => {
  if (!spg.armed && (!spg.sg || spg.sg.rows === 0)) return;
  spgPushCurrent();
  spgRender();
  if (spg.armed) spgStatus(`waterfall live · ${spg.sg ? spg.sg.rows : 0} rows · span 0 – ${eng(displayNyq(), "Hz", 3)}`);
}, 80);
