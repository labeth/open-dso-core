// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// superres_comp.js — analog-falloff compensation (DSP bandwidth enhancement)
// for the super-res stack. De-embeds a channel's MEASURED magnitude response
// (scope front-end + probe, supplied per channel by the scope's capabilities)
// by reshaping the crunched spectrum toward a flat target, flattening probe
// peaking and recovering resolution the analog rolloff cost. It runs on the
// STACK — whose extra ENOB (≈+2..4 bits) is the SNR headroom the high-frequency
// boost spends, so amplified noise stays below the single-shot floor. A plain
// single frame has no headroom to give; the stack does.
//
// Each probe, ground lead and channel has its own response, measured on the
// scope by the square-wave HARMONIC-COMB method (POST /api/usercal/response)
// and published in GET /api/caps (vertical.chain). The functions here take the
// channel's table {df, h[, f3]} as an argument or option and NEVER fall back to
// a fixed default table; a channel without a table is left uncompensated.
//
// Beyond the end of a table, srCompCalH continues a matched 2-pole rolloff tail
// (SRCOMP_FCA = SRCOMP_FCB = 120 MHz) so the response decays smoothly above the
// calibrated band. Gain is allowed below 1 where |H| > 1 so probe peaking is
// cut back to flat.

"use strict";

// Named example response table kept ONLY for unit and parity tests (never used
// as a default by the page): 51 points, 0..200 MHz on a 4 MHz grid, measured
// on a ×10 passive probe with its ground lead on one channel at 1 GS/s
// (combined 1/2.5/5/10/25/31.25 MHz square-wave harmonic combs; +3.5 dB peak
// at 52 MHz, first −3 dB crossing at 72.8 MHz, −6.5 dB dip at 84 MHz).
const SRCOMP_EXAMPLE = Object.freeze({
  df: 4e6,
  h: Object.freeze([
    1.0, 1.0006, 1.0084, 1.0235, 1.0445, 1.0714, 1.1116, 1.126,
    1.1494, 1.2175, 1.3028, 1.3874, 1.4392, 1.5014, 1.455, 1.3723,
    1.0834, 0.8443, 0.7242, 0.6335, 0.4958, 0.4751, 0.5132, 0.6027,
    0.653, 0.6657, 0.6394, 0.7407, 0.7915, 0.7105, 0.6419, 0.6025,
    0.5802, 0.5367, 0.4755, 0.464, 0.4228, 0.4187, 0.4187, 0.3818,
    0.293, 0.2148, 0.2001, 0.21, 0.2543, 0.284, 0.2623, 0.2282,
    0.2065, 0.2034, 0.2513,
  ]),
  f3: 72.8e6,
});

const SRCOMP_FCA = 120e6; // 2-pole rolloff tail beyond the end of a measured table
const SRCOMP_FCB = 120e6;
const SRCOMP_MIN_DF = 1e5;
const SRCOMP_MAX_DF = 1e8;
const SRCOMP_MAX_POINTS = 256;
const SRCOMP_MAX_SCAN = 2e9;

const SRCOMP_DEFAULT = { fbw: 150e6, order: 3, eps: 0.06, gmax: 6 };

// srCompTable(tab): normalise a channel response table {df, h[, f3]} (also
// accepts wire keys {df_hz, h[, f3_hz]}). Returns null when missing or unusable
// (non-finite/out-of-range df, < 2 or > 256 points, any non-finite or <= 0
// entry in h, or invalid f3). Never falls back to SRCOMP_EXAMPLE.
// TRLC-LINKS: REQ-DSO-142
function srCompTable(tab) {
  if (!tab || typeof tab !== "object") return null;
  const rawDf = tab.df !== undefined ? tab.df : tab.df_hz;
  if (typeof rawDf !== "number" || !Number.isFinite(rawDf) || rawDf < SRCOMP_MIN_DF || rawDf > SRCOMP_MAX_DF) return null;
  const h = tab.h;
  if (!(Array.isArray(h) || ArrayBuffer.isView(h)) || !(h.length >= 2 && h.length <= SRCOMP_MAX_POINTS)) return null;
  for (let i = 0; i < h.length; i++) {
    const v = h[i];
    if (typeof v !== "number" || !Number.isFinite(v) || !(v > 0)) return null;
  }
  const rawF3 = tab.f3 !== undefined ? tab.f3 : tab.f3_hz;
  let f3 = 0;
  if (rawF3 !== undefined && rawF3 !== null) {
    if (typeof rawF3 !== "number" || !Number.isFinite(rawF3) || rawF3 < 0) return null;
    f3 = rawF3;
  }
  return { df: rawDf, h, f3 };
}

