// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// decode_sent.js — SENT (SAE J2716) single-wire decoder, a classic script that
// mirrors decode_sent.go step for step so the web UI and the on-device LCD agree
// byte-for-byte. Reuses the shared sliceChannel() from decode.js (a global when
// loaded via <script>, or require()d under node). SENT is pulse-width / tick
// encoded, measured falling-edge to falling-edge: each pulse period / tick gives a
// value. A frame opens with a 56-tick SYNC (used to derive the tick), followed by
// nibble pulses (12..27 ticks => 0..15), optionally closed by a pause pulse.

// TRLC-LINKS: REQ-DSO-018
function sentHex1(v) { return "0123456789ABCDEF"[v & 0xf]; } // a lookup, not toString + toUpperCase a nibble

// sentCRC4Table is the SAE J2716 CRC-4 nibble table (polynomial x^4+x^3+x^2+1).
const sentCRC4Table = [0, 13, 7, 10, 14, 3, 9, 4, 1, 12, 6, 11, 15, 2, 8, 5];

// sentCRC4 computes the J2716 CRC-4 over the DATA nibbles (seed 5, augmented with
// a final table step). Covers the data nibbles only — not status, not the CRC
// nibble. A frame whose trailing CRC nibble differs is flagged, so a corrupted
// CRC (and noise, whose CRC is essentially never self-consistent) is not accepted.
// TRLC-LINKS: REQ-DSO-018
function sentCRC4(data) {
  let crc = 5;
  for (const d of data) crc = sentCRC4Table[crc] ^ (d & 0xf);
  crc = sentCRC4Table[crc]; // augmented final nibble
  return crc & 0xf;
}

// A SYNC and a nibble in ticks, the tolerance on them, and the nibbles of the
// longest and the shortest frame (Go sentMaxNibbles, sentMinNibbles).
const SENT_SYNC = 56, SENT_NMIN = 12, SENT_NMAX = 27, SENT_TOL = 0.20, SENT_MAX_NIBBLES = 8, SENT_MIN_NIBBLES = 3;

// sentPauseFirst reports that pulse k, taken for a SYNC, is the pause pulse
// before one (Go sentPauseFirst).
// TRLC-LINKS: REQ-DSO-018
function sentPauseFirst(period, k, nib, valid) {
  if (k + 1 >= period.length || period[k + 1] > 2 * period[k]) return false;
  let after = 0;
  const tick = period[k + 1] / SENT_SYNC;
  if (period[k + 1] / period[k] * SENT_SYNC <= SENT_NMAX * (1 + SENT_TOL)) { // a nibble at a long pause's scale: the CRC tells
    if (k + 1 + nib >= period.length) return false;
    const data = period.slice(k + 3, k + 2 + nib).map((p) => Math.max(0, Math.min(15, Math.round(p / tick) - SENT_NMIN)));
    const crc = data.pop();
    if (sentCRC4(data) !== crc) return false;
  }
  for (let j = k + 2; j <= k + 1 + nib && j < period.length; j++) {
    const r = period[j] / tick;
    if (r >= SENT_NMIN * (1 - SENT_TOL) && r <= SENT_NMAX * (1 + SENT_TOL)) after++;
  }
  return after >= valid;
}

// sentNibbles is how many nibbles a frame of the line has, by its CRCs
// (Go sentNibbles).
// TRLC-LINKS: REQ-DSO-018
function sentNibbles(period, first, tick, haveTick, isSync) {
  const good = new Array(SENT_MAX_NIBBLES + 1).fill(0), whole = good.slice();
  for (let k = first; k < period.length;) {
    if (!isSync(k, tick)) { k++; continue; }
    if (!haveTick) tick = period[k] / SENT_SYNC;
    k++;
    let crc = 5; // over the data nibbles so far: the status nibble is none
    for (let n = 1; n <= SENT_MAX_NIBBLES && k < period.length; n++) {
      const v = Math.round(period[k] / tick) - 12;
      if (v < 0 || v > 15) break;
      if (n >= SENT_MIN_NIBBLES) {
        whole[n]++;
        if ((sentCRC4Table[crc] & 0xf) === v) good[n]++;
      }
      if (n > 1) crc = sentCRC4Table[crc] ^ v;
      k++;
    }
  }
  let best = SENT_MAX_NIBBLES;
  for (let n = SENT_MAX_NIBBLES - 1; n >= SENT_MIN_NIBBLES; n--) if (good[n] > good[best] && 2 * good[n] >= whole[n]) best = n;
  return best;
}

