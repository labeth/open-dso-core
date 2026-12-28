// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_fft.js — FFT/peak detection + FFT view rendering (classic script; shares app.js globals).

"use strict";
// TRLC-LINKS: REQ-DSO-070
function peaksVisible() { return view.mode === "FFT" || view.mode === "YT"; }

// TRLC-LINKS: REQ-DSO-070
function chOn(ch) { return chanShown(ch); }

// TRLC-LINKS: REQ-DSO-070
function chHas(ch) { return !!chanArr(frame, ch); }

// In FFT mode over a LIVE band the frequency source is the full-record RAW feed
// (fftRaw), not the display frame: on native-fast the display is an interpolated
// ~50 ns window whose FFT is a few real samples on a bogus multi-GHz axis. The
// raw record is the un-interpolated capture (e.g. 20480 samples @ its real rate
// → true Nyquist + fine resolution). Frozen/single and the super-res review keep
// their own shown frame.
// TRLC-LINKS: REQ-DSO-070
function fftUseRaw() { return (view.mode === "FFT" || view.mode === "SPG") && fftRaw && chanNums().some((n) => fftRaw["c" + n]) && !frozen && !(typeof sr !== "undefined" && sr.showing); }
// TRLC-LINKS: REQ-DSO-070
function peakSrcCh(ch) {
  if (fftUseRaw()) { const s = capturedPart(fftRaw, ch); if (s) return s; }
  return frame ? capturedPart(frame, ch) || null : null;
}

// TRLC-LINKS: REQ-DSO-070
function peakNyq() {
  if (fftUseRaw() && fftRaw.sample_s > 0) return 1 / (2 * fftRaw.sample_s);
  // A frame may carry NO per-sample array for a channel (channel disabled, or an
  // envelope/roll band ships env min/max instead of c1) — use whichever channel
  // array exists; 0 when neither does (callers already treat 0 as "no Nyquist").
  const sig = frame ? chanNums().map((n) => frame["c" + n]).find(Boolean) || null : null;
  const dt = sig ? frameDtS(frame, sig.length) : 0; // dt_s-aware: true Nyquist on the nominal bands
  return dt > 0 ? 1 / (2 * dt) : 0;
}

// peakSpanS — the true time span of peakSrcCh's record: cycles-per-record =
// freq x this. In FFT-raw mode the source is the RAW record, so its span is
// sample_s x its length — NOT the display frame's col_span_s (a different
// record AND a nominal scale); the fitted-tone overlay was 2x off in
// frequency on 1-200 ns/div because of exactly that mix.
// TRLC-LINKS: REQ-DSO-070
function peakSpanS(src) {
  if (fftUseRaw() && fftRaw.sample_s > 0) return fftRaw.sample_s * src.length;
  return frame ? frameSpanS(frame, src.length) : 0;
}

// The palette slot a peak index occupies among a channel's (sorted) selection —
// keeps a peak's colour stable across the FFT markers, its list, and the overlay.
// TRLC-LINKS: REQ-DSO-070
function selColorCh(ch, i) {
  const S = fftCh[ch], order = [...S.selIdx].sort((a, b) => a - b), k = order.indexOf(i);
  return k < 0 ? null : COMPCOLS[ch][k % COMPCOLS[ch].length];
}

// gapFill trims the -1 head/tail margins and linearly interpolates interior
// gaps so the FFT sees a UNIFORM time grid. Filtering the gaps out would
// compact time and scale every reported frequency by the fill
// factor — badly wrong on a partially-filled superres stack, subtly wrong on
// a deep record's margins. Trimming doesn't change the sample interval, so
// peakNyq() (= 1/(2·dt)) stays correct.
// TRLC-LINKS: REQ-DSO-070
function gapFill(src) {
  if (!src) return null; // defensive: a missing channel array is "nothing to fill"
  src = wholeUnits(src); // also past the screen's edge: a clipped sine has harmonics
  let a = 0, b = src.length - 1;
  while (a <= b && Number.isNaN(src[a])) a++;
  while (b >= a && Number.isNaN(src[b])) b--;
  if (b - a < 32) return null;
  const out = new Float64Array(b - a + 1);
  let last = -1;
  for (let i = a; i <= b; i++) {
    if (Number.isNaN(src[i])) continue;
    if (last >= 0 && last < i - 1) {
      const v0 = out[last - a], v1 = src[i];
      for (let j = last + 1; j < i; j++) out[j - a] = v0 + (v1 - v0) * (j - last) / (i - last);
    }
    out[i - a] = src[i];
    last = i;
  }
  return out;
}

// fftNoSamples reports that the FFT source's record holds each interval's
// extremes (peak detect, a live envelope) and no samples: a spectrum of them shows
// tones that are not there, so there is none.
// TRLC-LINKS: REQ-DSO-070
function fftNoSamples() { const f = fftUseRaw() ? fftRaw : frame; return !!f && !!(f.peak_detect || f.is_env); }

