// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_draw.js — Y-T/X-Y trace, grid, math, refs, cursors drawing (classic script; shares app.js globals).

"use strict";
// Clear the afterglow accumulation buffer (the WebGL persistence framebuffer).
// Called on view/zoom/scale changes so stale trails don't linger.
// TRLC-LINKS: REQ-DSO-071
function clearPersist() { if (GLR) GLR.persistClear(); }

// ---- drawing ----
// DEC_LANE_PX is the decode lane's height (CSS px) under the Y-T plot.
const DEC_LANE_PX = 30;

// decLaneOn reports whether the Y-T plot has the decode lane under it: a
// protocol decoded, in Y-T, as the LCD's decode strip.
// TRLC-LINKS: REQ-DSO-207
function decLaneOn() {
  return view.mode === "YT" && typeof dcfg !== "undefined" && dcfg.proto !== "off";
}

// plotH is the Y-T plot's height in canvas px: the canvas less the decode
// lane while one shows, so the eight divisions end above the decoded bytes
// and no trace, marker or cursor lies under them (the LCD's plot ends above
// its decode strip alike).
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-207
function plotH() {
  return decLaneOn() ? Math.max(CH - DEC_LANE_PX * dpr, CH / 2) : CH;
}

// TRLC-LINKS: REQ-DSO-071
function drawGrid(g) {
  g.fillStyle = ink("plot"); g.fillRect(0, 0, CW, CH);
  g.strokeStyle = GRIDCOL; g.lineWidth = dpr;
  const PH = plotH();
  // TRLC-LINKS: REQ-DSO-071
  const vline = xf => { const px = Math.round(xf) + .5; g.beginPath(); g.moveTo(px, 0); g.lineTo(px, PH); g.stroke(); };
  // Vertical (TIME) divisions. In Y-T the lines are anchored to the trigger,
  // one a hardware division at home and a round fraction of it zoomed
  // (gridStepS), so there are always about ten; the toolbar names the view's
  // own scale apart from the hardware's. FFT/X-Y/no-frame keep the fixed DIVX
  // graticule.
  const w = view.win, span = w.b - w.a;
  let drewTime = false;
  if (view.mode === "YT" && frame && frame.tdiv_s > 0 && frame.col_span_s > 0 && span > 0) {
    const dtFrac = gridStepS(frame) / frame.col_span_s;            // one division as a record fraction
    const anchor = (frame.edge_frac >= 0) ? frame.edge_frac : 0.5; // the trigger
    const nLo = Math.ceil((w.a - anchor) / dtFrac), nHi = Math.floor((w.b - anchor) / dtFrac);
    if (nHi - nLo <= 400) { for (let n = nLo; n <= nHi; n++) vline((anchor + n * dtFrac - w.a) / span * (CW - 1)); drewTime = true; }
  }
  if (view.mode === "FFT") { // round frequencies, as the ruler under the plot
    const nyq = displayNyq(), f0 = view.fwin.a * nyq, f1 = view.fwin.b * nyq, step = freqStep(f1 - f0);
    if (step > 0) for (let i = Math.ceil(f0 / step); i * step < f1; i++) vline((i * step - f0) / (f1 - f0) * (CW - 1));
    drewTime = true;
  }
  if (!drewTime) for (let i = 1; i < DIVX; i++) vline(i * CW / DIVX);
  const sub = gridSubV();
  for (let i = 1; i < DIVY * sub; i++) { // one line per 25 codes, mapped through the voltage window
    const y = Math.round(yFor(128 + (i / sub - DIVY / 2) * 25, 1)) + .5;
    if (y < 0 || y > PH) continue;
    g.beginPath(); g.moveTo(0, y); g.lineTo(CW, y); g.stroke();
  }
  if (PH < CH) { const y = Math.round(PH) - .5; g.beginPath(); g.moveTo(0, y); g.lineTo(CW, y); g.stroke(); } // the plot's bottom edge
  if (view.mode === "FFT") return;
  g.strokeStyle = AXISCOL;
  const yMid = yFor(128, 1);                                        // code-128 (0 V) reference
  if (yMid >= 0 && yMid <= PH) { g.beginPath(); g.moveTo(0, yMid); g.lineTo(CW, yMid); g.stroke(); }
  // minor ticks: five a division along the centre line (the design's graticule)
  if (yMid < 0 || yMid > PH) return;
  g.strokeStyle = GRIDMINOR;
  const tk = 2.5 * dpr;
  g.beginPath();
  for (let i = 1; i < DIVX * 5; i++) if (i % 5) { const x = Math.round(i * CW / (DIVX * 5)) + .5; g.moveTo(x, yMid - tk); g.lineTo(x, yMid + tk); }
  g.stroke();
}

// gridSubV is the parts a voltage division is drawn in: one, or a round number
// of them once the voltage zoom shows fewer than two whole divisions, so the
// graticule and the volt axes always have lines to read from.
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-308
function gridSubV() {
  const divs = DIVY * (view.vwin.b - view.vwin.a);
  if (!(divs > 0) || divs >= 2) return 1;
  const p = 10 ** Math.floor(Math.log10(2 / divs));
  return p * [1, 2, 5, 10].find((m) => m * p * divs >= 2);
}

