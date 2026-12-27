// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_zonemask.js — zone-trigger + mask editor UI (classic script; shares app.js globals).

// --- coordinate transforms (display point <-> edge-anchored zone coords) ---
"use strict";
// TRLC-LINKS: REQ-DSO-014
function zmPointToZone(p, n) { // p = ptToNorm point -> {dtS, v}, volts on channel n's trace as drawn
  if (!frame || !frame.cols || !(frame.col_span_s > 0)) return null;
  const cols = frame.cols;
  const frac = view.win.a + p.x * (view.win.b - view.win.a);
  const c = frac * (cols - 1);
  const edgeCol = frame.edge_frac >= 0 ? frame.edge_frac * cols : cols / 2;
  return { dtS: (c - edgeCol) * (frame.col_span_s / cols), v: (chanCode(n, codeAtY(p.y, chanZoom(n))) - 128) * zmVpc(n) - zmOff(n) };
}

// zmVpc and zmOff are channel n's volts a code and offset in the frame shown,
// zmCode the code that reads v volts there.
// TRLC-LINKS: REQ-DSO-014
function zmVpc(n) { return frame["vpc" + n] > 0 ? frame["vpc" + n] : 1 / 25; }
// TRLC-LINKS: REQ-DSO-014
function zmOff(n) { return frame["off" + n + "_v"] || 0; }
// TRLC-LINKS: REQ-DSO-014
function zmCode(n, v) { return 128 + (v + zmOff(n)) / zmVpc(n); }
// zmProbe is channel n's probe factor over the one x was made with: another
// factor multiplies the volts of the signal, and of what was drawn on it.
// TRLC-LINKS: REQ-DSO-014
function zmProbe(n, x) { return x.probe > 0 ? (chanDisp("probe" + n) || 1) / x.probe : 1; }

// TRLC-LINKS: REQ-DSO-014
function zmZoneToRect(z) { // zone -> on-screen rect {x0,x1,y0,y1} in px, or null
  if (!frame || !frame.cols || !(frame.col_span_s > 0)) return null;
  const cols = frame.cols;
  const edgeCol = frame.edge_frac >= 0 ? frame.edge_frac * cols : cols / 2;
  const spc = frame.col_span_s / cols;
  const span = view.win.b - view.win.a || 1;
  const n = (z.ch || 0) + 1, k = zmProbe(n, z);
  const ya = yFor(chanCode(n, zmCode(n, z.v_hi * k)), chanZoom(n)), yb = yFor(chanCode(n, zmCode(n, z.v_lo * k)), chanZoom(n));
  // TRLC-LINKS: REQ-DSO-014
  const xOf = dt => ((edgeCol + dt / spc) / (cols - 1) - view.win.a) / span * CW;
  return {
    x0: xOf(Math.min(z.dt_lo_s, z.dt_hi_s)), x1: xOf(Math.max(z.dt_lo_s, z.dt_hi_s)),
    y0: Math.min(ya, yb), y1: Math.max(ya, yb),
  };
}

// zmMaskRows is the screen y of each of mask m's codes on channel n's trace: at
// their volts. The ends of the codes test nothing and stay there.
// TRLC-LINKS: REQ-DSO-014
function zmMaskRows(m, n) {
  const out = new Float64Array(256), k = zmProbe(n, m);
  for (let c = 0; c < 256; c++) {
    const code = m.vpc > 0 && c > 0 && c < 255 ? zmCode(n, ((c - 128) * m.vpc - m.off) * k) : c;
    out[c] = yFor(chanCode(n, code), chanZoom(n));
  }
  return out;
}

