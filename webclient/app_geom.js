// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_geom.js — viewport/window/nav geometry + marker/zoom math (classic script; shares app.js globals).

"use strict";
// Gate markers are stored EDGE-RELATIVE: srGate.a/b are a record-fraction OFFSET
// from the trigger edge, not an absolute record fraction. The served raw record is
// not phase-stable and the display re-centres on the edge every frame, so an
// absolute fraction would slide ~1 screen/frame; anchoring to the edge pins a
// marker to its feature. srEdgeAnchor is the current frame's edge (record fraction,
// 0.5 when free-run); srGateRF maps a stored offset to THIS frame's record fraction.
// TRLC-LINKS: REQ-DSO-202
function srEdgeAnchor() { return (frame && frame.edge_frac >= 0) ? frame.edge_frac : 0.5; }
// TRLC-LINKS: REQ-DSO-202
function srGateRF(off) { return off + srEdgeAnchor(); }

// TRLC-LINKS: REQ-DSO-202
function srGateDefaultFromView() {
  const w = view.win, s = w.b - w.a, anchor = srEdgeAnchor();
  // fallback: inset from the visible edges so both handles are easy to grab.
  // Stored EDGE-RELATIVE (record fraction minus the edge anchor), like all markers.
  srGate.a = w.a + 0.1 * s - anchor; srGate.b = w.a + 0.9 * s - anchor;
  const f = frame;
  if (!f || !f.cols || f.is_env) return;
  // Propose on the channel that will drive the matching: the one selected, or
  // (both) the trigger-source channel — the one the user is triggering on.
  const sel = +$("srCh").value || 0;
  const ch = chanArr(f, sel || trigChan());
  if (!ch) return;
  // Visible slice, clamped to the record: the deep home window can now run past
  // the record ends (blank margin, no samples), so view.win maps outside [0,1].
  let lo = Math.max(0, Math.round(w.a * (f.cols - 1)));
  let hi = Math.min(f.cols, Math.round(w.b * (f.cols - 1)) + 1);
  if (hi - lo < 32) return;
  const slice = Float32Array.from(ch.subarray(lo, hi));
  // Propose the ACTIVE region of the view (no trigger-edge exclusion — if the
  // edge is the interesting thing on screen, that's what gets marked), narrowed
  // to one period when clearly periodic. srBuildTemplate/srDetectPeriod are the
  // same primitives the engine's auto path uses.
  const act = (typeof srBuildTemplate === "function") ? srBuildTemplate(slice, slice.length, -1, slice.length) : null;
  if (!act) return;
  let gLo = act.lo, gHi = act.hi + 1;
  if (typeof srDetectPeriod === "function") {
    const p = srDetectPeriod(slice, gLo, gHi);
    if (p >= 16 && p < gHi - gLo) gHi = gLo + p;
  }
  if (gHi - gLo < 8) return;
  srGate.a = (lo + gLo) / (f.cols - 1) - anchor;
  srGate.b = (lo + gHi) / (f.cols - 1) - anchor;
}

// The ONE column<->pixel mapping: traces, overlays and decode all go through it,
// so they stay aligned at any zoom. At win={0,1} it is i/(n-1)*(CW-1).
// TRLC-LINKS: REQ-DSO-202
function xForCol(i, n) { const w = view.win; return (i / (n - 1) - w.a) / (w.b - w.a) * (CW - 1); }

// TRLC-LINKS: REQ-DSO-202
function fracForX(xpx) { const w = view.win; return w.a + (xpx / (CW - 1)) * (w.b - w.a); }

// TRLC-LINKS: REQ-DSO-202
function navFrac(ev) { const r = nav.getBoundingClientRect(); return Math.max(0, Math.min(1, (ev.clientX - r.left) / r.width)); }

// TRLC-LINKS: REQ-DSO-202
function navY(code, zoom) { zoom = zoom || 1; return NH * (1 - (128 + (code - 128) * zoom) / 255); }