// yFor maps a code to a screen y through the VOLTAGE window (vwin) — box
// zoom narrows vwin so a stack's sub-code detail becomes visible.
// TRLC-LINKS: REQ-DSO-202
function yFor(code, zoom) {
  zoom = zoom || 1;
  const v01 = 0.5 + (code - 128) * zoom / 200; // 0=bottom .. 1=top of full scale
  const w = view.vwin;
  return plotH() * (1 - (v01 - w.a) / (w.b - w.a));
}

// codeAtY inverts yFor for interactions (marker drags, shift+click): cy is
// the pointer's screen fraction (0=top), zoom the channel detent zoom.
// TRLC-LINKS: REQ-DSO-202
function codeAtY(cy, zoom) {
  zoom = zoom || 1;
  const w = view.vwin;
  const v01 = w.a + (1 - cy * CH / plotH()) * (w.b - w.a); // cy is of the canvas, the plot ends above a decode lane
  return 128 + (v01 - 0.5) * 200 / zoom;
}

// dispKeep notes with the live frame how the scope shows its channels: the
// magnification of the 2 and 5 mV/div detents and the inversion. A held frame
// is drawn and exported with its own, whatever the scope is set to since: its
// volts a code are its own too.
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-305
function dispKeep() {
  if (!frame || !st || frozen || (typeof shell !== "undefined" && shell.stale)) return;
  const d = frame.disp || (frame.disp = {});
  for (const n of chanNums()) for (const k of ["zoom", "inv", "probe"]) d[k + n] = st[k + n];
}
// chanDisp is the status' field k ("probe1") for the picture shown: the held
// frame's own, else the scope's.
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-305
function chanDisp(k) { const d = frozen && frame && frame.disp || st; return d ? d[k] : undefined; }
// chanZoom and chanInv are channel n's magnification and inversion as drawn.
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-305
function chanZoom(n) { return chanDisp("zoom" + n) || 1; }
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-305
function chanInv(n) { return !!chanDisp("inv" + n); }
// chanCode is where channel n draws code, and back: an inverted trace is
// mirrored about the centre, and what marks it (its zero, the trigger level)
// with it.
// TRLC-LINKS: REQ-DSO-071
function chanCode(n, code) { return chanInv(n) ? 255 - code : code; }
// shownVolts is volts v of channel n's record as the screen shows them, and back.
// TRLC-LINKS: REQ-DSO-071
function shownVolts(n, v) { return chanInv(n) ? 0 - v : v; }

// levelY is the screen y of a trigger level of volts at the probe tip, on the
// source channel's trace as drawn: with its offset and its detent's zoom (2
// and 5 mV/div are zooms of the 10 mV range); levelAt inverts it for the
// pointer (cy the canvas fraction). The level of a channel drawn upside down is
// in the volts shown.
// TRLC-LINKS: REQ-DSO-204
function levelY(volts) {
  const n = trigChan(), vpc = (frame && frame["vpc" + n]) || 1 / 25, off = (frame && frame["off" + n + "_v"]) || 0;
  return yFor(chanCode(n, 128 + (shownVolts(n, volts) + off) / vpc), chanZoom(n));
}
// TRLC-LINKS: REQ-DSO-204
function levelAt(cy) {
  const n = trigChan(), vpc = (frame && frame["vpc" + n]) || 1 / 25, off = (frame && frame["off" + n + "_v"]) || 0;
  return shownVolts(n, (chanCode(n, codeAtY(cy, chanZoom(n))) - 128) * vpc - off);
}

// inv (optional): display-level trace invert (SCPI Cn:INVS, st.inv1/st.inv2 —
// the SCPI shadow is the truth). Mirrors the RENDERED code about the display
// centre (127.5): v' = 255 − v, byte-identical to the LCD's invertCodes.
// All that is seen follows: math, X-Y, the overview, cursors, zones and
// measurements are of the volts shown. The served codes and the bus decoder
// keep the acquired polarity. Gap sentinels (-1) pass through untouched.
// TRLC-LINKS: REQ-DSO-071
function drawTrace(g, cols, color, zoom, inv) {
  if (!cols || !cols.length) return;
  g.strokeStyle = color; g.lineWidth = 1.6 * dpr; g.lineJoin = "round";
  const n = cols.length, [iLo, iHi] = winRange(n);
  if (iHi - iLo > 4 * CW) {
    // DENSE view (superres stacks reach 1.3M points; deep records zoomed
    // out): a lineTo per sample janks the canvas, so draw the min/max
    // envelope per pixel column instead — what a scope raster really shows.
    g.beginPath();
    let pen = false;
    for (let px = 0; px < CW; px++) {
      const a = Math.max(iLo, Math.ceil(fracForX(px) * (n - 1)));
      const b = Math.min(iHi, Math.ceil(fracForX(px + 1) * (n - 1)) - 1);
      // the column's extremes of the stored codes; inverted, those swap
      // (255 - min is the max): no invert a sample
      let lo = Infinity, hi = -Infinity;
      for (let i = a; i <= b; i++) {
        const v = cols[i];
        if (v < 0) continue;
        if (v < lo) lo = v;
        if (v > hi) hi = v;
      }
      if (inv && hi >= lo) { const t = lo; lo = 255 - hi; hi = 255 - t; }
      if (hi < lo) { pen = false; continue; }
      const y1 = yFor(hi, zoom), y2 = yFor(lo, zoom);
      if (pen) g.lineTo(px, y1); else g.moveTo(px, y1);
      g.lineTo(px, y2);
      pen = true;
    }
    g.stroke();
    return;
  }
  g.beginPath(); let pen = false;
  for (let i = iLo; i <= iHi; i++) {
    let v = cols[i];
    if (v < 0) { pen = false; continue; }
    if (inv) v = 255 - v;
    pen = plotLine(g, pen, xForCol(i, n), yFor(v, zoom));
  }
  g.stroke();
}

