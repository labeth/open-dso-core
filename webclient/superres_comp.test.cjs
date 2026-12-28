// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Node tests for superres_comp.js: the analog-falloff compensation math. A
// synthetic multi-tone in code space is ATTENUATED by the supplied table H(f)
// (simulating the scope rolloff), then srCompensate must RESTORE the in-band
// tones toward flat — much closer to unity than the attenuated input — while
// preserving DC/offset and the gap sentinel. Also checks a second custom table,
// wire-key normalisation, and that missing tables never fall back to the
// example table. Run by TestNodeJS (node_test.go).
"use strict";
const C = require("./superres_comp.js");
const TAB = C.SRCOMP_EXAMPLE;

let fails = 0;
// TRLC-LINKS: REQ-DSO-142, REQ-DSO-181
function check(name, ok, detail) {
  console.log((ok ? "ok   " : "FAIL ") + name + (detail ? "  [" + detail + "]" : ""));
  if (!ok) fails++;
}

// ---- no implicit default table ----
{
  check("SRCOMP_HCAL global constant removed", C.SRCOMP_HCAL === undefined);
  check("srCompCalH without table is flat 1", C.srCompCalH(52e6) === 1 && C.srCompCalH(84e6, null) === 1);
  check("srCompGain without table is flat 1", C.srCompGain(52e6, C.SRCOMP_DEFAULT) === 1 && C.srCompGain(84e6, C.SRCOMP_DEFAULT, null) === 1);
  const info0 = C.srCompInfo();
  check("srCompInfo without table returns zeros", info0.peakBoostDb === 0 && info0.recoveredF3 === 0 && info0.measF3 === 0);
  const sig = Float32Array.from({ length: 64 }, (_, i) => 128 + 30 * Math.sin(i * 0.4));
  const uncomp = C.srCompensate(sig, 1e-9);
  check("srCompensate without table returns input unchanged", uncomp.comp === sig && uncomp.measF3 === 0);
  // Wire-format keys ({df_hz, h, f3_hz}) are accepted directly too.
  const wireTab = { df_hz: TAB.df, h: Array.from(TAB.h), f3_hz: TAB.f3 };
  check("wire keys {df_hz, h, f3_hz} match {df, h, f3}",
    Math.abs(C.srCompCalH(52e6, wireTab) - C.srCompCalH(52e6, TAB)) < 1e-12 &&
    C.srCompInfo({}, wireTab).measF3 === TAB.f3);
}

// ---- FFT/IFFT round-trip ----
{
  const N = 256;
  const re = new Float64Array(N), im = new Float64Array(N);
  for (let i = 0; i < N; i++) { re[i] = Math.sin(i * 0.3) + 0.5 * Math.cos(i * 1.1); }
  const re0 = Float64Array.from(re);
  C.srCompFFT(re, im, false);
  C.srCompFFT(re, im, true);
  let maxErr = 0;
  for (let i = 0; i < N; i++) maxErr = Math.max(maxErr, Math.abs(re[i] - re0[i]), Math.abs(im[i]));
  check("FFT/IFFT round-trips", maxErr < 1e-9, "maxErr=" + maxErr.toExponential(1));
}

