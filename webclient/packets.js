// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// packets.js — groups a decoder Result (decode.js / decode_*.js) into packets
// (messages) for BUS's packet table, and keeps the list still while the same
// messages repeat. Pure: no DOM, no globals; loaded by ui.html and require()d
// by packets.test.cjs. The grouping is analysis.Packets' (analysis/packets.go),
// kept step for step with it, so that the page lists a record's packets as the
// scope's own screen does (analysis TestPagePacketsMatch).
//
// Grouping, per protocol family:
//   * byte streams (UART, SPI without chip select): bytes that follow each other
//     closely; an idle gap of 1.5 byte times ends a packet, and so does a break;
//   * I²C: START .. STOP (a repeated START closes the packet and opens the next),
//     with the address and R/W from the addr/rw spans;
//   * framed protocols: each frame from its own start marker, with no idle rule:
//     a frame's fields may be of any length.
// A packet is COMPLETE when nothing of it can lie outside the record: it opens
// on its start marker (or after idle line in the record), and an end marker,
// another packet or enough idle line follows it.
"use strict";

// A packet's faults (p.err), as analysis's Fault constants.
const PK_NAK = "NAK", PK_NO_DEVICE = "no device", PK_NO_STOP = "no STOP", PK_CRC = "CRC", PK_PID = "PID", PK_STUFF = "stuff",
  PK_CODING = "coding", PK_PARITY = "parity", PK_RATE = "data rate", PK_LENGTH = "length";

// pkOpenedFault names the fault an error span marks in the protocols that open
// each frame with a "sof" span; its keys are those protocols (Go openedFault).
const pkOpenedFault = { __proto__: null,
  lin: PK_CRC, modbus: PK_CRC, j1850: PK_CRC, usbpd: PK_CRC, dht: PK_CRC, onewire: PK_CRC, ps2: PK_PARITY, swd: PK_PARITY,
  wiegand: PK_PARITY, spdif: PK_PARITY, irnec: PK_PARITY, dmx512: PK_CODING, midi: PK_CODING, cec: PK_CODING, irsirc: PK_CODING,
  irrc5: PK_CODING, irrc6: PK_CODING, dali: PK_CODING, mdio: PK_NAK, quad: PK_CODING, stepper: PK_CODING, pwm: PK_CODING,
  rcencode: PK_CODING, ook: PK_CRC, miller: PK_CODING, morse: PK_CODING, dcf77: PK_PARITY, em4100: PK_PARITY, em4305: PK_PARITY,
  t55xx: PK_CODING, swim: PK_PARITY, sdq: PK_CODING, pjdl: PK_CRC, dsi: PK_CODING, qi: PK_PARITY, sdcard: PK_CRC, pdi: PK_PARITY,
  cjtag: PK_CODING, maple: PK_CRC, caliper: PK_CODING, irmp: PK_CODING, ws281x: "" };

// pkFramed is the room, in bits, a frame of the self-framing protocols needs
// before and after it (Go framed).
const pkFramed = { __proto__: null, manchester: [2.5, 2.5], flexray: [0, 10], usbls: [0, 3], mil1553: [0, 20], arinc429: [0, 0], sent: [0, 28] };

// TRLC-LINKS: REQ-DSO-214
function pkVal(s) { return Number.isFinite(+s.val) ? +s.val : 0; }
// TRLC-LINKS: REQ-DSO-214
function pkIsWord(kind) { return kind === "data" || kind === "frame-error" || kind === "parity-error"; }

// pkMiddle is the element sorting a would put at a.length >> 1, by
// selection (Hoare) in place: no filtered copies and full sort a call.
// TRLC-LINKS: REQ-DSO-214
function pkMiddle(a) {
  const k = a.length >> 1;
  let lo = 0, hi = a.length - 1;
  while (lo < hi) {
    const p = a[(lo + hi) >> 1];
    let i = lo, j = hi;
    while (i <= j) {
      while (a[i] < p) i++;
      while (a[j] > p) j--;
      if (i <= j) { const t = a[i]; a[i] = a[j]; a[j] = t; i++; j--; }
    }
    if (k <= j) hi = j; else if (k >= i) lo = i; else break;
  }
  return a[k];
}