// fftNoneWhy is why there is no spectrum of the source's record ("": there is, or
// one is on its way).
// TRLC-LINKS: REQ-DSO-070
function fftNoneWhy() {
  if (!fftNoSamples()) return "";
  if (st && st.acq_mode === 3 && !st.peak_why) return "No spectrum: peak detect records extremes at this time/div, not samples. Normal or a faster time/div has them";
  return frozen || (st && !st.running) ? "No spectrum: this record holds extremes, not samples" : "";
}

// fftSayNone writes that reason where the spectrum would be.
// TRLC-LINKS: REQ-DSO-070
function fftSayNone(g) {
  const why = fftNoneWhy();
  if (!why) return;
  g.save();
  g.fillStyle = DIMCOL; g.textAlign = "center"; g.textBaseline = "middle"; g.font = (12 * dpr) + "px system-ui";
  const [head, way] = why.split(". ");
  g.fillText(head, CW / 2, CH / 2, CW * .95);
  if (way) g.fillText(way, CW / 2, CH / 2 + 18 * dpr, CW * .95);
  g.restore();
}

// fftBandHz is the FFT source's filter bandwidth (0: none).
// TRLC-LINKS: REQ-DSO-070
function fftBandHz() { const f = fftUseRaw() ? fftRaw : frame; return (f && f.bandwidth_hz) || 0; }

// fftDroopHz is the output rate of the FFT source's decimation (0: none).
// TRLC-LINKS: REQ-DSO-070
function fftDroopHz() { const f = fftUseRaw() ? fftRaw : frame; return (f && f.droop_hz) || 0; }

// displayNyq is the span the FFT shows (the reduced Nyquist, or the filter's
// band) — used by every FFT frequency mapping so the axis stays self-consistent.
// TRLC-LINKS: REQ-DSO-070
function displayNyq() { let s = null; for (const n of chanNums()) if ((s = spectrumFor(n))) break; return s ? s.nyq : peakNyq(); }

// fftWin is the window of the page's spectra: the scope's (view.fft_window),
// so both show the same levels.
let fftWin = 0;
// fftWinFollow takes the scope's window, set on the LCD, a phone or this page,
// and shows a held record's spectrum through it too.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function fftWinFollow(v) {
  setFromStatus($("fftWin"), v);
  fftWinApply();
}
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function fftWinApply() {
  const v = +$("fftWin").value | 0;
  if (v === fftWin || !FFT_WINDOWS[v]) return;
  fftWin = v;
  peakListLastT = 0; // the list too, past its 1 Hz throttle
  redraw();
  if (ws.cur === "spectrum") specReadout();
}
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
$("fftWin").onchange = () => { $("fftWin")._userAt = performance.now(); fftWinApply(); sheetSet("view.fft_window", fftWin); };

// TRLC-LINKS: REQ-DSO-070
function spectrumFor(ch) {
  const src = peakSrcCh(ch), m = specMemo[ch];
  if (!src || fftNoSamples()) { m.src = null; m.spec = null; return null; } // channel off / env frame: no source
  if (m.src === src && m.win === fftWin) return m.spec;
  m.src = src; m.win = fftWin;
  const g = gapFill(src);
  m.spec = g ? fftReduce(g, peakNyq(), fftBandHz(), FFT_MAX, fftWin, fftDroopHz()) : null;
  return m.spec;
}

// TRLC-LINKS: REQ-DSO-070
function computePeaksCh(ch) {
  const S = fftCh[ch]; S.peaks = []; S.selIdx = new Set();
  if (!chOn(ch) || !chHas(ch)) return null;
  const spec = spectrumFor(ch);
  if (!spec) return null;
  if (spec._peaksMax !== maxPeaks) { spec._peaksMax = maxPeaks; spec._peaks = detectPeaks(spec, { floorDb: -50, maxPeaks }); } // once a spectrum, not a redraw
  S.peaks = spec._peaks;
  // picks follow their tones; a pick whose tone is gone is cleared
  const t = trackPicks(S.sel, S.peaks, spec.binHz, S.lostSince, Date.now());
  S.selIdx = t.idxs; S.sel = t.sel; S.lostSince = t.lostSince;
  return spec;
}

// TRLC-LINKS: REQ-DSO-070
function togglePeakCh(ch, pf) {
  const S = fftCh[ch], i = nearestPeak(S.peaks, pf);
  if (i < 0) return;
  // the picks that hold this peak (trackPicks set them to its frequency); a
  // pick shown lost nearby is not one of them
  const held = S.sel.includes(S.peaks[i].freq);
  if (held) S.sel = S.sel.filter(f => f !== S.peaks[i].freq);
  else S.sel.push(S.peaks[i].freq); // was not selected → add
  peakListLastT = 0; // selection changed: bypass the 1 Hz list throttle this redraw
  redraw();
}

// TRLC-LINKS: REQ-DSO-070
function clearPeaksCh(ch) { fftCh[ch].sel = []; peakListLastT = 0; redraw(); }