// --- overlay rendering (called from redraw) ---
// TRLC-LINKS: REQ-DSO-014
function drawZones(g) {
  if (view.mode !== "YT") return;
  for (const z of zm.zones) {
    const r = zmZoneToRect(z);
    if (!r) continue;
    g.fillStyle = hexA(z.avoid ? ink("dec-bad", "#f05050") : ink("dec-good", "#50dc78"), 0.13);
    g.strokeStyle = hexA(z.avoid ? ink("dec-bad", "#f05050") : ink("dec-good", "#50dc78"), 0.6);
    g.fillRect(r.x0, r.y0, r.x1 - r.x0, r.y1 - r.y0);
    g.strokeRect(r.x0, r.y0, r.x1 - r.x0, r.y1 - r.y0);
  }
  if (zm.drawArmed && zm.drawA && zm.drawB) { // live preview while dragging
    const x0 = Math.min(zm.drawA.x, zm.drawB.x) * CW, x1 = Math.max(zm.drawA.x, zm.drawB.x) * CW;
    const y0 = Math.min(zm.drawA.y, zm.drawB.y) * CH, y1 = Math.max(zm.drawA.y, zm.drawB.y) * CH;
    g.setLineDash([4, 4]);
    g.strokeStyle = hexA(ink("dec-good", "#50dc78"), 0.9);
    g.strokeRect(x0, y0, x1 - x0, y1 - y0);
    g.setLineDash([]);
  }
  // Map sample-based masks through trigger-relative time, including deep
  // records and display envelopes with a different number of columns.
  const mg = zm.mask && zm.mask.geometry;
  const maskVisible = zm.mask && frame && (mg
    ? mg.tdiv_s === frame.tdiv_s && mg.sample_s > 0 && frame.col_span_s > 0 && frame.edge_frac >= 0
    : frame.win_frac === 1 && st && (frame.win_cols || st.win_cols) === zm.mask.win);
  if (maskVisible) {
    const mc = (zm.mask.ch || 0) + 1, win = zm.mask.win, span = view.win.b - view.win.a || 1;
    // the mask sample under each drawn column, once for both envelopes
    const js = new Float64Array((CW + 1) >> 1);
    for (let x = 0, k = 0; x < CW; x += 2, k++) {
      const fr = view.win.a + (x / CW) * span;
      const dt = mg ? (fr * (frame.cols - 1) - frame.edge_frac * frame.cols) * frame.col_span_s / frame.cols : 0;
      js[k] = Math.round(mg ? dt / mg.sample_s + zm.mask.posFrac * win : fr * (win - 1));
    }
    const at = zmMaskRows(zm.mask, mc);
    g.strokeStyle = hexA(ink("warn", "#f2a63b"), 0.55);
    for (const env of [zm.mask.lo, zm.mask.hi]) {
      g.beginPath();
      let started = false;
      for (let x = 0, k = 0; x < CW; x += 2, k++) {
        const j = js[k];
        if (j < 0 || j >= win) { started = false; continue; }
        const y = at[env[j]];
        if (!started) { g.moveTo(x, y); started = true; } else g.lineTo(x, y);
      }
      g.stroke();
    }
  }
  if (zm.failMark && frame) { // violation marker on a gallery frame
    const span = view.win.b - view.win.a || 1;
    const x = (zm.failMark.frac - view.win.a) / span * CW;
    const n = zm.failMark.ch + 1, y = yFor(chanCode(n, zm.failMark.code), chanZoom(n));
    g.strokeStyle = ink("dec-bad", "#f05050");
    g.lineWidth = 2 * dpr;
    g.beginPath(); g.arc(x, y, 9 * dpr, 0, 2 * Math.PI); g.stroke();
    g.lineWidth = dpr;
  }
}

// Zone/mask test RAW capture codes; AC/GND coupling is a display-only
// transform here, so what the user sees would not be what is tested.
// Refuse to create misaligned artifacts (review finding).
// TRLC-LINKS: REQ-DSO-014
function zmCplOK(ch) {
  const cpl = st && st["cpl" + (ch + 1)];
  if (cpl) {
    zmStatus("zone/mask test the RAW capture — set CH" + (ch + 1) + " coupling to DC first");
    return false;
  }
  return true;
}

// TRLC-LINKS: REQ-DSO-014
function zmPointerDown(p) { // true = consumed
  if (!zm.drawArmed || view.mode !== "YT") return false;
  zm.drawA = p; zm.drawB = p;
  return true;
}

// TRLC-LINKS: REQ-DSO-014
function zmPointerMove(p) {
  if (!zm.drawArmed || !zm.drawA) return false;
  zm.drawB = p;
  redraw();
  return true;
}

