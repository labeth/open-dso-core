// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Shared FFT + peak-detection logic, used by ui.html (loaded as a <script>) and
// by peaks.test.cjs under node. Keep it pure (no DOM / no globals) so the exact
// code the browser runs is the code the test exercises.

// Iterative radix-2 FFT (in-place). re/im length must be a power of two. Only
// one point in pad (a power of two) need be given, the first n/pad: the rest
// are zeros, and the stages that would add them are a copy.
// TRLC-LINKS: REQ-DSO-070
function fftInPlace(re, im, pad = 1) {
  const n = re.length, { wr, wi } = fftTwiddles(n);
  for (let i = 1, j = 0; i < n; i++) {
    let bit = n >> 1;
    for (; j & bit; bit >>= 1) j ^= bit;
    j ^= bit;
    if (i < j) { const r = re[i], m = im[i]; re[i] = re[j]; im[i] = im[j]; re[j] = r; im[j] = m; }
  }
  if (pad > 1) for (let i = 0; i < n; i += pad) { re.fill(re[i], i + 1, i + pad); im.fill(im[i], i + 1, i + pad); }
  for (let h = pad; h < n; h <<= 1) {
    for (let i = 0; i < n; i += 2 * h) {
      for (let k = 0; k < h; k++) {
        const a = i + k, b = a + h, cr = wr[h + k], ci = wi[h + k];
        const vr = re[b] * cr - im[b] * ci, vi = re[b] * ci + im[b] * cr, ur = re[a], ui = im[a];
        re[a] = ur + vr; im[a] = ui + vi;
        re[b] = ur - vr; im[b] = ui - vi;
      }
    }
  }
}

// fftTwiddles is the FFT's factors for lengths up to n, made once: those of
// the stage that joins halves of h points lie at h..2h, in the order used.
// TRLC-LINKS: REQ-DSO-070
function fftTwiddles(n) {
  if (FFT_TW.wr.length >= n) return FFT_TW;
  const wr = new Float64Array(n), wi = new Float64Array(n);
  for (let h = 1; h < n; h <<= 1) for (let k = 0; k < h; k++) { wr[h + k] = Math.cos(-Math.PI * k / h); wi[h + k] = Math.sin(-Math.PI * k / h); }
  FFT_TW.wr = wr; FFT_TW.wi = wi;
  return FFT_TW;
}

const FFT_TW = { wr: new Float64Array(0), wi: new Float64Array(0) };

// windowMags is the first count (at most M/2) magnitudes of the M-point
// transform of x's first N samples, less their mean and through window win
// (FFT_WINDOWS), zero-padded to M. The samples are real: they go through a transform of half
// the length as its real and imaginary parts, and are told apart after.
// TRLC-LINKS: REQ-DSO-070
function windowMags(x, N, M, count, win = 0) {
  const H = M / 2, wt = fftWindow(N, win).w, { wr, wi } = fftTwiddles(M);
  let work = FFT_WORK.get(H); // kept: half a megabyte a transform otherwise
  if (!work) FFT_WORK.set(H, work = { re: new Float64Array(H), im: new Float64Array(H) });
  const { re, im } = work;
  let mean = 0;
  for (let i = 0; i < N; i++) mean += x[i];
  mean /= N;
  for (let i = 0; 2 * i < N; i++) { re[i] = (x[2 * i] - mean) * wt[2 * i]; im[i] = (x[2 * i + 1] - mean) * wt[2 * i + 1]; }
  re.fill(0, N / 2); im.fill(0, N / 2);
  fftInPlace(re, im, M / N);
  const mags = new Float64Array(count);
  for (let k = 0; k < count; k++) {
    const j = (H - k) & (H - 1), er = (re[k] + re[j]) / 2, ei = (im[k] - im[j]) / 2; // the even samples' transform
    const or = (im[k] + im[j]) / 2, oi = (re[j] - re[k]) / 2, c = wr[H + k], s = wi[H + k]; // the odd samples', to turn
    const r = er + or * c - oi * s, m = ei + or * s + oi * c;
    mags[k] = Math.sqrt(r * r + m * m);
  }
  return mags;
}

const FFT_WORK = new Map();