// plotLine goes on to (x, y) from pen, the point before ([x, y], or false
// after a gap), and answers the new one. What lies above or below the plot is
// cut at its edge: a steep edge between two points off a magnified plot runs
// across it.
// TRLC-LINKS: REQ-DSO-071
function plotLine(g, pen, x, y) {
  const lo = -4, hi = plotH() + 4;
  // TRLC-LINKS: REQ-DSO-071
  const inside = (v) => v >= lo && v <= hi;
  if (!pen) { if (inside(y)) g.moveTo(x, y); return [x, y]; }
  const [x0, y0] = pen;
  if ((y0 < lo && y < lo) || (y0 > hi && y > hi)) return [x, y];
  // TRLC-LINKS: REQ-DSO-071
  const at = (v) => { const e = Math.max(lo, Math.min(hi, v)); return [y === y0 ? x : x0 + (x - x0) * (e - y0) / (y - y0), e]; };
  if (!inside(y0)) g.moveTo(...at(y0));
  if (inside(y)) g.lineTo(x, y); else g.lineTo(...at(y));
  return [x, y];
}

// viewCovers is whether frame f's view window (vc1/vc2: the zoom's stretch
// read again at full detail, its first value at view_a of the served array
// and its last at view_b) covers the shown window.
// TRLC-LINKS: REQ-DSO-071
function viewCovers(f) {
  if (!f || !f.vc1 || !f.vc2 || f.vc1.length < 2 || !(f.view_b > f.view_a)) return false;
  const w = view.win, tol = (w.b - w.a) / 100;
  return f.view_a <= w.a + tol && f.view_b >= w.b - tol;
}

// drawViewTrace draws a view window's values (first at a, last at b of the
// served array) with drawTrace, the shown window put in the view's own
// fractions for the call.
// TRLC-LINKS: REQ-DSO-071
function drawViewTrace(g, vals, a, b, color, zoom, inv) {
  const w = view.win, wa = w.a, wb = w.b, s = b - a;
  w.a = (wa - a) / s; w.b = (wb - a) / s;
  try { drawTrace(g, vals, color, zoom, inv); } finally { w.a = wa; w.b = wb; }
}

// TRLC-LINKS: REQ-DSO-071
function drawEnv(g, mn, mx, color, zoom, inv) {
  if (!mn || !mx) return;
  zoom = zoom || 1; g.fillStyle = color; g.globalAlpha = .8;
  const n = mn.length, [iLo, iHi] = winRange(n);
  const sx = Math.max(1, (CW) / ((view.win.b - view.win.a) * n));
  for (let c = iLo; c <= iHi; c++) {
    // INVS mirrors the band: top code = inv(min), bottom code = inv(max).
    const vt = inv ? 255 - mn[c] : mx[c], vb = inv ? 255 - mx[c] : mn[c];
    const yt = yFor(vt, zoom), yb = yFor(vb, zoom);
    g.fillRect(xForCol(c, n), yt, sx, Math.max(1, yb - yt));
  }
  g.globalAlpha = 1;
}

// TRLC-LINKS: REQ-DSO-071
function drawTrigMarkers(g) {
  if (!st) return;
  // Horizontal trigger-LEVEL line (where the level sits on the trace = the
  // point the display now anchors on).
  if (levelKnown()) {
    const y = levelY(st.trig_volts);
    if (y >= 0 && y <= plotH()) {
      g.strokeStyle = TRIGLEVEL; g.globalAlpha = 1; g.setLineDash([4 * dpr, 6 * dpr]); g.lineWidth = dpr;
      g.beginPath(); g.moveTo(0, y + .5); g.lineTo(CW, y + .5); g.stroke(); g.setLineDash([]); g.globalAlpha = 1;
      // the level's handle is the T badge in its source's margin (app_shell.js)
    }
  }
  // Vertical trigger-POSITION marker (where in time the trigger sits), mapped
  // through the zoom window; hidden when it falls outside the visible range.
  // Prefer the real edge position in the served record (deep memory); fall back
  // to the HW trigger-position fraction when there's no software edge.
  const frac = (frame && frame.edge_frac >= 0) ? frame.edge_frac
             : (Number.isFinite(st.trig_pos_frac) && st.trig_pos_frac >= 0 && st.trig_pos_frac <= 1 ? st.trig_pos_frac : 0.5);
  if (frac >= view.win.a && frac <= view.win.b) {
    const tx = (frac - view.win.a) / (view.win.b - view.win.a) * CW;
    g.strokeStyle = TRIGZERO; g.lineWidth = dpr;
    g.beginPath(); g.moveTo(tx + .5, 0); g.lineTo(tx + .5, plotH()); g.stroke();
    // its handle is the T badge in the top margin (app_shell.js)
  }
}