// ---- filter figures on example table ----
{
  const info = C.srCompInfo({}, TAB);
  check("measF3 is 72.8 MHz", info.measF3 === 72.8e6, (info.measF3 / 1e6).toFixed(1) + " MHz");
  check("opts.table works identically to table arg",
    Math.abs(C.srCompInfo({ table: TAB }).recoveredF3 - info.recoveredF3) < 1e-9);
  check("default (150 MHz) recovered -3dB ~133 MHz", info.recoveredF3 > 125e6 && info.recoveredF3 < 140e6,
    (info.recoveredF3 / 1e6).toFixed(1) + " MHz");
  check("default (150 MHz) peak boost ~6.1 dB", info.peakBoostDb > 5 && info.peakBoostDb < 8,
    info.peakBoostDb.toFixed(2) + " dB");
  const info100 = C.srCompInfo({ fbw: 100e6 }, TAB);
  check("100 MHz target recovered -3dB ~88.5 MHz", info100.recoveredF3 > 82e6 && info100.recoveredF3 < 94e6,
    (info100.recoveredF3 / 1e6).toFixed(1) + " MHz");
  check("100 MHz target peak boost ~4.4 dB", info100.peakBoostDb > 3.5 && info100.peakBoostDb < 5.5,
    info100.peakBoostDb.toFixed(2) + " dB");
  const info200 = C.srCompInfo({ fbw: 200e6 }, TAB);
  check("200 MHz target recovered -3dB ~170 MHz", info200.recoveredF3 > 160e6 && info200.recoveredF3 < 180e6,
    (info200.recoveredF3 / 1e6).toFixed(1) + " MHz");
  check("200 MHz target peak boost ~11.1 dB", info200.peakBoostDb > 10 && info200.peakBoostDb < 12.5,
    info200.peakBoostDb.toFixed(2) + " dB");
  const info80 = C.srCompInfo({ fbw: 80e6 }, TAB);
  check("80 MHz target peak boost non-negative (cut-only)", info80.peakBoostDb >= 0 && info80.peakBoostDb < 0.5,
    info80.peakBoostDb.toFixed(2) + " dB");

  // (b) Gain must be allowed below 1 where |H| > 1 (+3.5 dB probe resonance at 52 MHz).
  const g52 = C.srCompGain(52e6, C.SRCOMP_DEFAULT, TAB);
  check("gain at 52 MHz peak is below 1", g52 > 0.5 && g52 < 1, "g(52M)=" + g52.toFixed(4));

  // (a) Hc*G within 1 dB of target from 4 MHz to 0.7*fbw for fbw 100e6 and 150e6.
  for (const fbw of [100e6, 150e6]) {
    const o = Object.assign({}, C.SRCOMP_DEFAULT, { fbw });
    let maxErrDb = 0, worstF = 0;
    for (let f = 4e6; f <= 0.7 * fbw; f += 0.5e6) {
      const hg = C.srCompCalH(f, TAB) * C.srCompGain(f, o, TAB);
      const ht = C.srCompTargetH(f, fbw, o.order);
      const errDb = Math.abs(20 * Math.log10(hg / ht));
      if (errDb > maxErrDb) { maxErrDb = errDb; worstF = f; }
    }
    check(`Hc*G within 1 dB of target (4..${(0.7 * fbw / 1e6).toFixed(0)} MHz, fbw=${fbw / 1e6} MHz)`,
      maxErrDb < 1.0, `maxErr=${maxErrDb.toFixed(3)} dB at ${(worstF / 1e6).toFixed(1)} MHz`);
  }
}

// ---- custom shorter table: tail matched at table end, derived measF3, auto capped at end ----
{
  const h = Array.from({ length: 21 }, (_, i) => 1 / Math.hypot(1, (i * 5e6) / 40e6));
  const custom = { df: 5e6, h }; // 0..100 MHz, no explicit f3
  check("custom table end matches h[last]", Math.abs(C.srCompCalH(100e6, custom) - h[20]) < 1e-12);
  const tail150 = C.srCompCalH(150e6, custom);
  // TRLC-LINKS: REQ-DSO-142, REQ-DSO-181
  const tp = (ff) => 1 / Math.sqrt((1 + (ff / 120e6) ** 2) * (1 + (ff / 120e6) ** 2));
  const want150 = h[20] * tp(150e6) / tp(100e6);
  check("custom table tail uses 120 MHz 2-pole matched at end", Math.abs(tail150 - want150) < 1e-12);
  const infoC = C.srCompInfo({ fbw: 80e6 }, custom);
  check("custom table derives measF3 ~40 MHz", Math.abs(infoC.measF3 - 40e6) < 1e6, (infoC.measF3 / 1e6).toFixed(1) + " MHz");
  const autoC = C.srCompAuto(10, 500e6, 0.9, custom);
  check("custom table auto caps at 100 MHz table end", autoC.fbw <= 100e6 + 1, (autoC.fbw / 1e6).toFixed(1) + " MHz");
}