// pkAddrText is a packet's address as the BUS lists write it in each bus's
// own terms (Go analysis.AddrText): I2C "24 W", CAN "123" ("123 R" remote),
// an ARINC 429 label in octal, a MIL-1553 "RT5 T", else hex.
// TRLC-LINKS: REQ-DSO-214
function pkAddrText(proto, p) {
  if (!p.hasAddr) return "";
  // TRLC-LINKS: REQ-DSO-214
  const hx = (v, n) => v.toString(16).toUpperCase().padStart(n, "0");
  if (proto === "i2c") return hx(p.addr, 2) + " " + (p.read ? "R" : "W");
  if (proto === "canfd" || proto === "can") return hx(p.addr, 3) + (p.read ? " R" : "");
  if (proto === "arinc429") return p.addr.toString(8).padStart(3, "0");
  if (proto === "mil1553") return "RT" + p.addr + " " + (p.read ? "T" : "R");
  return hx(p.addr, 2);
}

// pkWordWidth is the bytes a decoded word takes in a packet (Go wordWidth).
// TRLC-LINKS: REQ-DSO-214
function pkWordWidth(r) {
  if (r.proto === "mil1553") return 2;
  if (r.proto === "arinc429") return 3;
  if (r.proto !== "uart" && r.proto !== "manchester") return 1;
  let top = 0; // UART and Manchester words take 1..16 bits
  for (const s of r.spans) if (pkIsWord(s.kind)) top = Math.max(top, pkVal(s));
  return top > 0xffff ? 3 : top > 0xff ? 2 : 1;
}

// pkOpenedWidth is the bytes a unit of the protocols with wide units takes
// (Go openedWidth).
// TRLC-LINKS: REQ-DSO-214
function pkOpenedWidth(proto, s) {
  if (proto === "mdio" || proto === "wiegand" || proto === "irmp") return 2;
  if (proto === "spdif") return 3;
  if (proto === "swd" && s.text.replace(/^!/, "").length === 8) return 4;
  return 1;
}

// PkGrouper builds the packets of one decode (Go grouper).
// TRLC-LINKS: REQ-DSO-214
class PkGrouper {
  // TRLC-LINKS: REQ-DSO-214
  constructor(r, recordLen) {
    const m = r.meta || {}, bit = m.spb || m.samplesPerBit || m.tickSamples || m.colsPerClock;
    this.n = Math.max(recordLen, 1); this.bit = bit > 0 && Number.isFinite(bit) ? bit : 0;
    this.width = pkWordWidth(r); this.mixed = r.proto === "swd"; this.out = []; this.cur = null; this.start = false;
  }

  // open starts a packet at sample i0; startOK says its start is not cut.
  // TRLC-LINKS: REQ-DSO-214
  open(i0, startOK) {
    this.cur = { i0, i1: i0, bytes: [], byteErr: [], addr: -1, hasAddr: false, read: false, complete: false, err: "" };
    this.out.push(this.cur); this.start = startOK;
  }

  // close ends the open packet; endOK says its end is not cut.
  // TRLC-LINKS: REQ-DSO-214
  close(endOK) {
    const p = this.cur;
    if (!p) return;
    p.i0 = Math.min(Math.max(p.i0, 0), this.n - 1); p.i1 = Math.min(Math.max(p.i1, 0), this.n - 1);
    p.complete = this.start && endOK;
    this.cur = null;
  }

  // span widens the open packet to cover s.
  // TRLC-LINKS: REQ-DSO-214
  span(s) { this.cur.i0 = Math.min(this.cur.i0, s.i0, s.i1); this.cur.i1 = Math.max(this.cur.i1, s.i0, s.i1); }