// Per-channel GROUND (0 V) markers are the offset badges in the plot's left
// margin (app_shell.js shellMarks); the plot itself carries none.
// TRLC-LINKS: REQ-DSO-071
function drawChannelMarkers(g) { /* the DOM badges mark the offsets */ }

// TRLC-LINKS: REQ-DSO-203
function componentMemo(src, cyclesPerLen) {
  if (compMemo.src !== src) { compMemo.src = src; compMemo.map.clear(); }
  const m = compMemo.map;
  if (m.has(cyclesPerLen)) return m.get(cyclesPerLen);
  const out = component(src, cyclesPerLen);
  if (m.size >= 16) m.delete(m.keys().next().value); // bound memory: evict oldest
  m.set(cyclesPerLen, out);
  return out;
}

// mathParse reads a math function's value: "c<a><op>c<b>" (op "-", "+" or
// "*") is arithmetic on channels a and b, "res<n>" channel n less its picked
// FFT peaks; null for "off" or anything else.
// TRLC-LINKS: REQ-DSO-203
function mathParse(fn) {
  let m = /^c(\d+)([-+*])c(\d+)$/.exec(fn);
  if (m) return { op: m[2], a: +m[1], b: +m[3] };
  m = /^res(\d+)$/.exec(fn);
  return m ? { op: "res", a: +m[1] } : null;
}

// figureWaits is why there is no math trace or X-Y figure (the scope's words): a
// running scope is asked for samples, a stopped one takes none.
// TRLC-LINKS: REQ-DSO-203, REQ-DSO-071
function figureWaits() { return "too fast for this picture: " + (st && !st.running ? "press Run for samples" : "waiting for samples"); }
// framePairs: the frame is a live picture's extremes that do not follow channel
// a or b (the scope says of each: pairs_follow). The lowest of the one met the
// lowest of the other, and two sines in antiphase added up to a trace.
// TRLC-LINKS: REQ-DSO-203, REQ-DSO-071
function framePairs(a, b) { return !!frame && !!frame.peak_detect && ![a, b].every((n) => frame["m" + n] && frame["m" + n].pairs_follow); }

// figureShown: the page shows a math trace, a residual or an X-Y figure of the
// running scope, for which the display poll asks for samples.
// TRLC-LINKS: REQ-DSO-203, REQ-DSO-071
function figureShown() { return view.mode === "XY" || view.mode === "YT" && !!mathParse(mathFn); }

// TRLC-LINKS: REQ-DSO-203
function computeMath() {
  const p = mathParse(mathFn);
  if (!p || !frame || frame.is_env || !frameLen(frame) || framePairs(p.a, p.b || p.a)) return null;
  const a = chanArr(frame, p.a), b = p.op === "res" ? null : chanArr(frame, p.b);
  const selSig = p.op === "res" ? (fftCh[p.a] ? fftCh[p.a].sel.join(",") : "") : chanInv(p.a) + "," + chanInv(p.b);
  if (mathMemo.a === a && mathMemo.b === b &&
      mathMemo.scale === mathScale() && mathMemo.frame === frame && mathMemo.fn === mathFn && mathMemo.sel === selSig) return mathMemo.out;
  const out = computeMathRaw(p);
  mathMemo = { scale: mathScale(), frame, a, b, fn: mathFn, sel: selSig, out };
  return out;
}

