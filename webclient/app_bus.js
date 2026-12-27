// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_bus.js — the BUS workspace: entering it sends nothing to the scope (with
// decoding off the packet panel offers the Decoder and an explicit
// Auto-detect that warns it can change the timebase); the packet table lists
// the packets as hex plus a separate string column, marks those that the
// record cuts or that are read on a clipped trace, and holds still while
// the same messages repeat; a click zooms onto a packet; BUS again (or the
// pane's view switch) shows the eye diagram of the decoded line, then the
// scope's hardware stream of the bus. Classic script; shares app.js globals.
"use strict";

const busPk = new PacketList(200);
let busLive = [];           // the last capture's packets, cut ones included
let busSel = null;          // {i0, i1, n} of the packet zoomed onto, drawn on the trace ({stale} without a match)
let busSelId = null;        // the selected row's id: one row, though others repeat its content
let busRenderedV = -1, busDetecting = false;

// busListKey is the decoder settings and the timebase the packet list belongs
// to: a change (another protocol, rate, line or SPI mode; another timebase,
// whose records place the packets at other samples) starts it over, as the
// scope's list does, so no packet the old settings decoded is listed and no
// row keeps a place from another timebase (rows from a 500us/div record read
// times 0.4 of the true ones at 200us/div).
let busListKey = "";
let busGeom = null;         // {n, dt} of the record listed last
let busLater = false;       // a press held the list: it is written after it

// busSettings names what the decoder reads the bus with: other settings read
// another bus from the same record.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-278
function busSettings() { return [decKey(), dcfg.baud, dcfg.dataBaud, dcfg.bits, dcfg.cpol, dcfg.cpha, dcfg.msb, dcfg.layer, dcfg.layerAddr, dcfg.layerDir, dcfg.parity].join("|"); }

// busPackets are the packets of the decode r of the frame, each with its time
// (t, seconds from the trigger; NaN where the record has no time scale): a
// place is of one record only, its time stays true beside other records.
// TRLC-LINKS: REQ-DSO-214
function busPackets(r) {
  const n = frameLen(frame), dt = frameDtS(frame, n), edge = frame.edge_frac >= 0 ? frame.edge_frac * (n - 1) : 0;
  const ps = decodePackets(r, n);
  for (const p of ps) p.t = dt > 0 ? (p.i0 - edge) * dt : NaN;
  return ps;
}

// busOtherRecord reports that the frame is a record of another length or
// sample spacing than the one listed last (a Stop reads the whole memory):
// its packets are not the repeats of those listed.
// TRLC-LINKS: REQ-DSO-214
function busOtherRecord() {
  const was = busGeom, n = frameLen(frame), dt = frameDtS(frame, n);
  busGeom = { n, dt };
  return !!was && (Math.abs(n - was.n) > was.n / 100 || Math.abs(dt - was.dt) > was.dt / 100);
}

// busOnDecode runs after every decode (updateDecodeResults): group the result
// into packets and refresh the table when its content changed.
// TRLC-LINKS: REQ-DSO-214
function busOnDecode() {
  const key = busSettings() + "|" + (frame && frame.tdiv_s);
  if (key !== busListKey) {
    busListKey = key;
    if (busPk.rows.length) busPk.clear();
    busLive = [];
    busSel = null; busSelId = null; // the packet zoomed onto was one of them
  }
  if (dcfg.proto === "off") {
    if (busPk.rows.length) busPk.clear();
    busRenderTable();
    return;
  }
  const r = dcfg.result;
  if (!r || !r.ok || !frameLen(frame)) { busRenderTable(); return; }
  if (frozen && dcfg.reviewIdx < 0 && busSel) return; // a zoomed packet holds the list
  busLive = busPackets(r);
  if (dcfg.layer && typeof layerApply === "function") busLive = layerApply(dcfg.layer, r.proto, busLive, { addr: dcfg.layerAddr, dir: dcfg.layerDir });
  // the rows hold still while traffic repeats; a held record, and one of
  // another kind, is listed as it is
  const other = busOtherRecord(), still = frozen ? !busSel : !!st && !st.running;
  if (still || other) busPk.relist(busLive); else busPk.update(busLive);
  busRenderTable();
  if (typeof visOnDecode === "function") visOnDecode();
}