  // word appends a decoded word to the open packet, most significant byte first.
  // TRLC-LINKS: REQ-DSO-214
  word(s, bad) {
    this.span(s);
    const v = pkVal(s);
    if (this.width > 1 && !this.mixed) this.cur.width = this.width;
    for (let k = this.width - 1; k >= 0; k--) { this.cur.bytes.push((v >> (8 * k)) & 0xff); this.cur.byteErr.push(bad); }
  }

  // scan appends a cJTAG scan's bits to the open packet, most significant byte
  // first, four bytes at least, from its text: a span's value holds 31 of them.
  // TRLC-LINKS: REQ-DSO-214
  scan(s) {
    this.span(s);
    let hex = s.text.slice(2).replace(/^\.\./, "").padStart(8, "0");
    if (hex.length % 2) hex = "0" + hex;
    for (let k = 0; k < hex.length; k += 2) { this.cur.bytes.push(parseInt(hex.slice(k, k + 2), 16)); this.cur.byteErr.push(false); }
  }

  // markLast flags the bytes of the open packet's last word.
  // TRLC-LINKS: REQ-DSO-214
  markLast() {
    const e = this.cur.byteErr;
    for (let k = e.length - 1; k >= 0 && k >= e.length - this.width; k--) e[k] = true;
  }

  // addr gives the open packet its address.
  // TRLC-LINKS: REQ-DSO-214
  addr(a) { this.cur.addr = a; this.cur.hasAddr = true; }

  // room reports whether the record runs at least d samples past sample i.
  // TRLC-LINKS: REQ-DSO-214
  room(i, d) { return this.n - 1 - i >= d; }

  // gaps groups a byte stream (UART, SPI) by idle gaps, a UART break and the
  // frames the decoder could not complete ("gap").
  // TRLC-LINKS: REQ-DSO-214
  gaps(uart, spans) {
    const ws = [];
    for (const s of spans) if (pkIsWord(s.kind)) ws.push(Math.abs(s.i1 - s.i0));
    if (!ws.length) return;
    const med = pkMiddle(ws), bit = this.bit || med / 9; // a start bit and 8 data bits
    const idle = Math.max(1, 1.5 * (med + bit));
    let prev = "", prevEnd = 0; // what came before, and where it ended
    for (const s of spans) {
      if (s.kind === "gap") {
        if (this.cur) this.close(s.i0 - this.cur.i1 > idle);
        prev = "cut"; prevEnd = Math.max(prevEnd, s.i1);
      } else if (uart && s.kind === "frame-error" && pkVal(s) === 0) {
        this.close(true);
        prev = "break"; prevEnd = Math.max(prevEnd, s.i1);
      } else if (pkIsWord(s.kind)) {
        if (!this.cur || s.i0 - this.cur.i1 > idle) {
          this.close(true);
          this.open(s.i0, prev === "" ? s.i0 >= idle : prev === "cut" ? s.i0 - prevEnd > idle : true);
        }
        this.word(s, s.kind !== "data");
        prev = "word"; prevEnd = Math.max(prevEnd, s.i1);
      }
    }
    if (this.cur) this.close(this.room(this.cur.i1, idle));
  }

