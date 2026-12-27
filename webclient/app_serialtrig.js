// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_serialtrig.js — serial-trigger sub-panel, nested INSIDE the decode card.
// It reuses the live decode config (dcfg): protocol, channel roles, baud, bits,
// parity, CPOL/CPHA/MSB and threshold all come from decode, so the operator only
// enters the MATCH pattern here. Decode must be a concrete protocol to arm; the
// sub-panel is inside #decRoles, so it hides automatically when decode is off,
// and turning decode off auto-disarms. Config → POST /api/serial (the scope's
// SerialParams with this page's match and decoder settings), arm → /api/set
// serialmode. The scope is authoritative: the clock rate, the data delay and
// the receiver are the scope's, and the page sends only what is edited here.
"use strict";

// stParsePattern reads the trigger pattern (ADR-PROTOCOL-SEQUENCE-TRIGGER):
// hex units, "??" for any unit, "?" digits as nibble wildcards (A? = A0..AF)
// ERR for a decoder-reported error, SOF for the start of a frame, CMD for a
// MIL-1553 command word and STS for a MIDI status byte (top bit set). Plain hex stays a byte list; any wildcard or token
// makes a token pattern. At most 32 units.
// TRLC-LINKS: REQ-DSO-206
function stParsePattern(s, maxValue = 255) {
  const toks = (s || "").trim().split(/[\s,]+/).filter(x => x !== "");
  if (toks.length > 32) return null;
  const pattern = [];
  let plain = true;
  for (const t of toks) {
    if (/^err(or)?$/i.test(t)) { pattern.push({ kind: 4, value: 0, mask: 0 }); plain = false; continue; }
    if (/^sof$/i.test(t)) { pattern.push({ kind: 1, value: 0, mask: 0 }); plain = false; continue; }
    if (/^cmd$/i.test(t)) { pattern.push({ kind: 2, value: 0x10000, mask: 0x10000 }); plain = false; continue; }
    if (/^sts$/i.test(t)) { pattern.push({ kind: 2, value: 0x80, mask: 0x80 }); plain = false; continue; }
    if (!/^(0x)?[0-9a-fA-F?]{1,8}$/.test(t)) return null;
    const digits = t.replace(/^0x/i, "");
    const value = parseInt(digits.replace(/\?/g, "0"), 16);
    let mask = /^\?+$/.test(digits) ? 0 : parseInt(digits.replace(/[0-9a-fA-F]/g, "F").replace(/\?/g, "0"), 16);
    if (value > maxValue) return null;
    // Leading digits beyond the token's width are compared as zero.
    if (mask !== 0 && !digits.includes("?")) mask = maxValue;
    else if (mask !== 0) mask = (mask | (maxValue & ~(16 ** digits.length - 1))) & maxValue;
    if (digits.includes("?")) plain = false;
    pattern.push({ kind: 2, value, mask });
  }
  return plain ? { bytes: pattern.map(p => p.value), pattern: [] } : { bytes: [], pattern };
}
// stUnitMask covers one unit of protocol P with words of so many bits (Go UnitMask).
// TRLC-LINKS: REQ-DSO-206
function stUnitMask(P, bits) {
  if (P === 1 || P === 4) return 2 ** (bits > 0 && bits <= 16 ? bits : 8) - 1;
  return { 5: 0xf, 7: 0xffff, 8: 0x7ffff, 26: 0xffffff, 28: 0x7fffffff, 29: 0xffff, 30: 0xffff, 31: 1, 32: 1, 35: 0xf, 49: 0x7fffffff, 52: 0xffff }[P] || 0xff;
}
// stWholeUnits is match parsed of text as the scope reads it. Of a bus whose unit is
// wider than a byte it takes values that all fit a byte for bytes, two or more to a
// unit; a text with a unit written whole (0012 0034) means units, and goes as their
// bytes, most significant first. A wildcard's mask already tells a unit from a byte.
// TRLC-LINKS: REQ-DSO-206
function stWholeUnits(P, text, parsed) {
  const w = { 7: 2, 8: 3, 26: 3, 29: 2, 30: 2, 49: 4, 52: 2 }[P];
  const whole = text.trim().split(/[\s,]+/).some((t) => t.replace(/^0x/i, "").length > 2);
  if (!w || !whole || parsed.bytes.some((v) => v > 0xff)) return parsed;
  return { ...parsed, bytes: parsed.bytes.flatMap((v) => [...Array(w - 1).fill(0), v]) };
}
// TRLC-LINKS: REQ-DSO-206
function stParseAddr(s) {
  s = (s || "").trim();
  if (s === "") return -1; // any
  if (!/^(0x)?[0-9a-fA-F]{1,2}$/.test(s)) return null;
  const v = parseInt(s.replace(/^0x/i, ""), 16);
  return v <= 127 ? v : null;
}

