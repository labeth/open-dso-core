// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_superres.js — super-res stacker UI glue (classic script; shares app.js globals).

"use strict";
// TRLC-LINKS: REQ-DSO-019
function srStatus(msg) { sr.scopeLine = false; $("srStats").textContent = msg; }

// NO_SAMPLES is why nothing stacks or folds at this time/div.
const NO_SAMPLES = "the scope records only the lowest and highest of each step here, no waveform to work with: choose a faster time/div, and no peak detect";

const SR_IDLE = "idle — autogate, adjust the markers, then ARM"; // ui.html's #srStats

// srScopeLine shows the scope's own super-res while this page's stacker is
// idle: its stack is on the scope's screen only. It follows each status poll.
// TRLC-LINKS: REQ-DSO-019
function srScopeLine() {
  if (sr.armed) return;
  if (st && st.sr_active) {
    const t = "On the scope: " + scopeText(st.sr_status || "stacking…") + (st.sr_review ? " · showing the stack" : "") + " — its stack is on the scope's screen";
    if ($("srStats").textContent !== t) $("srStats").textContent = t;
    sr.scopeLine = true;
  } else if (sr.scopeLine) srStatus(SR_IDLE);
}

// TRLC-LINKS: REQ-DSO-019
function srUpdateStats(final) {
  const now = performance.now();
  if (!final && now - sr.lastUi < 500) return;
  sr.lastUi = now;
  if (!sr.st || !sr.st.frames) { srStatus("waiting for frames…"); return; }
  // Strided stats-only reduction: a full one over 1.3M bins each tick janks.
  const res = srResult(sr.st, { statsOnly: true, stride: Math.max(1, Math.ceil(sr.st.nbins / 65536)) });
  if (res.sigmaStack > 0) sr.lastBits = res.bitsGained || 0; // for the +bits stop target
  const el = ((now - sr.t0) / 1000).toFixed(0);
  const rate = res.effRateSa >= 1e9 ? (res.effRateSa / 1e9).toFixed(2) + " GSa/s" : (res.effRateSa / 1e6).toFixed(0) + " MSa/s";
  // A deposit kernel (drizzle) puts only ~frames/K contributors in each fine
  // bin, too sparse to measure per-bin σ — the time-domain bits estimate needs
  // dense (resampled) bins. Rather than report a bogus +0.0, say so and point to
  // the per-tone FFT SNR (which is the right kernel-independent figure there).
  const noise = res.sigmaStack > 0
    ? `σ ${res.sigmaSingle.toFixed(2)}→${res.sigmaStack.toFixed(3)} codes · +${res.bitsGained.toFixed(1)} bits${res.sigmaMeasured ? "" : "~"} (eff ${res.effBits.toFixed(1)})`
    : "σ n/a on this grid — read per-tone SNR in FFT";
  // Gated reference-lock stacks OCCURRENCES (hits) — one frame yields many on a
  // repetitive signal — so report hits · frames; the auto path reports frames.
  const count = res.gated ? `${res.hits} hits · ${res.frames} fr` : `${res.frames} stacked`;
  // Honest no-repeat feedback: everything rejected for a while means the GATED
  // CONTENT does not recur (as a whole) — tell the user instead of spinning.
  const noRepeat = res.gated && res.hits <= 1 && res.rejected >= 12
    ? " · gate content doesn't repeat — move/narrow the markers onto the repeating part" : "";
  srStatus(`${count} · ${res.rejected} rej` + (res.clipped ? ` (${res.clipped} clip)` : "") + (res.reseeds ? ` · reseed ${res.reseeds}` : "") +
    ` · ${el}s · ${noise} · ${rate} grid · fill ${(res.fill * 100).toFixed(1)}%` + noRepeat);
}

// srTargetReached: has the selected stop target been met? bits + stacks are
// acquisition-rate independent (the device gets the same result crunching
// slower than the engine); time is the wall-clock fallback; manual never stops.
// TRLC-LINKS: REQ-DSO-019
function srTargetReached() {
  if (!sr.st || sr.stopVal <= 0) return false;
  switch (sr.stopMode) {
    case "bits":   return sr.lastBits >= sr.stopVal;
    case "stacks": return (sr.st.gated ? sr.st.hits : sr.st.frames) >= sr.stopVal;
    case "time":   return (performance.now() - sr.t0) / 1000 >= sr.stopVal;
  }
  return false;
}

// sr.lanes are the channels of the stacker's two lanes (its c[0] and c[1]):
// C1 and C2 unless ARM chose a channel past C2 to align on.
sr.lanes = [1, 2];

// srL, srVpc and srOff are raw frame f's trace, volts per unit and offset
// of the stacker's lane k.
// TRLC-LINKS: REQ-DSO-019
function srL(f, k) { return f["c" + sr.lanes[k]]; }
// TRLC-LINKS: REQ-DSO-019
function srVpc(f, k) { return f["vpc" + sr.lanes[k]]; }
// TRLC-LINKS: REQ-DSO-019
function srOff(f, k) { return f["off" + sr.lanes[k] + "_v"] || 0; }

// srRelabel puts a stack's view frame, built with its lanes as channels 1
// and 2, on the lanes' own channels.
// TRLC-LINKS: REQ-DSO-019
function srRelabel(f) {
  if (sr.lanes[0] === 1 && sr.lanes[1] === 2) return;
  const moves = [];
  sr.lanes.forEach((n, k) => { for (const [a, b] of [["c", ""], ["vpc", ""], ["off", "_v"], ["m", ""], ["clip", ""]]) moves.push([a + (k + 1) + b, a + n + b, f[a + (k + 1) + b]]); });
  for (const [from] of moves) delete f[from];
  for (const [, to, v] of moves) f[to] = v;
}

// srCpls are the couplings the lanes are shown with (0 DC, 1 AC, 2 GND): the raw
// record is before them, the view after.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-096
function srCpls() { return sr.lanes.map((n) => (typeof st !== "undefined" && st && st["cpl" + n]) || 0); }

// srShows puts a view frame's two stacks on it as their channels show them
// (coupled; the page draws a channel's invert), and what the scope is asked to
// measure of them: raw the stacks as they were read, comp whether shown is
// compensated (a boolean, or one boolean per lane).
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-096
function srShows(f, raw, shown, cpl, dt, rail, comp, lanes = sr.lanes) {
  f.sr = [];
  shown.forEach((codes, k) => {
    const n = k + 1, c = cpl[k] || 0;
    f["m" + n] = null;
    if (!codes) return;
    const isComp = Array.isArray(comp) ? !!comp[k] : !!comp;
    f.sr.push({ n: lanes[k], codes, vpc: f["vpc" + n], off: f["off" + n + "_v"], cpl: c, dt, rail, cut: isComp ? srCut(raw[k], rail) : 0, comp: isComp });
    f["c" + n] = srCouple(codes, c);
    f["clip" + n] = srCut(raw[k], rail) > 0;
    if (c) f["off" + n + "_v"] = 0;
  });
}

// SR_MEAS_MAX is the most words the scope measures in one go.
const SR_MEAS_MAX = 1 << 17;
// srRemeasure asks the scope for the readings of view frame f, by the rules of its
// own (measure.View): again when a channel's invert is another one.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-217
function srRemeasure(f) {
  for (const s of f.sr || []) {
    const inv = chanInv(s.n) ? 1 : 0;
    if (s.inv === inv) continue;
    if (s.inv !== undefined) f["why" + s.n] = ""; // of the other way up; one asked again stands until the answer
    s.inv = inv;
    f["m" + s.n] = null;
    const q = srAsk(s.codes, SR_MEAS_MAX);
    if (!q) continue;
    // TRLC-LINKS: REQ-DSO-019
    const at = (c) => Math.round((128 + (c - 128) / q.scale) * 256), [lo, hi] = srRails(s.rail);
    const ends = !s.comp ? "&lo=" + at(lo) + "&hi=" + at(hi) : s.cut ? "&cut=" + s.cut : "";
    ask("/api/measure?vpc=" + s.vpc * q.scale + "&off=" + s.off + "&dt=" + s.dt * q.step + "&cpl=" + s.cpl + "&inv=" + inv + ends, { method: "POST", body: q.words })
      .then((r) => { if (!r.ok) throw Error("The scope did not measure the stack (" + r.status + "): it is asked again"); return r.json(); })
      .then((r) => {
        if (s.inv !== inv) return;
        // asked again it would find nothing again: not until the stack is another one
        if (r.ok) f["m" + s.n] = r.meas; else f["why" + s.n] = "The scope finds nothing to measure in the stack";
        if (frame === f) updateMeas();
      })
      // TRLC-LINKS: REQ-DSO-019
      .catch((e) => { if (s.inv === inv) { s.inv = undefined; f["why" + s.n] = /^The scope/.test(e.message) ? e.message : ""; } }); // asked again with the next status
  }
}

// srScaled: frame f was taken at another V/div than the stack: its codes are
// other volts.
// TRLC-LINKS: REQ-DSO-019
function srScaled(f) { return srVpc(f, 0) !== sr.meta.vpc1 || srVpc(f, 1) !== sr.meta.vpc2; }