// TRLC-LINKS: REQ-DSO-014
function zmPointerUp() {
  if (!zm.drawArmed || !zm.drawA || !zm.drawB) return false;
  const ch = +$("zmCh").value || 0, a = zmPointToZone(zm.drawA, ch + 1), b = zmPointToZone(zm.drawB, ch + 1);
  zm.drawArmed = false;
  $("zmDraw").classList.remove("on");
  zm.drawA = zm.drawB = null;
  if (a && b && Math.abs(a.dtS - b.dtS) > 0) {
    const z = {
      dt_lo_s: Math.min(a.dtS, b.dtS), dt_hi_s: Math.max(a.dtS, b.dtS),
      v_lo: Math.min(a.v, b.v), v_hi: Math.max(a.v, b.v),
      avoid: false, ch, probe: chanDisp("probe" + (ch + 1)) || 1,
    };
    zm.zones.push(z);
    zmPushZones();
  }
  redraw();
  return true;
}

// zmShown is zone z with its levels as the scope shows and takes them, with the
// invert they are shown under: the scope may have turned the channel over since.
// This page keeps them as the record has them (zmOfRecord), whichever way up
// the channel is drawn.
// TRLC-LINKS: REQ-DSO-014
function zmShown(z) { const inv = zmInv(z); return { ...zmTurned(z, inv), inv }; }
// TRLC-LINKS: REQ-DSO-014
function zmOfRecord(z) { return zmTurned(z, z.inv === undefined ? zmInv(z) : z.inv); }
// TRLC-LINKS: REQ-DSO-014
function zmInv(z) { return !!(st && st["inv" + ((z.ch || 0) + 1)]); }
// TRLC-LINKS: REQ-DSO-014
function zmTurned(z, inv) { return inv ? { ...z, v_lo: 0 - z.v_hi, v_hi: 0 - z.v_lo } : { ...z }; }

// TRLC-LINKS: REQ-DSO-014
function zmPushZones() {
  // each with the probe factor its volts are behind: the scope reads them at
  // its own, whichever this page has heard of
  const push = zm.zonesPush = (zm.zonesPush || 0) + 1;
  zm.zonesAt = Infinity; // a status asked for before the answer may still count the zones before
  postOrdered("/api/zones", "zones", zm.zones.map(zmShown)).then((r) => { // whole lists, the newest last
    if (push !== zm.zonesPush) return;
    zm.zonesAt = Date.now();
    if (!r || !r.ok) { zm.zones = zm.zonesHeld; zmStatus("zones not changed — " + ((r && r.err) || "no answer from the scope")); }
    else if (r.zones < zm.zones.length) { zm.zones.length = r.zones; zmStatus("the scope tests " + r.zones + " zones: the last one was not added"); }
    zm.zonesHeld = zm.zones.map((z) => ({ ...z }));
    zmZoneList(); redraw();
  });
  zmZoneList();
}

// zmReadZones takes the zones the scope has: drawn before this page was
// loaded or on another, or cleared elsewhere.
// TRLC-LINKS: REQ-DSO-014
async function zmReadZones() {
  if (zm.zonesBusy) return;
  zm.zonesBusy = true;
  const push = zm.zonesPush;
  try {
    const j = await (await fetch("/api/zones", within(STATUS_WAIT_MS))).json();
    if (!j || !j.ok || push !== zm.zonesPush) return; // changed here meanwhile
    if (zm.zones.length) zmStatus("the scope's zones were changed elsewhere: shown as it has them");
    zm.zones = j.zones.map(zmOfRecord);
    zm.zonesHeld = zm.zones.map((z) => ({ ...z }));
    zm.zonesAt = Date.now();
    zmZoneList(); redraw();
  } catch (e) { /* the next status asks again */ } finally { zm.zonesBusy = false; }
}

// zmProbesNow is the scope's probe factors and inverts: another one writes the
// list again.
// TRLC-LINKS: REQ-DSO-014
function zmProbesNow() { return st ? [st.probe1, st.probe2, st.inv1, st.inv2].join() : ""; }

// TRLC-LINKS: REQ-DSO-014
function zmZoneList() {
  // the volts of now, whatever probe factor the picture held has
  // TRLC-LINKS: REQ-DSO-014
  const now = (z) => (z.probe > 0 && st && st["probe" + ((z.ch || 0) + 1)] || 1) / (z.probe || 1);
  zm.listProbes = zmProbesNow();
  const rows = zm.zones.map(zmShown).map((z, i) =>
    `<div>z${i + 1} <button class="btn-mini zmm" data-i="${i}">${z.avoid ? "avoid" : "hit"}</button> ` +
    `${eng(z.dt_lo_s, "s", 2)}..${eng(z.dt_hi_s, "s", 2)} · ${eng(z.v_lo * now(z), "V", 2)}..${eng(z.v_hi * now(z), "V", 2)} ` +
    `<button class="btn-mini zmx" data-i="${i}">✕</button></div>`).join("");
  $("zmZoneList").innerHTML = rows;
  for (const b of document.querySelectorAll("#zmZoneList .zmm")) {
    // TRLC-LINKS: REQ-DSO-014
    b.onclick = () => { zm.zones[+b.dataset.i].avoid = !zm.zones[+b.dataset.i].avoid; zmPushZones(); redraw(); };
  }
  for (const b of document.querySelectorAll("#zmZoneList .zmx")) {
    // TRLC-LINKS: REQ-DSO-014
    b.onclick = () => { zm.zones.splice(+b.dataset.i, 1); zmPushZones(); redraw(); };
  }
}

