// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// CAN / CAN-FD decoder — the JS twin of Go internal/decode/decode_canfd.go.
// Kept algorithm-faithful (same slicing/destuffing/CRC) so the web overlay and
// the on-device LCD agree byte-for-byte. Classic CAN and CAN FD frames, 11- and
// 29-bit identifiers, FD ones to their CRC-17/21 (ISO 11898-1: stuff count and
// fixed stuff bits), flagged FD. A frame whose BRS bit switches the bit rate is
// read at cfg.dataBaud, or at the usual rate its CRC checks at (meta.dataBaud and
// "BRS 2M" tell which); where none does it ends in a "DATA RATE?" mark. A single sliced logic line: dominant = logic 0,
// recessive = logic 1; the line rests recessive, high; cfg.inverted: it rests low.
//
// Depends on sliceChannel / logicAt / fmtByte from decode.js (loaded first in
// the browser; pulled from the module under node).
if (typeof sliceChannel === "undefined" && typeof require !== "undefined") {
  const _d = require("./decode.js");
  globalThis.sliceChannel = _d.sliceChannel;
  globalThis.logicAt = _d.logicAt;
  globalThis.fmtByte = _d.fmtByte;
}

// The recessive run (bits) a SOF must follow: longer than bit stuffing lets a
// frame hold one (Go canSOFIdleBits).
const CAN_SOF_IDLE_BITS = 5.5;

// The common CAN bit rates an inferred rate snaps to (Go canStandardBauds).
const CAN_STANDARD_BAUDS = [10000, 20000, 50000, 83333, 100000, 125000, 250000, 500000, 800000, 1000000];

// The data-phase rates a CAN FD bus may switch to, the usual ones first (Go
// canDataBauds), what stands for the data phase at an unknown one, and how many
// frames may find none before the usual ones are tried no more.
const CAN_DATA_BAUDS = [2e6, 5e6, 4e6, 8e6, 1e6, 500e3, 2.5e6, 3e6, 1.5e6, 800e3, 6666667, 10e6];
const CAN_NO_RATE_TEXT = "DATA RATE?";
const CAN_NO_RATE_FRAMES = 8;
// the most frames one record's decode reads (Go canMostFrames)
const CAN_MOST_FRAMES = 4096;

// canRateText is a bit rate as the decode writes it: 2M, 500k, 6.67M.
// TRLC-LINKS: REQ-DSO-018
function canRateText(baud) {
  let unit = "", v = baud;
  if (baud >= 999.5e3) { unit = "M"; v = baud / 1e6; } else if (baud >= 1e3) { unit = "k"; v = baud / 1e3; }
  return String(Math.round(v * 100) / 100) + unit;
}

// canSnapBaud moves an inferred samples-per-bit onto the nearest standard CAN
// rate within 1.5%; otherwise the estimate stands (Go snapCANBaud).
// TRLC-LINKS: REQ-DSO-018
function canSnapBaud(spb, colTimeS) {
  if (!(spb > 0) || !(colTimeS > 0)) return spb;
  const baud = 1 / (spb * colTimeS);
  for (const std of CAN_STANDARD_BAUDS) if (Math.abs(baud - std) <= 0.015 * std) return 1 / (std * colTimeS);
  return spb;
}

// TRLC-LINKS: REQ-DSO-018
function canFail(reason) {
  return { ok: false, error: reason, proto: "canfd", spans: [], text: "", bytes: [] };
}

// canCRC15: classic-CAN CRC-15 (poly 0x4599) over the destuffed SOF..data bits.
// TRLC-LINKS: REQ-DSO-018
function canCRC15(bits) {
  let crc = 0;
  for (let k = 0; k < bits.length; k++) {
    const next = ((crc >> 14) & 1) ^ (bits[k] & 1);
    crc = (crc << 1) & 0x7fff;
    if (next) crc ^= 0x4599;
  }
  return crc & 0x7fff;
}

// fdDataLen maps a CAN-FD DLC (0..15) to its byte count.
// TRLC-LINKS: REQ-DSO-018
function fdDataLen(dlc) {
  if (dlc <= 8) return dlc;
  return { 9: 12, 10: 16, 11: 20, 12: 24, 13: 32, 14: 48, 15: 64 }[dlc] || 64;
}