// ==== ETS: phase-coherent equivalent-time reconstruction of a free-run clock ==
// TRLC-LINKS: REQ-DSO-019
function srEtsInit(f, fref, dt) {
  const nbins = 4 * (+$("srK").value || 32); // K16→64, K32→128, K64→256 phase bins
  sr.etsSt = srEtsNew(nbins, dt);
  sr.etsSt.rail = f.rail || null;
  sr.etsSt.f = fref; sr.etsSt.align = sr.alignCh;
  sr.etsSt.c[0].vpc = srVpc(f, 0) || 1 / 25; sr.etsSt.c[0].offV = srOff(f, 0);
  sr.etsSt.c[1].vpc = srVpc(f, 1) || 1 / 25; sr.etsSt.c[1].offV = srOff(f, 1);
  sr.cpl = srCpls();
  sr.meta = { tdiv_s: f.tdiv_s, cols: f.cols, sample_s: dt, vpc1: srVpc(f, 0), vpc2: srVpc(f, 1) };
}

// TRLC-LINKS: REQ-DSO-019
function srEtsIngest(f) {
  const alignSig = srL(f, sr.alignCh);
  if (!alignSig || f.is_env || f.peak_detect) { srStop(NO_SAMPLES); return; }
  const dt = f.sample_s;
  if (!(dt > 0)) { srStop("no sample interval on the raw feed"); return; }
  if (!sr.etsSt) {
    if (sr.etsF > 0) {
      srEtsInit(f, srEtsRefineFreq(Float64Array.from(alignSig), dt, sr.etsF), dt);
    } else {
      // AUTO detect: incoherent-average the spectrum over a few frames before
      // locking — one free-run frame's peak is unreliable (a square clock's
      // above-Nyquist harmonics ALIAS back in and can outweigh the attenuated
      // fundamental on any single frame; the average makes the true tone win).
      if (typeof spectrum !== "function") { srStop("ETS auto-detect needs the FFT — set the frequency"); return; }
      const spec = spectrum(alignSig, 1 / (2 * dt));
      if (!sr.etsDetect) sr.etsDetect = { sum: new Float64Array(spec.half), n: 0, half: spec.half, nyq: 1 / (2 * dt) };
      for (let k = 0; k < spec.half; k++) sr.etsDetect.sum[k] += spec.mags[k] * spec.mags[k];
      if (++sr.etsDetect.n < 8) { srStatus(`ETS: detecting clock… ${sr.etsDetect.n}/8`); return; }
      const { sum, half, nyq } = sr.etsDetect;
      const kMin = Math.max(1, Math.floor(20e6 / nyq * half));
      let best = 0, bk = 0; for (let k = kMin; k < half; k++) if (sum[k] > best) { best = sum[k]; bk = k; }
      sr.etsDetect = null;
      if (!bk) { srStop("ETS: no tone above 20 MHz — set the frequency"); return; }
      srEtsInit(f, srEtsRefineFreq(Float64Array.from(alignSig), dt, (bk / half) * nyq), dt);
    }
  } else if (f.sample_s !== sr.meta.sample_s) {
    srStop("acquisition changed (t/div or depth) — reconstruction kept"); return;
  } else if (srScaled(f)) { srStop("vertical scale changed — reconstruction kept"); return; }
  srEtsFeed(sr.etsSt, srL(f, 0), srL(f, 1));
  srEtsUpdateStats(false);
  if (sr.stopMode === "stacks" && sr.stopVal > 0 && sr.etsSt.frames >= sr.stopVal) { srStop("target reached"); return; }
  if (sr.stopMode === "time" && sr.stopVal > 0 && (performance.now() - sr.t0) / 1000 >= sr.stopVal) { srStop("target reached"); return; }
  if (sr.stopMode === "bits" && sr.stopVal > 0) {
    const r = srEtsResult(sr.etsSt);
    if ((r.bitsGained || 0) >= sr.stopVal) { srStop("target reached"); return; }
  }
}

// TRLC-LINKS: REQ-DSO-019
function srEtsUpdateStats(final) {
  const now = performance.now();
  if (!final && now - sr.lastUi < 500) return;
  sr.lastUi = now;
  if (!sr.etsSt || !sr.etsSt.frames) { srStatus("waiting for free-run frames…"); return; }
  const r = srEtsResult(sr.etsSt);
  const el = ((now - sr.t0) / 1000).toFixed(0);
  const eqRate = r.periodS > 0 ? r.nbins / r.periodS : 0;
  const rate = eqRate >= 1e9 ? (eqRate / 1e9).toFixed(1) + " GSa/s" : (eqRate / 1e6).toFixed(0) + " MSa/s";
  srStatus(`ETS ${eng(r.f, "Hz", 5)} · ${r.frames} fr${r.rejected ? " · " + r.rejected + " rej" : ""} · ${el}s · ` +
    `σ ${r.sigmaSingle.toFixed(2)}→${r.sigmaStack.toFixed(3)} · +${(r.bitsGained || 0).toFixed(1)} bits (eff ${(r.effBits || 8).toFixed(1)}) · ` +
    `swing ${r.swing.toFixed(1)} codes · ${rate} equiv · fill ${(r.fill * 100).toFixed(0)}%`);
}

// ==== decode-triggered super-res: stack a decoded protocol BYTE event ========
// The scope's FPGA triggers on the byte (the serial trigger, armed on it at
// ARM: software never decides a trigger), and each record it triggers stacks
// the occurrence the trigger sits on, aligned by its decode. Reuses the DECODE
// config from the Decode card and the gated multi-hit stacker (srSeedRef seeds
// the gate on the first occurrence's waveform; srGateFeed with hitCenters
// aligns+stacks the rest).
// TRLC-LINKS: REQ-DSO-019
function srEvtParseByte(s) {
  s = (s || "").trim().replace(/^'|'$/g, "");
  const hex = /^(?:0x)?([0-9a-f]{1,2})$/i.exec(s);
  if (hex) return parseInt(hex[1], 16);             // hex byte, e.g. 48
  return s.length === 1 ? s.charCodeAt(0) : NaN;    // one character, e.g. H; a longer text is no byte
}

// srEvtDecode decodes the align channel of a RAW frame and returns the spans of
// the target byte (data only): UART only (the Decode card must be set to UART).
// TRLC-LINKS: REQ-DSO-019
function srEvtDecode(sig, sampleS, target) {
  if (typeof dcfg === "undefined" || dcfg.proto !== "uart" || typeof decodeUART !== "function") return null;
  const cfg = { inverted: !!dcfg.inverted, baud: dcfg.baud > 0 ? dcfg.baud : null, bits: dcfg.bits || 8, parity: dcfg.parity || "none",
    threshold: dcfg.auto ? null : (+$("decThr").value || null), guard: 4 };
  const r = decodeUART(sig, sampleS, cfg);
  if (!r || !r.ok) return { spb: 0, occ: [] };
  return { spb: r.meta.samplesPerBit || 0, occ: r.spans.filter(s => s.kind === "data" && s.val === target) };
}

// TRLC-LINKS: REQ-DSO-019
function srEvtIngest(f) {
  const alignSig = srL(f, sr.alignCh);
  if (!alignSig || f.is_env || f.peak_detect) { srStop(NO_SAMPLES); return; }
  const dt = f.sample_s;
  if (!(dt > 0)) { srStop("no sample interval on the raw feed"); return; }
  if (!(sr.evtByte >= 0)) { srStop("decode-trig: enter a target byte (e.g. 48 or H)"); return; }
  const d = srEvtDecode(alignSig, dt, sr.evtByte);
  if (!d) { srStop("decode-trig needs the Decode card set to UART"); return; }
  const want = `0x${sr.evtByte.toString(16).toUpperCase()}`;
  // Only a record the FPGA triggered on the byte stacks, and only the
  // occurrence its trigger point sits on (the engine places it where the
  // matched byte's data begins).
  const hardware = f.trigd && /^hardware-uart/.test(f.trigger_kind || "") && f.edge_x != null && f.edge_x >= 0;
  const spb = d.spb || 0;
  const at = hardware && spb > 0 ? d.occ.filter(o => Math.abs(o.i0 - f.edge_x) <= 2 * spb)
    .sort((a, b) => Math.abs(a.i0 - f.edge_x) - Math.abs(b.i0 - f.edge_x)).slice(0, 1) : [];
  if (!at.length) {
    const backend = (typeof st !== "undefined" && st && st.serial_backend) || "arming";
    if (!sr.st) srStatus(`decode-trig: waiting for the scope's UART trigger on ${want} (${backend})…`);
    return;
  }
  d.occ = at;
  let firstFrame = false;
  if (!sr.st) {
    const K = +$("srK").value || 32;
    sr.st = srNew(f.cols, K);
    sr.st.rail = f.rail || null;
    sr.st.kernel = $("srKernel").value || "interp";
    sr.st.align = sr.alignCh; sr.st.sampleS = dt;
    sr.st.c[0].vpc = srVpc(f, 0) || 1 / 25; sr.st.c[0].offV = srOff(f, 0);
    sr.st.c[1].vpc = srVpc(f, 1) || 1 / 25; sr.st.c[1].offV = srOff(f, 1);
    sr.cpl = srCpls();
    sr.meta = { tdiv_s: f.tdiv_s, cols: f.cols, sample_s: dt, vpc1: srVpc(f, 0), vpc2: srVpc(f, 1) };
    const h = d.occ[0];
    // UART data spans end before parity/stop. Retain both plus decoder
    // guard samples so the stacked review is itself a complete frame.
    sr.evtMargin = Math.max(8, Math.ceil(2 * (d.spb || (h.i1 - h.i0) / 10)) + 8);
    const gLo = Math.max(0, h.i0 - sr.evtMargin), gHi = Math.min(f.cols, h.i1 + sr.evtMargin);
    if (gHi - gLo < 8 || !srSeedRef(sr.st, srL(f, 0), srL(f, 1), -1, { lo: gLo, hi: gHi })) { sr.st = null; srStatus("decode-trig: reference byte unusable (raise V/div for headroom)"); return; }
    firstFrame = true; // srSeedRef already stacked occ[0]
  } else if (f.sample_s !== sr.meta.sample_s) {
    srStop("acquisition changed (t/div or depth) — stack kept"); return;
  } else if (srScaled(f)) { srStop("vertical scale changed — stack kept"); return; }
  const list = firstFrame ? d.occ.slice(1) : d.occ;
  if (list.length) {
    const centers = list.map(o => Math.max(0, o.i0 - sr.evtMargin));
    srGateFeed(sr.st, srL(f, 0), srL(f, 1), { hitCenters: centers, centerR: sr.evtMargin });
  }
  srUpdateStats(false);
  if (sr.stopVal > 0 && srTargetReached()) { srStop("target reached"); return; }
}