// TRLC-LINKS: REQ-DSO-014
function zmStatus(m) { if (m !== undefined) $("zmStats").textContent = m || "—"; }

// zmLetGo forgets the page's mask: the scope holds another one now, or none.
// TRLC-LINKS: REQ-DSO-014
function zmLetGo() {
  zm.mask = null;
  zmStatus("the scope's mask was cleared or replaced elsewhere: this page let its copy go");
  redraw();
}

// ==== wiring ====

// ---- zone-trigger + mask wiring ----


// MASK_WHY names what keeps the mask test from comparing the captures
// (status mask_why), and what to do about it, as the LCD says it.
const MASK_WHY = {
  channel: "its channel is off", average: "Average is on", roll: "roll view", "no trigger": "no trigger",
  coupling: "coupling changed — build new",
  trigger: "trigger changed — build new", "time/div": "time/div changed — build new", "no window": "no samples under it",
};

// ---- zone trigger + mask testing (engine-side; this is the config surface) ----
// window property (not const): the scope draw path runs during load BEFORE
// this glue executes — a lexical binding would be a TDZ landmine there.
window.zm = {
  zones: [],      // client copy for rendering + editing: engine-format objects
  zonesHeld: [],  // as the scope took them last: a refused change goes back to them
  zonesAt: 0,     // when it answered (Infinity: not yet)
  mask: null,     // {lo, hi, win} client copy for rendering
  drawArmed: false, drawA: null, drawB: null,
  failMark: null, // {frac, code, ch} violation marker on a gallery frame
  lastRing: -1,
  lastZoneSkip: -1, // skip-delta tracker (stale-test warnings)
};




// --- zone drawing (armed drag; wired into the scope pointer handlers) ---
// TRLC-LINKS: REQ-DSO-014
$("zmDraw").onclick = () => {
  if (!zm.drawArmed && zmRefused("zones", "The zone trigger")) return;
  if (!zm.drawArmed && !zmCplOK(+$("zmCh").value || 0)) return;
  zm.drawArmed = !zm.drawArmed;
  zm.drawA = zm.drawB = null;
  $("zmDraw").classList.toggle("on", zm.drawArmed);
  zmStatus(zm.drawArmed ? "drag a rectangle on the scope to add a zone" : "");
};
// TRLC-LINKS: REQ-DSO-014
$("zmClearZones").onclick = () => { zm.zones = []; zmPushZones(); redraw(); };
// TRLC-LINKS: REQ-DSO-014
$("zmTrig").onclick = () => {
  const on = !$("zmTrig").classList.contains("on");
  if (on && zmRefused("zones", "The zone trigger")) return;
  $("zmTrig").classList.toggle("on", on);
  zm.trigAt = performance.now();
  send("zonemode", on ? 1 : 0);
  zmStatus(on ? "zone trigger ON — the FPGA fires only on edges that pass every zone" : "zone trigger off");
};

// Compact mask transport avoids large numeric JSON allocations on the ARM.
// TRLC-LINKS: REQ-DSO-014
function zmPackMask(a) {
  let out = "";
  for (let i = 0; i < a.length; i += 8192) out += String.fromCharCode(...a.slice(i, i + 8192));
  return btoa(out);
}

// zmRefused says why the scope runs no mask test or zone trigger (its
// caps), true when it runs none: nothing is built or armed then.
// TRLC-LINKS: REQ-DSO-014
function zmRefused(name, what) {
  const f = feature(name);
  if (f.ok) return false;
  zmStatus(`${what} is not available on this scope: ${f.why || "its engine does not run it"}`);
  return true;
}