// canReadRaw samples one wire bit at pos+0.5*spb (0=dominant,1=recessive) and
// advances pos by spb. Returns -1 out of range.
// TRLC-LINKS: REQ-DSO-018
function canResync(r) {
  // Re-synchronize as a CAN controller does: an edge within 0.4 bit of the
  // expected boundary becomes the boundary (free-running from SOF, a 2 %
  // bit-time error slips bits at 8 samples a bit).
  const E = r.S.edges, w = 0.4 * r.spb;
  while (r.ei < E.length && E[r.ei].x < r.pos - w) r.ei++;
  if (r.ei < E.length && Math.abs(E[r.ei].x - r.pos) <= w) r.pos = E[r.ei].x;
}

// TRLC-LINKS: REQ-DSO-018
function canReadRaw(r) {
  canResync(r);
  const center = r.pos + 0.5 * r.spb;
  r.li0 = Math.round(r.pos);
  let end = Math.round(r.pos + r.spb) - 1;
  if (end >= r.S.n) end = r.S.n - 1;
  if (end < r.li0) end = r.li0;
  r.li1 = end;
  r.pos += r.spb;
  const lvl = logicAt(r.S, center);
  if (lvl < 0) return -1;
  return r.inverted ? 1 - lvl : lvl;
}

// canNext returns the next destuffed bit, dropping a stuff bit after 5 identical.
// TRLC-LINKS: REQ-DSO-018
function canNext(r) {
  if (r.stuffOn && r.runLen >= 5) {
    const sv = canReadRaw(r);
    if (sv < 0) return -1;
    if (sv === r.runVal) r.stuffErr = true; // 6th identical bit = a stuff violation
    r.stuffed++;
    if (r.record) r.wire.push(sv);
    r.runVal = sv; r.runLen = 1;
  }
  const v = canReadRaw(r);
  if (v < 0) return -1;
  if (v === r.runVal) r.runLen++;
  else { r.runVal = v; r.runLen = 1; }
  if (r.record) { r.bits.push(v); r.wire.push(v); }
  return v;
}

// canReadField reads nbits destuffed bits MSB-first. Returns {val,i0,i1,ok}.
// TRLC-LINKS: REQ-DSO-018
function canReadField(r, nbits) {
  let val = 0, i0 = -1, i1 = -1;
  for (let k = 0; k < nbits; k++) {
    const b = canNext(r);
    if (b < 0) return { val: 0, i0, i1, ok: false };
    if (k === 0) i0 = r.li0;
    i1 = r.li1;
    val = (val << 1) | b;
  }
  return { val, i0, i1, ok: true };
}

// canInferSPB — deterministic cluster walk (mirrors decode_canfd.go's
// inferCANspb, which mirrors inferUARTspb): a low-transition payload (0x33/
// 0xCC patterns) can leave ONE single-bit gap in a sea of 2-bit ones, and
// a blind low percentile seeds on the 2-bit cluster and halves the rate
// (the sigrok oracle has such captures). Each ascending gap cluster is tried as
// the 1-bit hypothesis, refined by re-centered mean, validated by the
// fraction of gaps explained as integer bit multiples; ties go to the larger
// period. Gaps beyond ~16 candidate bits are idle spacing, not evidence.
// TRLC-LINKS: REQ-DSO-018
function canInferSPB(S) {
  const gaps = [];
  for (let k = 1; k < S.edges.length; k++) {
    const g = S.edges[k].i - S.edges[k - 1].i;
    if (g >= 2) gaps.push(g);
  }
  if (gaps.length < 3) return { spb: 0, reason: "too few edges / cannot infer baud" };
  gaps.sort((a, b) => a - b);
  const pre = new Float64Array(gaps.length + 1); // prefix sums of the sorted gaps
  for (let i = 0; i < gaps.length; i++) pre[i + 1] = pre[i] + gaps[i];
  const cands = [];
  for (let i = 0; i < gaps.length; ) {
    const seed = gaps[i];
    let sum = 0, j = i;
    for (; j < gaps.length && gaps[j] <= 1.5 * seed; j++) sum += gaps[j];
    cands.push(sum / (j - i));
    i = j;
  }
  let best = 0, bestFrac = -1;
  for (const cand of cands) {
    if (cand < 2.5) continue; // below the samples/bit floor: a spur cluster
    // The gaps kept (<= 16 candidate bits) are a prefix of the sorted list,
    // and those within 35 % of ref a contiguous run of it: both by bisection
    // on the same tests, the run's sum from the prefix sums (whole samples,
    // so exact), not a filtered copy and two passes a candidate.
    let kn = 0;
    for (let lo = 0, hi = gaps.length; lo < hi; ) {
      const m = (lo + hi) >> 1;
      if (gaps[m] <= 16 * cand) lo = kn = m + 1; else hi = m;
    }
    if (kn < 3) continue;
    let ref = cand;
    for (let pass = 0; pass < 2; pass++) {
      const tol = 0.35 * ref;
      let lo = 0, hi = kn;
      for (let a = 0, b = kn; a < b; ) { const m = (a + b) >> 1; const g = gaps[m]; if (g >= ref || Math.abs(g - ref) <= tol) b = m; else a = m + 1; lo = a; }
      for (let a = lo, b = kn; a < b; ) { const m = (a + b) >> 1; const g = gaps[m]; if (g <= ref || Math.abs(g - ref) <= tol) a = m + 1; else b = m; hi = a; }
      if (hi > lo) ref = (pre[hi] - pre[lo]) / (hi - lo);
    }
    let good = 0;
    for (let i = 0; i < kn; i++) {
      const g = gaps[i];
      const m = Math.round(g / ref);
      if (m >= 1 && Math.abs(g - m * ref) <= 0.35 * ref) good++;
    }
    const frac = good / kn;
    // >= keeps the LARGER candidate on an exact tie (candidates ascend).
    if (frac >= 0.7 && frac >= bestFrac) { best = ref; bestFrac = frac; }
  }
  if (best > 0) return { spb: best, reason: "" };
  return { spb: 0, reason: "baud ambiguous — set it explicitly" };
}