// TRLC-LINKS: REQ-DSO-206
function stProtoNum() {
  return { uart: 1, i2c: 2, spi: 3, manchester: 4, sent: 5, can: 6, mil1553: 7, arinc429: 8, usb: 9, flexray: 10,
    lin: 11, dmx512: 12, midi: 13, modbus: 14, onewire: 15, ws281x: 16, dht: 17, cec: 18, j1850: 19, irnec: 20,
    irsirc: 21, irrc5: 22, irrc6: 23, dali: 24, usbpd: 25, spdif: 26, ps2: 27, swd: 28, mdio: 29, wiegand: 30,
    quad: 31, stepper: 32, pwm: 33, rcencode: 34, ook: 35, miller: 36, morse: 37, dcf77: 38, em4100: 39, em4305: 40,
    t55xx: 41, swim: 42, sdq: 43, pjdl: 44, dsi: 45, qi: 46, sdcard: 47, pdi: 48, cjtag: 49, maple: 50, caliper: 51,
    irmp: 52 }[dcfg.proto] || 0;
}
// TRLC-LINKS: REQ-DSO-206
function stArmed() { return $("stArm") && $("stArm").classList.contains("on"); }

// stScope is the scope's serial trigger as /api/serial last gave it: what the
// page builds on, so the clock rate, the data delay and the receiver set on
// the scope (its rows, AUTO in BUS, a phone) are never replaced by the page's.
let stScope = null;

// stParsed is the match field's last parse: the status reads the params each
// second.
let stParsed = null;

// stFound is what the decoder found of the bus this page last read (dcfg.good:
// its figures, meta), where it is the bus the settings name; {} else. A trigger
// on a bus with its framing or data rate on Auto is told what was found, as the
// scope's own is (Go noteBusFound).
// TRLC-LINKS: REQ-DSO-206
function stFound(proto) {
  const g = dcfg.good;
  return g && g.key === decKey() && g.r.proto === proto && g.r.meta || {};
}

// stProtocols is the scope's list of the buses its trigger takes, each with why
// a match on it takes no SOF or ERR (Go SerialDecoder); null until it is read.
let stProtocols = null;
// stReadProtocols reads the list once.
// TRLC-LINKS: REQ-DSO-206
function stReadProtocols() {
  if (stProtocols) return;
  fetch("/api/serial/protocols", within(STATUS_WAIT_MS)).then((r) => r.json()).then((l) => { if (Array.isArray(l)) stProtocols = l; }, () => {});
}

// stRefusal is why the scope's receivers never send what the match of p asks
// for, "" when they do (Go SerialRefusal, which answers a match sent there).
// TRLC-LINKS: REQ-DSO-206
function stRefusal(p) {
  const d = (stProtocols || []).find((x) => x.id === p.proto);
  if (!d) return "";
  for (const u of p.pattern) {
    if (u.kind === 1 && d.noStart) return d.noStart;
    if (u.kind === 4 && d.noError) return d.noError;
  }
  return "";
}

// stMarks is the level of the marks of a bus whose decoder finds it: as the
// scope's decoder reads it, or this page's while the scope decodes another bus;
// the trigger's own (base) until either has read a frame.
// TRLC-LINKS: REQ-DSO-206
function stMarks(base) {
  const d = st && st.panel && st.panel.Display, own = stFound(dcfg.proto).inverted;
  if (d && d.DecProto === stProtoNum() + 1) return !!d.DecInverted; // the scope's numbers are the trigger's plus one
  return !!(own === undefined && base ? base.inverted : own);
}