// busShownRows is what the packet table lists: the packets kept, or, when none
// is complete, the capture's packets cut by the record edges (partial),
// as the scope's list does - a serial trigger at a fast timebase holds no
// whole message, and an empty list hid the bytes the strip shows.
// TRLC-LINKS: REQ-DSO-214
function busShownRows(kept, live) {
  if (kept.length) return { rows: kept, partial: false };
  return { rows: (live || []).filter((p) => p.bytes && p.bytes.length), partial: true };
}
// End of busShownRows.

// busTokens: the serial-trigger pattern as match tokens (rows holding it are marked).
// TRLC-LINKS: REQ-DSO-214
function busTokens() { return ($("stBytes").value || "").trim().split(/[\s,]+/).filter(Boolean).map((t) => t.replace(/^0x/i, "")); }

// busStartText is a packet's start from the trigger.
// TRLC-LINKS: REQ-DSO-214
function busStartText(p) { return Number.isFinite(p.t) ? eng(p.t, "s", 3) : "—"; }

// busPreview reports that the frames shown are a part of the record: the
// scope sends the whole memory only when it is stopped.
// TRLC-LINKS: REQ-DSO-214
function busPreview() { return !frozen && !!st && !!st.running && st.band === "sram"; }

// busCovers is the stretch of the bus the rows are of: the whole record, the
// part of it shown while running, or a roll's longest stretch without a gap.
// TRLC-LINKS: REQ-DSO-214
function busCovers() {
  const n = frame ? frameLen(frame) : 0, all = n > 0 ? n * frameDtS(frame, n) : 0;
  if (!(all > 0)) return "";
  const [from, to] = capturedRange(frame, n);
  if (to - from < n) return " Rows are of the longest stretch without a gap, " + eng(all * (to - from) / n, "s", 3) + " of " + eng(all, "s", 3) + ".";
  return (busPreview() ? " Rows are of the " + eng(all, "s", 3) + " shown while running." : " Rows are of the whole record, " + eng(all, "s", 3) + ".");
}

// busNote is the line over the table: the lines that are clipped (clip), or what
// the rows are and what selecting one does.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-214, REQ-DSO-316
function busNote(shown, toks, clip) {
  const mark = toks.length ? " ◆ marks packets holding the trigger pattern." : "";
  if (dcfg.result && !dcfg.result.ok) return "";
  if (clip) return clip + " clipped: the bytes may be wrong. More V/div or another offset brings the trace into range.";
  if (shown.partial) return !shown.rows.length ? "" :
    "Cut by the record edges: no whole message in this capture. " + (busPreview() ? "Stop lists the packets of the whole record." : "A slower timebase shows them whole.") + mark;
  if (busSel && busSel.stale) return "The selected packet is not in the held frame: it is marked stale. Unfreeze clears the selection.";
  return (frozen ? "Select a packet to mark it on the plot. Unfreeze clears the selection." : "Select a packet to mark it on the plot: the page holds its frame (no Stop is sent).") + mark + busCovers();
}