// canReadHeader reads a frame's start from sofStart, its SOF through the bits
// that tell its kind: the reader r then stands at the DLC, or, in a CAN FD
// frame, at its ESI bit. null when it holds none (Go readCANHeader).
// TRLC-LINKS: REQ-DSO-018
function canReadHeader(S, inverted, sofStart, spb) {
  const r = { S, inverted, pos: sofStart, spb, runVal: -1, runLen: 0,
    stuffOn: true, record: true, stuffed: 0, stuffErr: false, bits: [], wire: [], li0: -1, li1: -1, ei: 0 };
  // the resync walks the edges from the first at a sample a bit before the SOF
  const E = S.edges;
  let lo = 0, hi = E.length;
  while (lo < hi) { const m = (lo + hi) >> 1; if (E[m].i >= sofStart - spb) hi = m; else lo = m + 1; }
  r.ei = lo;

  const sof = canReadField(r, 1); // SOF: one dominant bit
  if (!sof.ok || sof.val !== 0) return null;
  const base = canReadField(r, 11); // 11-bit base identifier
  if (!base.ok) return null;
  let rtr = canReadField(r, 1); // RTR (standard) or SRR (extended)
  if (!rtr.ok) return null;
  const ide = canReadField(r, 1);
  if (!ide.ok) return null;
  const h = { r, sofI0: sof.i0, sofI1: sof.i1, idI0: base.i0, idEnd: base.i1, id: base.val,
    extended: ide.val === 1, remote: false, fd: false, brs: false, brsX: 0 };
  if (h.extended) {
    const ext = canReadField(r, 18);
    if (!ext.ok) return null;
    h.id = (base.val << 18) | ext.val; h.idEnd = ext.i1;
    rtr = canReadField(r, 1);
    if (!rtr.ok) return null;
  }
  // FDF: dominant (r0 of a base frame, r1 of an extended one) in classic CAN,
  // recessive in CAN FD, whatever the identifier's length.
  const fdf = canReadField(r, 1);
  if (!fdf.ok) return null;
  h.fd = fdf.val === 1;
  if (!h.fd) {
    h.remote = rtr.val === 1;
    if (h.extended && !canReadField(r, 1).ok) return null; // r0
    return h;
  }
  if (!canReadField(r, 1).ok) return null; // res
  const brs = canReadField(r, 1);
  if (!brs.ok) return null;
  h.brs = brs.val === 1; h.brsX = r.pos - r.spb;
  return h;
}

