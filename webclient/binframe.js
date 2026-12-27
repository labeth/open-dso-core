// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
"use strict";
// binframe.js — decoder for the frame wire (/api/frame.bin; layout doc
// beside wire.FrameHeader): a "DSF2" magic, a u32 header length, the JSON
// header, padding to 8 bytes, then the segments the header lists, each a
// typed array viewed in place.
//
// decodeFrame gives {...header, traces: [{ch, fmt, scale, coupling, clip,
// head, tail, meas, codes|min|max|view: TypedArray}]}: the words exactly as
// the scope stored them (Uint8Array or Uint16Array), any channel count.
//
// frameDisplay turns that into the frame object every consumer of the page
// reads: per channel n (1-based) c<n> (or e<n>min/e<n>max for an envelope,
// vc<n> for a view window), vpc<n>, off<n>_v, m<n>, clip<n>, in the display
// domain the drawing works in — 25 units a division about 128, the centre
// line, at the probe tip's volts = (unit − 128)·vpc − off. A two-channel
// 8-bit frame of that scale maps word for word (Int16Array); any other
// format maps to Float32Array with nothing rounded away, precision words
// among them. traces[] stays on the object for consumers that read stored
// words and their scale.
//
// Every call allocates fresh arrays (captures and references hold frames by
// reference). A protocol mismatch returns null.

const FRAME_MAGIC = [0x44, 0x53, 0x46, 0x32]; // "DSF2"

// DISPLAY_CPD and DISPLAY_MID are the display domain the drawing code works in.
const DISPLAY_CPD = 25, DISPLAY_MID = 128;

// TRLC-LINKS: REQ-DSO-023
function decodeFrame(buf) {
  if (!buf || buf.byteLength < 8) return null;
  const u8 = new Uint8Array(buf);
  if (FRAME_MAGIC.some((b, i) => u8[i] !== b)) return null;
  const hlen = new DataView(buf).getUint32(4, true);
  if (hlen < 2 || 8 + hlen > u8.length) return null;
  let h;
  try {
    h = JSON.parse(new TextDecoder().decode(u8.subarray(8, 8 + hlen)));
  } catch (e) {
    return null;
  }
  if (typeof h !== "object" || h === null || typeof h.seq !== "number") return null;
  const start = (8 + hlen + 7) & ~7;
  if (h.unchanged) return u8.length <= start && !(h.segs && h.segs.length) ? h : null;
  const traces = Array.isArray(h.traces) ? h.traces : [];
  const byCh = new Map();
  for (const t of traces) {
    if (typeof t !== "object" || t === null || !(t.ch >= 0) || byCh.has(t.ch)) return null;
    if (!t.fmt || !t.scale || !(t.scale.codes_per_div > 0)) return null;
    byCh.set(t.ch, t);
  }
  for (const s of Array.isArray(h.segs) ? h.segs : []) {
    const t = byCh.get(s.ch);
    if (!t || (s.storage !== "u8" && s.storage !== "u16") || s.storage !== t.fmt.storage) return null;
    const size = s.storage === "u16" ? 2 : 1, n = s.n | 0, at = s.at | 0;
    if (n < 0 || at < 0 || at % size || start + at + n * size > u8.length) return null;
    if (!["codes", "min", "max", "view", "raw"].includes(s.role) || t[s.role]) return null;
    // a view in place: the payload starts on 8 bytes and each segment on its word size
    t[s.role] = size === 2 ? new Uint16Array(buf, start + at, n) : new Uint8Array(buf, start + at, n);
  }
  h.traces = traces;
  return h;
}

// identityScale reports a trace whose words are the display domain itself.
// TRLC-LINKS: REQ-DSO-023
function identityScale(t) {
  return t.fmt.storage === "u8" && !t.fmt.frac && t.scale.zero === DISPLAY_MID && t.scale.codes_per_div === DISPLAY_CPD;
}

// toDisplay maps a trace's words into the display domain over len columns,
// head of them before the words (-1: the margins, no sample).
// TRLC-LINKS: REQ-DSO-023
function toDisplay(t, words, len, head) {
  const exact = identityScale(t);
  const out = exact ? new Int16Array(len) : new Float32Array(len);
  if (len > words.length) out.fill(-1);
  if (exact) { out.set(words, head); return out; }
  const k = DISPLAY_CPD / t.scale.codes_per_div, z = t.scale.zero;
  // a stopped record drawn on finer divisions than it was taken on runs off
  // the screen: it clips there, and is no gap (below 0)
  let clipped = false;
  for (let i = 0; i < words.length; i++) {
    const v = DISPLAY_MID + (words[i] - z) * k, on = Math.min(Math.max(v, 0), 2 * DISPLAY_MID);
    if (v !== on) clipped = true;
    out[head + i] = on;
  }
  if (clipped) CLIPPED.set(out, { words, head, k, z });
  return out;
}