// computeMathRaw is the math trace of p (mathParse) on the frame, in the
// display domain at mathScale() a division: of the volts shown, an inverted
// channel's negated. A residual is in its channel's codes, drawn as they are
// (drawMath turns it over with the channel).
// TRLC-LINKS: REQ-DSO-203
function computeMathRaw(p) {
  const n = frameLen(frame), out = new Array(n);
  // TRLC-LINKS: REQ-DSO-203
  const clip = v => v < 0 ? 0 : v > 255 ? 255 : v;
  if (p.op === "res") {
    const src = chanArr(frame, p.a), S = fftCh[p.a];
    if (!src || !S || !S.sel.length) return null;   // nothing selected → nothing to remove
    let mean = 0, cnt = 0; for (const v of src) if (v >= 0) { mean += v; cnt++; }
    mean = cnt ? mean / cnt : 128;
    const res = Float64Array.from(src); // NOT src.slice(): an Int16Array copy would truncate the fractional accumulation below
    for (const f of S.sel) {
      const comp = componentMemo(src, f * frameSpanS(frame, n)); // fitted tone at that freq (true span: peak freqs are dt_s/raw-true)
      if (!comp) continue;
      for (let i = 0; i < n; i++) if (res[i] >= 0) res[i] -= (comp[i] - mean); // remove its AC part
    }
    for (let i = 0; i < n; i++) out[i] = (src[i] < 0) ? -1 : clip(res[i]);
    return out;
  }
  const a = wholeUnits(chanArr(frame, p.a)), b = wholeUnits(chanArr(frame, p.b));
  if (!a || !b) return null;
  const v1 = chanVpc(frame, p.a), v2 = chanVpc(frame, p.b), o1 = chanOff(frame, p.a), o2 = chanOff(frame, p.b);
  const scale = mathScale() / 25, s1 = chanInv(p.a) ? -1 : 1, s2 = chanInv(p.b) ? -1 : 1; // the volts shown
  for (let i = 0; i < n; i++) {
    if (Number.isNaN(a[i] + b[i])) { out[i] = -1; continue; }
    const x = s1*((a[i]-128)*v1-o1);
    const y = s2*((b[i]-128)*v2-o2);
    let volts;
    if (p.op === "-") volts = x-y;
    else if (p.op === "+") volts = x+y;
    else volts = x*y;
    out[i] = clip(128 + volts/scale);
  }
  return out;
}

// mathScale is the math trace's units a division: the V/div of the
// lower-numbered operand (C1's for C2 − C1, as the page always drew it), or
// for a product 4× the product of both operands' V/div.
// TRLC-LINKS: REQ-DSO-203
function mathScale() {
  const p = mathParse(mathFn) || { op: "-", a: 1, b: 2 };
  // TRLC-LINKS: REQ-DSO-203
  const vd = (n) => chanVpc(frame, n)*25/chanZoom(n);
  return p.op === "*" ? 4*vd(p.a)*vd(p.b) : vd(p.op === "res" ? 1 : Math.min(p.a, p.b));
}

// TRLC-LINKS: REQ-DSO-203
function drawMath(g) {
  const m = computeMath(), p = mathParse(mathFn);
  const residual = !!p && p.op === "res";
  const label = $("mathScale");
  if (label) shellText(label, m && !residual ? `${eng(mathScale(), p && p.op === "*" ? "V²" : "V")}/div · zero at centre` : p && framePairs(p.a, p.b || p.a) ? figureWaits() : "");
  if (m) drawTrace(g, m, MATHCOL, residual ? chanZoom(p.a) : 1, residual && chanInv(p.a));
}

// mathOptions offers the math functions of the caps' channels: for each
// pair a < b, a − b, b − a, a + b and a × b, then each channel less its
// picked FFT peaks (on two channels exactly the page's own list). A
// function whose channel is gone turns the math off.
// TRLC-LINKS: REQ-DSO-203
function mathOptions() {
  const el = $("mathFn");
  if (!el) return;
  const nums = chanNums(), want = [["off", "Off"]];
  for (let i = 0; i < nums.length; i++) for (let j = i + 1; j < nums.length; j++) {
    const a = nums[i], b = nums[j], A = chanName(a), B = chanName(b);
    want.push([`c${a}-c${b}`, `${A} − ${B}`], [`c${b}-c${a}`, `${B} − ${A}`], [`c${a}+c${b}`, `${A} + ${B}`], [`c${a}*c${b}`, `${A} × ${B}`]);
  }
  for (const n of nums) want.push(["res" + n, chanName(n) + " − picked FFT peaks (remove carrier)"]);
  const have = [...el.options].map((o) => o.value + "=" + o.textContent).join("|");
  if (have === want.map(([v, t]) => v + "=" + t).join("|")) return;
  const keep = el.value;
  el.replaceChildren(...want.map(([v, t]) => { const o = document.createElement("option"); o.value = v; o.textContent = t; return o; }));
  el.value = want.some(([v]) => v === keep) ? keep : "off";
  if (el.value !== keep) { mathFn = "off"; if (typeof updateMathHint === "function") updateMathHint(); }
}
CAPS_HOOKS.push(mathOptions);