// build the SerialParams: the scope's (base), with the live decode config and
// the match inputs; returns null if the match pattern has invalid hex.
// TRLC-LINKS: REQ-DSO-206
function stParams(base = stScope) {
  const P = stProtoNum();
  // TRLC-LINKS: REQ-DSO-206
  const rc = r => (r > 1 ? r - 1 : 0);           // dcfg role 1..4 → engine chan 0..3
  const addr = stParseAddr($("stAddr").value);
  const maxValue = stUnitMask(P, dcfg.bits);
  const text = $("stBytes").value;
  if (!stParsed || stParsed.text !== text || stParsed.maxValue !== maxValue) stParsed = { text, maxValue, parsed: stParsePattern(text, maxValue) };
  const parsed = stParsed.parsed && stWholeUnits(P, text, stParsed.parsed);
  if (addr === null || parsed === null) return null;
  const bytes = parsed.bytes;
  // SPI and the clocked two-line buses take the clock and data roles
  const two = [3, 27, 28, 29, 30, 31, 32, 47, 48, 49, 50, 51].includes(P);
  // the polarity is a setting of this page for the first ten protocols; of the
  // others it is what the scope's decoder found (an IR line's marks high, an RC
  // line's low, Miller with pauses, an RFID reader's carrier)
  const inverted = P > 10 ? stMarks(base) : !!dcfg.inverted;
  return {
    ...(base || {}),
    proto: P,
    chA: P === 2 ? rc(dcfg.scl) : two ? rc(dcfg.clk) : rc(dcfg.line),
    chB: P === 2 ? rc(dcfg.sda) : two ? rc(dcfg.data) : 0,
    baud: dcfg.baud > 0 ? dcfg.baud : 0,
    spiClockHz: P === 3 && base ? Math.max(0, base.spiClockHz || 0) : 0, // the scope's Clock rate row (0: Auto)
    bits: [21, 30, 34, 35, 41, 44, 52].includes(P) ? dcfg.frameBits || 0 : dcfg.bits || 8, // a frame length or detected variant
    parity: P === 14 ? (dcfg.modbusParity || stFound("modbus").parity || "even") : dcfg.parity || "none",
    inverted,
    cpol: !!dcfg.cpol, cpha: !!dcfg.cpha, msb: P !== 3 || !!dcfg.msb, // the bit order is SPI's; the others MSB first, as the scope decodes them
    ieee: true, tickNs: P === 5 ? +$("decSentTick").value : 0, nibbles: P === 5 ? +$("decSentNibbles").value : 0,
    dataBaud: P === 6 ? dcfg.dataBaud || stFound("canfd").dataBaud || 0 : 0,
    threshold: dcfg.auto ? 0 : (+$("decThr").value || 0),
    haveThr: !dcfg.auto,
    addr, rw: +$("stRW").value, bytes, pattern: parsed.pattern,
  };
}

// stLastSig is the scope's match as this page last read or sent it: a
// different one read later was set on the scope (the LCD, a phone, AUTO in
// BUS, another page), which ends this page's ownership.
let stLastSig = "";
let stConfigError = "";
// stOwn: this page armed the trigger, or its match was edited here since. Only
// then does the page send an edit or disarm: a trigger armed on the LCD, a
// phone or another page is shown here as the scope has it (stAdopt), never
// replaced by this page's empty match or its own decode settings. A match
// changed on the scope ends it.
let stOwn = false, stAdopting = false;
// stSendGen counts this page's sends: a read begun before one may still hold
// the match it replaced.
let stSendGen = 0;

// stMatchSig is a trigger's match: units, I2C address and direction.
// TRLC-LINKS: REQ-DSO-206
function stMatchSig(p) { return JSON.stringify([p.bytes || [], p.pattern || [], p.addr == null ? -1 : p.addr, p.rw == null ? 2 : p.rw]); }