  // i2c groups START to STOP; a repeated START ends one packet and opens the
  // next, each with its own address.
  // TRLC-LINKS: REQ-DSO-214
  i2c(spans) {
    let addrPhase = false; // the last byte seen was the address
    for (const s of spans) {
      if (s.kind === "start") { this.close(true); this.open(s.i0, true); addrPhase = false; continue; }
      if (s.kind === "stop") { if (this.cur) { this.span(s); this.close(true); } continue; }
      if (s.kind === "frame-error") { // "(no STOP)": the record ended inside the transaction
        if (this.cur) { this.cur.err = PK_NO_STOP; this.close(false); }
        continue;
      }
      if (!this.cur) this.open(s.i0, false); // bytes without a START in the record
      this.span(s);
      if (s.kind === "addr") { this.addr((s.val !== undefined ? pkVal(s) : parseInt(s.text, 16)) & 0x7f); addrPhase = true; }
      else if (s.kind === "rw") this.cur.read = s.text === "R";
      else if (s.kind === "data") { this.word(s, false); addrPhase = false; }
      else if (s.kind === "nak") {
        if (addrPhase) this.cur.err = PK_NAK; // no device answered
        else if (!this.cur.read && this.cur.bytes.length) this.markLast(); // a write byte refused (a read's last NAK is the master's)
      }
    }
    this.close(false);
  }

  // can takes each frame from its SOF, complete with its ACK slot or, an FD
  // frame, with room for its CRC and ACK after it.
  // TRLC-LINKS: REQ-DSO-214
  can(spans) {
    let acked = false, fd = false;
    // TRLC-LINKS: REQ-DSO-214
    const end = () => { if (this.cur) this.close(acked || (fd && this.room(this.cur.i1, 32 * this.bit))); };
    for (const s of spans) {
      if (s.kind === "sof") { end(); this.open(s.i0, true); acked = fd = false; }
      if (!this.cur) this.open(s.i0, false);
      this.span(s);
      if (s.kind === "id") this.addr(pkVal(s));
      else if (s.kind === "rtr") this.cur.read = s.val === 1;
      else if (s.kind === "fd") fd = true;
      else if (s.kind === "data") this.word(s, false);
      else if (s.kind === "frame-error") this.cur.err = s.text === "DATA RATE?" ? PK_RATE : PK_CRC; // the CRC field: a mismatch or a stuffing violation
      else if (s.kind === "ack") acked = true;
      else if (s.kind === "nak") { acked = true; if (!this.cur.err) this.cur.err = PK_NAK; }
    }
    end();
  }

  // framed takes the frames of the self-framing protocols, each from its start
  // marker, the last one complete with room for more of it in the record.
  // TRLC-LINKS: REQ-DSO-214
  framed(proto, spans) {
    const mil = proto === "mil1553", head = pkFramed[proto][0] * this.bit, tail = pkFramed[proto][1] * this.bit;
    // TRLC-LINKS: REQ-DSO-214
    const end = (next) => { if (this.cur) this.close(next || this.room(this.cur.i1, tail)); };
    for (const s of spans) {
      if (s.kind === "gap") { end(true); continue; }
      const begins = proto === "arinc429" ? s.kind === "addr" // each word opens with its label
        : mil ? s.kind === "start" && (s.text !== "dsync" || !this.cur) : s.kind === "start" || s.kind === "sync";
      if (begins) {
        end(true);
        // a data word with no command word before it: the message was cut
        this.open(s.i0, s.i0 >= head && (!mil || s.text !== "dsync"));
      }
      if (!this.cur) this.open(s.i0, false);
      this.span(s);
      if (s.kind === "data") {
        if (mil && !this.cur.bytes.length && this.start) { // the command (or status) word: RT address and T/R bit
          this.addr((pkVal(s) >> 11) & 0x1f); this.cur.read = ((pkVal(s) >> 10) & 1) === 1;
        }
        this.word(s, false);
      } else if (s.kind === "crc") this.word(s, false); // SENT's CRC nibble
      else if (s.kind === "crc-error") { this.word(s, true); this.cur.err = PK_CRC; } // USB data CRC mismatch
      else if (s.kind === "addr") this.addr(pkVal(s));
      else if (s.kind === "frame-error") this.frameError(proto, s);
    }
    end(false);
  }