// TRLC-LINKS: REQ-DSO-018
function decodeSENT(codes, colTimeS, cfg) {
  cfg = cfg || {};
  const slice = (typeof sliceChannel === "function")
    ? sliceChannel
    : (typeof require === "function" ? require("./decode.js").sliceChannel : null);
  const SYNC = SENT_SYNC, NMIN = SENT_NMIN, NMAX = SENT_NMAX, TOL = SENT_TOL;
  // TRLC-LINKS: REQ-DSO-018
  const fail = (error) => ({ ok: false, error, proto: "sent", spans: [], text: "", bytes: [], meta: {} });

  let nib = cfg.nibbles | 0;
  if (nib <= 0) nib = SENT_MAX_NIBBLES; // status + 6 data + CRC, until measured
  if (nib > 64) nib = 64;       // bound the per-frame loop

  const S = slice(codes, cfg);
  if (!S.ok) return fail(S.reason);
  const n = S.n;

  // Falling edges (high->low) delimit pulse periods; x is the interpolated
  // crossing (sub-sample precision), i anchors the span.
  const fallX = [], fallI = [];
  for (const e of S.edges) if ((cfg.inverted ? e.dir > 0 : e.dir < 0) && e.i < n) { fallX.push(e.x); fallI.push(e.i); }
  if (fallX.length < 2) return fail("no SENT pulses (need >= 2 falling edges)");

  const np = fallX.length - 1;
  const period = new Array(np);
  for (let k = 0; k < np; k++) period[k] = fallX[k + 1] - fallX[k];

  const haveTick = cfg.tickNs > 0 && colTimeS > 0;
  let seedTick = haveTick ? (cfg.tickNs * 1e-9) / colTimeS : 0;

  // Locate the first SYNC (~56 ticks) and, when not overridden, derive the tick
  // from it. A real SYNC is followed by valid nibbles; a nibble mistaken for the
  // SYNC yields a tiny tick that blows every follower out of the 12..27 range.
  let firstSync = -1;
  if (haveTick) {
    // TRLC-LINKS: REQ-DSO-018
    const sync = (k) => Math.abs(period[k] / seedTick - SYNC) <= TOL * SYNC;
    for (let k = 0; k < np; k++) if (sync(k) && (k + 1 >= np || !sync(k + 1))) { firstSync = k; break; }
  } else {
    for (let k = 0; k < np; k++) {
      if (period[k] <= 0) continue;
      const tickHyp = period[k] / SYNC;
      if (tickHyp <= 0) continue;
      let valid = 0, checked = 0;
      for (let j = 1; j <= nib && k + j < np; j++) {
        checked++;
        const r = period[k + j] / tickHyp;
        if (r >= NMIN * (1 - TOL) && r <= NMAX * (1 + TOL)) valid++;
      }
      if (sentPauseFirst(period, k, nib, valid)) continue; // the pause pulse before the SYNC
      if (checked > 0 && valid >= Math.ceil(0.6 * checked)) { firstSync = k; seedTick = tickHyp; break; }
    }
    // Fallback for a short capture: take the longest pulse as the SYNC.
    if (firstSync < 0) {
      let maxK = -1, maxV = 0;
      for (let k = 0; k < np; k++) if (period[k] > maxV) { maxV = period[k]; maxK = k; }
      if (maxK >= 0 && maxV > 0) { firstSync = maxK; seedTick = maxV / SYNC; }
    }
  }
  if (firstSync < 0 || seedTick <= 0) return fail("no SENT SYNC (~56-tick) pulse found");

  // TRLC-LINKS: REQ-DSO-018
  const looksSync = (P, tick) => tick > 0 && Math.abs(P / tick - SYNC) <= TOL * SYNC;
  // a pause pulse may last as long as a SYNC: of two in a row the second is the SYNC
  // TRLC-LINKS: REQ-DSO-018
  const isSync = (k, tick) => looksSync(period[k], tick) && (k + 1 >= np || !looksSync(period[k + 1], tick));
  if ((cfg.nibbles | 0) <= 0) nib = sentNibbles(period, firstSync, seedTick, haveTick, isSync);

  const spans = [], bytes = [], toks = [];
  let goodCRC = false; // at least one frame whose CRC-4 checks out
  let curTick = seedTick, k = firstSync, guard = 0;
  const maxIter = np + 4; // paranoia: k strictly advances, so this never trips
  while (k < np) {
    if (++guard > maxIter) break;
    if (!isSync(k, curTick)) { k++; continue; }
    spans.push({ i0: fallI[k], i1: fallI[k + 1], text: "SYNC", kind: "sync", val: 0 });
    toks.push("SYNC");
    if (!haveTick) curTick = period[k] / SYNC; // recalibrate the tick every frame
    k++;

    // Collect the frame's nibbles so the trailing CRC nibble can be VERIFIED
    // (J2716 CRC-4 over the data nibbles) — a bad CRC is flagged, not accepted.
    const frameNibs = [];
    for (let nbIdx = 0; nbIdx < nib && k < np; nbIdx++) {
      const P = period[k];
      if (looksSync(P, curTick)) break; // SYNC mid-frame => truncated; re-handle it
      const val = Math.round(P / curTick) - 12;
      if (val < 0 || val > 15) {        // out-of-range pulse: a coding error
        const cv = val < 0 ? 0 : 15;
        const t = "!" + sentHex1(cv);
        spans.push({ i0: fallI[k], i1: fallI[k + 1], text: t, kind: "frame-error", val: cv });
        toks.push(t);
        frameNibs.push(cv);
        k++;
        continue;
      }
      frameNibs.push(val);
      if (nbIdx === nib - 1) {          // CRC nibble: verify over the data nibbles [1 .. len-2]
        const nn = frameNibs.length;
        const data = nn >= 2 ? frameNibs.slice(1, nn - 1) : [];
        const valid = sentCRC4(data) === val;
        let kind = "crc", txt = sentHex1(val);
        if (!valid) { kind = "frame-error"; txt = "!" + sentHex1(val); } else { goodCRC = true; }
        spans.push({ i0: fallI[k], i1: fallI[k + 1], text: txt, kind, val });
        toks.push(txt);
        bytes.push(val);
      } else {
        const t = sentHex1(val);
        spans.push({ i0: fallI[k], i1: fallI[k + 1], text: t, kind: "data", val });
        toks.push(t);
        bytes.push(val);
      }
      k++;
    }

    if (cfg.pausePulse && k < np && !looksSync(period[k], curTick)) {
      spans.push({ i0: fallI[k], i1: fallI[k + 1], text: "PAUSE", kind: "pause", val: 0 });
      toks.push("PAUSE");
      k++;
    }
  }
  if (spans.length === 0) return fail("no SENT SYNC (~56-tick) pulse found");
  // OK means a genuinely valid frame was decoded — at least one with a good CRC-4.
  // Corrupted frames still return their spans (flagged) but OK=false so nothing
  // downstream treats garbage as a confirmed SENT frame.
  return { ok: goodCRC, error: goodCRC ? null : "no CRC-valid SENT frame", proto: "sent",
    spans, text: toks.join(" "), bytes, meta: { tickSamples: curTick, threshold: S.threshold, nibbles: nib } };
}

if (typeof module !== "undefined" && module.exports) module.exports = { decodeSENT, sentHex1 };