// canOneFrame decodes a single frame starting at sofStart (fractional samples);
// rates are the data phase's samples a bit to try on a frame whose BRS bit is
// set; with known, the frame is read at the first though its CRC fails.
// Returns { ok, spans, toks, bytes, endI, crcOK, dataSpb, noRate }.
// TRLC-LINKS: REQ-DSO-018
function canOneFrame(S, inverted, sofStart, spb, rates, known) {
  const h = canReadHeader(S, inverted, sofStart, spb);
  if (!h) return { ok: false };
  if (!h.brs) return canReadRest(h, h.r, spb, 0);
  // The rate switches at the BRS bit's sample point, which no bit of the frame
  // tells, but an edge does: the recessive run BRS opens ends at the latest with
  // the stuff bit after five, so the first dominant edge lies none to four data
  // bits after BRS's end (none: an error-active node's ESI). Each count that
  // leaves BRS half a bit to one is read.
  const E = S.edges, dom = inverted ? 1 : -1;
  let run = Infinity;
  for (let j = h.r.ei; j < E.length; j++) {
    const x = E[j].x - h.brsX;
    if (x > 0.4 * spb && E[j].dir === dom) { run = x; break; }
  }
  let first = { ok: false };
  for (const ds of rates) {
    for (let esi = 0; esi < 5; esi++) {
      const brs = run - esi * ds;
      if (brs > 1.02 * spb + 1) continue;
      if (brs < 0.5 * spb) break;
      const r = Object.assign({}, h.r, { bits: h.r.bits.slice(), wire: h.r.wire.slice(), pos: h.brsX + brs, spb: ds });
      const fr = canReadRest(h, r, spb, ds);
      if (fr.crcOK) return fr;
      if (known && fr.ok && !first.ok) first = fr;
    }
  }
  if (known && rates.length > 0) return first;
  // No rate is known for it: what was read at the nominal one stands, and a mark
  // in place of the rest, to where the bus rests again.
  const { spans, toks } = canIdSpans(h);
  let end = S.n - 1;
  for (let j = h.r.ei; j < E.length; j++) {
    if (E[j].x <= h.brsX || E[j].dir === dom) continue;
    const next = j + 1 < E.length ? E[j + 1].x : S.n;
    if (next - E[j].x >= CAN_SOF_IDLE_BITS * spb) { end = E[j].i; break; }
  }
  spans.push({ i0: h.r.li0, i1: Math.max(end, h.r.li1), text: CAN_NO_RATE_TEXT, kind: "frame-error", val: 0 });
  toks.push("BRS", CAN_NO_RATE_TEXT);
  return { ok: true, spans, toks, bytes: [], endI: h.r.li1, crcOK: false, dataSpb: 0, noRate: true };
}

// canIdSpans are the spans and tokens of a frame's start.
// TRLC-LINKS: REQ-DSO-018
function canIdSpans(h) {
  const i0 = h.idI0, i1 = h.idEnd, idText = (h.id >>> 0).toString(16).toUpperCase();
  const spans = [
    { i0: h.sofI0, i1: h.sofI1, text: "SOF", kind: "sof", val: 0 },
    { i0, i1, text: idText, kind: "id", val: h.id },
    { i0, i1, text: h.extended ? "EXT" : "STD", kind: "ide", val: h.extended ? 1 : 0 },
    { i0, i1, text: h.remote ? "RTR" : "DATA", kind: "rtr", val: h.remote ? 1 : 0 },
  ];
  const toks = [(h.extended ? "XID:" : "ID:") + idText];
  if (h.remote) toks.push("RTR");
  if (h.fd) { spans.push({ i0, i1, text: "FD", kind: "fd", val: 1 }); toks.push("FD"); }
  return { spans, toks };
}

