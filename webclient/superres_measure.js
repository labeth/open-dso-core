// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// superres_measure.js — post-stack model fit + measurement (dual-mode).

// srModelFit least-squares-fits a sum of sinusoids at the top spectral peaks
// of the stacked waveform (frequencies from peaksLib.spectrum/detectPeaks),
// returning {freqs, synth(nOut)} for an arbitrarily dense reconstruction.
// Linear LSQ per frequency pair (sin,cos) + DC over the FILLED bins only.
"use strict";

if (typeof require !== "undefined") { Object.assign(globalThis, require("./superres_math.js"), require("./superres_template.js"), require("./superres_gate.js")); }

// TRLC-LINKS: REQ-DSO-019
function srModelFit(mean, K, sampleS, peaksLib, nPeaks) {
  // Decimate a huge stack up front: the fit's frequencies and coefficients are
  // span-limited, so the K× fine-grid points don't change the result, and a
  // full 1.3M-element gap-fill + normal-equations pass froze for ~0.4 s. The
  // dense output (synth) is unaffected — it evaluates the fitted sinusoids at
  // any density. dt scales by the decimation so the time axis is unchanged.
  const FIT_MAX = 32768;
  let dec = 1;
  if (mean.length > FIT_MAX) {
    dec = Math.ceil(mean.length / FIT_MAX);
    const m2 = new Float32Array(Math.floor(mean.length / dec));
    for (let i = 0; i < m2.length; i++) m2[i] = mean[i * dec];
    mean = m2;
  }
  const dt = (sampleS / K) * dec;
  // The spectrum needs a UNIFORM grid: gap-fill unfilled bins by linear
  // interpolation between their filled neighbours (gaps are rare in a
  // well-filled stack; bail out below 50% fill).
  const nb = mean.length;
  const grid = new Float64Array(nb);
  const vals = [], idx = [];
  let last = -1, lastV = 0;
  for (let i = 0; i < nb; i++) {
    if (mean[i] >= 0) {
      if (last < i - 1) {
        const v0 = last >= 0 ? lastV : mean[i];
        for (let j = last + 1; j < i; j++) grid[j] = v0 + (mean[i] - v0) * (last >= 0 ? (j - last) / (i - last) : 0);
      }
      grid[i] = mean[i];
      vals.push(mean[i]); idx.push(i);
      last = i; lastV = mean[i];
    }
  }
  for (let j = last + 1; j < nb; j++) grid[j] = lastV; // trailing gap: hold
  if (vals.length < 64 || vals.length < nb / 2) return null;
  // Cap the FFT input: only the low-frequency peaks matter for the fit, and a
  // 1M-point FFT froze for ~130 ms. Decimating preserves peak frequencies
  // (span-limited resolution); the fit uses the full-resolution grid anyway.
  let fgrid = grid, fdt = dt;
  const fftDec = Math.max(1, Math.ceil(nb / 32768));
  if (fftDec > 1) {
    fgrid = new Float64Array(Math.floor(nb / fftDec));
    for (let i = 0; i < fgrid.length; i++) fgrid[i] = grid[i * fftDec];
    fdt = dt * fftDec;
  }
  const spec = peaksLib.spectrum(fgrid, 1 / (2 * fdt));
  if (!spec) return null;
  // A one-cycle gate puts its dominant content in the unresolved DC/first
  // bins. Peak detection excludes those bins; fitting the remaining noise
  // would invent high-frequency components instead of modelling the signal.
  let dominant = 0;
  for (let k = 1; k < spec.mags.length; k++) if (spec.mags[k] > spec.mags[dominant]) dominant = k;
  if (dominant < 2) return null;
  const peaks = peaksLib.detectPeaks(spec, { floorDb: -60, maxPeaks: nPeaks || 6 });
  if (!peaks.length) return null;
  const freqs = peaks.map(p => p.freq);
  // Accumulate the normal equations (AᵀA)x = Aᵀy directly — never
  // materialize the design matrix (up to ~1.3M rows on a deep stack). Large
  // stacks are strided down to ~200k rows; statistically equivalent.
  const cols = 1 + 2 * freqs.length;
  const stride = Math.max(1, Math.floor(idx.length / 200000));
  const ata = Array.from({ length: cols }, () => new Float64Array(cols));
  const aty = new Float64Array(cols);
  const row = new Float64Array(cols);
  row[0] = 1;
  for (let r = 0; r < idx.length; r += stride) {
    const t = idx[r] * dt, y = vals[r];
    for (let f = 0; f < freqs.length; f++) {
      const w = 2 * Math.PI * freqs[f] * t;
      row[1 + 2 * f] = Math.sin(w);
      row[2 + 2 * f] = Math.cos(w);
    }
    for (let i = 0; i < cols; i++) {
      aty[i] += row[i] * y;
      for (let j = i; j < cols; j++) ata[i][j] += row[i] * row[j];
    }
  }
  for (let i = 0; i < cols; i++) for (let j = 0; j < i; j++) ata[i][j] = ata[j][i];
  for (let i = 0; i < cols; i++) { // elimination with partial pivot
    let p = i;
    for (let r = i + 1; r < cols; r++) if (Math.abs(ata[r][i]) > Math.abs(ata[p][i])) p = r;
    if (Math.abs(ata[p][i]) < 1e-12) return null;
    [ata[i], ata[p]] = [ata[p], ata[i]];
    [aty[i], aty[p]] = [aty[p], aty[i]];
    for (let r = i + 1; r < cols; r++) {
      const f = ata[r][i] / ata[i][i];
      for (let c = i; c < cols; c++) ata[r][c] -= f * ata[i][c];
      aty[r] -= f * aty[i];
    }
  }
  const x = new Float64Array(cols);
  for (let i = cols - 1; i >= 0; i--) {
    let s = aty[i];
    for (let c = i + 1; c < cols; c++) s -= ata[i][c] * x[c];
    x[i] = s / ata[i][i];
  }
  return {
    freqs,
    coeffs: x,
    // TRLC-LINKS: REQ-DSO-019
    synth(nOut) {
      const out = new Float32Array(nOut);
      const dtOut = (mean.length * dt) / nOut;
      for (let i = 0; i < nOut; i++) {
        const t = i * dtOut;
        let v = x[0];
        for (let f = 0; f < freqs.length; f++) {
          const w = 2 * Math.PI * freqs[f] * t;
          v += x[1 + 2 * f] * Math.sin(w) + x[2 + 2 * f] * Math.cos(w);
        }
        out[i] = v;
      }
      return out;
    },
  };
}