// TRLC-LINKS: REQ-DSO-202
function setWin(a, b) {
  if (a !== view.win.a || b !== view.win.b) clearPersist(); // the traces kept are of the window before
  view.win.a = a; view.win.b = b; scheduleRender();
}

// homeSpan: one acquisition screen = DIVX divisions of the HARDWARE time/div, as
// a fraction of the served record — so the home view (zoom 1) shows exactly the
// hardware timebase and the grid reads tdiv_s/div (what the knob/dropdown says).
// Deep memory holds more than one screen, so at fast HW timebases the record's
// WinCols display window is only a zoomed-in slice of it; this uses enough of the
// record to fill a full HW screen. Clamps to the whole record for a short capture.
// TRLC-LINKS: REQ-DSO-202
function homeSpan(f) {
  if (!f) return 1;
  if (f.tdiv_s > 0 && f.col_span_s > 0) return Math.min(1, DIVX * f.tdiv_s / f.col_span_s);
  return (f.win_frac > 0 && f.win_frac <= 1) ? f.win_frac : 1;
}

// The "home" window: the trigger-centered HARDWARE-timebase screen (grid =
// tdiv_s/div), including stopped captures. Full SRAM recall must not silently
// zoom out; the rest of the record remains accessible through navigation.
// TRLC-LINKS: REQ-DSO-202
function homeWindow(f) {
  if (!f) return { a: 0, b: 1 };
  let wf = homeSpan(f);
  if (f.is_env) wf = 1;
  const pf = (st && Number.isFinite(st.trig_pos_frac) && st.trig_pos_frac >= 0 && st.trig_pos_frac <= 1) ? st.trig_pos_frac : 0.5;
  const c = (f.edge_frac >= 0) ? f.edge_frac : 0.5; // matches server window() when EdgeX<0
  let a = c - wf * pf, b = c + wf * (1 - pf);
  // DEEP record with a real edge: keep the edge EXACTLY at posFrac and let the
  // window run past the record ends (blank margin, like the LCD) — do NOT clamp
  // it back into the record. The raw record is not phase-stable, so the edge is
  // the anchor; clamping would slide the edge off-centre when it sits near a
  // record end and make the trace jitter as the (multi-period) edge wanders.
  const deep = f.win_frac > 0 && f.win_frac < 1 && !f.is_env && f.edge_frac >= 0 && !(st && !st.running);
  if (!deep) {
    const span = Math.min(1, b - a);
    if (a < 0) { a = 0; b = span; } else if (b > 1) { b = 1; a = 1 - span; }
  }
  return { a, b };
}

// gridStepS is the time (s) one drawn division stands for: the hardware
// time/div at home; zoomed, that timebase over 1, 2 or 5 decades so the view
// keeps about ten divisions with round labels.
// TRLC-LINKS: REQ-DSO-202, REQ-DSO-310
function gridStepS(f) {
  const td = f && f.tdiv_s, span = (view.win.b - view.win.a) * ((f && f.col_span_s) || 0);
  if (!(td > 0) || !(span > 0)) return 0;
  const r = span / (DIVX * td); // screens of the hardware timebase shown
  if (Math.abs(r - 1) < 0.02) return td;
  const dec = Math.pow(10, Math.floor(Math.log10(r))), m = r / dec;
  return td * dec * (m < 1.15 ? 1 : m < 2.3 ? 2 : m < 5.75 ? 5 : 10);
}

// frameLen is how many values each trace of frame f holds: of the first
// channel it carries, C1 off or not; 0 for none.
// TRLC-LINKS: REQ-DSO-202
function frameLen(f) {
  if (f) for (const n of chanNums()) { const a = f["c" + n]; if (a && a.length) return a.length; }
  return 0;
}

// TRLC-LINKS: REQ-DSO-202
function goHome() { if (frame) { const h = homeWindow(frame); view.win.a = h.a; view.win.b = h.b; } view.vwin.a = 0; view.vwin.b = 1; userZoomed = false; clearPersist(); redraw(); }

// Acquisition signature: a change (band/env/depth/run-state) re-homes the window.
// TRLC-LINKS: REQ-DSO-202
function acqSig(f) { return (f.is_env ? "E" : "") + ":" + frameLen(f) + ":" + ((st && st.running) ? "R" : "S"); }