// busRenderTable rebuilds the rows only when the list changed (new content or
// the match pattern): while traffic repeats no row moves, and only the times
// that changed are written.
// TRLC-LINKS: REQ-DSO-214
function busRenderTable() {
  const off = dcfg.proto === "off";
  // this runs after every decode: the frame around the rows is written only
  // when it changes
  const empty = $("pkEmpty"), table = $("pktable");
  if (empty.hidden !== !off) empty.hidden = !off;
  if (table.hidden !== off) table.hidden = off;
  const r = dcfg.result;
  if (off) { $("pkNote").textContent = ""; busRenderedV = -1; $("pkBody").innerHTML = ""; return; }
  const toks = busTokens();
  const shown = busShownRows(busPk.rows, busLive);
  const layer = dcfg.layer && typeof LAYERS !== "undefined" ? (LAYERS.find((l) => l[0] === dcfg.layer) || [])[1] : "";
  const strHead = $("pkStrHead");
  if (strHead.textContent !== (layer || "Text")) strHead.textContent = layer || "Text";
  // TRLC-LINKS: REQ-DSO-214, REQ-DSO-241
  const cell = (p, str) => (layer ? `<td class="str${p.noteErr ? " bad" : ""}" title="${escHTML(p.note || "")}">${escHTML(p.note || "")}</td>` : `<td class="str" title="${escHTML(str)}">${escHTML(str)}</td>`);
  const clip = busClipped();
  const sig = busPk.version + "|" + clip + "|" + toks.join(" ") + "|" + layer + "|" + (r && !r.ok ? r.error : "") +
    (shown.partial ? "|" + busPreview() + "|" + shown.rows.map((p) => pkHex(p)).join("/") : "") + (layer ? "|" + shown.rows.map((p) => p.note + (p.noteErr ? "!" : "")).join("/") : "");
  const tb = $("pkBody"), note = busNote(shown, toks, clip);
  if ($("pkNote").textContent !== note) $("pkNote").textContent = note;
  if (sig === busRenderedV) {
    if (r && r.ok) shown.rows.forEach((p, i) => {
      const cell = tb.rows[i] && tb.rows[i].cells[1], t = busStartText(p);
      if (cell && cell.textContent !== t) cell.textContent = t;
    });
    return;
  }
  if (pressedIn(tb)) { // after the press: a stopped scope sends no other capture to write it with
    if (!busLater) { busLater = true; setTimeout(() => { busLater = false; busRenderTable(); }, 300); }
    return;
  }
  busRenderedV = sig;
  const focusId = document.activeElement && document.activeElement.parentElement === tb ? document.activeElement.dataset.id : null;
  if (r && !r.ok) {
    tb.innerHTML = `<tr><td class="e" colspan="6">${escHTML(r.error || "no decode")} — adjust the decoder or the timebase.</td></tr>`;
    return;
  }
  let html = "", anyAddr = false;
  if (shown.partial) {
    shown.rows.forEach((p, i) => {
      const t = busStartText(p);
      const addr = pkAddrText(r && r.proto, p);
      const hex = pkHex(p), hit = toks.length && pkMatch(p, toks);
      if (addr) anyAddr = true;
      html += `<tr class="cut${hit ? " hit" : ""}" title="Cut by the record edges"><td class="n">${pkNum(i)}${hit ? " ◆" : ""}</td><td>${t}</td><td class="addr">${addr}</td>` +
        `<td class="hex${pkBytesBad(p) ? " bad" : ""}">${escHTML(hex)}</td>${cell(p, pkString(p))}<td class="stat">Cut</td></tr>`;
    });
  }
  busPk.rows.forEach((p, i) => {
    const t = busStartText(p);
    const addr = pkAddrText(r && r.proto, p);
    const hex = pkHex(p), str = pkString(p), hit = toks.length && pkMatch(p, toks);
    if (addr) anyAddr = true;
    const cut = p.complete === false;
    const sel = busSelId === p.id, stale = sel && busSel && busSel.stale;
    html += `<tr data-i="${i}" data-id="${p.id}" tabindex="0" aria-selected="${sel}" class="${sel ? "is-sel" : ""}${cut ? " cut" : ""}${stale ? " is-stale" : ""}${hit ? " hit" : ""}" title="Select: the page holds this frame and marks the packet on the plot (Enter)">` +
      `<td class="n">${pkNum(i)}${hit ? " ◆" : ""}</td><td>${t}</td><td class="addr">${addr}</td>` +
      `<td class="hex${pkBytesBad(p) ? " bad" : ""}" title="${escHTML(hex)}">${escHTML(hex) || "(no data bytes)"}</td>` +
      `${cell(p, str)}<td class="stat${pkBad(p) ? " bad" : cut || clip ? " doubt" : ""}">${stale ? "Stale" : pkBad(p) ? "Error" : cut ? "Cut" : clip ? "Clipped" : "OK"}</td></tr>`;
  });
  if (!shown.rows.length) html = `<tr><td class="e" colspan="6">${busPreview() ? "No packet in the part of the record shown while running. Stop lists the packets of the whole record." : "No packet in this capture. A slower timebase shows more of the bus."}</td></tr>`;
  tb.innerHTML = html;
  busPacketPanel();
  table.classList.toggle("no-addr", !anyAddr);
  if (focusId) { const row = tb.querySelector(`tr[data-id="${focusId}"]`); if (row) row.focus({ preventScroll: true }); }
}

// busClipped names the lines the bus is read on that stand at the converter's
// end in this frame ("CH1", "" none), as the scope's list does.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-214
function busClipped() {
  const p = dcfg.proto;
  const lines = p === "i2c" ? [dcfg.scl, dcfg.sda] : p === "spi" || DEC_CLOCKED.includes(p) || DEC_PHYS_TWO[p] ? [dcfg.clk, dcfg.data] : [dcfg.line];
  return lines.filter((ch) => { const m = frame && frame["m" + ch]; return !!m && (m.clip_low || m.clip_high); }).map((ch) => "CH" + ch).join(" and ");
}