// spectrum: magnitude spectrum of a real sample vector through window win
// (FFT_WINDOWS; Hann when not given). nyq is the Nyquist frequency in Hz (caller computes it from the record's column
// count and duration). Returns null if there is too little data.
// TRLC-LINKS: REQ-DSO-070
function spectrum(samples, nyq, win = 0) {
  let N = 1; while (N * 2 <= samples.length) N <<= 1;
  if (N < 16) return null;
  const half = N / 2, mags = windowMags(samples, N, N, half, win);
  let peak = 1e-9;
  for (let k = 0; k < half; k++) if (mags[k] > peak) peak = mags[k];
  return { mags, half, nyq: nyq || 0, peak, win, enbw: fftWindow(N, win).enbw };
}

// FFT_WINDOWS are the scope's windows (framecalc.WindowNames), by the value of
// its sheet row view.fft_window.
const FFT_WINDOWS = ["Hann", "Flat top", "Rectangular"], WIN_FLATTOP = 1, WIN_RECT = 2;

// fftWindow is the N-point window win (framecalc.makeMagsTable), scaled so that
// a tone's magnitude is the same through every window (Hann's mean, a half),
// and its equivalent noise bandwidth in bins. Kept per size: a cosine a
// sample, every frame, was most of a spectrum.
// TRLC-LINKS: REQ-DSO-070
function fftWindow(N, win) {
  const key = N * FFT_WINDOWS.length + win;
  let t = FFT_WINDOW_TABLES.get(key);
  if (!t) {
    const w = new Float64Array(N), a = [0.21557895, 0.41663158, 0.277263158, 0.083578947, 0.006947368];
    let sum = 0, sq = 0;
    for (let i = 0; i < N; i++) {
      const x = 2 * Math.PI * i / (N - 1);
      if (win === WIN_FLATTOP) w[i] = (a[0] - a[1] * Math.cos(x) + a[2] * Math.cos(2 * x) - a[3] * Math.cos(3 * x) + a[4] * Math.cos(4 * x)) / (2 * a[0]);
      else w[i] = win === WIN_RECT ? 0.5 : 0.5 - 0.5 * Math.cos(x);
      sum += w[i]; sq += w[i] * w[i];
    }
    FFT_WINDOW_TABLES.set(key, t = { w, enbw: N * sq / (sum * sum) });
  }
  return t;
}

const FFT_WINDOW_TABLES = new Map();

// fftReduce is the LCD's transform of a record (framecalc.Spectrum, held to it
// by TestSpectrumJSParity): the largest power of two up to maxN points, each the
// mean of stride consecutive samples - the whole record, with a boxcar ahead of
// the decimation (taking every stride-th sample folded a square's harmonics
// back into the plot, and a stride sized from the display frame left most of a
// long record out) - through window win. nyq0 is the record's Nyquist. A decimated
// capture's filter ends the spectrum at bandHz: above it the bins hold the
// stopband (a capture filtered at 4.2 MHz is not drawn to 15.6 MHz). The
// result's nyq is the span shown, fs the transform's rate, points its length
// and peak its largest bin past DC, as the LCD's.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function fftReduce(g, nyq0, bandHz, maxN, win = 0, droopHz = 0) {
  let n = 1;
  while (n * 2 <= g.length && n < (maxN || 8192)) n <<= 1;
  if (n < 16) return null;
  // a record between two powers of two (a 2000-sample screen) is resampled
  // onto the next one, so the transform spans all of it (framecalc.Resample):
  // its bins end at half the record's own rate, above it are only mirror images
  if (g.length > n && 2 * n <= (maxN || 8192)) {
    const m = 2 * n, step = (g.length - 1) / (m - 1);
    return fftFinish(fftResample(g, m), nyq0 / step, bandHz, win, droopHz, (x) => fftFillResponse(Math.min(0.5, x / step)), nyq0, step);
  }
  const stride = Math.max(1, Math.floor(g.length / n));
  let x = g;
  if (stride > 1) {
    x = new Float64Array(n);
    for (let i = 0; i < n; i++) {
      let s = 0;
      for (let j = i * stride; j < (i + 1) * stride; j++) s += g[j];
      x[i] = s / stride;
    }
  }
  // a mean of stride samples lets a tone at the top of the span through at two
  // thirds and less
  const loss = stride > 1 ? (x) => Math.sin(Math.PI * x) / (stride * Math.sin(Math.PI * x / stride)) : null;
  const s = fftFinish(x, nyq0 / stride, bandHz, win, droopHz, loss);
  if (s) s.mean = stride;
  return s;
}