// ---- amplitude at a bin-exact tone via single-bin DFT ----
// TRLC-LINKS: REQ-DSO-142, REQ-DSO-181
function toneAmp(x, M, cyclesPerRecord) {
  let re = 0, im = 0;
  for (let i = 0; i < M; i++) {
    const p = 2 * Math.PI * cyclesPerRecord * i / M;
    re += x[i] * Math.cos(p); im += x[i] * Math.sin(p);
  }
  return 2 * Math.hypot(re, im) / M;
}

// ---- restore a probe-shaped multi-tone toward flat (both peak cut & dip lift) ----
{
  const M = 4096;               // power of two -> no resample, pure FFT path
  const dtFine = 0.5e-9;        // 2 GSa/s fine grid
  const T = M * dtFine;         // 2048 ns record
  const A = 12;                 // code amplitude per tone
  const DC = 128;
  // bin-exact tones covering DC-adjacent, +3.5 dB peak (~52 MHz), -6.5 dB dip
  // (~84 MHz), upper flat band (~100 MHz) and near-corner rolloff (~140 MHz):
  const tones = [
    { m: 10 }, { m: 106 }, { m: 172 }, { m: 205 }, { m: 287 },
  ].map(t => ({ m: t.m, f: t.m / T }));
  const clean = new Float32Array(M), shaped = new Float32Array(M);
  for (let i = 0; i < M; i++) {
    let c = DC, s = DC;
    for (const t of tones) {
      const ph = 2 * Math.PI * t.m * i / M;
      c += A * Math.cos(ph);
      s += A * C.srCompCalH(t.f, TAB) * Math.cos(ph); // chain response (peak & dip)
    }
    clean[i] = c; shaped[i] = s;
  }
  const r = C.srCompensate(shaped, dtFine, {}, TAB);
  const comp = r.comp;

  // DC preserved.
  let sc = 0, sr = 0;
  for (let i = 0; i < M; i++) { sc += shaped[i]; sr += comp[i]; }
  check("DC/offset preserved", Math.abs(sc / M - sr / M) < 0.5,
    "in=" + (sc / M).toFixed(2) + " out=" + (sr / M).toFixed(2));

  // Per-tone restoration: in the flat band (<= 0.7·fbw = 105 MHz), compensated
  // ratio must sit near unity (cutting the 52 MHz peak AND lifting the 84 MHz
  // and 100 MHz dips); near the 150 MHz target corner, it must track the target
  // and lift vs raw.
  for (const t of tones) {
    const rc = toneAmp(comp, M, t.m) / A;   // compensated / clean
    const ra = C.srCompCalH(t.f, TAB);      // uncompensated / clean
    const ht = C.srCompTargetH(t.f, C.SRCOMP_DEFAULT.fbw, C.SRCOMP_DEFAULT.order);
    const flat = t.f <= 105e6;
    const ok = flat
      ? (rc > 0.9 && rc < 1.1 && Math.abs(rc - ht) < 0.05 && Math.abs(rc - 1) <= Math.abs(ra - 1) + 0.03)
      : (rc > ra + 0.1 && Math.abs(rc - ht) < 0.08);
    check(`tone ${(t.f / 1e6).toFixed(0)}MHz restored`, ok,
      `raw=${ra.toFixed(2)} comp=${rc.toFixed(2)} tgt=${ht.toFixed(2)}${flat ? " (flat band)" : ""}`);
  }

  // No spurious negatives (would read as gaps).
  let neg = 0;
  for (let i = 0; i < M; i++) if (comp[i] < 0) neg++;
  check("no fabricated negatives", neg === 0, "neg=" + neg);
}