// TRLC-LINKS: REQ-DSO-019
function srIngest(f) {
  if (sr.ets) { srEtsIngest(f); return; }
  if (sr.evt) { srEvtIngest(f); return; }
  if (+$("srCh").value !== sr.ch) { srStop("channel changed — stack kept"); return; }
  const sig = srL(f, sr.alignCh);
  if (!sig || f.is_env || f.peak_detect) { srStop(NO_SAMPLES); return; }
  if (!sr.st) {
    const K = +$("srK").value || 32;
    sr.st = srNew(f.cols, K);
    sr.st.rail = f.rail || null;
    sr.st.kernel = $("srKernel").value || "interp"; // resample vs deposit (near-Nyquist)
    sr.st.align = sr.alignCh; // matching/alignment channel; BOTH channels stack
    sr.st.sampleS = f.sample_s || 0;
    sr.st.c[0].vpc = srVpc(f, 0) || 1 / 25;
    sr.st.c[0].offV = srOff(f, 0);
    sr.st.c[1].vpc = srVpc(f, 1) || 1 / 25;
    sr.st.c[1].offV = srOff(f, 1);
    sr.cpl = srCpls();
    sr.meta = { tdiv_s: f.tdiv_s, cols: f.cols, sample_s: f.sample_s, vpc1: srVpc(f, 0), vpc2: srVpc(f, 1) };
    if (sr.lockRef) {
      // Seed THIS frame as the match reference, then run so matching frames stack.
      // When the GATE markers are set, THEY are the region. sr.gateDt is the marked
      // span in SECONDS from the display's trigger edge (set at ARM); anchor it on
      // THIS raw frame's own edge — edge-relative, so a periodic feature is gated
      // the same whichever period's crossing anchors either frame. Otherwise auto.
      let gate = null;
      if (sr.gateDt) {
        if (!(f.sample_s > 0)) { srStop("no sample interval on the raw feed — can't place the gate"); return; }
        const anchor = f.edge_x != null && f.edge_x >= 0 ? f.edge_x : f.cols / 2;
        const s1 = Math.round(anchor + sr.gateDt.lo / f.sample_s);
        const s2 = Math.round(anchor + sr.gateDt.hi / f.sample_s);
        const lo = Math.max(0, s1), hi = Math.min(f.cols, s2);
        if (hi - lo < 8) { srStop("gate lies outside the captured record — move the markers nearer the trigger"); return; }
        gate = { lo, hi };
      }
      if (!srSeedRef(sr.st, srL(f, 0), srL(f, 1), f.edge_x != null ? f.edge_x : -1, gate)) {
        srStop("reference frame unusable (flat/clipped) — freeze a cleaner one"); return;
      }
      send("run", 1);
      srUpdateStats(false);
      return; // reference seeded; match+stack subsequent frames against it
    }
  } else if (f.cols !== sr.meta.cols || f.sample_s !== sr.meta.sample_s) {
    srStop("acquisition changed (t/div or depth) — stack kept");
    return;
  } else if (srScaled(f)) {
    // NCC is gain-invariant and the drift fit clamps >10×, so a V/div change
    // would silently corrupt code-space stacking — stop instead.
    srStop("vertical scale changed — stack kept");
    return;
  }
  const dz = sr.dither;
  if (dz.on) {
    // the dither moves the offset by a code at most: further off, it was turned
    // at the scope, and stays
    const set = st && st["off" + sr.lanes[sr.alignCh] + "_v"];
    if (Number.isFinite(set) && Math.abs(set - dz.base) > 3 * sr.st.c[sr.st.align].vpc) {
      dz.on = false;
      srStop("offset changed — stack kept"); return;
    }
    if (dz.pending > 0) { dz.pending--; return; } // offset still staging — skip
    // No commanded-value correction: the cal volts mapping / DAC granularity
    // mis-corrects (half-code clustering).
    // The ALIGNED drift fit in srFeed measures each frame's ACTUAL vertical
    // shift vs the base-offset reference (b-fit precision ~0.007 codes over
    // the window) and normalizes it out — whatever the DAC really did.
    // Advance the sweep every 2 ingested frames: `steps` phases spanning one
    // ADC LSB, cycling. The offset verb takes ELECTRICAL volts (the sliders
    // divide tip volts by the probe the same way); the next frame is skipped
    // (pending) while the staged DAC write lands.
    if (++dz.framesAtStep >= 2) {
      dz.framesAtStep = 0;
      dz.idx = (dz.idx + 1) % dz.steps;
      const target = dz.base - (dz.idx / dz.steps) * sr.st.c[sr.st.align].vpc; // tip volts, 0..−1 LSB
      const dch = sr.lanes[sr.alignCh]; // dither sweeps the ALIGN channel's offset DAC
      sendChan("offset", dch, target / probeOf(dch));
      dz.pending = 1;
    }
  }
  // BOTH channels stack (the align channel drives alignment/lucky-select).
  srFeed(sr.st, srL(f, 0), srL(f, 1), { maxLag: 8, edgeX: f.edge_x });
  srUpdateStats(false);
  // Stop when the target is reached. stacks (exact) and bits are acquisition-rate
  // INDEPENDENT — the device, crunching slower than the engine, reaches the same
  // stack; time is the wall-clock fallback. For bits, recompute EVERY stacked
  // frame with a FIXED stride (not the throttled display cadence) so the stop
  // frame is a function of the stack, not wall-clock.
  if (sr.stopMode === "bits" && sr.stopVal > 0) {
    const r = srResult(sr.st, { statsOnly: true, stride: Math.max(1, Math.ceil(sr.st.nbins / 8192)) });
    if (r.sigmaStack > 0) sr.lastBits = r.bitsGained || 0;
  }
  if (sr.stopVal > 0 && srTargetReached()) { srStop("target reached"); return; }
}

// TRLC-LINKS: REQ-DSO-019
function srStop(why) {
  sr.armed = false;
  srEvtRestore();
  if (sr.etsNorm) { sr.etsNorm = false; if (st && !st.norm) send("norm", 1); }
  if (sr.dither.on && sr.dither.idx !== 0) {
    const dch = sr.lanes[sr.alignCh || 0];
    sendChan("offset", dch, sr.dither.base / probeOf(dch)); // restore the pre-dither offset
    sr.dither.idx = 0;
  }
  $("srArm").textContent = "ARM";
  $("srArm").classList.remove("on");
  const ran = sr.ets ? sr.etsSt && sr.etsSt.frames : sr.st && sr.st.frames;
  if (sr.ets) srEtsUpdateStats(true); else srUpdateStats(true);
  if (why && ran) $("srStats").textContent += " · " + why;
  else if (why) srStatus(why);
}

// The stack view is a first-class TOGGLE: everything a single shot can do —
// measurements, FFT, X-Y, math, decode, cursors, CSV/PNG — works on the
// synthetic frame, and you can flip between live and stack freely (the
// stack zoom is remembered across visits).
// TRLC-LINKS: REQ-DSO-019
function srExitView() {
  sr.showing = false;
  sr.compInfo = null;
  $("srShow").classList.remove("on");
  sr.savedWin = { a: view.win.a, b: view.win.b, zoomed: userZoomed };
  frozen = false; $("freeze").classList.remove("on");
  if (typeof srUpdateCompInfo === "function") srUpdateCompInfo();
  // Live frames resume on the next poll; the poisoned acq signature re-homes.
}

// ==== wiring ====

// ---- super-res stacker wiring ----
// TRLC-LINKS: REQ-DSO-019
async function srLoop(gen) {
  if (!sr.armed || gen !== sr.gen) return;
  try {
    const f = await rawFrame("since=" + sr.lastSeq + "&waitms=2000&raw=1&lease=raw");
    if (f === null) throw new Error("decode");
    // Re-check AFTER the await: the fetch parks server-side for up to 1 s
    // and a reset/stop click mid-flight must not resurrect the stack.
    if (!sr.armed || gen !== sr.gen) return;
    srFails = 0;
    if (!f.unchanged && f.seq !== sr.lastSeq) {
      sr.lastSeq = f.seq;
      if (f.is_env || f.peak_detect) {
        sr.rawWaitAt ||= Date.now();
        if (!st || !st.running || Date.now() - sr.rawWaitAt > 5000)
          srStop("sampled waveform required — select NORMAL and RUN, then re-ARM");
        else srStatus("waiting for sampled waveform…");
      } else {
        sr.rawWaitAt = 0;
        srIngest(f);
      }
    }
    setTimeout(() => srLoop(gen), 10);
  } catch (e) {
    // Failure (outage, protocol) — back off like the display loop instead of
    // hammering a struggling device at the 10 ms tick.
    srFails++;
    setTimeout(() => srLoop(gen), Math.min(2000, 250 * srFails) + 250 * Math.random());
  }
}