// The resampling filter (framecalc's fillTable): a sinc under a Kaiser window,
// FILL_TAPS samples long at FILL_PHASES places between two of them, each of
// unit gain at DC, and its response from FILL_EDGE of the rate to a half.
const FILL_TAPS = 32, FILL_PHASES = 512, FILL_EDGE = 0.42, FILL_STEPS = 32;
let FILL_TABLE = null;
// TRLC-LINKS: REQ-DSO-070
function fftFill() {
  if (FILL_TABLE) return FILL_TABLE;
  const half = FILL_TAPS / 2, taps = new Float64Array(FILL_PHASES * FILL_TAPS), resp = new Float64Array(FILL_STEPS + 1);
  // TRLC-LINKS: REQ-DSO-070
  const i0 = (x) => { let s = 1, t = 1; for (let k = 1; k < 25; k++) { t *= (x / (2 * k)) * (x / (2 * k)); s += t; } return s; };
  for (let p = 0; p < FILL_PHASES; p++) {
    let sum = 0;
    for (let j = 0; j < FILL_TAPS; j++) {
      const x = j - half + 1 - p / FILL_PHASES, u = x / half;
      sum += taps[p * FILL_TAPS + j] = (x === 0 ? 1 : Math.sin(Math.PI * x) / (Math.PI * x)) * i0(5.65 * Math.sqrt(Math.max(0, 1 - u * u)));
    }
    for (let j = 0; j < FILL_TAPS; j++) taps[p * FILL_TAPS + j] /= sum;
  }
  const every = 32;
  for (let i = 0; i <= FILL_STEPS; i++) {
    const w = 2 * Math.PI * (FILL_EDGE + (0.5 - FILL_EDGE) * i / FILL_STEPS);
    let sum = 0;
    for (let p = 0; p < FILL_PHASES; p += every) for (let j = 0; j < FILL_TAPS; j++) sum += taps[p * FILL_TAPS + j] * Math.cos(w * (j - half + 1 - p / FILL_PHASES));
    resp[i] = sum / (FILL_PHASES / every);
  }
  return FILL_TABLE = { taps, resp };
}

// fftFillResponse is that filter's gain at x of the record's rate.
// TRLC-LINKS: REQ-DSO-070
function fftFillResponse(x) {
  const s = (x - FILL_EDGE) / (0.5 - FILL_EDGE) * FILL_STEPS;
  if (s <= 0) return 1;
  const r = fftFill().resp, i = Math.min(Math.floor(s), FILL_STEPS - 1), fr = Math.min(s - i, 1);
  return r[i] * (1 - fr) + r[i + 1] * fr;
}

// fftResample is g on m points spanning it, first to last (framecalc.Resample).
// TRLC-LINKS: REQ-DSO-070
function fftResample(g, m) {
  const { taps } = fftFill(), x = new Float64Array(m), k = (g.length - 1) / (m - 1), last = g.length - 1;
  for (let i = 0; i < m; i++) {
    const t = i * k;
    let j = Math.floor(t), p = Math.floor((t - j) * FILL_PHASES + 0.5), sum = 0;
    if (p === FILL_PHASES) { j++; p = 0; }
    const from = j - FILL_TAPS / 2 + 1, row = p * FILL_TAPS;
    if (from >= 0 && from + FILL_TAPS <= g.length) for (let q = 0; q < FILL_TAPS; q++) sum += taps[row + q] * g[from + q];
    else for (let q = 0; q < FILL_TAPS; q++) sum += taps[row + q] * g[Math.min(Math.max(from + q, 0), last)];
    x[i] = sum;
  }
  return x;
}

// CIC3_CLEAN is up to where, of its output rate, a spectrum of a CIC3
// decimation holds (dsp.CIC3Clean).
const CIC3_CLEAN = 0.1346;