// CLIPPED: the columns toDisplay stopped at the screen's edge, each with the
// trace's words it was made of.
const CLIPPED = new WeakMap();
// WHOLE: the arrays of wholeUnits, whose values under 0 are samples.
const WHOLE = new WeakSet();
// wholeUnits is columns src in display units past the screen's edge too, NaN
// where there is no sample: what a file, a spectrum or math is made of.
// TRLC-LINKS: REQ-DSO-023, REQ-DSO-069
function wholeUnits(src) {
  if (!src || WHOLE.has(src)) return src;
  const out = new Float64Array(src.length), c = CLIPPED.get(src);
  for (let i = 0; i < src.length; i++) out[i] = !(src[i] >= 0) ? NaN : c && c.words[i - c.head] !== undefined ? DISPLAY_MID + (c.words[i - c.head] - c.z) * c.k : src[i];
  WHOLE.add(out);
  return out;
}

// gapHeld makes the ranges [a, b) no capture covered (a roll view's, between
// its captures) no samples (-1): nothing is drawn, measured or decoded there.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-023
function gapHeld(cols, held) {
  if (cols) for (const [a, b] of held) cols.fill(-1, a, b);
}

// frameDisplay is the page's frame object of a decoded frame (see the
// file comment); null when its margins disagree with its columns.
// TRLC-LINKS: REQ-DSO-023
function frameDisplay(h) {
  if (!h || h.unchanged) return h;
  const f = Object.assign({}, h);
  delete f.segs;
  const flags = Array.isArray(h.flags) ? h.flags : [];
  if (flags.includes("envelope")) f.is_env = true;
  if (h.content === "peak-pairs") f.peak_detect = true;
  if (h.content === "raw-full-rate") f.full_rate = true;
  if (flags.includes("ordered")) f.ordered = true;
  // the interval the record was stored at: the converters' over the decimation,
  // whatever the readout reduced it to (the scope's header gives the same rate)
  const stored = h.capture_s * Math.max(h.acq_decim || 1, 1);
  if (stored > 0 && Math.abs(stored / h.sample_s - 1) > 1e-6) f.capture_sample_s = stored;
  if (h.capture_depth > 0) f.capture_depth = h.capture_depth;
  if (h.trig_kind) f.trigger_kind = h.trig_kind;
  if (h.acq_decim > 1) f.decimation = h.acq_decim;
  let cols = h.cols | 0;
  for (const t of h.traces) {
    const n = t.ch + 1, head = t.head | 0, tail = t.tail | 0;
    const words = t.codes || t.raw;
    if (head > 0) f.head = head; // the screen's columns before and after the record
    if (tail > 0) f.tail = tail;
    if (words || head + tail > 0) {
      const w = words || new Uint8Array(0), len = head + w.length + tail;
      if (cols > 0 && len !== cols && !h.raw) return null;
      f["c" + n] = toDisplay(t, w, len, head);
      if (!(cols > 0)) cols = len;
    }
    if (t.min && t.max) {
      if (t.min.length !== t.max.length) return null;
      f.is_env = true;
      f["e" + n + "min"] = toDisplay(t, t.min, t.min.length, 0);
      f["e" + n + "max"] = toDisplay(t, t.max, t.max.length, 0);
    }
    if (!f.rail && !identityScale(t) && t.fmt.max > t.fmt.min) { // the converter's ends, where they are not an 8-bit one's
      const k = DISPLAY_CPD / t.scale.codes_per_div;
      f.rail = [DISPLAY_MID + (t.fmt.min - t.scale.zero) * k, DISPLAY_MID + (t.fmt.max - t.scale.zero) * k];
    }
    if (t.view) f["vc" + n] = toDisplay(t, t.view, t.view.length, 0);
    if (t.fmt.frac > 0) f.fraction_bits = t.fmt.frac;
    // volts per display unit, so (unit − 128)·vpc − off reads the tip's volts
    f["vpc" + n] = t.scale.per_code_v * t.scale.codes_per_div / DISPLAY_CPD;
    f["off" + n + "_v"] = t.scale.off_v || 0;
    if (t.meas) f["m" + n] = t.meas;
    if (t.clip) f["clip" + n] = true;
  }
  f.cols = cols;
  if (h.held && h.held.length) {
    for (const t of h.traces) gapHeld(f["c" + (t.ch + 1)], h.held);
  }
  return f;
}

// decodeFrameReply decodes a frame reply into the page's frame object.
// TRLC-LINKS: REQ-DSO-023
function decodeFrameReply(buf) { return frameDisplay(decodeFrame(buf)); }

if (typeof module !== "undefined") module.exports = { decodeFrame, frameDisplay, decodeFrameReply, wholeUnits };