// canReadRest reads a frame's rest from r: an FD frame's ESI, the DLC, the data
// and the CRC and ACK. dataSpb is the samples a bit r reads at where the rate
// switched at BRS, 0 where it did not; spb the nominal bit's.
// TRLC-LINKS: REQ-DSO-018
function canReadRest(h, r, spb, dataSpb) {
  const fail = { ok: false };
  const { spans, toks } = canIdSpans(h);
  const fd = h.fd, remote = h.remote;
  if (fd && !canReadField(r, 1).ok) return fail; // ESI

  // DLC.
  const dlcF = canReadField(r, 4);
  if (!dlcF.ok) return fail;
  const dlc = dlcF.val;
  let nBytes = fd ? fdDataLen(dlc) : Math.min(dlc, 8);
  if (remote) nBytes = 0;
  spans.push({ i0: dlcF.i0, i1: dlcF.i1, text: "DLC:" + dlc, kind: "dlc", val: dlc });
  toks.push("DLC:" + dlc);

  // Data.
  const bytes = [];
  for (let k = 0; k < nBytes; k++) {
    const d = canReadField(r, 8);
    if (!d.ok) return fail;
    spans.push({ i0: d.i0, i1: d.i1, text: fmtByte(d.val, "hex"), kind: "data", val: d.val });
    toks.push(fmtByte(d.val, "hex"));
    bytes.push(d.val);
  }

  if (fd) {
    const crcOK = canFDTrailer(r, spb, dataSpb > 0, nBytes, spans, toks);
    return { ok: true, spans, toks, bytes, endI: Math.round(r.pos), crcOK, dataSpb };
  }

  // Classic CRC-15 over the recorded SOF..data bits.
  const want = canCRC15(r.bits);
  r.record = false;
  const crcF = canReadField(r, 15);
  if (!crcF.ok) return fail;
  let crcTxt = crcF.val.toString(16).toUpperCase().padStart(4, "0");
  let crcKind = "crc";
  if (crcF.val !== want || r.stuffErr) { crcTxt = "!" + crcTxt; crcKind = "frame-error"; } // CRC mismatch OR stuff violation
  spans.push({ i0: crcF.i0, i1: crcF.i1, text: "CRC:" + crcTxt, kind: crcKind, val: crcF.val });
  toks.push("CRC:" + crcTxt);

  // CRC delimiter (stuffing still on to swallow a trailing stuff bit), then ACK.
  const crcOK = crcKind === "crc";
  if (!canReadField(r, 1).ok) return { ok: true, spans, toks, bytes, endI: Math.round(r.pos), crcOK };
  r.stuffOn = false;
  const ackF = canReadField(r, 1);
  if (ackF.ok) {
    if (ackF.val === 0) { spans.push({ i0: ackF.i0, i1: ackF.i1, text: "ACK", kind: "ack", val: 0 }); toks.push("ACK"); }
    else { spans.push({ i0: ackF.i0, i1: ackF.i1, text: "NAK", kind: "nak", val: 1 }); toks.push("NAK"); }
  }

  return { ok: true, spans, toks, bytes, endI: Math.round(r.pos), crcOK };
}

// canFDCRC: CAN FD's CRC-17 or CRC-21 (by width) from a register of a one and
// zeros over the bits as sent (Go canFDCRC).
// TRLC-LINKS: REQ-DSO-018
function canFDCRC(bits, width) {
  const poly = width === 21 ? 0x102899 : 0x1685B;
  const mask = (1 << width) - 1;
  let crc = 1 << (width - 1);
  for (let k = 0; k < bits.length; k++) {
    const next = ((crc >> (width - 1)) & 1) ^ (bits[k] & 1);
    crc = (crc << 1) & mask;
    if (next) crc ^= poly;
  }
  return crc;
}

// canFDTrailer reads a CAN FD frame's stuff count and CRC after its data, the
// fixed stuff bits checked, then the delimiter and ACK at the nominal rate, and
// returns whether the CRC checked (Go canFDTrailer).
// TRLC-LINKS: REQ-DSO-018
function canFDTrailer(r, spb, switched, nBytes, spans, toks) {
  const width = nBytes > 16 ? 21 : 17;
  const stuffs = r.stuffed;
  r.stuffOn = false; r.record = false;
  let prev = r.wire.length > 0 ? r.wire[r.wire.length - 1] : 0;
  let fixedOK = true;
  const field = [];
  let c0 = -1, c1 = -1;
  for (let k = 0; k < 4 + width; k++) {
    if (k % 4 === 0) {
      const fsb = canReadRaw(r);
      if (fsb < 0) return false;
      fixedOK = fixedOK && fsb === 1 - prev;
      prev = fsb;
    }
    const b = canReadRaw(r);
    if (b < 0) return false;
    if (k === 4) c0 = r.li0;
    c1 = r.li1;
    field.push(b);
    prev = b;
  }
  let sc = 0, crc = 0;
  for (let k = 0; k < 4; k++) sc = (sc << 1) | field[k];
  for (let k = 4; k < field.length; k++) crc = (crc << 1) | field[k];
  const n = stuffs % 8, g = n ^ (n >> 1);
  const scOK = (sc >> 1) === g && ((sc ^ (sc >> 1) ^ (sc >> 2) ^ (sc >> 3)) & 1) === 0;
  const want = canFDCRC(r.wire.concat(field.slice(0, 4)), width);
  let text = crc.toString(16).toUpperCase().padStart(5, "0"), kind = "crc";
  if (!scOK || !fixedOK || crc !== want || r.stuffErr) { text = "!" + text; kind = "frame-error"; }
  spans.push({ i0: c0, i1: c1, text: "CRC:" + text, kind, val: crc });
  toks.push("CRC:" + text);
  const crcOK = kind === "crc";
  if (switched) canToACK(r, spb);
  else if (canReadRaw(r) < 0) return crcOK; // CRC delimiter
  const ackF = canReadField(r, 1);
  if (ackF.ok) {
    if (ackF.val === 0) { spans.push({ i0: ackF.i0, i1: ackF.i1, text: "ACK", kind: "ack", val: 0 }); toks.push("ACK"); }
    else { spans.push({ i0: ackF.i0, i1: ackF.i1, text: "NAK", kind: "nak", val: 1 }); toks.push("NAK"); }
  }
  return crcOK;
}