// TRLC-LINKS: REQ-DSO-070
function drawFFTHover() {
  if (!fftHover.on || boxZoom.moved) return;
  const nyq = displayNyq();
  const fw = view.fwin, fspan = fw.b - fw.a;
  const frac = fw.a + fftHover.x * fspan;
  const freq = frac * nyq;
  const ptrDb = -fftHover.y * 80;
  const px = fftHover.x * CW, py = fftHover.y * CH;
  ctx.save();
  ctx.strokeStyle = hexA(ink("trigger", "#ffd23f"), .4); ctx.lineWidth = dpr; ctx.setLineDash([3 * dpr, 3 * dpr]);
  ctx.beginPath(); ctx.moveTo(px + .5, 0); ctx.lineTo(px + .5, CH); ctx.stroke();
  ctx.beginPath(); ctx.moveTo(0, py + .5); ctx.lineTo(CW, py + .5); ctx.stroke();
  ctx.setLineDash([]);
  const lines = ["f " + eng(freq, "Hz", 4) + " · ptr " + ptrDb.toFixed(1) + " dB"];
  for (const ch of chanNums()) {
    if (!chanShown(ch)) continue;
    const spec = specMemo[ch].spec;
    if (!spec) continue;
    const k = Math.min(spec.half - 1, Math.round(frac * spec.half)); // bin k stands at k of half (nyq)
    if (k < 0 || k >= spec.half) continue;
    const db = 20 * Math.log10(spec.mags[k] / spec.peak + 1e-12);
    lines.push(chanName(ch) + " " + Math.max(-99.9, db).toFixed(1) + " dB");
  }
  ctx.font = (11 * dpr) + "px system-ui";
  const w = Math.max(...lines.map(t => ctx.measureText(t).width)) + 12 * dpr;
  const h = lines.length * 14 * dpr + 8 * dpr;
  const bx = px + 12 * dpr + w > CW ? px - 12 * dpr - w : px + 12 * dpr;
  const by = Math.max(4 * dpr, Math.min(CH - h - 4 * dpr, py - h / 2));
  ctx.fillStyle = hexA(ink("card"), .88);
  ctx.fillRect(bx, by, w, h);
  ctx.strokeStyle = hexA(ink("trigger", "#ffd23f"), .5); ctx.strokeRect(bx + .5, by + .5, w - 1, h - 1);
  lines.forEach((t, i) => {
    ctx.fillStyle = i === 0 ? ink("trigger", "#ffd24f") : chanColor(+t.slice(2, t.indexOf(" ")));
    ctx.fillText(t, bx + 6 * dpr, by + (i + 1) * 14 * dpr - 2 * dpr);
  });
  ctx.restore();
}

// specFine is a spectrum's curve between its bins (the same windowed samples,
// zero-padded eight times), for a view so narrow that straight lines from bin
// to bin would show as corners. Only drawn: peaks, levels and the table stay
// the bins'. Kept on the spectrum, so a held one is transformed once.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-320
function specFine(spec) {
  if (spec.fine !== undefined) return spec.fine;
  const N = spec.points, x = spec.x, M = Math.min(65536, 8 * N), k = M / N;
  if (!x || k < 2) return (spec.fine = null);
  const mags = windowMags(x, N, M, (spec.half - 1) * k + 1, spec.win);
  if (spec.drop) for (let i = 1; i < mags.length; i++) mags[i] /= spec.drop(i / k * spec.binHz); // as the bins
  let peak = 1e-9;
  for (let i = k; i < mags.length; i++) if (mags[i] > peak) peak = mags[i];
  return (spec.fine = { mags, half: mags.length, peak, span: spec.half * k });
}

// freqStep is the round step (1, 2 or 5) that puts about ten lines on a span.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-308
function freqStep(span) {
  if (!(span > 0)) return 0;
  const raw = span / 12, dec = Math.pow(10, Math.floor(Math.log10(raw))), m = raw / dec;
  return dec * (m <= 1.001 ? 1 : m <= 2.001 ? 2 : m <= 5.001 ? 5 : 10);
}