// ---- (c) synthetic 10 MHz square: magnitude response then comp at fbw=150 MHz ----
{
  const M = 4096, cyc = 8, f0 = 10e6, T = cyc / f0, dtFine = T / M;
  const lo = 80, hi = 180, mid = (lo + hi) / 2, amp = (hi - lo) / 2, step = hi - lo;
  // Ideal 10 MHz square: odd harmonics up to the 500 MHz 1 GS/s Nyquist, phase-
  // shifted onto a flat plateau at the record ends so circular FFT is seamless.
  const ideal = new Float32Array(M), uncomp = new Float32Array(M);
  for (let i = 0; i < M; i++) {
    const ph = 2 * Math.PI * cyc * i / M + Math.PI / 2;
    let vi = mid, vu = mid;
    for (let m = 1; m <= 49; m += 2) {
      const a = (4 * amp / Math.PI) / m;
      const s = Math.sin(m * ph);
      vi += a * s;
      vu += a * C.srCompCalH(m * f0, TAB) * s;
    }
    ideal[i] = vi; uncomp[i] = vu;
  }
  const comp = C.srCompensate(uncomp, dtFine, { fbw: 150e6 }, TAB).comp;
  // TRLC-LINKS: REQ-DSO-142, REQ-DSO-181
  const stats = (a) => {
    let mn = Infinity, mx = -Infinity;
    for (let i = 0; i < a.length; i++) { if (a[i] < mn) mn = a[i]; if (a[i] > mx) mx = a[i]; }
    return { pp: mx - mn, ov: Math.max(mx - hi, lo - mn) };
  };
  const si = stats(ideal), su = stats(uncomp), sc = stats(comp);
  const ppRel = Math.abs(sc.pp - si.pp) / si.pp;
  check("10 MHz square: comp peak-to-peak within 10% of ideal", ppRel <= 0.10,
    `ideal=${si.pp.toFixed(1)} uncomp=${su.pp.toFixed(1)} comp=${sc.pp.toFixed(1)} (${(ppRel * 100).toFixed(1)}%)`);
  check("10 MHz square: comp overshoot <= uncomp + 10% of step", sc.ov <= su.ov + 0.10 * step,
    `uncompOv=${(100 * su.ov / step).toFixed(1)}% compOv=${(100 * sc.ov / step).toFixed(1)}%`);
}

// ---- gap sentinel preserved ----
{
  const M = 1024, dtFine = 0.5e-9;
  const x = new Float32Array(M);
  for (let i = 0; i < M; i++) x[i] = 128 + 20 * Math.cos(2 * Math.PI * 20 * i / M);
  x[100] = -1; x[101] = -1; x[500] = -1; // gaps
  const r = C.srCompensate(x, dtFine, {}, TAB);
  check("gaps preserved as -1", r.comp[100] === -1 && r.comp[101] === -1 && r.comp[500] === -1);
  check("non-gap samples finite & >=0", r.comp[200] >= 0 && isFinite(r.comp[200]));
}

// ---- non-power-of-two length (exercises the resample path) ----
{
  const M = 3000, dtFine = 0.5e-9, T = M * dtFine;
  const cyc = 126, f = cyc / T;  // 126 cycles / 1500 ns = 84 MHz (the -6.5 dB dip), bin-exact
  const atten = new Float32Array(M);
  for (let i = 0; i < M; i++) atten[i] = 128 + 12 * C.srCompCalH(f, TAB) * Math.cos(2 * Math.PI * cyc * i / M);
  const r = C.srCompensate(atten, dtFine, {}, TAB);
  const rc = toneAmp(r.comp, M, cyc) / 12;
  check(`resample path restores ${(f / 1e6).toFixed(0)}MHz tone`, rc > 0.88 && rc < 1.15, "comp=" + rc.toFixed(2));
}

// ---- adaptive target: more bits → higher recovered −3 dB, bounded by budget ----
{
  const nyq = 250e6;
  let prev = 0, mono = true;
  const rows = [];
  for (const bits of [1.0, 1.5, 2.3, 3.3, 4, 5, 6]) {
    const o = C.srCompAuto(bits, nyq, 0.8, TAB);
    const info = C.srCompInfo(o);
    rows.push({ bits, f3: info.recoveredF3, peak: info.peakBoostDb, budget: o.budgetDb });
    if (info.recoveredF3 < prev - 1e6) mono = false;
    prev = info.recoveredF3;
  }
  check("auto: recovered −3dB rises with bits", mono,
    rows.map(r => `${r.bits}b→${(r.f3 / 1e6).toFixed(0)}MHz`).join(" "));
  const at10 = rows.find(r => r.bits === 1.0), at23 = rows.find(r => r.bits === 2.3), at5 = rows.find(r => r.bits === 5);
  check("auto: +1.0 bit recovers ~90-105 MHz", at10.f3 > 90e6 && at10.f3 < 105e6, (at10.f3 / 1e6).toFixed(0) + " MHz");
  check("auto: +2.3 bit recovers ~155-165 MHz", at23.f3 > 155e6 && at23.f3 < 165e6, (at23.f3 / 1e6).toFixed(0) + " MHz");
  // Deep stack stays inside the 200 MHz measured table; detrend prevents ringing.
  check("auto: +5 bit recovers > 170 MHz", at5.f3 > 170e6, (at5.f3 / 1e6).toFixed(0) + " MHz");
  check("auto: peak boost tracks the spent budget", rows.every(r => r.peak <= r.budget + 0.05),
    rows.map(r => `+${r.peak.toFixed(1)}/${r.budget.toFixed(1)}`).join(" "));
  const huge = C.srCompAuto(12, 500e6, 0.95, TAB);
  check("auto: fbw capped at 200 MHz table end", huge.fbw <= 200e6 + 1, (huge.fbw / 1e6).toFixed(0) + " MHz");
  const nyqCap = C.srCompAuto(12, 125e6, 0.95, TAB);
  check("auto: fbw capped at 0.8·Nyquist", nyqCap.fbw <= 0.8 * 125e6 + 1, (nyqCap.fbw / 1e6).toFixed(0) + " MHz");
}