// cic3Droop is a CIC3 decimation's amplitude at frequency f of output rate
// rate (dsp.CIC3Droop).
// TRLC-LINKS: REQ-DSO-037, REQ-DSO-070
function cic3Droop(f, rate) { const x = Math.PI * f / rate, s = Math.abs(x) > 1e-9 ? Math.sin(x) / x : 1; return s * s * s; }

// fftFinish is fftReduce's transform of x at Nyquist nyq, freed of what bringing
// the record to x took off its tones (loss, by frequency over x's rate), cut at
// bandHz and freed of a decimation's droop at output rate droopHz (0: none). Of a
// record resampled onto x, recNyq is its own Nyquist, where the bins end, and step
// its samples to one of x. The result's drop(hz) is all that was divided out at a
// frequency; band says a filter's band ends the span, mean the samples averaged to
// a point (of 2 and up, tones above the span fold back into it). rbwHz
// is the resolution bandwidth, as the LCD's caption gives it: the window's
// noise bandwidth, 1.5 bins for Hann.
// TRLC-LINKS: REQ-DSO-070
function fftFinish(x, nyq, bandHz, win, droopHz, loss, recNyq, step) {
  const s = spectrum(x, nyq, win);
  if (!s) return null;
  s.x = x; s.points = 2 * s.half; s.fs = 2 * nyq; s.binHz = nyq / s.half; s.rbwHz = s.enbw * s.binHz;
  s.mean = 1;
  // TRLC-LINKS: REQ-DSO-070
  s.recDrop = (hz) => droopHz > 0 ? cic3Droop(hz, droopHz) : 1; // of the record itself, before x
  // TRLC-LINKS: REQ-DSO-070
  s.drop = (hz) => (loss && hz > 0 ? loss(hz / (2 * nyq)) : 1) * s.recDrop(hz);
  if (recNyq) {
    const kb = Math.min(s.half, Math.floor(s.points * step / 2));
    s.mags = s.mags.subarray(0, kb); s.half = kb; s.nyq = kb * s.binHz; s.fs = 2 * recNyq;
  }
  if (loss) for (let k = 1; k < s.half; k++) s.mags[k] /= loss(k / s.points);
  if (droopHz > 0) {
    const clean = CIC3_CLEAN * droopHz;
    if (!(bandHz > 0 && bandHz < clean)) bandHz = clean;
    for (let k = 1; k < s.half && k * s.binHz <= bandHz + s.binHz; k++) s.mags[k] /= cic3Droop(k * s.binHz, droopHz);
  }
  if (bandHz > 0 && bandHz < s.fs / 2) {
    s.band = true;
    const kb = Math.min(s.half, Math.max(4, Math.ceil(bandHz / s.binHz)));
    s.mags = s.mags.subarray(0, kb); s.half = kb; s.nyq = kb * s.binHz;
  }
  let pk = 1e-9;
  for (let k = 1; k < s.half; k++) if (s.mags[k] > pk) pk = s.mags[k];
  s.peak = pk;
  return s;
}

// SPG_ROW_POINTS is a spectrogram row's transform length, as the scope's
// (framecalc.RowFFT): 1024 bins, more than the waterfall's columns.
const SPG_ROW_POINTS = 2048;

// fftRows is a record as spectrogram rows, oldest first, as the scope's
// waterfall takes it (framecalc.SpectrumRows): the record in consecutive
// stretches, each transformed at SPG_ROW_POINTS points with the stride and
// span of the record's own spectrum (fftReduce), so a capture paints a row
// for each stretch of the time it spans. A record whose spectrum is shorter
// than two rows' gives that spectrum alone.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
function fftRows(g, nyq0, bandHz, maxN, win = 0, droopHz = 0) {
  const full = fftReduce(g, nyq0, bandHz, maxN, win, droopHz);
  if (!full) return [];
  // a record resampled onto the power above: the rows take the one below
  const pts = full.points > g.length ? full.points / 2 : full.points;
  const k = Math.floor(pts / SPG_ROW_POINTS);
  if (k < 2) return [full];
  const stride = Math.max(1, Math.floor(g.length / pts)), seg = SPG_ROW_POINTS * stride;
  const rows = [];
  for (let i = 0; i < k; i++) {
    const part = g.subarray ? g.subarray(i * seg, (i + 1) * seg) : g.slice(i * seg, (i + 1) * seg);
    const s = fftReduce(part, nyq0, bandHz, SPG_ROW_POINTS, win, droopHz);
    if (s) rows.push(s);
  }
  return rows;
}