// The spectrum opens on the strongest tone's first ten harmonics (a 1 kHz
// signal: 0 to 10 kHz) and follows the signal until the user zooms or pans.
const fftOpen = { auto: true, span: 0, a: 0, b: 1 };
// fftOpenView sets that opening window from the peaks just found.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function fftOpenView() {
  const w = view.fwin, o = fftOpen;
  if (!o.auto) return;
  if (Math.abs(w.a - o.a) > 1e-9 || Math.abs(w.b - o.b) > 1e-9) { o.auto = false; return; } // the user's own window
  let top = null;
  for (const p of fftCh[pkChannel()].peaks) if (!top || p.db > top.db) top = p;
  const nyq = displayNyq();
  if (!top || !(top.freq > 0) || !(nyq > 0)) return;
  if (!(o.span > 0) || top.freq < o.span / 40 || top.freq > o.span / 3) { // moved well away: a new span
    const want = 9 * top.freq, dec = Math.pow(10, Math.floor(Math.log10(want))), m = want / dec;
    o.span = dec * (m <= 1 ? 1 : m <= 2 ? 2 : m <= 5 ? 5 : 10);
  }
  o.a = w.a = 0; o.b = w.b = Math.min(1, o.span / nyq);
}
// fftSpan is Reset zoom on a spectrum: the whole span to Nyquist, or from
// there back to the opening view.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function fftSpan() {
  const w = view.fwin, full = w.a <= 0 && w.b >= 1;
  w.a = 0; w.b = 1;
  fftOpen.auto = full; fftOpen.a = 0; fftOpen.b = 1;
  redraw();
}
// fftRangeText is the shown span in one unit: 0–10 kHz.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-310
function fftRangeText() {
  const nyq = displayNyq(), a = view.fwin.a * nyq, b = view.fwin.b * nyq;
  if (!(b > 0)) return "";
  const u = ruUnit(b);
  return ruNum(a, u[0], (b - a) / 10) + "–" + ruNum(b, u[0], (b - a) / 10) + " " + u[1] + "Hz";
}

// fftHeld reports that a redraw would show the spectrum already drawn: every
// channel's source record and scale are the ones drawn, and no pick is
// waiting out its lost tone.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-071
function fftHeld() {
  for (const ch of chanNums()) {
    const m = specMemo[ch], S = fftCh[ch], on = chOn(ch) && chHas(ch);
    if (m.shown !== on) return false;
    if (on && (m.src !== (peakSrcCh(ch) || null) || m.vpc !== chanVpc(frame, ch) || (m.spec && m.spec._peaksMax !== maxPeaks) || m.sel !== S.sel.length || (S.lostSince && S.lostSince.size))) return false;
  }
  return true;
}