// winRange returns the column index range [iLo,iHi] visible in view.win (a small
// margin so segments enter/exit cleanly). Iterating only these is also faster
// when zoomed in.
// TRLC-LINKS: REQ-DSO-202
function winRange(n) {
  const w = view.win;
  return [Math.max(0, Math.floor(w.a * (n - 1)) - 1), Math.min(n - 1, Math.ceil(w.b * (n - 1)) + 1)];
}

// ---- cursor dragging ----
// TRLC-LINKS: REQ-DSO-202
function ptToNorm(ev) {
  const r = scope.getBoundingClientRect();
  return { x: (ev.clientX - r.left) / r.width, y: (ev.clientY - r.top) / r.height };
}

// levelKnown reports whether the scope says its trigger level.
// TRLC-LINKS: REQ-DSO-202
function levelKnown() { return !!st && Number.isFinite(st.trig_volts); }

// TRLC-LINKS: REQ-DSO-202
function markerHit(p) {
  if (!st || view.mode !== "YT" || !frame) return null;
  // The badges' lines are taken hold of near the margin they stand in: the
  // level on its source's side, a channel's ground on its own; the nearest wins.
  const side = p.x < 0.13 ? 0 : p.x > 0.85 ? 1 : -1;
  if (side < 0) return null;
  let best = null, d = 0.06;
  if (levelKnown() && chanSide(trigChan()) === side) {
    const e = Math.abs(p.y - levelY(st.trig_volts) / CH);
    if (e < d) { best = { kind: "level" }; d = e; }
  }
  for (const n of chanNums()) {
    if (chanSide(n) !== side || !view["c" + n] || !frame["vpc" + n]) continue;
    const zoom = chanZoom(n), vpc = frame["vpc" + n];
    const e = Math.abs(p.y - yFor(chanCode(n, 128 + (frame["off" + n + "_v"] || 0) / vpc), zoom) / CH);
    if (e < d) { best = { kind: "off" + n, vpc, zoom }; d = e; }
  }
  return best;
}

// TRLC-LINKS: REQ-DSO-202
function moveMarker(ev) {
  const cy = Math.max(0, Math.min(1, ptToNorm(ev).y));
  if (mk.kind === "level") {
    mk.v = levelAt(cy); // top of screen = higher level = up
  } else mk.v = (chanCode(+mk.kind.slice(3), codeAtY(cy, mk.zoom)) - 128) * mk.vpc;
  markShow();
  scheduleRender();
}

// markShow puts the value a marker is dragged to into the status and its
// control: while the drag lasts, a status read has the scope's old one.
// TRLC-LINKS: REQ-DSO-202
function markShow() {
  if (!mk || mk.v === undefined) return;
  const ctl = mk.kind === "level" ? "lvl" : mk.kind;
  st[mk.kind === "level" ? "trig_volts" : mk.kind + "_v"] = mk.v;
  $(ctl).value = mk.v; $(ctl + "v").textContent = eng(mk.v, "V");
}

// TRLC-LINKS: REQ-DSO-202
function commitMarker() {
  if (mk.v === undefined) return; // taken hold of, not moved
  if (mk.kind === "level") sendTrigLevel(mk.v);
  else { const ch = +mk.kind.slice(3); sendChan("offset", ch, mk.v / probeOf(ch)); }
}

// TRLC-LINKS: REQ-DSO-202
function boxRect() {
  const r = scope.getBoundingClientRect();
  const x0 = (Math.min(boxZoom.sx, boxZoom.ex) - r.left) / r.width;
  const x1 = (Math.max(boxZoom.sx, boxZoom.ex) - r.left) / r.width;
  const y0 = (Math.min(boxZoom.sy, boxZoom.ey) - r.top) / r.height;
  const y1 = (Math.max(boxZoom.sy, boxZoom.ey) - r.top) / r.height;
  const wpx = Math.abs(boxZoom.ex - boxZoom.sx), hpx = Math.abs(boxZoom.ey - boxZoom.sy);
  return { x0: Math.max(0, x0), x1: Math.min(1, x1), y0: Math.max(0, y0), y1: Math.min(1, y1), wpx, hpx };
}