// stShowClock shows the scope's SPI Clock rate row in the page's field (MHz;
// empty is Auto, its placeholder the rate Auto measured), not while it is
// being typed.
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-229
function stShowClock(hz, text) {
  const el = $("dsClock");
  if (!el || held(el)) return;
  const v = hz > 0 ? String(+(hz / 1e6).toPrecision(9)) : "";
  if (el.value !== v) el.value = v;
  if (text !== undefined) el.placeholder = hz > 0 ? "" : text;
}
// stSetClock writes the field's clock rate to the scope's Clock rate row, the
// row the LCD and the phone set (empty: Auto).
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-229
function stSetClock() {
  const was = stScope && stScope.spiClockHz > 0 ? +(stScope.spiClockHz / 1e6).toPrecision(9) : "";
  const mhz = numTyped("dsClock", "SPI clock", was, { blank: 0 });
  if (mhz === null) return Promise.resolve();
  const hz = Math.round(mhz * 1e6);
  return sheetSet("bus.spi_clock", hz).then(() => stAdopt());
}

// stMatchText writes the scope's match as this page types it: hex units, "??"
// any unit, "A?" a nibble wildcard (then with all the digits that a unit of the bus
// has), ERR a decoder error, SOF a frame's start, CMD a MIL-1553 command word.
// TRLC-LINKS: REQ-DSO-206
function stMatchText(p) {
  // TRLC-LINKS: REQ-DSO-206
  const hex = (v, n) => v.toString(16).toUpperCase().padStart(n, "0");
  if (p.pattern && p.pattern.length) {
    const unit = stUnitMask(p.proto, p.bits), digits = unit.toString(16).length;
    return p.pattern.map((u) => {
      if (u.kind === 4) return "ERR";
      if (u.kind === 1) return "SOF";
      if (p.proto === 7 && u.mask & u.value & 0x10000) return "CMD";
      if (u.mask === 0x80 && (u.value & 0x80)) return "STS";
      if (!u.mask) return "??";
      if (u.mask === unit) return hex(u.value, 2);
      let t = "";
      for (let i = digits - 1; i >= 0; i--) { // the top digit may be of fewer than four bits
        const all = (unit >>> (4 * i)) & 15;
        t += ((u.mask >>> (4 * i)) & all) === all ? hex((u.value >>> (4 * i)) & 15, 1) : "?";
      }
      return t;
    }).join(" ");
  }
  return (p.bytes || []).map((b) => hex(b, 2)).join(" ");
}