  // frameError records a framed protocol's error span on the open packet.
  // TRLC-LINKS: REQ-DSO-214
  frameError(proto, s) {
    const p = this.cur;
    if (proto === "sent") this.word(s, true); // an out-of-range nibble, or a CRC nibble that does not check
    else if (proto === "manchester") p.err = PK_CODING;
    else if (proto === "flexray") { this.addr(pkVal(s)); p.err = PK_CRC; } // the header span, flagged for a header or frame CRC error
    else if (proto === "usbls") {
      if (s.text === "STUFF!") p.err = PK_STUFF;
      else if (s.text === "LENGTH!") p.err = PK_LENGTH;
      else { this.addr(pkVal(s)); p.err = PK_PID; }
    } else if (proto === "mil1553") { this.markLast(); p.err = PK_PARITY; }
    else p.err = PK_PARITY; // ARINC 429
  }

  // opened takes the frames that open on a "sof" span: units become the
  // packet's bytes, a unit flagged bad marks them and the packet's fault. A
  // frame is complete with the next one after it, or a tenth of the record.
  // TRLC-LINKS: REQ-DSO-214
  opened(proto, spans) {
    const tail = this.n / 10, fault = pkOpenedFault[proto];
    // TRLC-LINKS: REQ-DSO-214
    const end = (next) => { if (this.cur) this.close(next || this.room(this.cur.i1, tail)); };
    let units = 0;
    for (const s of spans) {
      if (s.kind === "sof") { end(true); this.open(s.i0, true); units = 0; continue; }
      if (s.kind === "gap") { end(true); continue; }
      if (!this.cur) { this.open(s.i0, false); units = 0; }
      this.span(s);
      if (s.kind === "nak") { // 1-Wire: a reset no device answered; CEC: a block no follower took
        if (proto === "onewire") this.cur.err = PK_NO_DEVICE;
        else { this.markLast(); this.cur.err = PK_NAK; }
        continue;
      }
      const bad = s.kind === "frame-error" || s.kind === "parity-error";
      if (s.kind !== "data" && !bad) continue;
      if (bad && s.text === "!") { this.cur.err = fault; continue; } // a frame cut short: no unit
      if (proto === "cjtag") this.scan(s);
      else { this.width = pkOpenedWidth(proto, s); this.word(s, bad); }
      if (bad) this.cur.err = fault;
      if (units === 0) {
        if (proto === "lin") this.addr(pkVal(s) & 0x3f);
        else if (["modbus", "cec", "irnec", "irrc5", "irrc6", "dali"].includes(proto)) this.addr(pkVal(s));
        else if (proto === "mdio") { this.addr((pkVal(s) >> 5) & 0x1f); this.cur.read = ((pkVal(s) >> 11) & 1) === 1; }
      }
      units++;
    }
    end(false);
  }
}

// decodePackets groups r.spans into packets, in record order. recordLen is the
// sample count of the decoded record; without one it is taken to end at the
// last span, so its last packet counts as cut (Go Packets).
// TRLC-LINKS: REQ-DSO-214
function decodePackets(r, recordLen) {
  if (!r || !r.ok || !r.spans || !r.spans.length) return [];
  let n = recordLen > 0 ? recordLen : 0;
  if (!n) for (const s of r.spans) n = Math.max(n, s.i0 + 1, s.i1 + 1);
  const g = new PkGrouper(r, n), proto = r.proto;
  if (proto === "i2c") g.i2c(r.spans);
  else if (proto === "canfd") g.can(r.spans);
  else if (proto in pkFramed) g.framed(proto, r.spans);
  else if (proto in pkOpenedFault) g.opened(proto, r.spans);
  else g.gaps(proto === "uart", r.spans); // UART, SPI, and any byte stream to come
  return g.out;
}

// pkBad reports an error anywhere in a packet: a fault of the whole, a byte
// read wrong or refused, or one its layer found, a checksum (Go Packet.Bad).
// TRLC-LINKS: REQ-DSO-214
function pkBad(p) { return !!p.err || !!p.noteErr || pkBytesBad(p); }
// pkBytesBad reports a byte of the packet read wrong or refused, or a fault of
// the whole: what its bytes' column marks.
// TRLC-LINKS: REQ-DSO-214
function pkBytesBad(p) { return !!p.err || (p.byteErr || []).includes(true); }