// TRLC-LINKS: REQ-DSO-202
function applyBoxZoom() {
  const b = boxRect();
  if (view.mode === "FFT") {
    if (b.wpx < 12) return;
    const fw = view.fwin, span = fw.b - fw.a;
    const na = fw.a + b.x0 * span, nb = fw.a + b.x1 * span;
    if (nb - na > 1e-6) { view.fwin.a = na; view.fwin.b = nb; }
    return;
  }
  const w = view.win, hspan = w.b - w.a;
  if (b.wpx >= 12) {
    const na = w.a + b.x0 * hspan, nb = w.a + b.x1 * hspan;
    if (nb - na >= MINSPAN * 0.01) { view.win.a = na; view.win.b = nb; }
  }
  if (b.hpx >= 12) {
    const vw = view.vwin, vspan = vw.b - vw.a;
    // screen y grows downward; vwin is bottom→top
    const k = CH / plotH(); // the box is of the canvas; the plot ends above a decode lane
    const na = vw.a + (1 - Math.min(1, b.y1 * k)) * vspan, nb = vw.a + (1 - Math.min(1, b.y0 * k)) * vspan;
    if (nb - na > 1e-4) { view.vwin.a = na; view.vwin.b = nb; }
  }
  userZoomed = true;
  clearPersist();
}

// TRLC-LINKS: REQ-DSO-202
function moveCursor(ev) {
  const p = ptToNorm(ev);
  // TRLC-LINKS: REQ-DSO-202
  const clamp = x => Math.max(0, Math.min(1, x));
  if (cur.drag[0] === "t") cur[cur.drag] = clamp(p.x); else cur[cur.drag] = Math.min(clamp(p.y), plotH() / CH);
  curAnchor(cur.drag); // Y-T: the cursor now keeps this time or level
  scheduleRender();
}

// moveSrGate maps the pointer's canvas-x into a RECORD fraction (so the marker
// stays on the signal through zoom) and updates the dragged gate edge.
// TRLC-LINKS: REQ-DSO-202
function moveSrGate(ev) {
  const px = ptToNorm(ev).x, span = view.win.b - view.win.a;
  // Record fraction under the pointer, clamped onto the record, stored EDGE-RELATIVE
  // (minus the edge anchor) so the marker tracks the trigger-locked trace, not a
  // fixed sample. Recomputed per move: the same screen x maps to the same offset
  // whichever frame's edge is current, so the marker stays under the pointer.
  const rf = Math.max(0, Math.min(1, view.win.a + px * span));
  srGate[srGate.drag] = rf - srEdgeAnchor();
  srGate.placed = true; // user-positioned: gate toggles must not auto-replace it
  scheduleRender();
}

// Wheel over the scope: zoom about the cursor (Y-T only). Anchors the record
// fraction under the pointer so it stays put as the span grows/shrinks.
// TRLC-LINKS: REQ-DSO-202
function panWin(dir) {
  userZoomed = true;
  const w = view.win, span = w.b - w.a;
  const na = Math.max(0, Math.min(1 - span, w.a + span * 0.15 * dir));
  setWin(na, na + span);
}

// TRLC-LINKS: REQ-DSO-202
function stepTdiv(dir) {
  const sel = $("tdiv");
  if (!sel.options.length) return;
  if (stepAfterAutoset(() => stepTdiv(dir))) return;
  const i = Math.max(0, Math.min(sel.options.length - 1, sel.selectedIndex + dir));
  if (i !== sel.selectedIndex) { sel.selectedIndex = i; send("tdiv", +sel.value); }
}

// nearest ladder value to a target (time/div, V/div).
// TRLC-LINKS: REQ-DSO-202
function nearestLadder(target, list) {
  let best = list[0], bd = Infinity;
  for (const v of list) { const d = Math.abs(v - target); if (d < bd) { bd = d; best = v; } }
  return best;
}