// pkNum is a packet's number as the table shows it: two digits at least.
// TRLC-LINKS: REQ-DSO-214
function pkNum(i) { return String(i + 1).padStart(2, "0"); }

// TRLC-LINKS: REQ-DSO-214
function escHTML(s) { return String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;"); }

// busZoom selects a packet: the page holds its frame (Freeze: this page
// only, no Stop is sent to the scope), the held capture is decoded again and
// the packet with the same content nearest the row is framed and marked on
// the plot. A row whose packet is not in the held frame is
// flagged stale and nothing else is selected in its place.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
function busZoom(i) {
  const row = busPk.select(i);
  if (!row || !frameLen(frame)) return;
  busSelId = row.id;
  if (!frozen) {
    frozen = true; $("freeze").classList.add("on"); refreshAria();
    toast("The page holds this frame so the packet stays put (the scope keeps running). Unfreeze (Z) clears the selection.");
  }
  const at = row.t; // the list is made again from the held frame
  computeDecode();
  const n = frameLen(frame);
  const cands = busPackets(dcfg.result).filter((p) => pkRowKey(p) === row.key);
  if (!cands.length) {
    busSel = { stale: true, n };
    busRenderedV = -1; busRenderTable();
    toast("That packet is not in the held frame: the selection is marked stale.", "warn");
    redraw();
    return;
  }
  let p = cands[0];
  for (const c of cands) if (Math.abs(c.t - at) < Math.abs(p.t - at)) p = c;
  const a = p.i0 / (n - 1), b = p.i1 / (n - 1), pad = Math.max((b - a) * 0.15, 8 / n);
  view.win.a = a - pad; view.win.b = b + pad; view.vwin.a = 0; view.vwin.b = 1;
  userZoomed = true;
  busSel = { i0: p.i0, i1: p.i1, n };
  busPk.relist(busLive); // the held frame's packets, in time order
  const held = busPk.rows.find((r) => r.i0 === p.i0 && r.key === row.key);
  if (held) busSelId = held.id;
  busRenderedV = -1; busRenderTable();
  clearPersist(); redraw();
}

// busZoomRow selects a table row's packet. The list may have moved on since the
// row was made: the packet is found by its id, not by its place.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
function busZoomRow(tr) {
  const i = busPk.rows.findIndex((p) => String(p.id) === tr.dataset.id);
  if (i >= 0) busZoom(i);
  else { busRenderedV = -1; busRenderTable(); toast("That packet has left the list.", "warn"); }
}

// busPacketPanel is the inspector's panel of the selected packet: its number,
// start from the trigger, length and bytes. Away while nothing is selected.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
function busPacketPanel() {
  const pane = $("p-packet"), k = busPk.rows.findIndex((p) => p.id === busSelId), on = !!busSel && k >= 0;
  if (pane.hidden === on) pane.hidden = !on;
  if (!on) return;
  const p = busPk.rows[k], n = busSel.n, dt = frameDtS(frame, n), edge = frame.edge_frac >= 0 ? frame.edge_frac * (n - 1) : 0;
  shellText($("pkSelTitle"), "Packet " + pkNum(k));
  shellText($("pkSelSub"), busSel.stale ? "Stale" : "Selected");
  shellText($("pkSelStart"), busSel.stale || !(dt > 0) ? "—" : eng((busSel.i0 - edge) * dt, "s", 4));
  shellText($("pkSelLen"), busSel.stale || !(dt > 0) ? "—" : eng((busSel.i1 - busSel.i0) * dt, "s", 4));
  shellText($("pkSelData"), (pkHex(p) || "—") + " hex" + (pkString(p) ? " · " + pkString(p) : ""));
}

// busDrawSel outlines the selected packet on the decode strip and shades its
// time on the plot (called by drawDecode).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
function busDrawSel(g, bandY, bandH) {
  if (!busSel || busSel.stale || !frameLen(frame) || frameLen(frame) !== busSel.n) return;
  const x0 = xForCol(busSel.i0, busSel.n), x1 = xForCol(busSel.i1, busSel.n);
  if (x1 < 0 || x0 > CW) return;
  g.fillStyle = hexA(ink("accent"), .14); g.fillRect(x0, 0, Math.max(dpr, x1 - x0), bandY - 4 * dpr);
  g.strokeStyle = FFTCUR; g.lineWidth = 2 * dpr;
  g.strokeRect(x0 - 2 * dpr, bandY - 4 * dpr, Math.max(4 * dpr, x1 - x0 + 4 * dpr), bandH + 8 * dpr);
  g.lineWidth = dpr;
}

$("pkBody").addEventListener("click", (ev) => {
  const tr = ev.target.closest("tr[data-i]");
  if (tr) busZoomRow(tr);
});
$("pkBody").addEventListener("keydown", (ev) => {
  const tr = ev.target.closest("tr[data-i]");
  if (!tr) return;
  if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); ev.stopPropagation(); busZoomRow(tr); }
  else if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
    const nx = ev.key === "ArrowDown" ? tr.nextElementSibling : tr.previousElementSibling;
    if (nx && nx.tabIndex === 0) { ev.preventDefault(); nx.focus(); }
  }
});
// Unfreezing clears the packet selection; the decoder settings stay.
$("freeze").addEventListener("click", () => { if (!frozen) busUnselect(); busRenderTable(); });
// TRLC-LINKS: REQ-DSO-316
function busUnselect() {
  if (!busSel && busPk.selKey === null) return;
  busSel = null; busPk.selKey = null; busSelId = null; busRenderedV = -1; busRenderTable(); redraw();
}