// pkSpanFaults says of each span of a decode whether it is a fault, worked out
// once a decode (Go decode.Faults, which the packets, the lanes and the lists
// of the scope go by): an unanswered address, a refused byte and a frame,
// parity or check error are; the last byte of an I2C read, which the master
// leaves unacknowledged to end it, is none.
// TRLC-LINKS: REQ-DSO-207, REQ-DSO-214
function pkSpanFaults(r) {
  if (r._faults && r._faults.length === r.spans.length) return r._faults;
  const out = new Uint8Array(r.spans.length);
  let read = false, data = false;
  r.spans.forEach((s, i) => {
    if (s.kind === "start" || s.kind === "stop" || s.kind === "sof") read = data = false;
    else if (s.kind === "addr") data = false;
    else if (s.kind === "rw") read = s.text === "R";
    else if (s.kind === "data") data = true;
    else if (s.kind === "nak") out[i] = !read || !data ? 1 : 0;
    else if (s.kind === "frame-error" || s.kind === "parity-error" || s.kind === "crc-error") out[i] = 1;
  });
  r._faults = out;
  return out;
}

// PK_WORDS are the buses whose words, not bytes, are counted.
const PK_WORDS = new Set(["mil1553", "arinc429", "manchester", "uart"]);

// listedUnits counts the bytes (or a word bus's words) of the packets the
// list takes from a capture: the whole ones, or the cut ones where there are
// no others. A record that begins inside a byte decodes the rest of it as a
// byte of its own, which is none of the bus's. As analysis.ListedUnits counts
// for the LCD; a decode that groups into no packets counts its own bytes.
// TRLC-LINKS: REQ-DSO-214
function listedUnits(r, recordLen) {
  const ps = decodePackets(r, recordLen), whole = ps.filter((p) => p.complete);
  if (!ps.some((p) => p.bytes.length)) return r && r.bytes ? r.bytes.length : 0;
  return (whole.length ? whole : ps).reduce((n, p) => n + p.bytes.length, 0) / (PK_WORDS.has(r.proto) ? pkWordWidth(r) : 1);
}

// unitWord names what n decoded units of a protocol are, as the LCD does.
// TRLC-LINKS: REQ-DSO-207
function unitWord(proto, n) {
  const w = proto === "sent" ? "nibble" : proto === "mil1553" || proto === "arinc429" || proto === "manchester" ? "word" : "byte";
  return n === 1 ? w : w + "s";
}

// TRLC-LINKS: REQ-DSO-214
function pkHex(p) { return p.bytes.map((b, i) => (p.byteErr[i] ? "!" : "") + (b > 0xff ? b.toString(16).toUpperCase() : b.toString(16).toUpperCase().padStart(2, "0"))).join(" "); }
// pkString renders the bytes as text: printable ASCII as is, anything else as ".".
// TRLC-LINKS: REQ-DSO-214
function pkString(p) { return p.bytes.map((b) => (b >= 0x20 && b < 0x7f ? String.fromCharCode(b) : ".")).join(""); }
// TRLC-LINKS: REQ-DSO-214
function pkKey(p) { return (p.hasAddr ? p.addr + (p.read ? "R" : "W") + ":" : "") + pkHex(p) + (p.err ? "|" + p.err : ""); }