// srCompCalH(f, table): measured chain response at |f|, linearly interpolated
// over table {df, h}. Beyond the end of the table, continue a matched 2-pole
// rolloff tail (SRCOMP_FCA = SRCOMP_FCB = 120 MHz) so the response decays
// smoothly above the calibrated band. Returns 1 (flat) when table is missing.
// TRLC-LINKS: REQ-DSO-142
function srCompCalH(f, table) {
  const t = srCompTable(table);
  if (!t) return 1;
  f = Math.abs(f);
  const df = t.df, tab = t.h, last = (tab.length - 1) * df;
  if (f <= 0) return tab[0];
  if (f >= last) {
    // TRLC-LINKS: REQ-DSO-142
    const tp = ff => 1 / Math.sqrt((1 + (ff / SRCOMP_FCA) ** 2) * (1 + (ff / SRCOMP_FCB) ** 2));
    const k = tab[tab.length - 1] / tp(last); // match the table at the boundary
    return Math.max(1e-4, k * tp(f));
  }
  const i = Math.floor(f / df), w = f / df - i;
  return tab[i] * (1 - w) + tab[i + 1] * w;
}

// srCompMeasF3(table): first −3 dB crossing of table's magnitude response.
// Uses table.f3 when supplied (> 0); otherwise linearly interpolates in dB
// across table.h (matching usercal's responseF3Hz). Returns 0 when table is
// missing or never drops to −3 dB inside the measured table.
// TRLC-LINKS: REQ-DSO-142
function srCompMeasF3(table) {
  const t = srCompTable(table);
  if (!t) return 0;
  if (t.f3 > 0) return t.f3;
  let prevDb = 20 * Math.log10(Math.max(1e-9, t.h[0]));
  for (let i = 1; i < t.h.length; i++) {
    const db = 20 * Math.log10(Math.max(1e-9, t.h[i]));
    if (prevDb > -3 && db <= -3) {
      return ((i - 1) + (-3 - prevDb) / (db - prevDb)) * t.df;
    }
    prevDb = db;
  }
  return 0;
}

// srCompTargetH(f): flat-top target response, −3 dB at fbw, order-`order`
// super-Gaussian (flat through ~0.75·fbw then a clean roll that bounds the
// high-frequency noise gain).
// TRLC-LINKS: REQ-DSO-142
function srCompTargetH(f, fbw, order) {
  return Math.exp(-0.6931471805599453 * Math.pow(Math.abs(f) / fbw, 2 * order));
}

// srCompGain(f, o, table): the real, zero-phase de-embed gain G(f) for table
// (passed as the 3rd argument or o.table). Wiener inverse of H_chain (eps
// regularises the division) reshaped to the target; capped at gmax and allowed
// below 1 where H_chain > 1 (cutting probe resonance back to flat). Zero-phase
// (real, even) — corrects magnitude only, so edges sharpen symmetrically with
// no added group delay. Returns 1 (no-op) when no table is provided.
// TRLC-LINKS: REQ-DSO-142
function srCompGain(f, o, table) {
  const opts = o || SRCOMP_DEFAULT;
  const t = srCompTable(table || opts.table);
  if (!t) return 1;
  const fbw = opts.fbw || SRCOMP_DEFAULT.fbw;
  const order = opts.order || SRCOMP_DEFAULT.order;
  const eps = opts.eps || SRCOMP_DEFAULT.eps;
  const gmax = opts.gmax || SRCOMP_DEFAULT.gmax;
  const hc = srCompCalH(f, t), ht = srCompTargetH(f, fbw, order);
  const g = (ht * hc) / (hc * hc + eps * eps);
  return g > gmax ? gmax : g;
}