// TRLC-LINKS: REQ-DSO-070
function drawFFT() {
  const specs = {};
  for (const ch of chanNums()) {
    const m = specMemo[ch];
    specs[ch] = computePeaksCh(ch);
    m.shown = chOn(ch) && chHas(ch); m.vpc = chanVpc(frame, ch); m.sel = fftCh[ch].sel.length; // what fftHeld compares
  }
  fftOpenView();
  drawGrid(ctx);
  const nyq = displayNyq();
  const fw = view.fwin, fspan = fw.b - fw.a;
  // TRLC-LINKS: REQ-DSO-070
  const yAt = db => CH * Math.max(0, Math.min(1, -db / 80)); // 80 dB span
  for (const ch of chanNums()) {
    const spec = specs[ch];
    updateFFTListCh(ch);
    if (!spec) continue;
    const fine = (spec.half * fspan < CW / 3 && specFine(spec)) || null;
    const { mags, half, peak } = fine || spec;
    // TRLC-LINKS: REQ-DSO-070
    const dbAt = k => 20 * Math.log10(mags[k] / peak + 1e-12);
    // bin (fractional) → screen x through the frequency window
    // TRLC-LINKS: REQ-DSO-070
    const bins = fine ? fine.span : half; // point k stands at k of these (nyq)
    // TRLC-LINKS: REQ-DSO-070
    const xAt = frac => (frac / bins - fw.a) / fspan * (CW - 1);
    const base = chanColor(ch);
    const kLo = Math.max(0, Math.floor(fw.a * bins) - 1);
    const kHi = Math.min(half - 1, Math.ceil(fw.b * bins) + 1);
    ctx.strokeStyle = base; ctx.lineWidth = 1.3 * dpr; ctx.globalAlpha = 0.85; ctx.beginPath();
    if (kHi - kLo > 2 * CW) {
      // More bins than pixels: draw the per-pixel max envelope (peaks are
      // what matter in a spectrum) instead of one lineTo per bin.
      let started = false;
      for (let px = 0; px <= CW; px++) {
        const f0 = fw.a + (px / CW) * fspan, f1 = fw.a + ((px + 1) / CW) * fspan;
        let a = Math.floor(f0 * bins), b = Math.ceil(f1 * bins);
        if (a < 0) a = 0; if (b >= half) b = half - 1;
        if (b < a) continue;
        let mx = 0; for (let k = a; k <= b; k++) if (mags[k] > mx) mx = mags[k];
        const y = yAt(20 * Math.log10(mx / peak + 1e-12));
        if (started) ctx.lineTo(px, y); else { ctx.moveTo(px, y); started = true; }
      }
    } else {
      for (let k = kLo; k <= kHi; k++) { const x = xAt(k), y = yAt(dbAt(k)); if (k === kLo) ctx.moveTo(x, y); else ctx.lineTo(x, y); }
    }
    ctx.stroke(); ctx.globalAlpha = 1;
    // peak markers; selected ones highlighted (palette) + labelled
    ctx.textBaseline = "bottom"; ctx.font = "bold " + (11 * dpr) + "px system-ui";
    const topL = fftCh[ch].peaks.reduce((m, q) => Math.max(m, peakLvl(q)), -Infinity); // labels read re the strongest tone, as Rel
    for (let i = 0; i < fftCh[ch].peaks.length; i++) {
      const p = fftCh[ch].peaks[i], px = (p.freq / nyq - fw.a) / fspan * (CW - 1), py = Math.max(0, yAt(fine ? peakLvl(p) - topL : p.db)), col = selColorCh(ch, i), r = 3 * dpr;
      if (px < -20 || px > CW + 20) continue;
      if (col) { // a pick: its line, and its frequency in a label by the tone
        ctx.strokeStyle = FFTCUR; ctx.lineWidth = dpr;
        ctx.beginPath(); ctx.moveTo(Math.round(px) + .5, 0); ctx.lineTo(Math.round(px) + .5, CH); ctx.stroke();
        const text = eng(p.freq, "Hz") + "  " + (peakLvl(p) - topL).toFixed(1) + " dB", tw = ctx.measureText(text).width + 14 * dpr, h = 20 * dpr;
        const tx = px + 6 * dpr + tw > CW ? px - 6 * dpr - tw : px + 6 * dpr, ty = Math.min(CH - h - 4 * dpr, Math.max(4 * dpr, py + 4 * dpr) + (ch - 1) * (h + 4 * dpr));
        ctx.fillStyle = FFTMARK; ctx.fillRect(tx, ty, tw, h);
        ctx.fillStyle = base; ctx.fillRect(tx, ty, 2 * dpr, h);
        ctx.fillStyle = FFTCUR; ctx.fillText(text, tx + 8 * dpr, ty + h - 4 * dpr);
        continue;
      }
      ctx.fillStyle = base;
      ctx.beginPath(); ctx.moveTo(px, py - r * 2); ctx.lineTo(px - r, py - r * 0.5); ctx.lineTo(px + r, py - r * 0.5); ctx.closePath(); ctx.fill();
    }
    ctx.textBaseline = "alphabetic";
  }
  fftSayNone(ctx);
  // Physics markers on a superres stack: the fine grid extends the axis K×
  // past the RAW Nyquist (no real signal beyond it), and the aligned channel's
  // MEASURED analog rolloff (from caps.vertical.chain) bounds trustworthy
  // amplitude. With BW compensation on, the recovered −3 dB is marked too, so
  // the extended axis + boost can't mislead.
  if (sr.showing && sr.st && sr.st.sampleS > 0) {
    const measF3 = srChainF3(sr.lanes[sr.st.align]); // 0: not measured on this channel
    const marks = [
      { f: 1 / (2 * sr.st.sampleS), label: "raw Nyquist — no real content beyond", col: hexA(ink("dec-bad"), .8) },
      ...(measF3 ? [{ f: measF3, label: "chain −3 dB (measured analog rolloff)", col: hexA(ink("dec-warn"), .7) }] : []),
    ];
    if (sr.comp && sr.compInfo && sr.compInfo.recoveredF3 > 0) {
      marks.push({ f: sr.compInfo.recoveredF3, label: "BW-comp −3 dB (recovered)", col: hexA(ink("dec-good", "#78dc8c"), .85) });
    }
    ctx.font = (10 * dpr) + "px system-ui";
    for (const mk2 of marks) {
      const frac = mk2.f / nyq;
      if (frac <= fw.a || frac >= fw.b) continue;
      const x = (frac - fw.a) / fspan * (CW - 1);
      ctx.strokeStyle = mk2.col; ctx.lineWidth = dpr; ctx.setLineDash([8 * dpr, 5 * dpr]);
      ctx.beginPath(); ctx.moveTo(x + .5, 22 * dpr); ctx.lineTo(x + .5, CH); ctx.stroke();
      ctx.setLineDash([]);
      ctx.fillStyle = mk2.col;
      ctx.save();
      ctx.translate(x - 4 * dpr, CH * 0.45); ctx.rotate(-Math.PI / 2);
      ctx.fillText(mk2.label, 0, 0);
      ctx.restore();
    }
  }
  drawFFTHover();
}