// ZM_NUMS are the mask build's number fields: their names, and limits past the
// ones their steppers offer.
const ZM_NUMS = { zmN: ["Mask captures", { int: true }], zmTolT: ["Mask time tolerance", { int: true, max: 1048576 }], zmTolV: ["Mask voltage tolerance", { max: 255 }] };
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-301
function zmNum(id) { return numTyped(id, ZM_NUMS[id][0], undefined, ZM_NUMS[id][1]); }
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-301
for (const id in ZM_NUMS) $(id).onchange = () => { zmNum(id); };

// --- mask build from N raw frames (dilated client-side, uploaded) ---
// TRLC-LINKS: REQ-DSO-014
$("zmBuild").onclick = async () => {
  if (zmRefused("mask", "The mask test")) return;
  if (!st || !st.win_cols) { zmStatus("no window info yet"); return; }
  const N = zmNum("zmN"), tolT = zmNum("zmTolT"), tolV = zmNum("zmTolV");
  if (N === null || tolT === null || tolV === null) return;
  const ch = +$("zmCh").value || 0;
  if (!zmCplOK(ch)) return;
  const build = zm.build = (zm.build || 0) + 1; // a newer build or Clear mask ends this one
  let win = 0;
  const posFrac = Number.isFinite(st.trig_pos_frac) && st.trig_pos_frac >= 0 && st.trig_pos_frac <= 1 ? st.trig_pos_frac : 0.5;
  let lo, hi, geometry, frameGeometry, vpc = 0, off = 0;
  let got = 0, lastSeq = 0, tries = 0, lastErr = "";
  zmStatus("building mask 0/" + N + "…");
  while (got < N && tries < N * 6) {
    tries++;
    try {
      const f = await rawFrame("since=" + lastSeq + "&waitms=1000&raw=1");
      if (build !== zm.build) return;
      if (!f || f.unchanged || f.seq === lastSeq) continue;
      lastSeq = f.seq;
      if (!(f.edge_x >= 0) || !(f.sample_s > 0) || (f.peak_detect && !f.ordered && st.acq_mode !== 3)) continue;
      const sig = chanArr(f, ch + 1);
      if (!sig) continue;
      // what a clipped trace hides, its mask would pass
      if (f["clip" + (ch + 1)]) { zmStatus("mask build failed — CH" + (ch + 1) + " is clipped: raise its V/div"); return; }
      const fw = Math.min(f.win_cols || st.win_cols, f.cols);
      const key = [fw, f.tdiv_s, f.sample_s, !!f.peak_detect].join(":");
      // codes of two scales are no one mask: another V/div, offset or probe starts it over
      const v0 = f["vpc" + (ch + 1)] || 0, o0 = f["off" + (ch + 1) + "_v"] || 0;
      if (!win || key !== geometry || Math.abs(v0 - vpc) > vpc / 200 || Math.abs(o0 - off) > vpc / 2) {
        win = fw; geometry = key; got = 0; vpc = v0; off = o0;
        frameGeometry = {tdiv_s: f.tdiv_s, sample_s: f.sample_s, peak_detect: !!f.peak_detect, pos_frac: posFrac};
        if (!(win > 0) || win > 1048576) { zmStatus("mask build failed — window exceeds SRAM record depth"); return; }
        lo = new Array(win).fill(255); hi = new Array(win).fill(0);
      }
      const left = Math.round(f.edge_x - posFrac * win);
      for (let j = 0; j < win; j++) {
        const s = left + j;
        if (s < 0 || s >= f.cols) continue;
        // the mask is whole display units: a finer code (a frame of more
        // bits) widens it to the units about it
        const v = sig[s], vl = Math.floor(v), vh = Math.ceil(v);
        if (vl < lo[j]) lo[j] = vl;
        if (vh > hi[j]) hi[j] = vh;
      }
      got++;
      if (got % 8 === 0) zmStatus("building mask " + got + "/" + N + "…");
    } catch (e) {
      // A dropped transfer (a full-rate record while a view holds a lease is
      // megabytes) costs one try, not the build.
      if (build !== zm.build) return;
      lastErr = (e && e.message) || String(e);
      await new Promise((resolve) => setTimeout(resolve, 200));
    }
  }
  if (got < 4) { zmStatus("mask build failed — " + (got === 0 && lastErr ? lastErr : "no locked frames (trigger on-signal?)")); return; }
  // Dilate by the tolerances (wsmath.js maskDilate, shared with COMPARE's
  // stacked master; unobserved columns become always-pass first).
  const { lo: dLo, hi: dHi } = maskDilate(lo, hi, tolT, tolV);
  const scale = vpc > 0 ? { vpc, off_v: off, probe: st["probe" + (ch + 1)] || 1 } : {}; // the codes' volts: the mask keeps them at any V/div
  let gen = null; // this install's number: the scope may clear or replace it later
  try {
    const install = zm.installing = fetch("/api/mask", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ lo_b64: zmPackMask(dLo), hi_b64: zmPackMask(dHi), win, ch, ...frameGeometry, ...scale }) });
    const response = await install;
    const result = await response.json();
    if (build !== zm.build) return; // cleared, or built again, while it was on its way
    if (!response.ok || !result.ok) throw new Error(result.err || "server rejected mask");
    if (typeof result.gen === "number") gen = result.gen;
  } catch (e) { if (build === zm.build) zmStatus("mask build failed — " + e.message); return; }
  zm.mask = { lo: dLo, hi: dHi, win, ch, posFrac, geometry: frameGeometry, gen, genAt: Date.now(), vpc, off, probe: scale.probe || 0 };
  zmStatus("mask built from " + got + " frames (±" + tolT + " samp, ±" + tolV + " codes) — set test mode");
  redraw();
};
// TRLC-LINKS: REQ-DSO-014
$("zmMode").onchange = () => send("maskmode", +$("zmMode").value);
// Clear mask: the scope drops the mask, its test and its counts (and a build
// or master under way on the LCD); this page lets its copy go.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-139
$("zmClearMask").onclick = async () => {
  zm.build = (zm.build || 0) + 1;
  zm.picked = (zm.picked || 0) + 1; // a failed capture asked for is not shown any more
  try { await zm.installing; } catch (e) { /* it never arrived, or may yet: cleared either way */ } // sent beside it, the clear could arrive first
  try {
    await fetch("/api/mask", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ win: 0 }) });
  } catch (e) { /* the status poll shows the scope's state */ }
  zm.mask = null; zm.failMark = null;
  $("zmMode").value = "0";
  if (typeof performance !== "undefined") $("zmMode")._userAt = performance.now();
  zmStatus("mask cleared — build one from a clean signal");
  redraw();
};
// TRLC-LINKS: REQ-DSO-014
$("zmClearStats").onclick = () => { send("maskclear", 0); zm.failMark = null; redraw(); };