// srCouple is a stack's codes as its channel shows them: under AC coupling (1)
// about the centre, under GND (2) a flat line there; -1 stays a gap.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-096
function srCouple(codes, cpl) {
  if (!codes || cpl !== 1 && cpl !== 2) return codes;
  let sum = 0, n = 0;
  for (let i = 0; i < codes.length; i++) if (codes[i] >= 0) { sum += codes[i]; n++; }
  const by = n ? 128 - sum / n : 0, out = new Float32Array(codes.length);
  for (let i = 0; i < codes.length; i++) out[i] = codes[i] < 0 ? -1 : cpl === 2 ? 128 : Math.max(0, Math.min(255, codes[i] + by));
  return out;
}

// srRails are the ends of the converter a stack's codes came from: the frames' rail,
// an 8-bit one's 6 and 253 otherwise (srClipped).
// TRLC-LINKS: REQ-DSO-019
function srRails(rail) { return [Math.max(6, rail ? rail[0] + 0.5 : 0), Math.min(253, rail ? rail[1] - 0.5 : 255)]; }

// srCut says which ends of the converter a stack reaches, in more than two of its
// points: 1 the low one, 2 the high one, 3 both.
// TRLC-LINKS: REQ-DSO-019
function srCut(codes, rail) {
  const [lo, hi] = srRails(rail);
  let l = 0, h = 0;
  for (let i = 0; i < codes.length; i++) { const v = codes[i]; if (v >= 0 && v <= lo) l++; else if (v >= hi) h++; }
  return (l > 2 ? 1 : 0) + (h > 2 ? 2 : 0);
}

// srAsk is what the scope is asked to measure of a stack (POST /api/measure): its
// codes as Q8.8 words, at most max of them, gaps at the ends left off and ones
// inside bridged; how many points a word are, and the scale the codes were brought
// into the words' range with (1 but for a compensated stack that leaves it). null
// for too little.
// TRLC-LINKS: REQ-DSO-019
function srAsk(codes, max) {
  let a = 0, b = codes.length - 1, lo = 0, hi = 255;
  while (a <= b && codes[a] < 0) a++;
  while (b >= a && codes[b] < 0) b--;
  if (b - a + 1 < 16) return null;
  for (let i = a; i <= b; i++) if (codes[i] > hi) hi = codes[i];
  const scale = Math.max(1, (hi - 128) / 127), step = Math.ceil((b - a + 1) / max);
  const words = new Uint16Array(Math.floor((b - a) / step) + 1);
  let last = codes[a];
  for (let k = 0, i = a; k < words.length; k++, i += step) {
    let v = codes[i];
    if (v < 0) { // a bin nothing fell in: on the line between its neighbours
      let j = i;
      while (codes[j] < 0) j++;
      v = last + (codes[j] - last) * (step / (j - i + step));
    }
    last = v;
    words[k] = Math.max(0, Math.min(65535, Math.round((128 + (v - 128) / scale) * 256)));
  }
  return { words, step, scale };
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = { srModelFit, srCouple, srRails, srCut, srAsk };
}