// stScopeProto is the protocol of the scope's serial trigger (stAdopt), named
// when it was armed on the scope or the phone and this page decodes nothing.
let stScopeProto = 0;
// stAdopt reads the scope's serial trigger: its settings for the page to
// build on and show (the clock rate), and, unless this page owns it, the
// match, I2C address and direction (not while one of them is being typed). A
// match changed on the scope since this page read or sent it ends the
// page's ownership: the scope's is shown from then on.
// TRLC-LINKS: REQ-DSO-206
function stAdopt() {
  if (stAdopting) return Promise.resolve();
  stReadProtocols();
  stAdopting = true;
  const gen = stSendGen;
  return fetch("/api/serial", within(STATUS_WAIT_MS)).then((r) => r.json()).then((j) => {
    if (!j || !j.ok || gen !== stSendGen) return;
    const p = j.params || {};
    stScope = p;
    stShowClock(p.spiClockHz || 0);
    const sig = stMatchSig(p);
    if (stOwn && stLastSig && sig !== stLastSig) stOwn = false;
    stLastSig = sig;
    if (stOwn) return;
    if (held($("stBytes")) || held($("stAddr")) || held($("stRW"))) return;
    stScopeProto = p.proto || 0;
    $("stBytes").value = stMatchText(p);
    $("stAddr").value = p.addr >= 0 ? p.addr.toString(16).toUpperCase().padStart(2, "0") : "";
    $("stRW").value = String(p.rw == null ? 2 : p.rw);
    stStatus();
  }).catch(() => {}).finally(() => { stAdopting = false; });
}
// stFollowScope drops this page's own edits and shows the scope's match
// (Default setup cleared it).
// TRLC-LINKS: REQ-DSO-206
function stFollowScope() { stOwn = false; stLastSig = ""; return stAdopt(); }
let stModePending = null, stModeGeneration = 0, stArmGeneration = 0;
let stModeAckAt = 0; // when the scope answered the mode asked for last (0: not yet, or never)
const ST_MODE_ERROR = "Trigger mode was not applied. Check the connection and retry.";
// stTakeBack: an arm was cancelled, and it or the disarm that followed it got
// no answer: either may reach the scope late or never. A status asked for
// since (at) that shows this page's match (sig) armed all the same is that
// arm, and gets the cancel's disarm once more (the operator cancelled it; no
// arm is ever sent again). It ends then, or a minute after (until).
let stTakeBack = null;
let stPushing = Promise.resolve();
// stPush sends this page's match and decoder settings, on an edit made here,
// over the scope's serial trigger as it is now (read first), so the scope's
// own settings stay.
// TRLC-LINKS: REQ-DSO-206
function stPush() {
  if (!stParams()) return Promise.reject(new Error("bad pattern")); // stStatus() surfaces the invalid hex
  const gen = ++stSendGen;
  // one at a time: an earlier edit's request arriving last would undo this one
  const push = stPushing.then(() => stPushNow(gen));
  stPushing = push.catch(() => {});
  return push;
}
// TRLC-LINKS: REQ-DSO-206
function stPushNow(gen) {
  return fetch("/api/serial", within(STATUS_WAIT_MS)).then((r) => r.json()).then((j) => { if (j && j.ok && j.params) stScope = j.params; }, () => {})
    .then(() => {
      const p = stParams();
      if (!p) throw new Error("bad pattern");
      if (!p.proto) throw new Error("decode off"); // turned off meanwhile: nothing to send
      return fetch("/api/serial", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(p) })
        .then(async r => { const j = await r.json(); if (!r.ok || !j || !j.ok) throw Object.assign(new Error("rejected"), { why: j && j.err }); return p; });
    })
    .then((p) => { stScope = p; stLastSig = stMatchSig(p); if (gen === stSendGen) ++stSendGen; if (stConfigError) { stConfigError = ""; stStatus(); } })
    .catch(error => {
      if (error.message !== "decode off") { stConfigError = error.why ? "Not applied: " + error.why + "." : "Trigger settings were not applied. Check the connection and retry."; stStatus(); }
      throw error;
    });
}

// TRLC-LINKS: REQ-DSO-206
function stSetArmed(on) {
  const generation = ++stModeGeneration;
  stModePending = on ? 1 : 0; stModeAckAt = 0;
  if (on) stTakeBack = null;
  $("stArm").classList.toggle("on", on);
  return send("serialmode", stModePending).then(r => {
    if (generation !== stModeGeneration) return r;
    if (r.ok) stModeAckAt = Date.now();
    else {
      stModePending = null;
      $("stArm").classList.toggle("on", !!(st && st.serial_mode));
      stConfigError = ST_MODE_ERROR;
      stStatus();
    }
    return r;
  });
}

// stCancelArm takes back an arm that was sent (its answer in armed).
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-302
async function stCancelArm(armed) {
  const press = stArmGeneration, sig = stLastSig;
  stOwn = false;
  const r = await stSetArmed(false);
  if (press !== stArmGeneration) return; // armed again meanwhile
  if (!r.ok || !armed || !(armed.ok || armed.err)) stTakeBack = { sig, at: Date.now(), until: Date.now() + 60000 };
  if (r.ok) stStatus("arming cancelled");
}

// stTakeBackTick disarms a cancelled arm that reached the scope after all.
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-302
function stTakeBackTick() {
  const b = stTakeBack;
  if (!b) return;
  if (typeof shell !== "undefined" && shell.stale) { b.until = Date.now() + 60000; return; } // what the scope has shows once it is back
  if (Date.now() > b.until) { stTakeBack = null; return; }
  if (!st.serial_mode || statusAsked <= b.at || b.busy) return;
  // armed: with this page's match, read now, or with one set elsewhere since
  b.busy = true;
  fetch("/api/serial", within(STATUS_WAIT_MS)).then((r) => r.json()).then((j) => {
    if (stTakeBack !== b || !j || !j.ok) return;
    stTakeBack = null;
    if (stMatchSig(j.params || {}) !== b.sig) return;
    stOwn = false;
    return stSetArmed(false).then((r) => { if (r.ok) { stConfigError = ""; stStatus("arming cancelled"); } });
  }).catch(() => {}).finally(() => { b.busy = false; });
}