// srEvtArm arms the scope's serial trigger on the decode-trig byte (the
// FPGA's UART matcher), keeping the serial trigger as it was for srStop.
// TRLC-LINKS: REQ-DSO-019
async function srEvtArm() {
  if (typeof dcfg === "undefined" || dcfg.proto !== "uart" || typeof stPush !== "function") { srStatus("decode-trig needs the Decode card set to UART"); return false; }
  if (!(sr.evtByte >= 0) || sr.evtByte > 255) { srStatus("decode-trig: enter a target byte (e.g. 48 or H)"); return false; }
  // the scope's serial trigger as it is (protocol, lines, match), for STOP
  let params = null;
  try { const j = await (await ask("/api/serial")).json(); if (j && j.ok) params = j.params; } catch {}
  sr.evtPrev = { bytes: $("stBytes").value, armed: stArmed(), own: stOwn, params };
  $("stBytes").value = sr.evtByte.toString(16).toUpperCase().padStart(2, "0");
  stOwn = true;
  try { await stPush(); } catch {
    $("stBytes").value = sr.evtPrev.bytes; stOwn = sr.evtPrev.own; sr.evtPrev = null;
    srStatus("decode-trig: the scope did not take the UART trigger"); return false;
  }
  if (!stArmed()) await stSetArmed(true);
  stStatus();
  return true;
}
// srEvtRestore puts the serial trigger back as it was before decode-trig.
// TRLC-LINKS: REQ-DSO-019
function srEvtRestore() {
  const prev = sr.evtPrev;
  if (!prev) return;
  sr.evtPrev = null;
  $("stBytes").value = prev.bytes;
  stOwn = prev.own;
  if (!prev.armed) stSetArmed(false);
  // the scope's match back, armed or not (its stored one), over the scope's
  // settings as they are now (a clock rate or delay set meanwhile stays)
  if (prev.params) {
    const m = prev.params;
    ask("/api/serial").then((r) => r.json()).then((j) => {
      const now = j && j.ok && j.params ? j.params : m;
      return askPost("/api/serial", { ...now, bytes: m.bytes, pattern: m.pattern, addr: m.addr, rw: m.rw });
    }).catch(() => {}).finally(() => { stLastSig = ""; stStatus(); });
  } else if (prev.armed) stPush().catch(() => {}).finally(() => stStatus());
}

// TRLC-LINKS: REQ-DSO-019
$("srArm").onclick = async () => {
  if (sr.armed) { srStop("stopped"); return; }
  if (!st || !["native-fast", "decimated", "sram"].includes(st.band)) {
    srStatus(st ? NO_SAMPLES : "no answer from the scope yet");
    return;
  }
  if (typeof srNew !== "function") {
    srStatus("superres script missing");
    return;
  }
  if (["srStopVal", "srEtsFreq"].some((id) => srNum(id) === null)) return;
  if (typeof ej !== "undefined" && ej.armed) ejStop("stopped — superres armed (one raw consumer)");
  sr.st = null; sr.etsSt = null; sr.etsDetect = null; sr.meta = null; sr.lastSeq = 0; sr.savedWin = null;
  sr.rawWaitAt = 0;
  sr.stopMode = $("srStopMode").value;
  sr.stopVal = +$("srStopVal").value;
  sr.lastBits = 0;
  // ETS (free-run clock reconstruction) — a distinct feed path; skip the
  // gate/reference machinery, it folds every free-run frame by measured phase.
  sr.ets = $("srEts").checked;
  sr.etsF = srNum("srEtsFreq") * 1e6;
  sr.evt = $("srEvt").checked && !sr.ets; // decode-triggered byte-event stack (ETS wins if both)
  sr.evtByte = srEvtParseByte($("srEvtByte").value);
  if (sr.ets && st && st.norm) { sr.etsNorm = true; send("norm", 0); } // free-run so every cycle is captured; srStop puts Normal back
  if (sr.evt) { // the FPGA triggers on the byte
    if (sr.arming) return; // a press while it is being set
    sr.arming = true;
    try { if (!(await srEvtArm())) return; } finally { sr.arming = false; }
  }
  // GATE markers set → seed the first frame as the reference with THAT region
  // (works from SINGLE or free-run). Otherwise: frozen → lock the frozen frame;
  // running → auto-adopt.
  sr.lockRef = srGate.on || !!(st && !st.running);
  // The markers are EDGE-RELATIVE (record-fraction offsets from the trigger edge):
  // the raw record is not phase-stable, so the crossing — not a fixed sample — is
  // the anchor. The span in SECONDS from the edge is just the offset times the
  // record's time span; the raw-fed seed re-anchors that on each frame's own edge,
  // so a periodic feature is gated identically whichever period's crossing anchors
  // either frame.
  sr.gateDt = null;
  if (srGate.on && !sr.ets) {
    if (frame && frame.cols > 1 && frame.col_span_s > 0 && !frame.is_env) {
      const gLo = Math.min(srGate.a, srGate.b), gHi = Math.max(srGate.a, srGate.b);
      sr.gateDt = { lo: gLo * frame.col_span_s, hi: gHi * frame.col_span_s };
    } else {
      srEvtRestore();
      srStatus("gate needs a live/frozen trace on screen"); return;
    }
  }
  sr.ch = +$("srCh").value || 0; // latched — a mid-capture change stops the stack
  // "both" (0) aligns on the trigger-source channel; a channel chosen locks
  // the alignment. The stack's two lanes are C1 and C2, or C1 and the
  // aligning channel when that is past C2.
  const alignNum = sr.ch || trigChan();
  sr.lanes = alignNum > 2 ? [1, alignNum] : [1, 2];
  sr.alignCh = alignNum === 1 ? 0 : 1;
  sr.dither.on = $("srDither").checked;
  sr.dither.base = (st && st["off" + sr.lanes[sr.alignCh] + "_v"]) || 0;
  sr.dither.idx = 0; sr.dither.pending = 0; sr.dither.framesAtStep = 0;
  sr.t0 = performance.now();
  sr.armed = true;
  $("srArm").textContent = "STOP";
  $("srArm").classList.add("on");
  srStatus(sr.ets ? "reconstructing (equivalent-time)… use AUTO trigger" : sr.evt ? "decode-trig stacking… (the scope's UART trigger on the byte)" : srGate.on ? "stacking… (gate = markers)" : "stacking…");
  srLoop(++sr.gen);
};

// TRLC-LINKS: REQ-DSO-019
$("srReset").onclick = () => { if (sr.fpgaAbort) sr.fpgaAbort.abort(); sr.fpga = null; if (sr.showing) srExitView(); srStop(); sr.st = null; sr.etsSt = null; sr.etsDetect = null; sr.meta = null; sr.savedWin = null; sr.compInfo = null; srModel = null; if (typeof srUpdateCompInfo === "function") srUpdateCompInfo(); redraw(); srStatus("idle"); };

// AUTOGATE: always (re-)place the markers on the best feature in the current
// view, then show them. GATE: show/hide toggle — auto-places only the first time;
// after that the markers are wherever you dragged them (the only truth).
// TRLC-LINKS: REQ-DSO-019
$("srAutoGate").onclick = () => {
  srGateDefaultFromView();
  srGate.placed = true;
  srGate.on = true;
  $("srGate").classList.add("on");
  srStatus("gate placed — drag to adjust, then ARM");
  redraw();
};
// TRLC-LINKS: REQ-DSO-019
$("srGate").onclick = () => {
  srGate.on = !srGate.on;
  if (srGate.on && !srGate.placed) { srGateDefaultFromView(); srGate.placed = true; }
  $("srGate").classList.toggle("on", srGate.on);
  if (srGate.on) srStatus("gate on — drag the markers over the feature, then ARM");
  redraw();
};

// Stop-mode selector: adapt the target field's default + step to the units.
// TRLC-LINKS: REQ-DSO-019
$("srStopMode").onchange = () => {
  const m = $("srStopMode").value, v = $("srStopVal");
  const d = { bits: [4, 0.5], stacks: [500, 50], time: [60, 10] }[m];
  v.disabled = !d;
  if (d) { numPut("srStopVal", d[0]); v.step = d[1]; }
};
// SR_NUMS are the super-res card's number fields; no clock frequency is Auto.
const SR_NUMS = { srStopVal: ["Stop target"], srEtsFreq: ["ETS clock frequency", { min: 0, blank: 0 }], srFpgaN: ["FPGA records", { int: true }], srFpgaPts: ["FPGA match points", { int: true }] };
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-301
function srNum(id) { return numTyped(id, SR_NUMS[id][0], undefined, SR_NUMS[id][1]); }
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-301
for (const id in SR_NUMS) $(id).onchange = () => { srNum(id); };