// canToACK moves r from the CRC delimiter of a frame that switched its rate to
// the ACK bit, at the nominal rate from here. The delimiter is sent at the data
// rate up to its sample point and at the nominal one after it, and may last a bit
// longer until the receivers' ACK arrives (ISO 11898-1): the ACK is the dominant
// level within two nominal bits (Go toACK).
// TRLC-LINKS: REQ-DSO-018
function canToACK(r, spb) {
  canResync(r);
  const start = r.pos, dom = r.inverted ? 1 : -1, E = r.S.edges;
  r.pos = start + 0.8 * r.spb + 0.2 * spb; r.spb = spb;
  for (let j = r.ei; j < E.length && E[j].x <= start + 2 * spb; j++)
    if (E[j].dir === dom && E[j].x > start) { r.pos = E[j].x; return; }
}

// canSpbs are the samples a bit of the rates a record can show (three samples a
// bit or more) that are no slower than the nominal one, spb (Go canSpbs).
// TRLC-LINKS: REQ-DSO-018
function canSpbs(spb, colTimeS, bauds) {
  return bauds.map((b) => 1 / (b * colTimeS)).filter((s) => s >= 3 && s <= 1.01 * spb);
}

// canIdleBefore: edge k follows a recessive run a frame cannot hold (Go).
// TRLC-LINKS: REQ-DSO-018
function canIdleBefore(S, k, spb) {
  return S.edges[k].x - (k > 0 ? S.edges[k - 1].x : 0) >= CAN_SOF_IDLE_BITS * spb;
}

// decodeCANFD decodes the record's frames at cfg.nominalBaud, or at the rate the
// edges tell. In a frame whose BRS bit switches the rate most bits are the data
// phase's, and the edges tell that rate instead: when no frame checks at it, the
// standard nominal rates below it are read, and one stands where such a frame's
// CRC checks (Go canAutoRate).
// TRLC-LINKS: REQ-DSO-018
function decodeCANFD(codes, colTimeS, cfg) {
  cfg = cfg || {};
  const S = sliceChannel(codes, { threshold: cfg.haveThr ? cfg.threshold : undefined });
  if (!S.ok) return canFail(S.reason);
  if (cfg.nominalBaud > 0) {
    if (!(colTimeS > 0)) return canFail("invalid colTimeS for explicit baud");
    return canDecodeAt(S, colTimeS, cfg, (1 / cfg.nominalBaud) / colTimeS).res;
  }
  const inf = canInferSPB(S);
  let res = canFail(inf.reason);
  if (!inf.reason) {
    const d = canDecodeAt(S, colTimeS, cfg, canSnapBaud(inf.spb, colTimeS));
    if (d.good) return d.res;
    res = d.res;
  }
  if (!(colTimeS > 0)) return res;
  for (let i = CAN_STANDARD_BAUDS.length - 1; i >= 0; i--) {
    const spb = 1 / (CAN_STANDARD_BAUDS[i] * colTimeS);
    if (!(spb >= 3) || (!inf.reason && spb < 1.02 * inf.spb) || !canSwitchedFrame(S, !!cfg.inverted, spb)) continue;
    const d = canDecodeAt(S, colTimeS, cfg, spb);
    if (d.good && d.res.meta.dataBaud > 0) return d.res;
  }
  return res;
}