// drawRefTrace overlays a reference. With `tm` ({edge, dt} of the reference and
// the live record's) the reference is placed by time from the trigger, so one
// taken from a record of another length (an averaged master) lines up; without
// it, index-proportionally over the record.
// TRLC-LINKS: REQ-DSO-203
function drawRefTrace(g, cols, refVpc, refOff, curVpc, curOff, color, ch, tm) {
  if (!cols || !cols.length || !curVpc) return;
  const zoom = chanZoom(ch);
  g.strokeStyle = color; g.lineWidth = 1.2 * dpr; g.lineJoin = "round";
  g.globalAlpha = 0.7; g.setLineDash([4 * dpr, 3 * dpr]);
  g.beginPath(); let pen = false;
  const n = cols.length;
  let iLo, iHi, xOf;
  if (tm) {
    // live record index of reference index i, then its screen x
    // TRLC-LINKS: REQ-DSO-203
    const liveIdx = (i) => tm.edgeL + (i - tm.edge) * tm.dt / tm.dtL;
    // TRLC-LINKS: REQ-DSO-203
    const refIdx = (frac) => tm.edge + (frac * (tm.nL - 1) - tm.edgeL) * tm.dtL / tm.dt;
    iLo = Math.max(0, Math.floor(refIdx(view.win.a)) - 1); iHi = Math.min(n - 1, Math.ceil(refIdx(view.win.b)) + 1);
    // TRLC-LINKS: REQ-DSO-203
    xOf = (i) => xForCol(liveIdx(i), tm.nL);
    if (iHi - iLo > 4 * CW) tm.step = Math.ceil((iHi - iLo) / (4 * CW)); // dense: a few points per pixel
  } else {
    [iLo, iHi] = winRange(n);
    // TRLC-LINKS: REQ-DSO-203
    xOf = (i) => xForCol(i, n);
  }
  const step = tm && tm.step ? tm.step : 1;
  for (let i = iLo; i <= iHi; i += step) {
    const rc = cols[i];
    if (rc < 0) { pen = false; continue; }
    const code = 128 + ((rc - 128) * refVpc - refOff + curOff) / curVpc;
    pen = plotLine(g, pen, xOf(i), yFor(chanCode(ch, code), zoom)); // mirrored with its channel
  }
  g.stroke(); g.globalAlpha = 1; g.setLineDash([]);
}

// TRLC-LINKS: REQ-DSO-203
function drawRefs(g) {
  for (const [slot, r] of [["A", refs.A], ["B", refs.B], ["B", srModel]]) {
    if (!r || !r.show) continue;
    // A superres model fit spans the raw record it was fit on; drawing it
    // index-proportionally over a different time base would silently show a
    // time-compressed curve. Hide it unless the spans match (~1%).
    if (r.srSpanS && frame && frame.col_span_s &&
        Math.abs(r.srSpanS - frame.col_span_s) > 0.01 * r.srSpanS) continue;
    // time placement when both the reference and the live record know their trigger
    let tm = null;
    const live = frame && chanNums().map((n) => frame["c" + n]).find(Boolean);
    if (live && !frame.is_env && r.dt > 0 && r.edge >= 0 && frame.edge_frac >= 0) {
      const nL = live.length, dtL = frameDtS(frame, nL);
      if (dtL > 0) tm = { edge: r.edge, dt: r.dt, edgeL: frame.edge_frac * (nL - 1), dtL, nL };
    }
    // each channel the reference holds, on that channel's live scale
    for (const k of refChans(r)) {
      const v = r["vpc" + k];
      drawRefTrace(g, r["c" + k], v, r["off" + k], frame ? frame["vpc" + k] : v, frame ? frame["off" + k + "_v"] || 0 : 0, REFCOL[slot], k, tm && Object.assign({}, tm));
    }
  }
}

// saveRef has the scope store its screen as reference slot ("A"/"B"): the
// page shows the scope's references, so the LCD, the phone and this page
// hold the same REF A and B.
// TRLC-LINKS: REQ-DSO-203, REQ-DSO-227
function saveRef(slot) { return refAct(slot, refs[slot] ? "replace" : "store"); }

// refAct stores, shows, hides or clears a reference on the scope and takes
// both of the scope's slots from its answer.
// TRLC-LINKS: REQ-DSO-227
async function refAct(slot, op) {
  let j = null;
  try {
    // showing and hiding undo each other: the newest counts. A store does not undo them.
    j = await askLatest("ref " + slot + (op === "show" || op === "hide" ? " shown" : ""), async () => (await askPost("/api/refs", { slot, op })).json());
  } catch (e) { j = null; }
  if (!j) { toast("REF " + slot + ": no answer from the scope", "warn"); return false; }
  if (j.refs) { refsTaken++; takeScopeRefs(j.refs); } // newer than any read still on its way
  if (!j.ok) toast("REF " + slot + ": " + (j.error || "the scope refused it"), "warn");
  return !!j.ok;
}