// srChainList returns the valid per-channel magnitude response entries
// published by GET /api/caps (vertical.chain), or [] when none is measured.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srChainList() {
  const list = caps && caps.vertical && caps.vertical.chain;
  if (!Array.isArray(list)) return [];
  return list.filter((e) => {
    if (!e || !Number.isInteger(e.ch) || e.ch < 1) return false;
    if (typeof srCompTable === "function") return !!srCompTable(e);
    return typeof e.df_hz === "number" && Number.isFinite(e.df_hz) && e.df_hz >= 1e5 && e.df_hz <= 1e8 &&
      Array.isArray(e.h) && e.h.length >= 2 && e.h.length <= 256 &&
      e.h.every((v) => typeof v === "number" && Number.isFinite(v) && v > 0) &&
      (e.f3_hz === undefined || e.f3_hz === null || (typeof e.f3_hz === "number" && Number.isFinite(e.f3_hz) && e.f3_hz >= 0));
  });
}

// srFmtHz formats a frequency concisely without trailing decimals (e.g. "200 MHz", "96 MHz").
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srFmtHz(hz) {
  return eng(hz, "Hz", 3).replace(/(\.\d*?)0+(?= )/, "$1").replace(/\.(?= )/, "");
}

// srProbeNow is channel ch's probe factor as reported by status (0 when status
// has not reported one).
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srProbeNow(ch) {
  if (typeof st === "undefined" || !st) return 0;
  const raw = st["probe" + (ch > 1 ? ch : 1)];
  if (!(raw > 0)) return 0;
  return typeof probeOf === "function" ? probeOf(ch) : raw;
}

// srProbeMismatch returns channel tab.ch's current probe factor when tab was
// measured at a different probe factor, else 0.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srProbeMismatch(tab) {
  if (!tab || !(tab.probe > 0)) return 0;
  const p = srProbeNow(tab.ch);
  return p > 0 && Math.abs(tab.probe - p) > 1e-6 * tab.probe ? p : 0;
}

// srManualOpts caps a manual BW target at the measured table end and
// 0.8·rawNyq (when known), recording why it was capped for #srCompInfo.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srManualOpts(asked, tab, rawNyq) {
  const tabEnd = (tab.h.length - 1) * tab.df;
  const nyqCap = rawNyq > 0 ? 0.8 * rawNyq : Infinity;
  let fbw = asked, cappedWhy = "";
  if (tabEnd < fbw || nyqCap < fbw) {
    if (nyqCap < tabEnd) { fbw = nyqCap; cappedWhy = "half the sample rate"; }
    else { fbw = tabEnd; cappedWhy = "end of the measured table"; }
  }
  return { fbw, table: tab, askedFbw: asked, cappedWhy };
}

// srChainTable returns channel ch's (1-based) compensation table {ch, probe,
// df, h, f3} from capabilities, or null when that channel has not been
// measured. Never falls back to any built-in example table.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srChainTable(ch) {
  const e = srChainList().find((x) => x.ch === ch);
  return e ? { ch: e.ch, probe: e.probe || 0, df: e.df_hz, h: e.h, f3: e.f3_hz || 0 } : null;
}

// srHasChain reports whether at least one channel has a measured response table.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srHasChain() { return srChainList().length > 0; }

// srChainF3 is the measured −3 dB frequency of channel ch (1-based), or the
// lowest across measured channels when ch is omitted; 0 when unmeasured.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srChainF3(ch) {
  if (ch) {
    const t = srChainTable(ch);
    return t ? (t.f3 || (typeof srCompMeasF3 === "function" ? srCompMeasF3(t) : 0)) : 0;
  }
  if (!srHasChain()) return 0;
  const v = caps && caps.vertical && caps.vertical.chain_f3_hz;
  if (v > 0) return v;
  const f3s = srChainList().map((e) => e.f3_hz || (typeof srCompMeasF3 === "function" ? srCompMeasF3(e) : 0)).filter((x) => x > 0);
  return f3s.length ? Math.min(...f3s) : 0;
}

// srAlignChan is the 1-based physical channel currently aligned on (the active
// stack's align channel when viewing, else the panel selection / trigger source).
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srAlignChan() {
  if (sr.showing) {
    if (sr.fpgaView && sr.fpga) return sr.fpga.align === 1 ? 2 : 1;
    if (sr.ets && sr.etsSt) return sr.lanes[sr.etsSt.align];
    if (sr.st) return sr.lanes[sr.st.align];
  }
  const sel = +($("srCh") && $("srCh").value) || 0;
  return sel || (typeof trigChan === "function" ? trigChan() : 1);
}

// srCompTraces compensates each lane's trace with its own channel's table from
// capabilities (C1 with channel 1's table, C2 with channel 2's); any lane
// whose channel has no table or whose probe factor changed since measurement
// is left uncompensated. Sets sr.compInfo to the aligned channel's figures and
// returns { traces: [t0, t1], comp: [bool, bool] }.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srCompTraces(traces, lanes, alignIdx, dt, bitsGained, rawNyq) {
  sr.compInfo = null;
  if (!sr.comp || typeof srCompensate !== "function" || !(dt > 0)) {
    return { traces: traces.slice(), comp: [false, false] };
  }
  const out = traces.slice(), comp = [false, false], infos = [null, null];
  for (let k = 0; k < traces.length; k++) {
    const ch = lanes[k], tab = srChainTable(ch);
    if (!traces[k] || !tab) continue;
    const mm = srProbeMismatch(tab);
    if (mm) {
      infos[k] = { ch, probeMismatch: true, measuredProbe: tab.probe, currentProbe: mm };
      continue;
    }
    const opts = sr.compFbw === "auto"
      ? srCompAuto(bitsGained, rawNyq, sr.compSpend, tab)
      : srManualOpts(+sr.compFbw, tab, rawNyq);
    const r = srCompensate(traces[k], dt, opts, tab);
    out[k] = r.comp;
    comp[k] = true;
    infos[k] = Object.assign({}, r, {
      ch, auto: !!opts.auto, budgetDb: opts.budgetDb, bitsGained: opts.bitsGained,
      tabEnd: (tab.h.length - 1) * tab.df, askedFbw: opts.askedFbw, cappedWhy: opts.cappedWhy || "",
    });
  }
  const alignCh = lanes[alignIdx];
  if (infos[alignIdx]) {
    sr.compInfo = infos[alignIdx];
  } else {
    const alignTab = srChainTable(alignCh);
    if (alignTab) {
      const mm = srProbeMismatch(alignTab);
      if (mm) {
        sr.compInfo = { ch: alignCh, probeMismatch: true, measuredProbe: alignTab.probe, currentProbe: mm };
      } else {
        const opts = sr.compFbw === "auto"
          ? srCompAuto(bitsGained, rawNyq, sr.compSpend, alignTab)
          : srManualOpts(+sr.compFbw, alignTab, rawNyq);
        sr.compInfo = Object.assign({}, srCompInfo(opts, alignTab), {
          ch: alignCh, auto: !!opts.auto, budgetDb: opts.budgetDb, bitsGained: opts.bitsGained,
          tabEnd: (alignTab.h.length - 1) * alignTab.df, askedFbw: opts.askedFbw, cappedWhy: opts.cappedWhy || "",
        });
      }
    } else {
      sr.compInfo = { ch: alignCh, missing: true };
    }
  }
  return { traces: out, comp };
}

// Build the synthetic review frame from the current stack into the global
// `frame`, optionally analog-falloff compensated. Factored out so the BW-comp
// toggle can re-render the already-showing view in place.
// TRLC-LINKS: REQ-DSO-019
function srMakeViewFrame() {
  if (sr.fpgaView) { srMakeFpgaViewFrame(); return; }
  if (sr.ets) { srMakeEtsViewFrame(); return; }
  const res = srResult(sr.st);
  const n = sr.st.n;
  const dt = sr.st.sampleS / sr.st.K; // seconds per fine bin
  // res.mean is the ALIGN channel's stack, res.mean2 the other — map them back to
  // the PHYSICAL channels so the review honors the selection (align C2 must show
  // as the pink C2 trace, not swap into C1).
  let c1m = sr.st.align === 0 ? res.mean : res.mean2;
  let c2m = sr.st.align === 0 ? res.mean2 : res.mean;
  const raw = [c1m, c2m];
  // Analog-falloff compensation: de-embed each channel's measured response table
  // from capabilities on the crunched fine grid so EVERY downstream view
  // (Y-T/FFT/X-Y/measure) shows the recovered signal; a channel without a table
  // is left uncompensated.
  const rawNyq = sr.st.sampleS > 0 ? 1 / (2 * sr.st.sampleS) : 250e6;
  const cd = srCompTraces(raw, sr.lanes, sr.st.align, dt, res.bitsGained, rawNyq);
  [c1m, c2m] = cd.traces;
  srUpdateCompInfo();
  // A gated stack's mean spans only the gate (gridL raw samples), not the whole
  // record — size the time axis and edge anchor to the grid actually served.
  const spanCols = sr.st.gated ? sr.st.gridL : n;
  const edgeFrac = sr.st.gated
    ? (sr.st.refEdgeX >= sr.st.gateLo && sr.st.refEdgeX < sr.st.gateHi ? (sr.st.refEdgeX - sr.st.gateLo) / sr.st.gridL : -1)
    : (sr.st.edgeX >= 0 ? sr.st.edgeX / n : -1);
  frame = {
    // seq is REUSED from the live frame (the stack has no publish seq of its
    // own); sr_view marks the frame so exports don't collide with the live
    // frame's files ("scope-<seq>-superres.csv" vs "scope-<seq>.csv").
    seq: frame ? frame.seq : 0, unchanged: false, sr_view: true,
    c1: c1m, c2: c2m, is_env: false,
    cols: res.mean.length, col_span_s: spanCols * sr.st.sampleS,
    tdiv_s: sr.meta.tdiv_s, displayed_sdiv_s: sr.meta.tdiv_s,
    vpc1: sr.st.c[0].vpc, vpc2: sr.st.c[1].vpc,
    off1_v: sr.st.c[0].offV, off2_v: sr.st.c[1].offV,
    edge_frac: edgeFrac,
    win_frac: 1, depth: 0,
    trigd: true, interp: false, coherent: true, ptp: 0,
  };
  srShows(frame, raw, [c1m, c2m], sr.cpl, dt, sr.st.rail, cd.comp);
  srRelabel(frame);
}