// windowGain is a window's response to a tone d bins (|d| ≤ 0.5) off a bin,
// relative to a tone on the bin (analysis.windowGain): Hann sinc(d) / (1 − d²),
// none sinc(d), the flat top level within 0.01 dB.
// TRLC-LINKS: REQ-DSO-216
function windowGain(win, d) {
  if (d === 0 || win === WIN_FLATTOP) return 1;
  const sinc = Math.sin(Math.PI * d) / (Math.PI * d);
  return win === WIN_RECT ? sinc : sinc / (1 - d * d);
}

// FLAT_OFFSET is the parabola's answer for a tone 0, 1/40 .. 1/2 bin from its
// peak bin through the flat top (analysis.flatOffset): the parabola does not fit
// that window's shape and put a tone up to 0.14 bin off.
const FLAT_OFFSET = (() => {
  const a = [0.21557895, -0.41663158, 0.277263158, -0.083578947, 0.006947368]; // its cosines
  // TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
  const lvl = (d) => { let s = a[0] / d; for (let j = 1; j < 5; j++) s += a[j] * d / (d * d - j * j); return Math.log(Math.abs(Math.sin(Math.PI * d) * s)); };
  const t = [0];
  for (let i = 1; i <= 20; i++) { const d = i / 40, l = lvl(d + 1), b = lvl(d), c = lvl(d - 1); t.push(0.5 * (l - c) / (l - 2 * b + c)); }
  return t;
})();

// flatOffset is the place of a tone the parabola puts at d through the flat top.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function flatOffset(d) {
  const t = FLAT_OFFSET, m = Math.abs(d);
  let i = 1;
  while (i < 20 && t[i] < m) i++;
  return Math.sign(d) * Math.min(0.5, (i - 1 + (m - t[i - 1]) / (t[i] - t[i - 1])) / 40);
}

// peakOffset is how far (in bins) a tone lies from its peak bin of magnitude
// mb between ma and mc (analysis.peakOffset): the parabola through their
// logarithms, or without a window the two bins' ratio.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-070
function peakOffset(win, ma, mb, mc) {
  if (win === WIN_RECT) { const r = Math.max(ma, mc) / mb, d = r / (1 + r); return mc >= ma ? d : -d; }
  const a = Math.log(ma + 1e-12), b = Math.log(mb + 1e-12), c = Math.log(mc + 1e-12);
  const d = 0.5 * (a - c) / (a - 2 * b + c || -1e-9);
  if (Math.abs(d) > 1) return 0;
  return win === WIN_FLATTOP ? flatOffset(d) : d;
}

// detectPeaks: local maxima above floorDb, interpolated for sub-bin
// frequency (peakOffset). Returns AT MOST maxPeaks entries — the strongest by magnitude —
// but SORTED BY FREQUENCY ascending so the displayed list order is stable
// frame-to-frame (magnitude ranking jitters with noise; frequency does not).
// Each peak has its bin level `db` and the tone's level `lvl`: the bin level
// corrected for the window's scalloping at the refined frequency (a tone
// between bins reads up to 1.42 dB low in its bin through Hann) — analysis.Peaks' DB, so the
// web's and the LCD's peak tables show the same numbers.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
function detectPeaks(spec, opts) {
  const floorDb = (opts && opts.floorDb != null) ? opts.floorDb : -50;
  const maxPeaks = (opts && opts.maxPeaks != null) ? opts.maxPeaks : 8;
  if (!spec) return [];
  const { mags, half, nyq, peak, win = 0 } = spec;
  // TRLC-LINKS: REQ-DSO-070
  const dbAt = k => 20 * Math.log10(mags[k] / peak + 1e-12);
  const cand = [];
  // from bin 1: a tone with one period in the window (bin 1 has DC below it
  // and no bin two below)
  for (let k = 1; k < half - 2; k++) {
    if (mags[k] > mags[k-1] && mags[k] >= mags[k+1] &&
        (k < 2 || mags[k] > mags[k-2]) && mags[k] >= mags[k+2] && dbAt(k) > floorDb) {
      const d = peakOffset(win, mags[k-1], mags[k], mags[k+1]);
      const db = dbAt(k);
      cand.push({ k, frac: k + d, freq: nyq > 0 ? (k + d) / half * nyq : 0, db, lvl: db - 20 * Math.log10(windowGain(win, Math.max(-0.5, Math.min(0.5, d)))) });
    }
  }
  cand.sort((p, q) => q.db - p.db);        // strongest first
  const top = cand.slice(0, maxPeaks);
  top.sort((p, q) => p.freq - q.freq);     // stable display order
  return top;
}