// updateRefRows syncs COMPARE's REF A/B controls with the stored references.
// TRLC-LINKS: REQ-DSO-203
function updateRefRows() {
  for (const slot of ["A", "B"]) {
    const r = refs[slot];
    const show = $("refShow" + slot), clr = $("refClear" + slot), info = $("refInfo" + slot);
    if (!show) continue;
    show.disabled = !r; clr.disabled = !r;
    const word = r && r.show ? "Shown" : "Show", store = r ? "Replace" : "Store " + slot;
    if (show.textContent !== word) show.textContent = word;
    if ($("refSave" + slot).textContent !== store) $("refSave" + slot).textContent = store;
    show.classList.toggle("on", !!(r && r.show));
    show.setAttribute("aria-pressed", r && r.show ? "true" : "false");
    const held = r ? refChans(r) : [];
    const chans = held.map(chanName).join("+");
    // each channel's V/div at the tip as stored, with its probe when not 1x
    // TRLC-LINKS: REQ-DSO-227
    const scale = (ch) => {
      const v = r["vdiv" + ch], p = (r.probe || [1, 1])[ch - 1] || 1;
      return v > 0 && r["c" + ch] ? chanName(ch) + " " + fmtVdiv(+v.toPrecision(3)) + (p !== 1 ? " ×" + p : "") : "";
    };
    const vdivs = held.map(scale).filter(Boolean).join(", ");
    const text = !r ? "empty" : (r.label ? r.label + " · " : "") + (chans || "no trace") +
      (r.tdiv ? " · " + fmtTdiv(r.tdiv) + "/div" : "") + (vdivs ? " · " + vdivs : "") + " · " + new Date(r.at || Date.now()).toLocaleTimeString();
    if (info.textContent !== text) info.textContent = text;
    // the setup it was stored at, which AUTO in COMPARE puts the scope back on
    const su = r && r.setup;
    const tip = su ? "Stored at " + fmtTdiv(su.tdiv_s) + "/div, trigger CH" + (su.trig_src + 1) + (su.rising ? " rising" : " falling") +
      " at " + Math.round(su.pos_frac * 100) + " %, " + su.vdiv.map((v, i) => chanName(i + 1) + " " + fmtVdiv(+v.toPrecision(3))).join(", ") +
      " (AUTO in COMPARE restores it)" : "";
    if (info.title !== tip) info.title = tip;
  }
  if (typeof wsDots === "function") wsDots();
  if (typeof cmpRender === "function" && typeof ws !== "undefined" && ws.cur === "compare") cmpRender();
}
for (const slot of ["A", "B"]) {
  // TRLC-LINKS: REQ-DSO-203
  $("refShow" + slot).onclick = () => { const r = refs[slot]; if (r) refAct(slot, r.show ? "hide" : "show"); };
}

// TRLC-LINKS: REQ-DSO-071
function drawYT(g) {
  drawGrid(g);
  drawRefs(g); // references sit UNDER the live traces
  if (frame) {
    // the channels drawn last first, so C1 lies on top
    const shown = chanNums().reverse().filter((n) => view["c" + n]);
    if (frame.is_env) {
      for (const n of shown) drawEnv(g, frame["e" + n + "min"], frame["e" + n + "max"], chanColor(n), chanZoom(n), chanInv(n));
    } else if (viewCovers(frame)) {
      // zoomed into a live envelope: the stretch read again at full detail
      for (const n of shown) drawViewTrace(g, frame["vc" + n], frame.view_a, frame.view_b, chanColor(n), chanZoom(n), chanInv(n));
      drawMath(g);
    } else {
      for (const n of shown) drawTrace(g, frame["c" + n], chanColor(n), chanZoom(n), chanInv(n));
      drawMath(g);
    }
  }
  drawChannelMarkers(g);
  drawTrigMarkers(g);
}

// xyPair is X-Y's channels, [x, y]: C1 against C2, or the pair chosen on a
// scope of more channels (xyOptions).
const xyPair = [1, 2];

// TRLC-LINKS: REQ-DSO-071
function drawXY() {
  drawGrid(ctx);
  const [cx, cy] = xyPair, X = chanArr(frame, cx), Y = chanArr(frame, cy);
  if (!frame || !X || !Y) return;
  if (framePairs(cx, cy)) {
    ctx.fillStyle = DIMCOL; ctx.font = (12 * dpr) + "px system-ui";
    ctx.fillText("X-Y: " + figureWaits(), 8 * dpr, 16 * dpr);
    return;
  }
  ctx.strokeStyle = MATHCOL; ctx.lineWidth = 1.2 * dpr; ctx.lineJoin = "round";
  ctx.beginPath(); let pen = false;
  const n = Math.min(X.length, Y.length), zx = chanZoom(cx), zy = chanZoom(cy);
  const step = Math.max(1, Math.floor(n / 20000)); // dense stacks: stride the Lissajous
  for (let i = 0; i < n; i += step) {
    const a = X[i], b = Y[i];
    if (a < 0 || b < 0) { pen = false; continue; }
    // on the grid both ways, as Y-T shows each: 25 codes a division, its zoom,
    // its mirroring, and up it the voltage window
    const x = (0.5 + (chanCode(cx, a) - 128) * zx / (25 * DIVX)) * CW, y = yFor(chanCode(cy, b), zy);
    if (pen) ctx.lineTo(x, y); else { ctx.moveTo(x, y); pen = true; }
  }
  ctx.stroke();
  ctx.fillStyle = DIMCOL; ctx.font = (12 * dpr) + "px system-ui";
  ctx.fillText("X: " + chanName(cx) + "   Y: " + chanName(cy), 8 * dpr, 16 * dpr);
}