// srCompInfo(opts, table): filter figures independent of the data — peak boost
// (dB, >= 0 since DC is held at unity in srCompensate), the first −3 dB
// crossing of the compensated response (Hc·G), and measF3 of the table (passed
// as 2nd argument or opts.table). Returns zeros when no table is provided.
// TRLC-LINKS: REQ-DSO-142
function srCompInfo(opts, table) {
  const o = Object.assign({}, SRCOMP_DEFAULT, opts || {});
  const t = srCompTable(table || o.table);
  if (!t) return { peakBoostDb: 0, recoveredF3: 0, fbw: o.fbw, measF3: 0 };
  const last = (t.h.length - 1) * t.df;
  const fbw = Number.isFinite(o.fbw) && o.fbw > 0 ? o.fbw : SRCOMP_DEFAULT.fbw;
  const scanMax = Math.min(SRCOMP_MAX_SCAN, Math.max(400e6, last * 2, fbw * 2));
  let peak = 1, f3 = 0, prevDb = 0, prevF = 0;
  for (let f = 0; f <= scanMax; f += 0.5e6) {
    const g = srCompGain(f, o, t);
    if (g > peak) peak = g;
    const respDb = 20 * Math.log10(Math.max(1e-9, srCompCalH(f, t) * g));
    if (f3 === 0 && f > 0 && respDb <= -3 && prevDb > -3) {
      f3 = prevF + (f - prevF) * (-3 - prevDb) / (respDb - prevDb); // linear interp
    }
    prevDb = respDb; prevF = f;
  }
  return { peakBoostDb: 20 * Math.log10(peak), recoveredF3: f3, fbw: o.fbw, measF3: srCompMeasF3(t) };
}

// srCompAuto(bitsGained, rawNyqHz, spend, table): choose the compensation to
// spend the stack's MEASURED noise reduction as high-frequency boost. The boost
// G(f) amplifies the stack noise at f by G(f); the stack is quieter than one
// raw frame by 2^bitsGained, so the largest boost that keeps the compensated
// trace no noisier than a single acquisition is 2^bitsGained (= bitsGained·6.02
// dB). We spend a fraction `spend` of that budget and pick the HIGHEST
// recovered bandwidth whose peak boost fits — so a longer stack (more bits)
// automatically recovers a higher −3 dB. Ceilings: 0.8·raw ADC Nyquist (no real
// signal beyond Nyquist) and the end of the measured table (so auto never
// targets the extrapolated tail). Attaches `table` to the returned opts object.
// TRLC-LINKS: REQ-DSO-142
function srCompAuto(bitsGained, rawNyqHz, spend, table) {
  const t = srCompTable(table);
  const s = Number.isFinite(spend) && spend > 0 ? spend : 0.8;
  const bg = Number.isFinite(bitsGained) && bitsGained > 0 ? bitsGained : 0;
  const budgetDb = bg * 6.0206 * s;
  const budgetLin = Math.pow(10, budgetDb / 20);
  const eps = Math.min(0.12, 0.5 / budgetLin); // Wiener floor admits up to `budgetLin` boost
  const gmax = budgetDb > 0 ? budgetLin * 1.25 : 1; // hard cap just above the budget; unity (cut-only) with 0 bits
  const order = 3;
  // Ceiling = min(table end, 0.8·raw Nyquist): auto never targets the
  // extrapolated tail beyond the measured table and never pushes past
  // 0.8·Nyquist. The endpoint detrend in srCompensate prevents wrap ringing on
  // gated steps even at high boost.
  const tabEnd = t ? (t.h.length - 1) * t.df : 200e6;
  const nyq = Number.isFinite(rawNyqHz) && rawNyqHz > 0 ? rawNyqHz : 250e6;
  const ceil = Math.min(tabEnd, 0.8 * nyq);
  const floor = Math.min(t ? t.df : 1e6, ceil);
  // TRLC-LINKS: REQ-DSO-142
  const peak = fbw => srCompInfo({ fbw, eps, gmax, order }, t).peakBoostDb;
  // TRLC-LINKS: REQ-DSO-142
  const mk = fbw => ({ fbw, eps, gmax, order, budgetDb, bitsGained: bg, auto: true, table: t });
  if (peak(ceil) <= budgetDb) return mk(ceil);
  if (peak(floor) >= budgetDb) return mk(floor);
  let lo = floor, hi = ceil;
  for (let i = 0; i < 26; i++) { const mid = (lo + hi) / 2; if (peak(mid) <= budgetDb) lo = mid; else hi = mid; }
  return mk(lo);
}