// ---- edge-gate ringing: a gated single EDGE is a step; the detrend must keep
// the circular-FFT wrap from ringing across the record even at max boost ----
{
  const M = 4096, dtFine = 1 / 32e9, lo = 60, hi = 200;
  const clean = new Float32Array(M); // chain-limited edge (~22 ns rise — the real signal can't be sharper)
  for (let i = 0; i < M; i++) clean[i] = (lo + hi) / 2 + (hi - lo) / 2 * Math.tanh((i - M / 2) / 160);
  // aggressive auto budget (deep stack) — the exact case that rang before
  const opts = C.srCompAuto(9.6, 250e6, 0.8, TAB);
  const comp = C.srCompensate(clean, dtFine, opts).comp;
  let mn = 1e9, mx = -1e9, wrap = 0;
  for (let i = 0; i < M; i++) { if (comp[i] < mn) mn = comp[i]; if (comp[i] > mx) mx = comp[i]; }
  for (let i = 0; i < 40; i++) wrap = Math.max(wrap, Math.abs(comp[i] - clean[i]), Math.abs(comp[M - 1 - i] - clean[M - 1 - i]));
  const span = hi - lo;
  check("edge-gate: total swing bounded (< 1.6× signal, was 5.2×)", (mx - mn) < 1.6 * span, `${((mx - mn) / span).toFixed(2)}×`);
  check("edge-gate: NO wrap-boundary ringing (detrend)", wrap < 0.05 * span, `boundary dev ${wrap.toFixed(1)} codes`);
}

// a slow record ends below 40 MHz: the bandwidth aimed at stays inside it
{
  const o = C.srCompAuto(0, 10e6, 0.8, TAB);
  const info = C.srCompInfo(o);
  check("auto: within a 10 MHz record", o.fbw <= 8e6 && info.peakBoostDb >= 0, `fbw=${o.fbw} peak=${info.peakBoostDb.toFixed(2)}dB`);
}