// srMakeEtsViewFrame builds the ONE-PERIOD equivalent-time reconstruction into
// the global `frame` (optionally BW-compensated to recover the attenuated
// high-frequency amplitude). Two periods are tiled so a full cycle is easy to
// see. dtFine = period / phase-bins.
// TRLC-LINKS: REQ-DSO-019
function srMakeEtsViewFrame() {
  const st = sr.etsSt, r = srEtsResult(st);
  const nb = st.nbins, dtFine = r.periodS / nb;
  let c1m = r.c1 ? r.c1.mean : null;
  let c2m = r.c2 && r.c2.mean ? r.c2.mean : null;
  const raw = [c1m, c2m];
  const rawNyq = dtFine > 0 ? 0.5 / dtFine : 250e6; // fine-grid Nyquist (huge); comp cal caps itself at table end
  const cd = srCompTraces(raw, sr.lanes, st.align, dtFine, r.bitsGained, rawNyq);
  [c1m, c2m] = cd.traces;
  srUpdateCompInfo();
  // tile two periods so a whole cycle reads clearly
  // TRLC-LINKS: REQ-DSO-019
  const tile = (m) => { if (!m) return null; const out = new Float32Array(nb * 2); for (let i = 0; i < nb * 2; i++) out[i] = m[i % nb]; return out; };
  const c1t = tile(c1m), c2t = tile(c2m);
  frame = {
    seq: frame ? frame.seq : 0, unchanged: false, sr_view: true,
    c1: c1t, c2: c2t, is_env: false,
    cols: nb * 2, col_span_s: 2 * r.periodS,
    tdiv_s: sr.meta.tdiv_s, displayed_sdiv_s: sr.meta.tdiv_s,
    vpc1: st.c[0].vpc, vpc2: st.c[1].vpc, off1_v: st.c[0].offV, off2_v: st.c[1].offV,
    edge_frac: -1, win_frac: 1, depth: 0,
    trigd: true, interp: false, coherent: true, ptp: 0,
  };
  srShows(frame, raw, [c1t, c2t], sr.cpl, dtFine, st.rail, cd.comp);
  srRelabel(frame);
}

// ---- probe response measurement (POST /api/usercal/response) ----
let srMeasPollMs = 250; // progress poll cadence (ms)

// srMeasStatus shows the measurement progress, result summary or refusal text.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srMeasStatus(text, warn) {
  const el = $("srMeasStat");
  if (!el) return;
  el.textContent = text || "";
  el.className = "sub" + (warn ? " warn" : "");
  el.hidden = !text;
}

// srMeasGuideUpdate updates the one-sentence connection guide for the chosen
// channel in the inline measurement box.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srMeasGuideUpdate() {
  const el = $("srMeasGuide");
  if (!el) return;
  const ch = +($("srMeasCh") && $("srMeasCh").value) === 2 ? 2 : 1;
  el.textContent = "Connect a fast-edged square wave of about 1 MHz (50% duty, unclipped) to " + chanName(ch) + ".";
}

// srMeasControls keeps the measurement buttons' disabled state in step with an
// in-flight measurement and the scope's user_cal capability.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srMeasControls() {
  const uc = caps && caps.features && caps.features.user_cal;
  const noCal = !!(uc && uc.ok === false);
  const busy = !!sr.measBusy;
  for (const id of ["srCompMeasure", "srCompRemeasure"]) {
    const b = $(id);
    if (!b) continue;
    if (b._title === undefined) b._title = b.title;
    b.disabled = busy || noCal;
    b.title = noCal ? "Unavailable: " + (uc.why || "user calibration is not available on this scope") : b._title;
  }
  const start = $("srMeasStart");
  if (start) start.disabled = busy || noCal;
  const seg = $("srMeasCh");
  if (seg && seg.querySelectorAll) for (const b of seg.querySelectorAll("button")) b.disabled = busy || noCal;
  if (typeof kickMirrors === "function") kickMirrors();
}

// srMeasOpen opens the inline channel chooser and connection guide.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srMeasOpen(opener) {
  if (sr.measBusy) return;
  sr.measOpener = opener || null;
  if (typeof revealControl === "function" && $("srMeasBox")) revealControl($("srMeasBox"));
  const pref = srAlignChan();
  if ($("srMeasCh")) $("srMeasCh").value = pref === 2 ? "2" : "1";
  srMeasGuideUpdate();
  srMeasControls();
  if ($("srMeasBox")) $("srMeasBox").hidden = false;
  if ($("srMeasStart")) try { $("srMeasStart").focus({ preventScroll: true }); } catch (e) { /* hidden */ }
}

// srMeasClose cancels an in-flight measurement or hides the prompt.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srMeasClose(refocus) {
  if (sr.measBusy && sr.measAbort) {
    sr.measRefocus = !!refocus;
    sr.measAbort.abort();
    return;
  }
  if ($("srMeasBox")) $("srMeasBox").hidden = true;
  const back = sr.measOpener;
  sr.measOpener = null;
  if (refocus && back && back.isConnected && !back.hidden && back.getClientRects && back.getClientRects().length) {
    try { back.focus({ preventScroll: true }); } catch (e) { /* hidden */ }
  }
}

// srMeasRun POSTs /api/usercal/response for the chosen channel, follows
// /api/usercal/progress until it ends, shows the result text or refusal
// reason, and re-fetches /api/caps on success.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
async function srMeasRun() {
  if (sr.measBusy) return;
  const ch = +($("srMeasCh") && $("srMeasCh").value) === 2 ? 2 : 1;
  const stopped = [];
  if (sr.armed && typeof srStop === "function") {
    srStop("stopped — probe response measurement started");
    stopped.push("super-resolution");
  }
  if (typeof ej !== "undefined" && ej.armed && typeof ejStop === "function") {
    ej.optStop = true;
    ejStop("stopped — probe response measurement started");
    stopped.push("eye diagram");
  }
  const abort = new AbortController();
  sr.measBusy = true;
  sr.measAbort = abort;
  sr.measRefocus = false;
  srMeasControls();
  srMeasStatus("Measuring " + chanName(ch) + " probe response…" + (stopped.length ? " (" + stopped.join(" and ") + " stopped)" : ""));
  let postDone = false, sawRunning = false, endedProgress = null, sleepT = 0, wake = null;
  // TRLC-LINKS: REQ-DSO-019
  const waitTick = () => new Promise((res) => {
    wake = res;
    sleepT = setTimeout(() => { wake = null; res(); }, srMeasPollMs);
  });
  // TRLC-LINKS: REQ-DSO-019
  const stopPoll = () => {
    postDone = true;
    clearTimeout(sleepT);
    if (wake) { const w = wake; wake = null; w(); }
  };
  abort.signal.addEventListener("abort", stopPoll, { once: true });
  // TRLC-LINKS: REQ-DSO-019
  const readProg = async () => {
    try {
      const pr = await ask("/api/usercal/progress", { signal: abort.signal }, STATUS_WAIT_MS);
      if (!pr.ok) return null;
      return await pr.json().catch(() => null);
    } catch (e) { return null; }
  };
  const pollP = (async () => {
    while (!postDone && !abort.signal.aborted) {
      await waitTick();
      if (postDone || abort.signal.aborted) break;
      const p = await readProg();
      if (!p || postDone || abort.signal.aborted) continue;
      if (p.running) {
        sawRunning = true;
        if (p.text) srMeasStatus(scopeText(p.text));
      } else if (sawRunning) {
        endedProgress = p;
        if (p.text) srMeasStatus(scopeText(p.text));
        break;
      }
    }
  })();
  try {
    const r = await ask("/api/usercal/response?ch=" + ch, { method: "POST", signal: abort.signal }, ASK_FILE_MS);
    stopPoll();
    await pollP;
    const j = await r.json().catch(() => null);
    if (!r.ok) {
      const why = (j && (j.error || j.err)) || (r.status === 404 ? "probe response measurement is not available on this scope" : "the scope answered HTTP " + r.status);
      srMeasStatus("Response measurement refused: " + scopeText(why), true);
      return;
    }
    // Follow /api/usercal/progress until running is false (immediate on the
    // synchronous device handler, and also covers an asynchronous server).
    while (!endedProgress && !abort.signal.aborted) {
      const p = await readProg();
      if (!p) break;
      if (!p.running) { endedProgress = p; break; }
      if (p.text) srMeasStatus(scopeText(p.text));
      await waitTick();
    }
    const summary = (j && j.summary) || (endedProgress && endedProgress.text) || ("Response calibration done: " + chanName(ch));
    srMeasStatus(scopeText(summary));
    if ($("srMeasBox")) $("srMeasBox").hidden = true;
    sr.measOpener = null;
    if (typeof capsReload === "function") await capsReload();
    if (typeof kickStatus === "function") kickStatus();
  } catch (e) {
    stopPoll();
    await pollP;
    if (abort.signal.aborted) {
      if ($("srMeasBox")) $("srMeasBox").hidden = true;
      srMeasStatus("Response measurement cancelled.");
    } else {
      srMeasStatus("Response measurement failed: " + (e && e.message || e), true);
    }
  } finally {
    stopPoll();
    const cancelled = abort.signal.aborted;
    const refocus = cancelled && sr.measRefocus;
    sr.measBusy = false;
    sr.measAbort = null;
    sr.measRefocus = false;
    srMeasControls();
    if (cancelled) srMeasClose(refocus);
  }
}