// nearestPeak: index of the peak whose frequency is closest to freq, or -1 if
// there is no selection (freq < 0) or no peaks. This is what makes a selection
// survive across frames — we re-locate the tracked peak by FREQUENCY every
// frame instead of trusting a list index that magnitude re-sorting would move.
// TRLC-LINKS: REQ-DSO-070
function nearestPeak(peaks, freq) {
  if (!peaks || !peaks.length || !(freq >= 0)) return -1;
  let best = 0, bd = Infinity;
  for (let i = 0; i < peaks.length; i++) {
    const d = Math.abs(peaks[i].freq - freq);
    if (d < bd) { bd = d; best = i; }
  }
  return best;
}

// fitTone: amplitude+phase of the single tone at cyclesPerLen cycles across
// the whole array (= freq * recordDuration), by projecting the mean-removed
// signal onto cos/sin. Values < 0 are gaps, skipped in the fit.
// TRLC-LINKS: REQ-DSO-070
function fitTone(samples, cyclesPerLen) {
  const M = samples.length;
  if (M < 2) return null;
  const w = 2 * Math.PI * cyclesPerLen / M;
  let mean = 0, cnt = 0;
  for (let i = 0; i < M; i++) { const v = samples[i]; if (v >= 0) { mean += v; cnt++; } }
  if (!cnt) return null; mean /= cnt;
  // LEAST-SQUARES fit of A·cos(wi)+B·sin(wi) over the valid samples. A naive
  // 2/N DFT coefficient assumes the basis is orthogonal over the window, which is
  // only true for an INTEGER number of cycles — for a non-integer cycle count (or
  // gaps) it overestimates the amplitude, so subtracting it to null a carrier
  // would OVERSHOOT. Solving the 2×2 normal equations is correct in all cases.
  // Evaluate cos(w·i)/sin(w·i) by incremental phasor rotation rather than two
  // trig calls per sample — the fit and synth loops each run over up to ~1.3M
  // samples on a superres stack. Re-anchor to exact trig every 1024 steps so
  // float drift stays ~1e-13 (negligible against 8-bit codes) and can't build up
  // across a long record.
  const cw = Math.cos(w), sw = Math.sin(w);
  // A single tone is massively over-determined: fitting A/B on ~64k samples is
  // statistically indistinguishable from fitting all ~1.3M, so stride the FIT
  // (the synth below stays full-res — its output is drawn/subtracted per sample).
  // The phasor then rotates by fstep·w each step (re-anchored the same way).
  const FIT_MAX = 65536;
  const fstep = M > FIT_MAX ? Math.floor(M / FIT_MAX) : 1;
  const cwF = fstep === 1 ? cw : Math.cos(fstep * w), swF = fstep === 1 ? sw : Math.sin(fstep * w);
  let scc = 0, sss = 0, scs = 0, dc = 0, ds = 0;
  { let c = 1, s = 0, k = 0;
    for (let i = 0; i < M; i += fstep) {
      if ((k++ & 1023) === 0) { const a = w * i; c = Math.cos(a); s = Math.sin(a); }
      const v = samples[i];
      if (v >= 0) { const d = v - mean; scc += c * c; sss += s * s; scs += c * s; dc += d * c; ds += d * s; }
      const nc = c * cwF - s * swF; s = s * cwF + c * swF; c = nc;
    }
  }
  const det = scc * sss - scs * scs;
  let A = 0, B = 0;
  if (Math.abs(det) > 1e-9) { A = (dc * sss - ds * scs) / det; B = (ds * scc - dc * scs) / det; }
  return { A, B, mean, w, cw, sw, M };
}