// busStreamOk reports whether the scope can stream its bus (caps feature
// "streamer"); busStreamNA says why not in the Stream view, where the
// operator looks for it, while packet decoding stays available.
// TRLC-LINKS: REQ-DSO-313
function busStreamOk() { return feature("streamer").ok !== false; }
// TRLC-LINKS: REQ-DSO-313
function busStreamNA() {
  const ok = busStreamOk(), na = $("streamNA"), why = feature("streamer").why || "this scope has no gap-free stream";
  const t = ok ? "" : "BUS Stream is unavailable on this scope: " + why + ". Packets, the log, the eye and the visual view remain available.";
  if (na.textContent !== t) na.textContent = t;
  na.hidden = ok;
  for (const id of ["streamStops", "streamWebDec"]) { const r = $(id) && $(id).closest(".r"); if (r) r.hidden = !ok; }
  const b = document.querySelector('#busView > button[data-value="stream"]');
  if (b) { b.classList.toggle("na", !ok); b.title = ok ? "The scope streams the bus in hardware" : "Unavailable: " + why; }
}
if (typeof CAPS_HOOKS !== "undefined") CAPS_HOOKS.push(busStreamNA);

// ---- views: packets / log / eye / stream ----------------------------------------
// The Stream view is the scope's: choosing it puts the scope's BUS on its
// Stream view (the BUS sheet's Stream row), which streams the bus, and another
// view here takes the scope back to its packets. byScope: the scope's view
// changed and the page follows it (nothing is sent back).
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-215, REQ-DSO-228
function busSetView(v, byScope) {
  const was = ws.busView;
  ws.busView = v;
  $("busView").value = v;
  for (const el of document.querySelectorAll("#p-packets .bview")) el.hidden = el.dataset.view !== v;
  $("pkTitle").textContent = { packets: "Packets", log: "Decode log", eye: "Eye diagram", stream: "Stream", visual: "Visual" }[v];
  if (v === "eye") busEyeOn(); else busEyeOff();
  if (v !== "visual") busAudioOff();
  busRoom(v === "eye" || v === "visual");
  if (v === "packets") { busRenderedV = -1; busRenderTable(); }
  if (v === "visual" && typeof visDraw === "function") {
    if (!vis.s || vis.proto !== dcfg.proto) visReset();
    // a bus the scope streams gap-free is followed whole (every note, key, step,
    // frame), unless Gap-free was turned off here
    if (visStreamed(dcfg.proto) && vis.gapless !== false && !busScopeStreaming()) { vis.autoStream = true; visAskStream(true); }
    visSide(true); setTimeout(() => visDraw(true), 30);
  }
  if (!byScope && v === "stream" && busStreamOk()) busAskStream(true);
  busStreamNA();
  // the Stream view and the Visual view of a bus it reads byte for byte follow
  // the scope's stream: going between them keeps it, leaving them ends it
  // TRLC-LINKS: REQ-DSO-228, REQ-DSO-278
  const follows = (x) => x === "stream" || (x === "visual" && typeof visStreamed === "function" && visStreamed(dcfg.proto));
  if (!byScope && follows(was) && !follows(v) && (was === "stream" || busScopeStreaming())) busAskStream(false);
  busScopeStream();
}