// pkUnits is the pattern in the bytes of a packet whose units take w of them,
// where it has a unit typed as one ("1234", the ninth bit of "1FF"): each unit
// from its most significant byte on, a short one behind zeros, as the trigger
// takes it.
// TRLC-LINKS: REQ-DSO-214
function pkUnits(tokens, w) {
  return tokens.flatMap((t) => {
    if (/^(sof|cmd)$/i.test(t)) return [t];
    if (/^(err(or)?|\?+)$/i.test(t)) return Array(w).fill(/^e/i.test(t) ? "ERR" : "??");
    if (/^sts$/i.test(t)) return Array(w - 1).fill("??").concat(t);
    return t.padStart(2 * w, "0").match(/../g);
  });
}

// pkMatch reports whether a packet holds the pattern (serial-trigger tokens:
// hex units, "??" any unit, "A?" a nibble wildcard, "ERR" an errored unit;
// "SOF" the packet's start, the units after it opening the packet; "CMD" a
// MIL-1553 message's command word, its first two bytes; "STS" a MIDI status
// byte) - as the scope's tokMatch; a unit of more than a byte may stand as one.
// TRLC-LINKS: REQ-DSO-214
function pkMatch(p, tokens) {
  tokens = (tokens || []).map((t) => t.replace(/^0x/i, ""));
  const step = p.width > 1 && tokens.some((t) => /^[0-9a-f?]{3,}$/i.test(t)) ? p.width : 1;
  if (step > 1) tokens = pkUnits(tokens, step);
  if (tokens && tokens.length && /^(sof|cmd)$/i.test(tokens[0])) {
    const skip = /^cmd$/i.test(tokens[0]) ? 2 : 0;
    if (skip && (!p.hasAddr || p.bytes.length < 2)) return false;
    if (tokens.length === 1) return p.bytes.length > 0;
    const q = { bytes: p.bytes.slice(skip), byteErr: p.byteErr.slice(skip) };
    return tokens.length - 1 <= q.bytes.length && pkMatchAt(q, tokens.slice(1), 0);
  }
  if (!tokens || !tokens.length || tokens.length > p.bytes.length) return false;
  for (let i = 0; i + tokens.length <= p.bytes.length; i += step) if (pkMatchAt(p, tokens, i)) return true;
  return false;
}

// pkMatchAt reports whether the tokens hold at byte i of a packet.
// TRLC-LINKS: REQ-DSO-214
function pkMatchAt(p, tokens, i) {
  // TRLC-LINKS: REQ-DSO-214
  const one = (tok, k) => {
    if (/^err(or)?$/i.test(tok)) return !!p.byteErr[k];
    if (p.byteErr[k]) return false;
    if (/^sts$/i.test(tok)) return p.bytes[k] >= 0x80;
    const h = p.bytes[k].toString(16).toUpperCase().padStart(tok.length, "0");
    if (h.length !== tok.length) return false;
    for (let d = 0; d < tok.length; d++) if (tok[d] !== "?" && tok[d].toUpperCase() !== h[d]) return false;
    return true;
  };
  for (let j = 0; j < tokens.length; j++) if (!one(tokens[j], i + j)) return false;
  return true;
}

// pkListed: the table takes a packet that is complete, or cut by the record
// with something of it to show.
// TRLC-LINKS: REQ-DSO-214
function pkListed(p) { return p.complete || p.bytes.length > 0 || p.hasAddr; }

// pkRowKey is a packet's key as a row: what is left of a message that the
// record cuts is not that message.
// TRLC-LINKS: REQ-DSO-214
function pkRowKey(p) { return (p.complete ? "" : "cut ") + pkKey(p); }

// PacketList keeps the rows of the packet table: the packets of a capture,
// those the record cuts among them (not complete). A cut one is another piece
// at every capture, so none replaces the rows, and a capture with no complete
// packet leaves them alone. When a new capture brings only messages already listed (the same byte
// sequences, in any number, possibly shifted), the rows are NOT replaced, so
// the table holds still while traffic repeats; their positions follow the new
// capture. New content replaces the rows. Rows keep an id while their content
// stays listed, and the selection follows a packet by content. A row carries
// its packet's time (t, seconds from the trigger) with its place: a row the
// capture has not keeps both from the one it was seen in.
// TRLC-LINKS: REQ-DSO-214
class PacketList {
  // TRLC-LINKS: REQ-DSO-214
  constructor(max) { this.rows = []; this.selKey = null; this.nextId = 1; this.max = max || 200; this.version = 0; }