// ---- radix-2 iterative FFT (in place). n MUST be a power of two. inverse:
// conjugate-FFT-conjugate with 1/n scaling. re/im are Float64Array(n). ----
// TRLC-LINKS: REQ-DSO-142
function srCompFFT(re, im, inverse) {
  const n = re.length;
  for (let i = 1, j = 0; i < n; i++) {
    let bit = n >> 1;
    for (; j & bit; bit >>= 1) j ^= bit;
    j ^= bit;
    if (i < j) { const tr = re[i]; re[i] = re[j]; re[j] = tr; const ti = im[i]; im[i] = im[j]; im[j] = ti; }
  }
  for (let len = 2; len <= n; len <<= 1) {
    const ang = (inverse ? 2 : -2) * Math.PI / len;
    const wr = Math.cos(ang), wi = Math.sin(ang);
    for (let i = 0; i < n; i += len) {
      let cr = 1, ci = 0;
      for (let k = 0; k < len / 2; k++) {
        const a = i + k, b = i + k + len / 2;
        const xr = re[b] * cr - im[b] * ci, xi = re[b] * ci + im[b] * cr;
        re[b] = re[a] - xr; im[b] = im[a] - xi;
        re[a] += xr; im[a] += xi;
        const ncr = cr * wr - ci * wi; ci = cr * wi + ci * wr; cr = ncr;
      }
    }
  }
  if (inverse) { // n is a power of two: * (1/n) is exactly / n, without a divide a bin
    const inv = 1 / n;
    for (let i = 0; i < n; i++) { re[i] *= inv; im[i] *= inv; }
  }
}

// srCompResample: circular linear resample src[0..M-1] → length Ndst over the
// SAME time span (so frequency bin k always maps to k/T, independent of N).
// TRLC-LINKS: REQ-DSO-142
function srCompResample(src, M, Ndst) {
  const dst = new Float64Array(Ndst);
  const ratio = M / Ndst;
  for (let j = 0; j < Ndst; j++) {
    const t = j * ratio, i0 = Math.floor(t), w = t - i0;
    // i0 < M (t < M); only the last point's right neighbour wraps: no modulo a point
    const a = src[i0 < M ? i0 : i0 % M], i1 = i0 + 1, b = src[i1 < M ? i1 : i1 % M];
    dst[j] = a * (1 - w) + b * w;
  }
  return dst;
}