// TRLC-LINKS: REQ-DSO-070
function drawYTPeaks(g) {
  if (view.mode !== "YT" || !frame || frame.is_env) return;
  // Nothing selected and no residual math → the spectra only feed the pick
  // lists. Refresh those at ~1 Hz instead of paying two full-record FFTs per
  // frame (the dominant avoidable per-frame client cost at 20 fps).
  const needFFT = chanNums().some((n) => fftCh[n].sel.length) || /^res\d+$/.test(mathFn);
  if (!needFFT) {
    const now = performance.now();
    if (now - peakListLastT > 1000) {
      peakListLastT = now;
      for (const ch of chanNums()) { computePeaksCh(ch); updateFFTListCh(ch); }
    }
    return;
  }
  for (const ch of chanNums()) { computePeaksCh(ch); updateFFTListCh(ch); }
  g.save();
  g.font = "bold " + (12 * dpr) + "px system-ui";
  let row = 0;
  for (const ch of chanNums()) {
    const S = fftCh[ch];
    // a pick whose tone is gone: its frequency, greyed, until it is cleared
    for (const f of (S.lostSince || new Map()).keys()) {
      g.fillStyle = hexA(ink("dim", "#969696"), .8);
      g.fillText(chanName(ch) + " f = " + eng(f, "Hz", 4) + " lost", CW - 165 * dpr, (18 + row * 15) * dpr);
      row++;
    }
    if (!S.selIdx.size) continue;
    const src = peakSrcCh(ch), zoom = chanZoom(ch), pal = COMPCOLS[ch];
    if (!src) continue; // selections can outlive a channel being toggled off
    let k = 0;
    for (const i of [...S.selIdx].sort((a, b) => a - b)) {
      const f = S.peaks[i].freq, comp = componentMemo(src, f * peakSpanS(src));
      if (comp) {
        const col = pal[k % pal.length];
        drawTrace(g, comp, col, zoom, chanInv(ch)); // on the trace, turned over with it
        g.fillStyle = col;
        g.fillText(chanName(ch) + " f = " + eng(f, "Hz", 4), CW - 165 * dpr, (18 + row * 15) * dpr);
        row++;
      }
      k++;
    }
  }
  g.restore();
}

// peakVolts: absolute amplitude (volts, peak) of a spectral line. |X| of a
// sine of amplitude A through any of the windows is A·N·cg/2 with coherent gain
// cg = 0.5 (fftWindow), so A = 4·|X|/N codes; ×vpc for volts. Parabolic-refined peaks
// under-read by up to ~15% (scalloping) — labelled ≈ for that reason.
// TRLC-LINKS: REQ-DSO-070
function peakVolts(ch, p) {
  const spec = specMemo[ch].spec, src = specMemo[ch].src;
  if (!spec || !frame) return 0;
  const vpc = chanVpc(frame, ch);
  // The fitted tone, not the Hann bin: between bins the bin reads up to
  // 1.42 dB low (scalloping) — 1.70 V for a 1.98 V fundamental.
  const span = src ? peakSpanS(src) : 0;
  if (src && span > 0) { // a fit over the whole record: once a tone of a spectrum
    const memo = spec._tones || (spec._tones = new Map());
    let a = memo.get(p.freq);
    if (a === undefined) memo.set(p.freq, a = toneAmplitude(src, p.freq * span) / (spec.recDrop ? spec.recDrop(p.freq) : 1)); // less the decimation's droop, as the level
    return a * vpc;
  }
  const N = spec.points; // the transform's length (half counts the bins kept below a filter's band)
  const mag = spec.peak * Math.pow(10, peakLvl(p) / 20);
  return 4 * mag / N * vpc;
}

// Noise-floor magnitude of a channel's current spectrum = the MEDIAN AC-bin
// magnitude (the handful of real peaks are sparse, so they don't move the
// median). Memoized on the spectrum object, so the sort runs once per new
// spectrum, not per redraw. Lets each selected peak report its SNR above the
// floor — on a stack that's the improved (crunched) per-frequency figure.
// TRLC-LINKS: REQ-DSO-070
function specFloor(ch) {
  const spec = specMemo[ch] && specMemo[ch].spec;
  if (!spec) return 0;
  if (spec._floor !== undefined) return spec._floor;
  const lo = Math.max(1, Math.floor(spec.half * 0.02)); // skip DC / near-DC
  const m = spec.mags;
  const tmp = Float64Array.from(m.subarray ? m.subarray(lo, spec.half) : m.slice(lo, spec.half)).sort(); // typed: numeric, no comparator call
  spec._floor = tmp.length ? tmp[tmp.length >> 1] : 0;
  return spec._floor;
}