// serial is only tested on the real-time bands that flow through the trigger
// gate — envelope/roll/stream bypass it, so warn when armed on those.
// TRLC-LINKS: REQ-DSO-206
function stBandInactive() {
  return !!(st && (st.band === "envelope" || st.band === "roll" || st.stream));
}

// A message (arming cancelled, turn on decode) stays a few seconds over the
// live status, which would otherwise wipe it within a second; an error or
// this page's own arm or edit replaces it (stStatusHeld = 0).
let stStatusHeld = 0;

// TRLC-LINKS: REQ-DSO-206
function stStatus(msg) {
  if (!$("stStats")) return;
  if (msg !== undefined) { stStatusHeld = Date.now() + 3000; $("stStats").textContent = msg; return; }
  if (Date.now() < stStatusHeld && !stConfigError) return;
  if (stProtoNum() && stParams() === null) { $("stStats").textContent = "invalid hex in the match pattern" + (stArmed() ? " · previous settings remain armed" : ""); return; }
  if (stConfigError) { $("stStats").textContent = stConfigError + (stArmed() ? " Previous settings remain armed." : ""); return; }
  if (!stArmed()) { $("stStats").textContent = ""; return; }
  if (stBandInactive()) { $("stStats").textContent = "⚠ inactive on this band (env/roll/stream)"; return; }
  // The FPGA decides a serial trigger; "none: <why>" is an armed match it
  // cannot take yet (the levels still being learned, no matcher in the image).
  const backendName = (st && st.serial_backend) || "";
  if (backendName.startsWith("none: ")) { $("stStats").textContent = `armed · no hardware trigger yet: ${backendName.slice(6)}`; return; }
  const name = backendName.replace(/^hardware-/, "");
  const protocol = name.replace(/-sequence$/, "");
  const labels = {uart: "UART", i2c: "I²C", spi: "SPI", sent: "SENT", mil1553: "MIL-1553", usbls: "USB", manchester: "Manchester", can: "CAN", arinc429: "ARINC 429", flexray: "FlexRay"};
  const backend = /^hardware-/.test(backendName)
    ? `hardware ${labels[protocol] || protocol}${name.endsWith("-sequence") ? " sequence" : ""}` : "waiting for the scope";
  $("stStats").textContent = `armed · ${backend} · ${(st && st.serial_matches) || 0} matches`;
}

// called by the decode panel (updateDecodePanel) when the decode config changes,
// here or on the scope: disarm if decode was turned off. The bus itself (its
// protocol, lines, mode) the scope gives its armed trigger.
// TRLC-LINKS: REQ-DSO-206
function stOnDecodeChange() {
  if (!$("stArm")) return;
  if (stProtoNum() === 0) { ++stArmGeneration; if (stOwn && (stArmed() || stModePending === 1)) stDisarmLater(); stStatus(""); }
}
// stDisarmLater disarms once no Auto runs: Auto turns the decoding off while
// it looks for the bus, and a setting this page sent of itself would end it.
// TRLC-LINKS: REQ-DSO-206
function stDisarmLater() {
  if (scopeSweeps()) { setTimeout(stDisarmLater, 250); return; }
  if (stProtoNum() === 0 && stOwn && (stArmed() || stModePending === 1)) stSetArmed(false);
}
// stOnPageEdit sends a decoder setting edited on this page that the scope has
// no row for (UART word and parity, inverted inputs, the threshold, SENT's
// tick and nibbles) to a trigger this page armed.
// TRLC-LINKS: REQ-DSO-206
function stOnPageEdit() {
  if ($("stArm") && stProtoNum() && stArmed() && stOwn) stPush().catch(() => {});
}