// ---- hostile / broken tables rejected cleanly (no freeze, no NaN, no phase-inverting negative gain) ----
{
  const badTables = [
    ["df=Infinity", { df_hz: Infinity, h: [1, 0.5] }],
    ["df=1e15", { df_hz: 1e15, h: [1, 0.5] }],
    ["df too small", { df_hz: 1e4, h: [1, 0.5] }],
    ["h has NaN", { df_hz: 4e6, h: [1, NaN, 0.8] }],
    ["h has Infinity", { df_hz: 4e6, h: [1, Infinity, 0.8] }],
    ["h has negative", { df_hz: 4e6, h: [1, -0.06, 0.8] }],
    ["h has zero", { df_hz: 4e6, h: [1, 0, 0.8] }],
    ["h has string", { df_hz: 4e6, h: [1, "0.5"] }],
    ["h too long (>256)", { df_hz: 4e6, h: Array(257).fill(1) }],
    ["f3=Infinity", { df_hz: 4e6, h: [1, 0.8], f3_hz: Infinity }],
    ["f3<0", { df_hz: 4e6, h: [1, 0.8], f3_hz: -1 }],
  ];
  for (const [label, bt] of badTables) {
    check("hostile table rejected: " + label, C.srCompTable(bt) === null);
  }
  const negTab = { df_hz: 4e6, h: [1, -0.06, 0.8] };
  const nanTab = { df_hz: 4e6, h: [1, NaN, 0.8] };
  check("negative table does not produce negative gain", C.srCompGain(4e6, C.SRCOMP_DEFAULT, negTab) === 1);
  check("NaN table does not produce NaN gain", C.srCompGain(4e6, C.SRCOMP_DEFAULT, nanTab) === 1);
  const sig = Float32Array.from({ length: 64 }, (_, i) => 128 + 20 * Math.sin(i * 0.3));
  const rNan = C.srCompensate(sig, 1e-9, {}, nanTab);
  check("NaN table returns input untouched without NaN", rNan.comp === sig && rNan.comp.every(Number.isFinite));
  const infInfo = C.srCompInfo({}, { df_hz: Infinity, h: [1, 0.5] });
  check("Infinity df table returns zero info without hanging", infInfo.peakBoostDb === 0 && infInfo.recoveredF3 === 0 && infInfo.measF3 === 0);
  const hugeFbwInfo = C.srCompInfo({ fbw: 1e15 }, TAB);
  check("huge fbw scan is bounded without hanging", Number.isFinite(hugeFbwInfo.peakBoostDb));
}

// ---- auto budget: low-BW 1x probe stays within budget; 0 bits gained never boosts ----
{
  const h1x = Array.from({ length: 31 }, (_, i) => 1 / Math.hypot(1, (i * 2e6) / 10e6));
  const tab1x = { df: 2e6, h: h1x }; // 10 MHz single-pole, 0..60 MHz
  const o1x = C.srCompAuto(1.0, 250e6, 0.8, tab1x);
  const info1x = C.srCompInfo(o1x, tab1x);
  check("auto: 1x 10 MHz probe (+1 bit) fits noise budget",
    info1x.peakBoostDb <= o1x.budgetDb + 0.05 && o1x.fbw < 40e6,
    `fbw=${(o1x.fbw / 1e6).toFixed(1)}MHz peak=${info1x.peakBoostDb.toFixed(2)}dB budget=${o1x.budgetDb.toFixed(2)}dB`);

  const o0 = C.srCompAuto(0, 250e6, 0.8, TAB);
  const info0 = C.srCompInfo(o0, TAB);
  check("auto: 0 bits gained gives 0 dB budget and no boost (cut-only)",
    o0.budgetDb === 0 && info0.peakBoostDb === 0 && C.srCompGain(52e6, o0, TAB) < 1 && info0.recoveredF3 > 65e6,
    `budget=${o0.budgetDb} peak=${info0.peakBoostDb.toFixed(2)}dB f3=${(info0.recoveredF3 / 1e6).toFixed(1)}MHz`);

  const o1x0 = C.srCompAuto(0, 250e6, 0.8, tab1x);
  const info1x0 = C.srCompInfo(o1x0, tab1x);
  check("auto: 1x probe with 0 bits gained gives 0 dB boost and keeps probe BW",
    o1x0.budgetDb === 0 && info1x0.peakBoostDb === 0 && info1x0.recoveredF3 > 8e6,
    `peak=${info1x0.peakBoostDb.toFixed(2)}dB f3=${(info1x0.recoveredF3 / 1e6).toFixed(1)}MHz`);
}

// ---- srCompMeasF3 does not invent a crossing from the 120 MHz tail when table stays above -3 dB ----
{
  const highBw = { df_hz: 4e6, h: Array.from({ length: 25 }, (_, i) => 1 - 0.2 * (i / 24)), f3_hz: 0 };
  check("srCompMeasF3 returns 0 when table never drops to -3 dB", C.srCompMeasF3(highBw) === 0,
    "got " + C.srCompMeasF3(highBw));
  check("srCompInfo.measF3 is 0 when table never drops to -3 dB", C.srCompInfo({ fbw: 96e6 }, highBw).measF3 === 0);
}

if (fails) { console.log(fails + " FAILURES"); process.exit(1); }
console.log("ALL PASS");