// srCompensate(mean, dtFine, opts, table): de-embed a code-space fine-grid
// stack using table (passed as 4th argument or opts.table).
//   mean   : Float32Array (code space), −1 = unfilled (gap) sentinel.
//   dtFine : seconds per fine bin (sampleS / K).
// Returns { comp: Float32Array (same length; gaps preserved as −1, filled
//           samples floored at 0), peakBoostDb, recoveredF3, fbw, measF3 }.
// When no valid table is supplied, returns mean untouched (uncompensated).
// TRLC-LINKS: REQ-DSO-142
function srCompensate(mean, dtFine, opts, table) {
  const o = Object.assign({}, SRCOMP_DEFAULT, opts || {});
  const t = srCompTable(table || o.table);
  const M = mean.length;
  const info = srCompInfo(o, t);
  if (!t || !(dtFine > 0) || M < 8) return Object.assign({ comp: mean }, info);

  // 1. Fill −1 gaps by circular linear interpolation into a work buffer.
  const x = new Float64Array(M);
  let anyFilled = false;
  for (let i = 0; i < M; i++) { if (mean[i] >= 0) { x[i] = mean[i]; anyFilled = true; } }
  if (!anyFilled) return Object.assign({ comp: mean }, info);
  // forward/back nearest-fill then linear blend across runs of gaps
  let last = -1;
  for (let i = 0; i < M; i++) {
    if (mean[i] >= 0) {
      if (last >= 0 && i - last > 1) {
        const a = x[last], b = x[i];
        for (let j = last + 1; j < i; j++) x[j] = a + (b - a) * (j - last) / (i - last);
      } else if (last < 0) {
        for (let j = 0; j < i; j++) x[j] = x[i]; // leading gap: hold first value
      }
      last = i;
    }
  }
  if (last >= 0 && last < M - 1) for (let j = last + 1; j < M; j++) x[j] = x[last]; // trailing gap

  // 1b. Endpoint detrend: subtract the line joining the first/last samples so
  // the record is boundary-matched. The FFT is circular, so a record that
  // starts and ends at different levels — a gated single EDGE is a STEP — has a
  // discontinuity at the wrap; the boost RINGS that step across the whole record
  // (worse than the signal itself). The trend is DC + lowest frequency (gain
  // ≈ 1), so removing it before the transform and adding it back unfiltered
  // after is faithful, and it leaves the wrap continuous (endpoints → 0).
  const trend0 = x[0], trendSlope = (x[M - 1] - x[0]) / Math.max(1, M - 1);
  for (let i = 0; i < M; i++) x[i] -= trend0 + trendSlope * i;

  // 2. Resample to nearest power of two (keeps the FFT radix-2, exact freq map).
  let N = 1; while (N < M) N <<= 1;
  if (N - M > M - (N >> 1) && (N >> 1) >= 8) N >>= 1; // round to nearest pow2
  const re = srCompResample(x, M, N), im = new Float64Array(N);

  // 3. FFT → apply the real, even, zero-phase gain per bin. Time span is T =
  //    M·dtFine, so bin k ↔ frequency k/T (k ≤ N/2; mirror for k > N/2). DC
  //    (k=0) is held at unity so the vertical offset is preserved exactly.
  srCompFFT(re, im, false);
  const T = M * dtFine;
  for (let k = 0; k <= (N >> 1); k++) {
    const g = k === 0 ? 1 : srCompGain(k / T, o, t);
    re[k] *= g; im[k] *= g;
    const kk = (N - k) % N;
    if (kk !== k) { re[kk] *= g; im[kk] *= g; }
  }
  srCompFFT(re, im, true); // inverse

  // 4. Resample back to M, floor filled samples at 0 (the < 0 gap sentinel),
  //    and restore the original gap pattern (never fabricate a stacked sample
  //    where nothing was stacked).
  const back = srCompResample(re, N, M);
  const comp = new Float32Array(M);
  for (let i = 0; i < M; i++) comp[i] = mean[i] < 0 ? -1 : Math.max(0, back[i] + trend0 + trendSlope * i);
  return Object.assign({ comp }, info);
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = {
    srCompensate, srCompGain, srCompCalH, srCompMeasF3, srCompTable, srCompTargetH,
    srCompInfo, srCompAuto, srCompFFT, srCompResample,
    SRCOMP_EXAMPLE, SRCOMP_FCA, SRCOMP_FCB, SRCOMP_DEFAULT,
  };
}