// busAskStream puts the scope on its Stream view or back on its packets. Until
// the scope answered and the status shows it there (or 5 s pass after the
// answer), a status from before is not the scope's view changing.
// TRLC-LINKS: REQ-DSO-228
function busAskStream(on) {
  const ask = busStreamAsk = { on, busy: true, until: Date.now() + 5000 };
  busScopeWas = on;
  pageStream(on).finally(() => { ask.busy = false; ask.until = Date.now() + 5000; });
}

// busScopeStreaming reports the scope's BUS on its Stream view.
// TRLC-LINKS: REQ-DSO-228
function busScopeStreaming() {
  const p = st && st.panel;
  return !!(p && p.WorkspaceID === "bus" && p.View === "Stream");
}
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-215
$("busView").onchange = () => { if (ws.cur !== "bus") setWs("bus"); busSetView($("busView").value); };

// busRoom gives the eye and the Visual view room: the lower pane grows to at
// least half the column while one is shown and returns to its size after.
// TRLC-LINKS: REQ-DSO-215, REQ-DSO-278
function busRoom(room) {
  lowerRoom("p-packets", room, 0.55);
}

// The eye folds the decoded data line: arm it on that channel when the eye view
// opens (as BUS again does on the scope) and stop it when the view closes, so the
// raw feed it leases is released.
// TRLC-LINKS: REQ-DSO-215
function busEyeOn() {
  const p = dcfg.proto;
  const ch = p === "spi" || DEC_CLOCKED.includes(p) ? dcfg.data : p === "i2c" ? dcfg.sda : p !== "off" ? dcfg.line : +$("ejCh").value;
  if (ej.armed && ej.ch && ej.ch !== ch) ejStop("channel changed");
  $("ejCh").value = String(chanNums().includes(ch) ? ch : 1);
  if (!ej.armed) $("ejArm").click();
  setTimeout(() => ejRender(true), 60);
}
// TRLC-LINKS: REQ-DSO-215
function busEyeOff() { ej.optStop = true; if (ej.armed) ejStop("eye view closed"); }

// busAudioOff ends Visual's digital audio when its view is left: it has its Play
// and Live there, and the timebase it borrowed is the scope's again.
// TRLC-LINKS: REQ-DSO-280
function busAudioOff() { if (typeof vis !== "undefined" && vis.audio.on) visAudioOff(); }

// ---- detection -------------------------------------------------------------------
// BUS decodes the bus the scope decodes (the page follows the scope's decoder
// settings: decFollowScope). Entering BUS sends nothing: with decode off the
// packet panel offers the manual route (the Decoder panel) and an explicit
// Auto-detect, which asks the scope's Auto to find the bus and warns that it
// can change the timebase.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
async function busDetect(onEntry) {
  if (busDetecting) return;
  busDetecting = true;
  let found = false;
  try {
    // the scope decodes a bus already (a status not yet followed): take it,
    // never detect again over it (that could step the scope's timebase)
    const scope = decScopeSettings(st && st.panel && st.panel.Display);
    if (onEntry && scope && scope.proto !== "off") { decScopeSig = ""; decFollowScope(); return; }
    found = await decDetect();
  } finally { busDetecting = false; }
  if (typeof wsDots === "function") wsDots(); // the tab's dot with the notice
  const note = $("decDetectMsg").textContent;
  if (found) toast("BUS: " + note + " — decoding is on" + (onEntry ? " (it stays on in the other workspaces)" : ""));
  else toast("BUS: " + (note || "no bus detected — choose a protocol in the Decoder pane"), "warn");
  busRenderTable();
}
// TRLC-LINKS: REQ-DSO-214
$("pkDetect").onclick = () => busDetect(false);

