// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_nav.js — navigator strip drawing (classic script; shares app.js globals).

// drawSrGate overlays the super-res gate markers (SRCOL, the --sr token shared with the device)
// with a shaded region between them. Positions are EDGE-RELATIVE offsets mapped to
// this frame's record fraction (srGateRF) then into the view, so they stay pinned
// to the trigger-locked signal through zoom/pan and the edge's frame-to-frame wander.
"use strict";
// TRLC-LINKS: REQ-DSO-071
function drawSrGate() {
  if (!srGate.on || view.mode !== "YT") return;
  const g = ctx, span = view.win.b - view.win.a || 1;
  // TRLC-LINKS: REQ-DSO-071
  const xf = f => (f - view.win.a) / span * CW;
  const xa = xf(srGateRF(Math.min(srGate.a, srGate.b))), xb = xf(srGateRF(Math.max(srGate.a, srGate.b)));
  g.save();
  g.fillStyle = SRCOL; g.globalAlpha = 0.10; g.fillRect(xa, 0, xb - xa, CH); g.globalAlpha = 1;
  g.strokeStyle = SRCOL; g.lineWidth = dpr; g.fillStyle = SRCOL;
  for (const x of [xa, xb]) {
    g.beginPath(); g.moveTo(x, 0); g.lineTo(x, CH); g.stroke();
    g.fillRect(x - 4 * dpr, 0, 8 * dpr, 10 * dpr); g.fillRect(x - 4 * dpr, CH - 10 * dpr, 8 * dpr, 10 * dpr);
  }
  g.font = `${11 * dpr}px sans-serif`; g.fillText("gate", (xa + xb) / 2 - 11 * dpr, 12 * dpr);
  g.restore();
}

// ---- navigator overview strip ----
// TRLC-LINKS: REQ-DSO-071
function drawNavTrace(cols, color, inv) {
  if (!cols || !cols.length) return;
  const n = cols.length;
  navCtx.fillStyle = color; navCtx.globalAlpha = .75;
  let next = Math.floor(0 / NW * n); // a column starts where the last ended: one floor a column
  for (let px = 0; px < NW; px++) {
    let lo = 256, hi = -1;
    const a = next;
    next = Math.floor((px + 1) / NW * n);
    const b = Math.max(a + 1, next);
    for (let i = a; i < b && i < n; i++) { const v = cols[i]; if (v < 0) continue; if (v < lo) lo = v; if (v > hi) hi = v; }
    if (hi < 0) continue;
    if (inv) [lo, hi] = [255 - hi, 255 - lo]; // turned over with the trace (drawTrace)
    const yt = navY(hi, 1), yb = navY(lo, 1);
    navCtx.fillRect(px, yt, 1, Math.max(1, yb - yt));
  }
  navCtx.globalAlpha = 1;
}

// navWindow marks the shown part of the record, x0..x1: the rest is shaded,
// the window outlined with a handle at each end.
// TRLC-LINKS: REQ-DSO-071, REQ-DSO-310
function navWindow(x0, x1) {
  const g = navCtx, a = Math.max(0, x0), b = Math.min(NW, x1), h = 14 * dpr;
  g.fillStyle = hexA(ink("nav-shade"), .68);
  if (a > 0) g.fillRect(0, 0, a, NH);
  if (b < NW) g.fillRect(b, 0, NW - b, NH);
  g.fillStyle = hexA(ink("nav-fill"), .13); g.fillRect(a, 0, Math.max(1, b - a), NH);
  g.strokeStyle = ink("nav-edge"); g.lineWidth = dpr;
  g.strokeRect(a + .5, .5, Math.max(1, b - a - 1), NH - 1);
  g.fillStyle = ink("nav-handle");
  for (const x of [a, b]) g.fillRect(Math.max(0, Math.min(NW - 4 * dpr, x - 2 * dpr)), NH / 2 - h / 2, 4 * dpr, h);
}

// The navigator overview redraws fully on the GPU when what it shows changed
// (navSame): a new frame, decode, window or size. A redraw for the plot alone
// (a hover, a marker's drag) leaves its picture, which the canvas keeps.
// TRLC-LINKS: REQ-DSO-071
function drawNavFFT() {
  for (const ch of chanNums()) {
    if (!chanShown(ch)) continue;
    const spec = specMemo[ch].spec;
    if (!spec) continue;
    const { mags, half, peak } = spec;
    navCtx.fillStyle = chanColor(ch);
    navCtx.globalAlpha = 0.7;
    for (let px = 0; px < NW; px++) {
      const a = Math.floor(px / NW * half), b = Math.max(a + 1, Math.floor((px + 1) / NW * half));
      let mx = 0;
      for (let k = a; k < b && k < half; k++) if (mags[k] > mx) mx = mags[k];
      const db = 20 * Math.log10(mx / peak + 1e-12);
      const h = Math.max(1, NH * Math.max(0, 1 + db / 80)); // 80 dB floor
      navCtx.fillRect(px, NH - h, 1, h);
    }
    navCtx.globalAlpha = 1;
  }
  navWindow(view.fwin.a * NW, view.fwin.b * NW); // the visible frequency window
}