// srApplyChainCaps keeps the BW-comp row and the "not measured" hint in step
// with caps.vertical.chain: without any channel table the row is hidden and
// compensation is off; once tables arrive, the row shows (and an active
// compensated stack view re-renders with the new tables, or uncompensated if
// tables were deleted).
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srApplyChainCaps() {
  const has = srHasChain();
  const wasComp = sr.comp;
  if ($("srCompRow")) $("srCompRow").hidden = !has;
  if ($("srCompHint")) $("srCompHint").hidden = has;
  if ($("srComp")) $("srComp").disabled = !has;
  if ($("srCompBw")) $("srCompBw").disabled = !has;
  if (!has && sr.comp) {
    sr.comp = false;
    if ($("srComp")) $("srComp").checked = false;
    const pre = $("srPreset");
    if (pre && SR_PRESETS[pre.value] && SR_PRESETS[pre.value].comp) pre.value = "custom";
  }
  srMeasControls();
  if (sr.showing && (sr.comp || wasComp)) { srMakeViewFrame(); computeDecode(); redraw(); updateMeas(); updateCursors(); }
  else { sr.compInfo = null; srUpdateCompInfo(); }
}
CAPS_HOOKS.push(srApplyChainCaps);

// srStatusFollow refreshes compensation info (and an active compensated stack
// view when a channel's probe factor changes) as status updates probe factors
// or the trigger source (which selects the aligned channel when #srCh is both).
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srStatusFollow() {
  if (!srHasChain()) return;
  const probeSig = chanNums().map((n) => srProbeNow(n)).join(",");
  const trigSig = typeof trigChan === "function" ? String(trigChan()) : "";
  if (probeSig !== sr.probeSig) {
    sr.probeSig = probeSig;
    sr.trigSig = trigSig;
    if (sr.showing && sr.comp) { srMakeViewFrame(); computeDecode(); redraw(); updateMeas(); updateCursors(); }
    else { sr.compInfo = null; srUpdateCompInfo(); }
    return;
  }
  if (trigSig !== sr.trigSig) {
    sr.trigSig = trigSig;
    if (!sr.showing) { sr.compInfo = null; srUpdateCompInfo(); }
  }
}

// srUpdateCompInfo writes the compensation readout (measured → recovered −3 dB
// and the peak boost of the aligned channel's table) into the panel.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
function srUpdateCompInfo() {
  const el = $("srCompInfo");
  if (!el) return;
  if (!srHasChain()) { el.textContent = ""; return; }
  if (!sr.comp) {
    el.textContent = srChainList().map((e) => {
      const t = srChainTable(e.ch);
      const mm = srProbeMismatch(t);
      if (mm) return chanName(e.ch) + " measured at " + t.probe + "×, probe is " + mm + "× — measure again";
      const f3 = e.f3_hz || (typeof srCompMeasF3 === "function" ? srCompMeasF3(e) : 0);
      const tabEnd = (e.h.length - 1) * e.df_hz;
      return chanName(e.ch) + (f3 > 0 ? " " + eng(f3, "Hz", 2) : " > " + srFmtHz(tabEnd));
    }).join(" · ");
    return;
  }
  let info = sr.compInfo;
  if (!info) {
    const ch = srAlignChan(), tab = srChainTable(ch);
    if (!tab) { el.textContent = chanName(ch) + " not measured — left uncompensated"; return; }
    const mm = srProbeMismatch(tab);
    if (mm) { el.textContent = chanName(ch) + " measured at " + tab.probe + "×, probe is " + mm + "× — left uncompensated, measure again"; return; }
    if (sr.compFbw === "auto") { el.textContent = chanName(ch) + " · auto — view the stack to size the boost"; return; }
    if (typeof srCompInfo === "function") {
      const opts = srManualOpts(+sr.compFbw, tab, 0);
      info = Object.assign({}, srCompInfo(opts, tab), {
        ch, tabEnd: (tab.h.length - 1) * tab.df, askedFbw: opts.askedFbw, cappedWhy: opts.cappedWhy,
      });
    } else { el.textContent = ""; return; }
  }
  if (info.missing) { el.textContent = chanName(info.ch) + " not measured — left uncompensated"; return; }
  if (info.probeMismatch) {
    el.textContent = chanName(info.ch) + " measured at " + info.measuredProbe + "×, probe is " + info.currentProbe + "× — left uncompensated, measure again";
    return;
  }
  const chLbl = info.ch ? chanName(info.ch) + " · " : "";
  const tab = info.ch ? srChainTable(info.ch) : null;
  const tabEnd = info.tabEnd || (tab ? (tab.h.length - 1) * tab.df : 0);
  const measTxt = info.measF3 > 0 ? eng(info.measF3, "Hz", 2) : (tabEnd > 0 ? "> " + srFmtHz(tabEnd) : "—");
  const capNote = info.cappedWhy ? ` · target ${srFmtHz(info.askedFbw)} capped to ${srFmtHz(info.fbw)}: ${info.cappedWhy}` : "";
  const body = `−3 dB ${measTxt} → ${eng(info.recoveredF3, "Hz", 2)} · +${info.peakBoostDb.toFixed(1)} dB boost${capNote}`;
  el.textContent = info.auto ? `${chLbl}auto (+${(info.bitsGained || 0).toFixed(1)} bit budget) · ${body}` : `${chLbl}${body}`;
}

// Goal presets — configure EVERY optimization knob (grid/kernel/stop/dither/
// BW-comp/target/spend), leaving only the signal choices (ch, gate) to the
// user. Applied to the controls + state; grid/kernel/stop take effect on ARM.
const SR_PRESETS = {
  // Accumulate bits and spend them as boost: highest recovered −3 dB.
  hibw: { K: "64", kernel: "interp", stopMode: "time", stopVal: 60, dither: false, comp: true, fbw: "auto", spend: 0.9 },
  // Accumulate with NO boost: lowest noise floor / most effective bits.
  enob: { K: "32", kernel: "interp", stopMode: "bits", stopVal: 4, dither: false, comp: false, fbw: "auto", spend: 0.8 },
  // Coarse grid fills fast + short stop: a quick usable stack, modest boost.
  fast: { K: "16", kernel: "interp", stopMode: "time", stopVal: 8, dither: false, comp: true, fbw: "auto", spend: 0.65 },
};
// TRLC-LINKS: REQ-DSO-019
function srApplyPreset(name) {
  const p = SR_PRESETS[name];
  if (!p) return false; // "custom" — leave the controls as the user set them
  $("srK").value = p.K;
  $("srKernel").value = p.kernel;
  $("srStopMode").value = p.stopMode;
  if ($("srStopMode").onchange) $("srStopMode").onchange();
  numPut("srStopVal", p.stopVal);
  $("srDither").checked = p.dither;
  const skippedComp = !!(p.comp && !srHasChain());
  $("srComp").checked = sr.comp = p.comp && !skippedComp;
  $("srCompBw").value = p.fbw; sr.compFbw = p.fbw; sr.compSpend = p.spend;
  if (skippedComp && $("srPreset")) $("srPreset").value = "custom";
  if (sr.showing) { srMakeViewFrame(); computeDecode(); redraw(); updateMeas(); updateCursors(); }
  else { sr.compInfo = null; srUpdateCompInfo(); }
  return skippedComp;
}

// TRLC-LINKS: REQ-DSO-019
$("srShow").onclick = () => {
  if (sr.showing) { srExitView(); return; }
  const has = sr.ets ? (sr.etsSt && sr.etsSt.frames) : (sr.st && sr.st.frames);
  if (!has && sr.fpga) { srFpgaShow(); return; } // the last FPGA stack
  sr.fpgaView = false;
  if (!has) { srStatus(sr.ets ? "nothing reconstructed yet" : "nothing stacked yet"); return; }
  srMakeViewFrame();
  sr.showing = true;
  $("srShow").classList.add("on");
  frozen = true; $("freeze").classList.add("on");
  if (sr.savedWin) {
    view.win.a = sr.savedWin.a; view.win.b = sr.savedWin.b; userZoomed = sr.savedWin.zoomed;
  } else {
    view.win.a = 0; view.win.b = 1; userZoomed = true; // whole stack; wheel-zoom into the detail
  }
  lastSig = "superres"; // poison the acq signature so returning to live re-homes
  computeDecode(); redraw(); updateMeas(); updateCursors();
  if (sr.ets) srEtsUpdateStats(true); else srUpdateStats(true);
};