// busResume is the BUS view to show again, its stream asked for, when the
// page comes back to BUS ("" none).
let busResume = "";
WS_HOOKS.push({
  // TRLC-LINKS: REQ-DSO-214
  enter(id) {
    if (id !== "bus") return;
    // the bus decoded, when one is, is kept (and a scope streaming is not
    // stopped); entering BUS issues no detection command (REQ-DSO-214)
    if (ws.busView === "eye") busEyeOn();
    busRenderedV = -1; busRenderTable();
    // back on BUS: the view that followed the scope's stream asks for it again
    if (busResume) { const v = busResume; busResume = ""; busSetView(v); }
  },
  // TRLC-LINKS: REQ-DSO-214, REQ-DSO-228
  leave(prev) {
    if (prev !== "bus") return;
    busEyeOff();
    busAudioOff();
    // a stream this page asked for is given back while it shows another
    // workspace: the scope captures for it again (kept, SCOPE stood still)
    if ((ws.busView === "stream" || ws.busView === "visual") && pageStreamHeld) {
      busResume = ws.busView;
      busStreamAsk = { on: false, until: Date.now() + 5000 };
      busScopeWas = false;
      pageStreamRelease();
    }
  },
});


// ---- the scope's own stream ----------------------------------------------------------
// While the scope streams its bus in hardware (its BUS Stream view, entered on
// the scope, the phone or here) the Stream view shows it: its status and newest
// transcript lines as the LCD's list writes them. The page follows the scope:
// the scope entering its Stream view shows this one, leaving it the packets.
let busStreamBusy = false, busScopeWas = false, busStreamAsk = null;
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
async function busScopeStream() {
  const on = busScopeStreaming();
  if (busStreamAsk && !busStreamAsk.busy && (on === busStreamAsk.on || Date.now() > busStreamAsk.until)) busStreamAsk = null;
  if (!busStreamAsk && on !== busScopeWas) {
    busScopeWas = on;
    // the Visual view follows the scope's stream itself: it stays
    if (on && ws.busView !== "stream" && ws.busView !== "visual") busSetView("stream", true);
    else if (!on && ws.busView === "stream") busSetView("packets", true);
  }
  const d = st && st.panel && st.panel.Display;
  $("streamEmpty").hidden = !(ws.busView === "stream" && busStreamOk() && d && d.DecProto === 0 && !d.DecDetecting);
  const s = st && st.stream, box = $("scopeStream");
  if (!s || !s.state) { if (!box.hidden) { box.hidden = true; $("scopeStreamText").textContent = ""; } return; }
  box.hidden = false;
  const head = "On the scope: " + s.state + " · " + scopeText(s.label) + " · " + s.units + " units" + (s.units_per_s > 0 ? " · " + eng(s.units_per_s, "/s", 3) : "") +
    " · err " + s.errors + (s.errors && s.checked ? " of " + s.checked + " " + s.checked_as : "") + " · lost " + s.lost + (s.mode ? " · " + s.mode : "") + (s.err ? " · " + s.err : "") + (s.note ? " · " + s.note : "");
  if ($("scopeStreamHead").textContent !== head) $("scopeStreamHead").textContent = head;
  if (ws.cur !== "bus" || busStreamBusy || document.hidden) return;
  busStreamBusy = true;
  try {
    const r = await fetch("/api/stream/window?rows=12", within(STATUS_WAIT_MS));
    if (r.ok) {
      const p = await r.json(), t = [p.Header, ...(p.Lines || [])].join("\n");
      if ($("scopeStreamText").textContent !== t) $("scopeStreamText").textContent = t;
    }
  } catch (e) { /* the next tick reads again */ } finally { busStreamBusy = false; }
}
setInterval(busScopeStream, 500);
// TRLC-LINKS: REQ-DSO-228
$("streamStops").onchange = () => sheetSet("bus.stream_trigger", +$("streamStops").value);
// TRLC-LINKS: REQ-DSO-228
$("streamDetect").onclick = () => busDetect(false);

// ---- trigger on bytes --------------------------------------------------------------
// TRLC-LINKS: REQ-DSO-206
function busInsert(tok) {
  const el = $("stBytes"), v = el.value.trim();
  el.value = (v ? v + " " : "") + tok;
  el.dispatchEvent(new Event("change", { bubbles: true }));
  busRenderedV = -1; busRenderTable();
}
// TRLC-LINKS: REQ-DSO-206
$("stInsAny").onclick = () => busInsert("??");
// TRLC-LINKS: REQ-DSO-206
$("stInsErr").onclick = () => busInsert("ERR");
// TRLC-LINKS: REQ-DSO-206
$("stClear").onclick = () => { $("stBytes").value = ""; $("stBytes").dispatchEvent(new Event("change", { bubbles: true })); busRenderedV = -1; busRenderTable(); };
// Enter in the match field arms the trigger (detecting the bus first when decoding is off).
$("stBytes").addEventListener("keydown", (ev) => {
  if (ev.key !== "Enter") return;
  ev.preventDefault();
  if (!stArmed()) $("stArm").click(); else $("stBytes").dispatchEvent(new Event("change", { bubbles: true }));
});
$("stBytes").addEventListener("input", () => { busRenderedV = -1; busRenderTable(); });