// updateFFTSel fills SPECTRUM's Selected tone panel for the picked peaks of
// the table's channel: the tone's frequency, its level in dBV, its level
// relative to the channel's strongest peak (dB), the amplitude and the SNR
// above the noise floor. A pick follows its frequency, never its row, so a
// table that reorders keeps the same tone; a tone gone from the spectrum is
// shown as lost until it is cleared.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-320
function updateFFTSel(ch) {
  const el = $("fftSel");
  const S = fftCh[ch];
  if (ch !== pkChannel()) return;
  const lost = [...(S.lostSince || new Map()).keys()];
  let html = "", sub = "";
  if (!peaksVisible() || (!S.selIdx.size && !lost.length)) {
    html = `<div class="sub">No tone picked. Click a peak in the table or on the plot.</div>`;
  } else {
    const spec = specMemo[ch] && specMemo[ch].spec, floor = specFloor(ch);
    const H = spec ? harmonics(S.peaks, spec) : { harm: [], topDb: S.peaks.reduce((m, q) => Math.max(m, peakLvl(q)), -Infinity) };
    const picked = [...S.selIdx].sort((a, b) => a - b).filter((i) => S.peaks[i]);
    for (const i of picked) {
      const p = S.peaks[i], lv = peakDBV(ch, p), name = peakName(p, i, H.harm[i], spec);
      if (!sub) sub = name;
      let snr = "—";
      if (spec && floor > 0) {
        const d = 20 * Math.log10((spec.peak * Math.pow(10, peakLvl(p) / 20)) / floor);
        snr = d.toFixed(0) + " dB (≈" + Math.max(0, d / 6.02).toFixed(1) + " bit)";
      }
      // TRLC-LINKS: REQ-DSO-320
      const fact = (k, v, cls) => `<div class="fact"><span>${k}</span><b${cls ? ` class="${cls}"` : ""}>${escHTML(v)}</b></div>`;
      if (picked.length > 1) html += `<div class="cap cc${ch}">CH${ch} · ${escHTML(name)}</div>`;
      html += fact("Frequency", eng(p.freq, "Hz", 4), "cc" + ch) +
        fact("Level", Number.isFinite(lv) ? lv.toFixed(2) + " dBV" : "—") +
        fact("Relative", (peakLvl(p) - H.topDb).toFixed(2) + " dB") +
        fact("Amplitude", "≈" + eng(peakVolts(ch, p), "Vpk", 3)) +
        fact("SNR", snr);
    }
    if (picked.length >= 2) {
      const fs = picked.map((i) => S.peaks[i].freq).sort((a, b) => a - b);
      html += `<div class="fact"><span>Δf · ratio</span><b>${eng(fs[1] - fs[0], "Hz", 3)} · ${(fs[1] / fs[0]).toFixed(3)}</b></div>`;
    }
    for (const f of lost) html += `<div class="fact pk-lost"><span>Lost</span><b>${eng(f, "Hz", 4)} · the tone is gone</b></div>`;
  }
  if (el.dataset.sig !== html) { el.dataset.sig = html; el.innerHTML = html; }
  const ts = $("toneSub");
  if (ts && ts.textContent !== sub) ts.textContent = sub;
}

// pkChannel is the channel SPECTRUM's peak table shows (its C1/C2 choice).
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function pkChannel() { const n = +$("pkCh").value | 0; return chanNums().includes(n) ? n : 1; }

// peakDBV is a peak's level in dBV (RMS) from its tone level (peaks.js lvl: the
// Hann bin corrected for scalloping, within 0.06 dB between bins): amplitude =
// 4·|X|/N codes (coherent gain 0.5, N the transform's points - not twice the
// bins a decimated capture's band keeps) × volts per code, ÷ √2 for RMS. The
// Rel column and THD use the same tone levels, as the LCD's table does.
// TRLC-LINKS: REQ-DSO-216
function peakDBV(ch, p) {
  const spec = specMemo[ch] && specMemo[ch].spec;
  if (!spec || !frame) return -Infinity;
  const vpc = chanVpc(frame, ch);
  const v = 4 * spec.peak * Math.pow(10, peakLvl(p) / 20) / spec.points * vpc / Math.SQRT2;
  return v > 0 ? 20 * Math.log10(v) : -Infinity;
}

// updateFFTListCh renders the peak table when it shows this channel: rank,
// frequency, level (dBV, from the fitted tone), level relative to the largest
// peak, and the harmonic number of the largest peak (peaks.js harmonics()).
// Rows keep their elements while the count holds, so a click is never dropped.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function updateFFTListCh(ch) {
  if (ch !== pkChannel()) return;
  const body = $("fftBody");
  if (!(chOn(ch) && chHas(ch))) {
    const t = `<tr><td class="e" colspan="4">${!chOn(ch) ? "CH" + ch + " is off — turn it on to list its peaks." : "No sampled CH" + ch + " record yet."}</td></tr>`;
    if (body.dataset.sig !== t) { body.dataset.sig = t; body.innerHTML = t; }
    $("pkSub").textContent = "";
    updateFFTSel(ch);
    return;
  }
  const S = fftCh[ch], need = S.peaks.length;
  const H = harmonics(S.peaks, specMemo[ch].spec);
  let rows = body.querySelectorAll("tr.pk");
  if (rows.length !== need || body.dataset.sig !== "rows") {
    let html = "";
    for (let i = 0; i < need; i++) html += `<tr class="pk pick" data-i="${i}" tabindex="0" aria-selected="false"><td class="ph l"></td><td class="pf cc${ch}"></td><td class="pl"></td><td class="pr"></td></tr>`;
    if (!need) html = `<tr><td class="e" colspan="4">No peaks above the floor.</td></tr>`;
    body.innerHTML = html;
    body.dataset.sig = need ? "rows" : "none";
    rows = body.querySelectorAll("tr.pk");
  }
  for (let i = 0; i < need; i++) {
    const p = S.peaks[i], tr = rows[i], col = selColorCh(ch, i);
    if (tr._freq !== p.freq) { tr._freq = p.freq; tr.dataset.freq = p.freq; } // selection carries the FREQUENCY
    if (tr._col !== col) { // null: not picked, as the row is made
      tr._col = col;
      tr.classList.toggle("is-sel", !!col);
      tr.style.boxShadow = col ? `inset 3px 0 0 ${col}` : "";
      tr.setAttribute("aria-selected", col ? "true" : "false");
    }
    const lv = peakDBV(ch, p);
    // TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
    const set = (cls, t) => { const c = tr.querySelector(cls); if (c.textContent !== t) c.textContent = t; };
    set(".pf", eng(p.freq, "Hz", 4));
    set(".pl", Number.isFinite(lv) ? lv.toFixed(2) + " dBV" : "—");
    set(".pr", (peakLvl(p) - H.topDb).toFixed(2) + " dB");
    set(".ph", peakName(p, i, H.harm[i], specMemo[ch].spec));
  }
  shellText($("pkSub"), "CH" + ch);
  updateFFTSel(ch);
}