// canSwitchedFrame reports whether one of the record's first frames, read at spb
// samples a bit, is a CAN FD one whose BRS bit is set (Go).
// TRLC-LINKS: REQ-DSO-018
function canSwitchedFrame(S, inverted, spb) {
  const sofDir = inverted ? 1 : -1;
  let seen = 0;
  for (let k = 0; k < S.edges.length; k++) {
    if (S.edges[k].dir !== sofDir || !canIdleBefore(S, k, spb)) continue;
    const h = canReadHeader(S, inverted, S.edges[k].x, spb);
    if (h && h.fd && h.brs) return true;
    if (++seen >= 16) break;
  }
  return false;
}

// canDecodeAt decodes the record's frames at spb samples a nominal bit: { res,
// good }, good when one's CRC checked (Go canDecodeAt).
// TRLC-LINKS: REQ-DSO-018
function canDecodeAt(S, colTimeS, cfg, spb) {
  if (!(spb >= 3)) return { res: canFail(spb.toFixed(1) + " samples/bit; need >= 3"), good: false };
  const inverted = !!cfg.inverted; // the line rests low
  // the data-phase rates to read a switched frame at: the one given, or the
  // usual ones, as samples a bit
  const given = cfg.dataBaud > 0;
  let rates = colTimeS > 0 ? canSpbs(spb, colTimeS, given ? [cfg.dataBaud] : CAN_DATA_BAUDS) : [];

  const sofDir = inverted ? 1 : -1;
  let spans = [], toks = [], bytes = [];
  let frames = 0, unread = 0, good = false, found = 0, nextAllowed = 0;
  for (let k = 0; k < S.edges.length; k++) {
    const e = S.edges[k];
    if (e.dir !== sofDir || e.i < nextAllowed) continue;
    // a SOF follows a recessive run longer than stuffing allows (5 bits): a
    // record opening inside a frame reads no SOF there; at the record's start
    // a shorter run keeps only a frame whose CRC checks (Go canIdleBefore)
    const idle = canIdleBefore(S, k, spb);
    if (!idle && k > 0) continue;
    if (frames >= CAN_MOST_FRAMES) { // what follows is said to be left out (Go canMostFrames)
      const txt = "NOT READ past " + CAN_MOST_FRAMES + " frames";
      spans.push({ i0: e.i, i1: S.n - 1, text: txt, kind: "gap", val: 0 });
      toks.push(txt);
      break;
    }
    const tries = !given && found === 0 && unread >= CAN_NO_RATE_FRAMES ? [] : rates;
    const fr = canOneFrame(S, inverted, e.x, spb, tries, given || found > 0);
    if (!fr.ok || (!idle && !fr.crcOK)) continue;
    if (fr.crcOK && fr.dataSpb > 0 && found === 0) {
      found = fr.dataSpb; rates = [found];
      if (unread > 0) { // the frames before it, read again at its rate
        spans = []; toks = []; bytes = [];
        frames = 0; unread = 0; good = false; nextAllowed = 0; k = -1;
        continue;
      }
    }
    if (fr.noRate) unread++;
    good = good || fr.crcOK;
    frames++;
    for (const s of fr.spans) spans.push(s);
    // "FD" is told before what follows the switch
    if (fr.dataSpb > 0) fr.toks.splice(fr.toks.indexOf("FD") + 1, 0, "BRS " + canRateText(1 / (fr.dataSpb * colTimeS)));
    for (const t of fr.toks) toks.push(t);
    for (const b of fr.bytes) bytes.push(b);
    nextAllowed = fr.endI + 1;
  }
  if (frames === 0) return { res: canFail("no CAN frame found"), good: false };
  const res = { ok: true, error: null, proto: "canfd", spans, text: toks.join(" "), bytes,
    meta: { bitrate: Math.round(1 / (spb * colTimeS)), threshold: S.threshold, samplesPerBit: spb, frames, dataBaud: found > 0 ? Math.round(1 / (found * colTimeS)) : 0 } };
  return { res, good };
}

if (typeof module !== "undefined" && module.exports)
  module.exports = { decodeCANFD, canCRC15, fdDataLen };