// BW-compensation toggle + target: re-render the stack view in place when it's
// already showing (a pure post-process of the crunched grid, no re-stacking).
// TRLC-LINKS: REQ-DSO-019
$("srComp").onchange = () => {
  sr.comp = $("srComp").checked && srHasChain();
  $("srComp").checked = sr.comp;
  if (sr.showing) { srMakeViewFrame(); computeDecode(); redraw(); updateMeas(); updateCursors(); }
  else { sr.compInfo = null; srUpdateCompInfo(); }
};
// TRLC-LINKS: REQ-DSO-019
$("srCompBw").onchange = () => {
  const v = $("srCompBw").value;
  sr.compFbw = v === "auto" ? "auto" : (+v || 150e6);
  if (sr.comp && sr.showing) { srMakeViewFrame(); computeDecode(); redraw(); updateMeas(); updateCursors(); }
  else if (sr.comp) { sr.compInfo = null; srUpdateCompInfo(); }
};
// TRLC-LINKS: REQ-DSO-019
$("srCh").onchange = () => { if (!sr.showing) { sr.compInfo = null; srUpdateCompInfo(); } };
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
$("srCompMeasure").onclick = () => srMeasOpen($("srCompMeasure"));
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
$("srCompRemeasure").onclick = () => srMeasOpen($("srCompRemeasure"));
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
$("srMeasCh").onchange = srMeasGuideUpdate;
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
$("srMeasStart").onclick = () => { srMeasRun(); };
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-142
$("srMeasCancel").onclick = () => srMeasClose(true);
$("srMeasBox").addEventListener("keydown", (e) => {
  if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); srMeasClose(true); }
});
// TRLC-LINKS: REQ-DSO-019
$("srPreset").onchange = () => {
  const label = $("srPreset").selectedOptions[0].textContent;
  const skippedComp = srApplyPreset($("srPreset").value);
  srStatus(`preset: ${label} — ARM to apply` + (skippedComp ? " (BW comp off: probe response not measured)" : ""));
};

// TRLC-LINKS: REQ-DSO-019
$("srFit").onclick = () => {
  if (!sr.st || !sr.st.frames) { srStatus("nothing stacked yet"); return; }
  const res = srResult(sr.st);
  const am = res.mean; // res.mean IS the align channel's stack
  const ac = sr.st.c[sr.st.align], k = sr.st.align + 1; // the channel fitted: drawn on its scale
  const fit = srModelFit(am, sr.st.K, sr.st.sampleS, { spectrum, detectPeaks }, 6);
  if (!fit) { srStatus("model fit needs a filled gate with several cycles — widen the gate and re-ARM"); return; }
  srModel = {
    ["c" + k]: Array.from(srCouple(fit.synth(Math.min(am.length, 16384)), (sr.cpl || [])[sr.st.align])),
    ["vpc" + k]: ac.vpc, ["off" + k]: (sr.cpl || [])[sr.st.align] ? 0 : ac.offV, show: true,
    // only overlay on a matching time base; a gated stack spans just the gate
    srSpanS: (sr.st.gated ? sr.st.gridL : sr.st.n) * sr.st.sampleS,
  };
  redraw();
  srStatus("model overlay: " + fit.freqs.map(f => eng(f, "Hz", 3)).join(", "));
};

// ==== FPGA stacking (ADR-STACKING-IMAGE-SPLIT) ====
// The server switches to the stacking image, stacks N records of edge-locked
// hits in the FPGA and returns only the crunched result. The window spans
// FPGA_WINDOW samples centred on each crossing of the align channel's
// mid-level; the grid is the selected ×K. Codes map to volts with the live
// channel scaling.
const FPGA_WINDOW = 32;
// TRLC-LINKS: REQ-DSO-141
function srFpgaLevel(sig) {
  if (!sig || sig.length < 8) return null;
  let lo = Infinity, hi = -Infinity;
  // indexed: the whole live record is scanned; below 0 is no sample
  for (let i = 0; i < sig.length; i++) { const v = sig[i]; if (v < 0) continue; if (v < lo) lo = v; if (v > hi) hi = v; }
  if (!(hi - lo >= 16)) return null;
  return { level: (lo + hi) >> 1, hysteresis: Math.max(2, (hi - lo) >> 3) };
}
// TRLC-LINKS: REQ-DSO-141
// srMakeFpgaViewFrame builds the FPGA stack's review frame, with the same
// analog-falloff compensation as the software stack view (BW comp, auto spends
// the FPGA stack's measured bits gained; raw 2 ns samples set the Nyquist).
function srMakeFpgaViewFrame() {
  const f = sr.fpga;
  const r = f.res.result, K = f.res.factor, dt = f.res.sample_s / K;
  // Mean is the align channel's stack, Mean2 the other: map to physical channels.
  let c1m = f.align === 0 ? r.Mean : r.Mean2, c2m = f.align === 0 ? r.Mean2 : r.Mean;
  const raw = [c1m, c2m];
  const rawNyq = f.res.sample_s > 0 ? 1 / (2 * f.res.sample_s) : 250e6;
  const cd = srCompTraces(raw, [1, 2], f.align, dt, r.BitsGained, rawNyq);
  [c1m, c2m] = cd.traces;
  srUpdateCompInfo();
  frame = {
    seq: frame ? frame.seq : 0, unchanged: false, sr_view: true,
    c1: c1m, c2: c2m, is_env: false,
    cols: r.Mean.length, col_span_s: FPGA_WINDOW * f.res.sample_s,
    tdiv_s: f.tdiv_s, displayed_sdiv_s: f.tdiv_s,
    vpc1: f.vpc1, vpc2: f.vpc2, off1_v: f.off1, off2_v: f.off2,
    edge_frac: 0.5, win_frac: 1, depth: 0,
    trigd: true, interp: false, coherent: true, ptp: 0,
  };
  srShows(frame, raw, [c1m, c2m], f.cpl, dt, f.rail, cd.comp, [1, 2]); // the FPGA stacks these two
}
// TRLC-LINKS: REQ-DSO-141
function srFpgaShow() {
  if (!sr.fpga) return;
  sr.fpgaView = true;
  srMakeFpgaViewFrame();
  const f = sr.fpga, r = f.res.result, K = f.res.factor;
  sr.showing = true;
  $("srShow").classList.add("on");
  frozen = true; $("freeze").classList.add("on");
  view.win.a = 0; view.win.b = 1; userZoomed = true;
  lastSig = "superres";
  computeDecode(); redraw(); updateMeas(); updateCursors();
  const x = f.res, bits = r.SigmaStack > 0 ? `σ ${r.SigmaSingle.toFixed(2)}→${r.SigmaStack.toFixed(3)} codes · +${r.BitsGained.toFixed(1)} bits` : "σ n/a";
  const reduction = x.bus_reads > 0 ? (2 * x.raw_words / x.bus_reads).toFixed(0) : "?";
  const shape = x.template ? ` · shape ${x.template.length} pts, ${x.rejected} rejected` : "";
  srStatus(`FPGA · ${x.records} records · ${x.hits} hits of ${x.crossings} crossings${shape} · ${bits} · grid ×${K} · ` +
    `bus ${reduction}× below raw · load ${x.load_s.toFixed(1)}s · stack ${x.stack_s.toFixed(1)}s`);
}
// TRLC-LINKS: REQ-DSO-141
$("srFpga").onclick = async () => {
  if (sr.fpgaBusy) return;
  if (sr.showing) srExitView();
  const live = frame, ch = +$("srCh").value;
  if (ch > 2) { srStatus("FPGA: it aligns on CH1 or CH2, not " + chanName(ch)); return; }
  const align = ch === 2 ? 1 : 0;
  const lv = live && srFpgaLevel(align ? live.c2 : live.c1);
  if (!lv) { srStatus("FPGA: need a live frame with signal swing on the align channel"); return; }
  const K = +$("srK").value || 32, records = srNum("srFpgaN"), points = srNum("srFpgaPts");
  if (records === null || points === null) return;
  const match = $("srFpgaMatch").checked ? { points, tolerance: +$("srFpgaTol").value || 0 } : undefined;
  const body = { records, record_words: 65536, match, stack: {
    channel: align, falling: false, level: lv.level, hysteresis: lv.hysteresis,
    pre_samples: FPGA_WINDOW / 2, min_separation: FPGA_WINDOW,
    bins: FPGA_WINDOW * K, factor: K, channel_mask: 3 } };
  const abort = new AbortController();
  sr.fpgaAbort = abort;
  sr.fpgaBusy = true;
  $("srFpga").classList.add("on");
  srStatus(`FPGA: stacking ${records} records (level ${lv.level}, hysteresis ${lv.hysteresis})…`);
  try {
    // it ends without an answer too, when the scope goes: the image is loaded, then a record takes well under a second
    const r = await ask("/api/superres/fpga", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), signal: abort.signal }, ASK_FILE_MS + records * 1000);
    if (!r.ok) { srStatus("FPGA: " + (await r.text()).trim()); return; }
    const res = await r.json();
    if (abort.signal.aborted) return;
    sr.fpga = { res, align, cpl: [1, 2].map((n) => (st && st["cpl" + n]) || 0), rail: live.rail || null, tdiv_s: live.tdiv_s, vpc1: live.vpc1 || 1 / 25, vpc2: live.vpc2 || 1 / 25, off1: live.off1_v || 0, off2: live.off2_v || 0 };
    srFpgaShow();
  } catch (e) {
    if (!abort.signal.aborted) srStatus("FPGA: " + e);
  } finally {
    sr.fpgaAbort = null;
    sr.fpgaBusy = false;
    $("srFpga").classList.remove("on");
  }
};