// toneAmplitude: the peak amplitude (code units) of the least-squares fitted
// tone at cyclesPerLen. A Hann bin's magnitude reads up to 1.42 dB low when the
// tone falls between bins (scalloping): a 1.98 V fundamental half a bin off
// reads 1.70 V from the bin.
// TRLC-LINKS: REQ-DSO-070
function toneAmplitude(samples, cyclesPerLen) {
  const t = fitTone(samples, cyclesPerLen);
  return t ? Math.hypot(t.A, t.B) : 0;
}

// component: reconstruct the single-frequency contribution of `samples`
// (fitTone) as a same-length array in the SAME code units, so it can be drawn
// straight over the time trace — "show me just this frequency inside the
// waveform". Gaps (values < 0) are still produced in the output.
// TRLC-LINKS: REQ-DSO-070
function component(samples, cyclesPerLen) {
  const t = fitTone(samples, cyclesPerLen);
  if (!t) return null;
  const { A, B, mean, w, cw, sw, M } = t;
  const out = new Array(M);
  { let c = 1, s = 0;
    for (let i = 0; i < M; i++) {
      if ((i & 1023) === 0) { const a = w * i; c = Math.cos(a); s = Math.sin(a); }
      out[i] = mean + A * c + B * s;
      const nc = c * cw - s * sw; s = s * cw + c * sw; c = nc;
    }
  }
  return out;
}

// HARM_MAX is the highest harmonic numbered and counted in the THD
// (analysis.MaxHarmonic).
const HARM_MAX = 10;
// A fundamental under HARM_BINS bins has a quarter of all places and more
// within 1.5 bins of a multiple; a peak between the multiples at most
// HARM_STRONG_DB under it is then of the signal (panel's harmBins and
// harmStrongDB).
const HARM_BINS = 12, HARM_STRONG_DB = 12;

// peakLvl: a peak's tone level (detectPeaks' lvl), its bin level for a peak
// from elsewhere.
// TRLC-LINKS: REQ-DSO-216
function peakLvl(p) { return Number.isFinite(p.lvl) ? p.lvl : p.db; }

// harmonics numbers the peaks that sit on multiples of the fundamental and
// sums the THD, as analysis.Harmonics does for the LCD. The fundamental f0 is
// the strongest peak (by tone level) the spectrum tells from DC, at least its
// resolution bandwidth (spec.rbwHz) up: a peak below that is no H1 and no
// harmonic (peakName writes "< RBW"). Nor is there one to number where the
// strongest is under HARM_BINS bins up and strong peaks lie between its
// multiples: the lobes of a burst (panel's resolvedHarmonics). A peak is harmonic n (n = round(f/f0),
// 1..10) when it lies within max(1.5 bins, 1 % of n·f0) of n·f0; of several,
// the strongest. The bin width is recovered from the peaks (freq/k of the
// highest bin). THD = √(Σ_{n=2..10} 10^((L_n − L_1)/10)) over the harmonics
// LISTED (L = tone level), so a longer list may include more of them; `count`
// says how many it summed. Returns {f0, fund, topDb, harm[], thd, count}:
// fund is the fundamental's index, topDb the strongest tone level (Rel is
// relative to it), harm[i] 0 for a peak that is no harmonic, thd a fraction
// (NaN without a harmonic).
// TRLC-LINKS: REQ-DSO-216
function harmonics(peaks, spec) {
  const out = { f0: 0, fund: -1, topDb: 0, harm: [], thd: NaN, count: 0 };
  if (!peaks || !peaks.length) return out;
  out.harm = peaks.map(() => 0);
  const rbw = spec && spec.rbwHz > 0 ? spec.rbwHz : 0;
  let top = -1, first = -1; // the strongest of all (Rel is against it), and of those resolved
  for (let i = 0; i < peaks.length; i++) {
    const p = peaks[i], l = peakLvl(p);
    if (!Number.isFinite(l) || !(p.freq > 0) || !Number.isFinite(p.freq)) continue;
    if (top < 0 || l > peakLvl(peaks[top])) top = i;
    if (p.freq >= rbw && (first < 0 || l > peakLvl(peaks[first]))) first = i;
  }
  if (top < 0) return out;
  out.topDb = peakLvl(peaks[top]);
  if (first < 0) return out;
  const f0 = peaks[first].freq;
  out.f0 = f0;
  let binHz = 0, topBin = 0;
  for (const p of peaks) if (p.k > topBin && p.freq > 0 && Number.isFinite(p.freq)) { binHz = p.freq / p.k; topBin = p.k; }
  const best = new Array(HARM_MAX + 1).fill(-1);
  for (let i = 0; i < peaks.length; i++) {
    const p = peaks[i], l = peakLvl(p);
    if (!Number.isFinite(p.freq) || !Number.isFinite(l) || p.freq < rbw) continue;
    const n = Math.round(p.freq / f0);
    if (!(n >= 1 && n <= HARM_MAX)) continue;
    if (Math.abs(p.freq - n * f0) > Math.max(1.5 * binHz, 0.01 * n * f0)) continue;
    if (best[n] < 0 || l > peakLvl(peaks[best[n]])) best[n] = i;
  }
  best.forEach((i, n) => { if (i >= 0) out.harm[i] = n; });
  if (spec && f0 < HARM_BINS * spec.binHz &&
      peaks.some((p, i) => !out.harm[i] && p.freq > f0 && peakLvl(p) > peakLvl(peaks[first]) - HARM_STRONG_DB)) {
    out.harm.fill(0); out.f0 = 0;
    return out;
  }
  out.fund = best[1];
  if (out.fund < 0) return out;
  const l1 = peakLvl(peaks[out.fund]);
  let sum = 0, count = 0;
  for (let n = 2; n <= HARM_MAX; n++) if (best[n] >= 0) { sum += Math.pow(10, (peakLvl(peaks[best[n]]) - l1) / 10); count++; }
  out.count = count;
  if (count) out.thd = Math.sqrt(sum);
  return out;
}