// ==== wiring ====
// TRLC-LINKS: REQ-DSO-206
(function initSerialTrig() {
  if (!$("stArm")) return;
  stAdopt(); // the scope's stored match, armed or not
  let arming = 0, cancel = false, sent = false, armed = null; // the arm under way (its generation): a bus search and the config push take seconds
  // TRLC-LINKS: REQ-DSO-206
  $("stArm").onclick = async () => {
    // A click while an arm is under way cancels it, not starts an arm of its
    // own (two quick clicks would arm). One that decoding turned off has already
    // taken back only waits for its answer: this click is a new arm.
    if (arming && (cancel || arming === stArmGeneration)) { cancel = true; ++stArmGeneration; stStatus("arming cancelled"); return; }
    const on = !stArmed(), generation = ++stArmGeneration;
    if (on) { arming = generation; cancel = sent = false; armed = null; }
    try {
      // With decoding off, find the bus first (BUS's Trigger on bytes pane): a
      // serial trigger needs the decoder's protocol and settings.
      if (on && stProtoNum() === 0 && typeof decDetect === "function") {
        stStatus("detecting the bus…");
        await decDetect();
        if (generation !== stArmGeneration) return;
      }
      if (stProtoNum() === 0) { stStatus("turn on decode to arm a serial trigger"); return; }
      // Arming a match not edited here arms the scope's stored one (set on the
      // LCD or a phone, kept while disarmed), not "any byte" from the empty
      // field.
      if (on && !stOwn) await stAdopt();
      if (generation !== stArmGeneration) return;
      stOwn = on;
      if (on) {
        try { await stPush(); } catch { stStatusHeld = 0; stStatus(); return; } // install config BEFORE arming; abort on invalid/rejected
      }
      if (generation !== stArmGeneration || stProtoNum() === 0) return;
      if (on) sent = true;
      const r = await stSetArmed(on);
      if (on && arming === generation) armed = r;
      if (generation !== stArmGeneration) return;
      stStatusHeld = 0;
      stStatus();
    } finally {
      if (arming === generation) {
        arming = 0;
        // cancelled once the arm was on its way to the scope: take it back,
        // answered or not (an arm without an answer may still get there)
        const back = cancel && sent;
        cancel = false;
        if (back) await stCancelArm(armed);
      }
    }
  };
  for (const id of ["stAddr", "stRW", "stBytes"])
    // TRLC-LINKS: REQ-DSO-206
    $(id).onchange = () => { stOwn = true; if (stArmed()) stPush().catch(() => {}); stStatusHeld = 0; stStatus(); };
  $("dsClock").onchange = stSetClock;
})();

// resync + live status: the page follows the scope and sends nothing here.
setInterval(() => {
  if (!$("stArm") || !st || (typeof superseded !== "undefined" && superseded)) return;
  // the scope's trigger, armed or not: its settings, and its match unless
  // this page edited its own (set or cleared elsewhere - the LCD, a phone,
  // Default setup, AUTO - the field follows; armed, the strip's caption
  // names it too)
  if (!document.hidden) stAdopt();
  stTakeBackTick();
  // Ignore pre-command status polls until one asked for since the scope's answer
  // has the requested mode (an older one may have it from before the command);
  // one asked for well after the scope's answer is the scope's state, as asked or not.
  if (stModePending !== null) {
    if (stModeAckAt && statusAsked >= stModeAckAt && ((st.serial_mode || 0) === stModePending || statusAsked > stModeAckAt + 1500)) stModePending = null;
    else { stStatus(); return; }
  }
  // the scope's state, whatever this page decodes: armed on the scope or the
  // phone with this page's decode off it is still armed
  const late = st.serial_mode && stConfigError === ST_MODE_ERROR;
  if (late) stConfigError = ""; // the arm got there after all
  if (st.serial_mode && !stArmed()) { // engine armed, UI didn't know: not this page's, unless its own arm came late
    $("stArm").classList.add("on");
    if (!late) stOwn = false;
  }
  if (!st.serial_mode && stArmed()) { $("stArm").classList.remove("on"); stOwn = false; } // engine disarmed elsewhere
  if (stProtoNum() === 0) { if (stOwn && stArmed() && !scopeSweeps()) stSetArmed(false); stStatus(); return; }
  stStatus();
}, 1000);