// --- live meter + failure gallery (driven off the 1 Hz status poll) ---
setInterval(() => {
  if (!st) return;
  // the scope's mask is no longer the one this page installed: cleared or
  // replaced on the LCD, by a phone, COMPARE's master or another page (its
  // count moved past ours), or the app restarted (its count stays behind
  // ours in a status asked for since: a slow one may be older than the mask). Let it go.
  const zmm = zm.mask, g = st.mask_gen || 0;
  if (zmm && typeof zmm.gen === "number" && (g > zmm.gen || (g < zmm.gen && statusAsked > zmm.genAt))) zmLetGo();
  // so with the zones: another page, Default setup or a restart left another number
  if ((st.zone_count || 0) !== zm.zones.length && statusAsked > zm.zonesAt) zmReadZones();
  // the test mode and the mask as the scope has them, set on the LCD, a phone or another page
  // (not for 3 s after a pick here: the status poll may still show the mode before it)
  const mode = String(st.mask_mode || 0), z = $("zmMode"), picked = typeof performance !== "undefined" && z._userAt && performance.now() - z._userAt < 3000;
  if (z.value !== mode && !picked) z.value = mode;
  if (zm.zones.length && zm.listProbes !== zmProbesNow()) zmZoneList(); // their volts follow the probe factor
  const idle = /^(no mask|mask cleared|the scope's mask was cleared|the scope has a mask)/.test($("zmStats").textContent);
  if (!zm.mask && idle && st.mask_set && !/^the scope has a mask/.test($("zmStats").textContent)) zmStatus("the scope has a mask, built on the LCD, a phone or another page");
  else if (!zm.mask && idle && !st.mask_set && /^the scope has a mask/.test($("zmStats").textContent)) zmStatus("no mask — build one from a clean signal first");
  if (st.mask_mode > 0 || st.mask_fail > 0 || st.mask_pass > 0) {
    const total = (st.mask_pass || 0) + (st.mask_fail || 0);
    let line = `pass ${st.mask_pass || 0} · FAIL ${st.mask_fail || 0}` +
      (total ? ` · ${((st.mask_fail || 0) / total * 100).toFixed(3)}%` : "") +
      (st.mask_stopped ? " · STOPPED ON FAIL" : "");
    if (st.mask_skip > 0) line += ` · skip ${st.mask_skip}`;
    // a test that only skips is DEAD — say so instead of looking happy
    if (st.mask_mode > 0 && st.mask_why) line = "NOT TESTING: " + (MASK_WHY[st.mask_why] || st.mask_why) + " · " + line;
    else if (st.mask_mode > 0 && st.mask_cut) line += " · part of the mask is off range, the rest is tested";
    $("zmMeter").textContent = line;
  } else { $("zmMeter").textContent = ""; }
  // the zone trigger as the scope has it: Default setup, a phone or another
  // page turned it (not for 3 s after a press here, as the test mode above)
  if (!(performance.now() - zm.trigAt < 3000)) $("zmTrig").classList.toggle("on", st.zone_mode > 0);
  if (st.zone_mode > 0 && (st.zone_skip || 0) > zm.lastZoneSkip && zm.lastZoneSkip >= 0)
    zmStatus("zone trigger inactive at this timebase (env/roll frames can't qualify)");
  zm.lastZoneSkip = st.zone_skip || 0;
  // The FPGA decides the zone trigger: say so, or why it cannot yet.
  if (st.zone_mode > 0) {
    const b = st.zone_backend || "";
    const line = b.startsWith("none: ") ? "zone trigger ON — no hardware trigger yet: " + b.slice(6) : b === "hardware" ? "zone trigger ON — decided in the FPGA" : "";
    if (line && zm.lastZoneLine !== line) { zmStatus(line); zm.lastZoneLine = line; }
  } else zm.lastZoneLine = "";
  if ((st.mask_ring || 0) !== zm.lastRing && !pressedIn($("zmGallery"))) {
    zm.lastRing = st.mask_ring || 0;
    let html = "";
    for (let i = 0; i < zm.lastRing; i++) html += `<button class="btn-mini zmf" data-i="${i}">fail ${i + 1}</button> `;
    $("zmGallery").innerHTML = html;
    for (const b of document.querySelectorAll("#zmGallery .zmf")) {
      // TRLC-LINKS: REQ-DSO-014
      b.onclick = async () => {
        const pick = zm.picked = (zm.picked || 0) + 1; // the last one picked shows, whichever answer comes last
        try {
          const r = await (await fetch("/api/maskfail?i=" + b.dataset.i, within(STATUS_WAIT_MS))).json();
          if (!r.ok || pick !== zm.picked) return;
          frame = {
            seq: r.seq, unchanged: false,
            c1: Int16Array.from(r.c1), c2: r.c2 ? Int16Array.from(r.c2) : null,
            is_env: false, cols: r.valid, col_span_s: r.valid * r.sample_s, dt_s: r.sample_s,
            tdiv_s: st.tdiv_s, displayed_sdiv_s: st.displayed_sdiv_s,
            // the volts it was taken at, and its V/div step's magnification
            vpc1: r.vpc1 || 1 / 25, vpc2: r.vpc2 || 1 / 25, off1_v: r.off1_v || 0, off2_v: r.off2_v || 0,
            edge_frac: r.edge_x >= 0 ? r.edge_x / r.valid : -1,
            win_frac: Math.min(1, r.win_cols / r.valid), depth: r.valid,
            trigd: true, interp: false, coherent: true, ptp: 0,
            disp: { zoom1: r.zoom1 || st.zoom1, zoom2: r.zoom2 || st.zoom2, inv1: st.inv1, inv2: st.inv2, probe1: st.probe1, probe2: st.probe2 },
          };
          zm.failMark = { frac: r.fail_sample / (r.valid - 1), code: r.fail_code, ch: r.ch || 0 };
          frozen = true; $("freeze").classList.add("on");
          userZoomed = false; lastSig = "maskfail";
          const h = homeWindow(frame); view.win.a = h.a; view.win.b = h.b;
          redraw();
          zmStatus("failure " + (+b.dataset.i + 1) + " @ capture #" + r.seq + " — violation circled (unfreeze to resume)");
        } catch (e) { }
      };
    }
  }
}, 1000);