// xyOptions gives X-Y a choice of its two channels when the scope has more
// than two (beside the Scope pane's view choice); with two it is C1 against
// C2 and the pane has no choice. A pair whose channel is gone goes back to
// the first two.
// TRLC-LINKS: REQ-DSO-071
function xyOptions() {
  const nums = chanNums();
  if (!nums.includes(xyPair[0]) || !nums.includes(xyPair[1])) { xyPair[0] = nums[0]; xyPair[1] = nums[1] || nums[0]; }
  let box = $("xyPair");
  if (nums.length <= 2) { if (box) box.remove(); return; }
  if (!box) {
    const at = $("viewScope") && $("viewScope").closest(".hl");
    if (!at) return;
    box = document.createElement("span");
    box.className = "hl"; box.id = "xyPair";
    box.innerHTML = '<span class="lbl">X</span><select id="xyX" aria-label="X-Y horizontal channel"></select><span class="lbl">Y</span><select id="xyY" aria-label="X-Y vertical channel"></select>';
    at.after(box);
    for (const [id, k] of [["xyX", 0], ["xyY", 1]]) {
      // TRLC-LINKS: REQ-DSO-071
      $(id).onchange = () => { xyPair[k] = +$(id).value; if (view.mode === "XY") readersShow(xyPair); redraw(); };
    }
  }
  for (const [id, k] of [["xyX", 0], ["xyY", 1]]) {
    const sel = $(id);
    sel.replaceChildren(...nums.map((n) => { const o = document.createElement("option"); o.value = String(n); o.textContent = chanName(n); return o; }));
    sel.value = String(xyPair[k]);
  }
}
CAPS_HOOKS.push(xyOptions);

// TRLC-LINKS: REQ-DSO-071
function drawCursors() {
  if (!view.cursors) return;
  curSync(); // Y-T: on their signal times and levels
  const g = ctx, PH = view.mode === "YT" ? plotH() : CH;
  // TRLC-LINKS: REQ-DSO-217
  const onX = (t) => t >= 0 && t <= 1;
  // TRLC-LINKS: REQ-DSO-217
  const onY = (v) => v >= 0 && v * CH <= PH;
  g.lineWidth = dpr; g.strokeStyle = CURCOL; g.setLineDash([4 * dpr, 4 * dpr]);
  const ts = curShows("t"), vs = curShows("v"); // the kind that is on (app_core.js curShows)
  if (ts) for (const t of [cur.t1, cur.t2]) { if (!onX(t)) continue; const x = Math.round(t * CW) + .5; g.beginPath(); g.moveTo(x, 0); g.lineTo(x, PH); g.stroke(); }
  if (vs) for (const v of [cur.v1, cur.v2]) { if (!onY(v)) continue; const y = Math.round(v * CH) + .5; g.beginPath(); g.moveTo(0, y); g.lineTo(CW, y); g.stroke(); }
  g.setLineDash([]);
  // the letters beside the guides are badges (app_shell.js shellMarks); a
  // cursor beyond the screen keeps its value and shows an arrow at the side it
  // is beyond
  g.fillStyle = CURCOL; g.font = "bold " + (10 * dpr) + "px system-ui";
  if (ts) for (const [i, t] of [[1, cur.t1], [2, cur.t2]]) {
    if (onX(t)) continue;
    const x = t < 0 ? 0 : CW, d = t < 0 ? 1 : -1, y = (14 + 12 * i) * dpr;
    g.beginPath(); g.moveTo(x, y); g.lineTo(x + d * 10 * dpr, y - 6 * dpr); g.lineTo(x + d * 10 * dpr, y + 6 * dpr); g.fill();
    g.fillText(i === 1 ? "A" : "B", x + d * 12 * dpr - (d < 0 ? 7 * dpr : 0), y + 4 * dpr);
  }
  if (vs) for (const [i, v] of [[1, cur.v1], [2, cur.v2]]) {
    if (onY(v)) continue;
    const y = v < 0 ? 0 : PH, d = v < 0 ? 1 : -1, x = (20 + 16 * i) * dpr;
    g.beginPath(); g.moveTo(x, y); g.lineTo(x - 6 * dpr, y + d * 10 * dpr); g.lineTo(x + 6 * dpr, y + d * 10 * dpr); g.fill();
    g.fillText(i === 1 ? "A" : "B", x + 8 * dpr, y + d * 8 * dpr + 4 * dpr);
  }
}

// TRLC-LINKS: REQ-DSO-071
function drawBoxZoom(g) {
  if (!boxZoom.active || !boxZoom.moved) return;
  const b = boxRect();
  g.save();
  g.strokeStyle = hexA(ink("pending", "#ff9f2e"), .9); g.lineWidth = dpr; g.setLineDash([5 * dpr, 4 * dpr]);
  g.fillStyle = hexA(ink("pending", "#ff9f2e"), .08);
  const x = b.x0 * CW, y = b.y0 * CH, w = (b.x1 - b.x0) * CW, h = (b.y1 - b.y0) * CH;
  g.fillRect(x, y, w, h); g.strokeRect(x, y, w, h);
  g.restore();
}