  // update returns true when the rows were replaced.
  // TRLC-LINKS: REQ-DSO-214
  update(ps) {
    const done = (ps || []).filter((p) => p.complete);
    const have = new Map();
    for (const r of this.rows) if (!have.has(r.key)) have.set(r.key, r);
    const keys = done.map(pkRowKey);
    if (this.rows.length && done.length && keys.every((k) => have.has(k))) {
      // same messages: hold still, refresh the positions of those seen now
      const pools = new Map();
      done.forEach((p, i) => { const k = keys[i]; if (!pools.has(k)) pools.set(k, []); pools.get(k).push(p); });
      for (const r of this.rows) {
        const pool = pools.get(r.key);
        const p = pool && pool.shift();
        r.present = !!p;
        if (p) { r.i0 = p.i0; r.i1 = p.i1; r.t = p.t; r.note = p.note; r.noteErr = p.noteErr; }
      }
      return false;
    }
    if (!done.length) { // nothing complete in this capture: keep what is listed
      for (const r of this.rows) r.present = false;
      return false;
    }
    this.replace(ps);
    return true;
  }

  // replace makes the rows these packets, in their order. A row keeps the id
  // of a listed row with its content; no two rows share one.
  // TRLC-LINKS: REQ-DSO-214
  replace(ps) {
    const done = ps.filter(pkListed), keys = done.map(pkRowKey), ids = new Map();
    for (const r of this.rows) { if (!ids.has(r.key)) ids.set(r.key, []); ids.get(r.key).push(r.id); }
    this.rows = done.slice(0, this.max).map((p, i) => {
      const old = ids.get(keys[i]);
      return Object.assign({}, p, { key: keys[i], id: old && old.length ? old.shift() : this.nextId++, present: true });
    });
    this.version++;
  }

  // relist makes the rows the packets of one held capture in time
  // order: rows that held still while traffic repeated carry places of several
  // captures. It returns true when the rows changed.
  // TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
  relist(ps) {
    const done = (ps || []).filter(pkListed).slice(0, this.max);
    if (!done.some((p) => p.complete)) return false;
    if (done.length === this.rows.length && done.every((p, i) => pkRowKey(p) === this.rows[i].key && p.i0 === this.rows[i].i0 && p.t === this.rows[i].t)) return false;
    this.replace(done);
    return true;
  }

  // TRLC-LINKS: REQ-DSO-214
  clear() { this.rows = []; this.selKey = null; this.version++; }
  // TRLC-LINKS: REQ-DSO-214
  select(i) { const r = this.rows[i]; this.selKey = r ? r.key : null; return r || null; }
  // TRLC-LINKS: REQ-DSO-214
  selected() { return this.selKey === null ? null : this.rows.find((r) => r.key === this.selKey) || null; }

  // findMatch returns the index of the next row (from `from`, stepping dir) that
  // holds the pattern, wrapping around; -1 when none does.
  // TRLC-LINKS: REQ-DSO-214
  findMatch(tokens, from, dir) {
    const n = this.rows.length;
    if (!n) return -1;
    dir = dir < 0 ? -1 : 1;
    for (let k = 1; k <= n; k++) {
      const i = (((from + dir * k) % n) + n) % n;
      if (pkMatch(this.rows[i], tokens)) return i;
    }
    return -1;
  }
}

if (typeof module !== "undefined" && module.exports) {
  module.exports = { pkAddrText, pkBad, pkBytesBad, pkSpanFaults, decodePackets, listedUnits, unitWord, PacketList, pkHex, pkString, pkKey, pkRowKey, pkMatch };
}