// busSummary: one line saying what the serial trigger does now (and why it cannot fire).
// TRLC-LINKS: REQ-DSO-206
function busSummary() {
  const el = $("stSum");
  const armed = stArmed(), pat = $("stBytes").value.trim() || "any unit";
  // the transactions an I2C trigger takes: the fields are the scope's while it is armed there
  const addr = $("stAddr").value.trim(), dir = { 0: " write", 1: " read" }[$("stRW").value] || "";
  const i2c = dcfg.proto === "i2c" || dcfg.proto === "off" && stScopeProto === 2;
  const at = !i2c || !addr && !dir ? "" : addr ? " in a" + (dir || " transfer") + (dir === " read" ? " from 0x" : " to 0x") + addr.replace(/^0x/i, "").toUpperCase() : " in a" + dir;
  let cls = "tsum", txt;
  const scopeProto = ["", "UART", "I²C", "SPI", "Manchester", "SENT", "CAN", "MIL-1553", "ARINC 429", "USB", "FlexRay",
    "LIN", "DMX512", "MIDI", "Modbus RTU", "1-Wire", "WS281x", "DHT", "HDMI-CEC", "J1850 VPW", "IR NEC", "IR Sony", "IR RC-5",
    "IR RC-6", "DALI", "USB PD", "S/PDIF", "PS/2", "SWD", "MDIO", "Wiegand", "Quadrature", "Stepper", "PWM", "RC encode", "OOK",
    "Miller", "Morse", "DCF77", "EM4100", "EM4305", "T55xx", "SWIM", "SDQ", "PJON", "DSI", "Qi", "SD card", "PDI", "cJTAG", "Maple",
    "Caliper", "IR multi"][stScopeProto] || "";
  if (!armed) txt = "Not armed — the trigger is " + trigTypeLabel((st && st.trig && st.trig.type) || ["edge", "pulse", "slope", "video"][(st && st.trig_type) || 0] || "edge") + " on " + chanName(((st && st.trig_source) || 0) + 1) + ".";
  else if (dcfg.proto === "off" && !stOwn && scopeProto) { cls += " is-on"; txt = "Armed on the scope: triggering on " + pat + at + " in its " + scopeProto + " decode (decode here to list the packets)."; }
  else if (dcfg.proto === "off") { cls += " is-warn"; txt = "Armed, but decoding is off — choose a protocol."; }
  else if (stBandInactive()) { cls += " is-warn"; txt = "Armed, but inactive on this band (envelope, roll or stream)."; }
  else { cls += " is-on"; txt = "Armed: triggering on " + pat + at + " in the " + $("decProto").selectedOptions[0].textContent + " decode."; }
  if (el.className !== cls) el.className = cls;
  if (el.textContent !== txt) el.textContent = txt;
  // the same state, briefly, in SCOPE's trigger pane
  const note = $("serialNote");
  note.hidden = !armed;
  if (armed) note.textContent = "Serial trigger armed on " + pat + " — edit it in BUS (Alt+2).";
}

// TRLC-LINKS: REQ-DSO-214
function busStatusLine() {
  const p = dcfg.proto, r = dcfg.result;
  let t = "Off";
  if (p !== "off") {
    const line = $("decLine").selectedOptions[0];
    t = $("decProto").selectedOptions[0].textContent;
    if (r && !r.ok) t += " · " + (r.error || "no decode");
    else if (p === "uart" && line) t = line.textContent + " · " + $("decBaud").value + " baud · " + $("decBits").value + ({ even: "E", odd: "O" }[$("decParity").value] || "N") + "1";
    else if (r && r.meta && (r.meta.baud || r.meta.bitrate)) t += " · " + Math.round(r.meta.baud || r.meta.bitrate) + " baud";
  }
  shellText($("pkSubT"), t);
  const d = p === "off" ? "Off" : $("decProto").selectedOptions[0].textContent;
  if ($("decSub").textContent !== d) $("decSub").textContent = d;
}
setInterval(() => { busSummary(); busStatusLine(); }, 500);