// peakName is what the table calls peak p, the list's i-th: "H3", its rank
// "#6" for no harmonic, "< RBW" where the spectrum can place no tone.
// TRLC-LINKS: REQ-DSO-216
function peakName(p, i, harm, spec) {
  if (spec && spec.rbwHz > 0 && p.freq < spec.rbwHz) return "< RBW";
  return harm ? "H" + harm : "#" + (i + 1);
}

// PICK_BINS is how far a picked peak follows its tone from frame to frame:
// a drifting tone is followed, another peak is never taken for it (the
// scope's marker allows the same 2.5 bins). PICK_LOST_MS is how long a pick
// whose tone is gone stays, shown lost, before it is cleared: a tone that
// drops out briefly keeps its pick.
const PICK_BINS = 2.5, PICK_LOST_MS = 3000;

// trackPicks follows the picked frequencies sel onto this frame's peaks: a
// pick moves to the peak within PICK_BINS bins of it (two picks on one peak
// become one); with none that near it keeps its frequency while its tone has
// been gone under PICK_LOST_MS (lostSince: when each pick lost it), then is
// cleared. Returns the picks kept, the indices of the peaks they hold and the
// lost times to pass to the next frame.
// TRLC-LINKS: REQ-DSO-070
function trackPicks(sel, peaks, binHz, lostSince, now) {
  const kept = [], idxs = new Set(), lost = new Map();
  const reach = PICK_BINS * (binHz > 0 ? binHz : 0);
  for (const f of sel) {
    const i = nearestPeak(peaks, f);
    if (i >= 0 && Math.abs(peaks[i].freq - f) <= reach) {
      if (!idxs.has(i)) { idxs.add(i); kept.push(peaks[i].freq); }
      continue;
    }
    const since = lostSince && lostSince.has(f) ? lostSince.get(f) : now;
    if (now - since < PICK_LOST_MS) { kept.push(f); lost.set(f, since); }
  }
  return { sel: kept, idxs, lostSince: lost };
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = { fftInPlace, windowMags, fftWindow, FFT_WINDOWS, spectrum, fftReduce, fftRows, peakOffset, SPG_ROW_POINTS, detectPeaks, nearestPeak, trackPicks, PICK_LOST_MS, component, fitTone, toneAmplitude, harmonics, peakName };
}