// TRLC-LINKS: REQ-DSO-071
function drawNavYT() {
  navCtx.strokeStyle = ink("card-grid"); navCtx.lineWidth = 1;
  navCtx.beginPath(); navCtx.moveTo(0, NH / 2 + .5); navCtx.lineTo(NW, NH / 2 + .5); navCtx.stroke();
  if (frame && !frame.is_env) {
    // the channels drawn last first, so C1 lies on top
    for (const n of chanNums().reverse()) if (chanShown(n)) drawNavTrace(frame["c" + n], chanColor(n), chanInv(n));
  }
  drawNavDecode(); // decode tokens across the WHOLE record (small-window view)
  navWindow(view.win.a * NW, view.win.b * NW); // the visible window
}

// navWas is what the overview showed when it was drawn last (empty: draw).
let navWas = [];
nav.addEventListener("webglcontextlost", () => { navWas = []; });
// navSame reports that the overview would be drawn as it stands.
// TRLC-LINKS: REQ-DSO-071
function navSame() {
  const w = view.mode === "FFT" ? view.fwin : view.win, now = [view.mode, NW, NH, w.a, w.b, frame, dcfg.proto, dcfg.result, skinNow];
  for (const n of chanNums()) now.push(chanShown(n) && chanColor(n), chanInv(n), view.mode === "FFT" ? specMemo[n].spec : frame && frame["c" + n]);
  const same = now.length === navWas.length && now.every((v, i) => v === navWas[i]);
  navWas = now;
  return same;
}

// TRLC-LINKS: REQ-DSO-071
function drawNav() {
  if (nav.style.display === "none" || !NAVR || NAVR.lost() || navSame()) return;
  NAVR.begin(ink("plot"));            // clears to the navigator background
  if (view.mode === "FFT") drawNavFFT();
  else drawNavYT();
  NAVR.end();
}

// Decode lane in the NAVIGATOR: every token across the whole record, so you see
// what goes where in the small window; the main window shows the detail. Uses
// full-record nav coords (not the zoom window), colour-coded by kind, with the
// byte text drawn wherever a token is wide enough.
// TRLC-LINKS: REQ-DSO-071
function drawNavDecode() {
  if (dcfg.proto === "off" || !frame || frame.is_env || !frameLen(frame)) return;
  const r = dcfg.result;
  if (!r || !r.ok || !r.spans.length) return;
  const n = frameLen(frame), laneH = 13 * dpr, laneY = NH - laneH;
  navCtx.fillStyle = hexA(ink("card"), 0.66); navCtx.fillRect(0, laneY, NW, laneH);
  navCtx.textBaseline = "middle"; navCtx.textAlign = "center"; navCtx.font = "bold " + (9 * dpr) + "px system-ui";
  // TRLC-LINKS: REQ-DSO-071
  const nx = i => i / (n - 1) * NW, spans = r.spans, cy = laneY + laneH / 2;
  for (let k = 0; k < spans.length; k++) {
    const s = spans[k], col = DECCOL[s.kind] || DECCOL.gap;
    let x0 = nx(s.i0), x1 = Math.max(nx(s.i1), x0 + 1.5 * dpr);
    if (s.kind === "start" || s.kind === "stop") { navCtx.fillStyle = col; navCtx.fillRect(x0 - dpr, laneY, 1.6 * dpr, laneH); continue; }
    navCtx.fillStyle = hexA(col, 0.85); navCtx.fillRect(x0, laneY + dpr, x1 - x0, laneH - 2 * dpr);
    // Fit inside the token box, else spill right into the gap to the next token.
    if (navCtx.measureText(s.text).width <= x1 - x0 - 2 * dpr) {
      navCtx.fillStyle = ink("card"); navCtx.textAlign = "center"; navCtx.fillText(s.text, (x0 + x1) / 2, cy);
    } else {
      const nextX0 = k + 1 < spans.length ? nx(spans[k + 1].i0) : NW;
      const label = fitLabel(navCtx, s.text, nextX0 - x0 - 2 * dpr);
      if (label) { navCtx.fillStyle = col; navCtx.textAlign = "left"; navCtx.fillText(label, x0 + 2 * dpr, cy); }
    }
  }
  navCtx.textAlign = "left"; navCtx.textBaseline = "alphabetic";
}