// TRLC-LINKS: REQ-DSO-070
function updateFFTLists() { for (const n of chanNums()) updateFFTListCh(n); }

// ==== wiring ====

// ---- peak-table selection wiring ----
// One delegated handler on the (never-replaced) tbody. Toggling by the row's
// own frequency is robust to the list re-sorting between render and click.
$("fftBody").addEventListener("click", ev => {
  const tr = ev.target.closest(".pk");
  if (!tr || tr.dataset.freq == null) return;
  togglePeakCh(pkChannel(), +tr.dataset.freq);
});
$("fftBody").addEventListener("keydown", ev => {
  const tr = ev.target.closest(".pk");
  if (!tr) return;
  if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); tr.click(); }
  else if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
    const nx = ev.key === "ArrowDown" ? tr.nextElementSibling : tr.previousElementSibling;
    if (nx) { ev.preventDefault(); nx.focus(); }
  }
});
// Clear selection drops the picks of the shown channel: the view only, no
// acquisition setting is sent.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-320
$("fftClear").onclick = () => { clearPeaksCh(pkChannel()); const S = fftCh[pkChannel()]; if (S.lostSince) S.lostSince.clear(); updateFFTLists(); };
// peakCountApply lists as many peaks as the count field holds (1..64); a field
// being emptied or typed in keeps the count.
// TRLC-LINKS: REQ-DSO-070
let peakCountSet = 8; // the count last set here or told by the scope, not a digit typed on the way
// TRLC-LINKS: REQ-DSO-070
function peakCountApply() {
  const v = Math.round(+$("fftN").value);
  if (!(v >= 1)) return;
  maxPeaks = Math.min(64, v);
  peakListLastT = 0;
  for (const ch of chanNums()) computePeaksCh(ch);
  updateFFTLists(); redraw();
}
// Typing, the spinner and a pasted value (input) list at once; a committed
// edit (change) is the scope's peak count too (view.peaks), as on the LCD.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
$("fftN").oninput = () => { $("fftN")._userAt = performance.now(); peakCountApply(); };
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
$("fftN").onchange = () => {
  const v = numTyped("fftN", "Peaks", peakCountSet, { int: true });
  peakCountApply(); // the one given back too
  if (v === null) return;
  $("fftN")._userAt = performance.now();
  peakCountSet = maxPeaks;
  sheetSet("view.peaks", maxPeaks);
};
// pkCountFollow shows the scope's peak count (view.peaks, set on the LCD, a
// phone or this page) as the count listed here.
// TRLC-LINKS: REQ-DSO-216
function pkCountFollow(n) {
  peakCountSet = n;
  const el = $("fftN"), before = el.value;
  setFromStatus(el, n);
  if (el.value !== before) peakCountApply();
}
// pkShow shows SPECTRUM's peak table for the channel chosen.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function pkShow() { $("fftBody").dataset.sig = ""; $("fftSel").textContent = ""; computePeaksCh(pkChannel()); updateFFTLists(); }
// pkFollow shows the scope's FFT source (view.fft_source, set on the LCD,
// a phone or this page) as SPECTRUM's channel.
// TRLC-LINKS: REQ-DSO-216
function pkFollow(ch) {
  const el = $("pkCh"), before = el.value;
  setFromStatus(el, ch);
  if (el.value !== before) pkShow();
}
// A choice here is the scope's FFT source, as on the LCD.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
$("pkCh").onchange = () => { $("pkCh")._userAt = performance.now(); pkShow(); sheetSet("view.fft_source", pkChannel() - 1); };

// fftChans gives every caps channel its peak list, spectrum memo and pick
// palette (channels 1 and 2 have theirs from the start: C1 warm, C2 cool;
// a channel past them takes the palette of its parity).
// TRLC-LINKS: REQ-DSO-070
function fftChans() {
  for (const n of chanNums()) {
    if (!fftCh[n]) fftCh[n] = { peaks: [], sel: [], selIdx: new Set() };
    if (!specMemo[n]) specMemo[n] = { src: null, spec: null };
    if (!COMPCOLS[n]) COMPCOLS[n] = COMPCOLS[2 - (n % 2)];
  }
}
CAPS_HOOKS.push(fftChans);
