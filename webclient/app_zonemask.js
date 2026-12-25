// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_zonemask.js — zone-trigger + mask editor UI (classic script; shares app.js globals).

// --- coordinate transforms (display point <-> edge-anchored zone coords) ---
"use strict";
// TRLC-LINKS: REQ-DSO-014
function zmPointToZone(p, n) { // p = ptToNorm point -> {dtS, code} on channel n's trace as drawn
  if (!frame || !frame.cols || !(frame.col_span_s > 0)) return null;
  const cols = frame.cols;
  const frac = view.win.a + p.x * (view.win.b - view.win.a);
  const c = frac * (cols - 1);
  const edgeCol = frame.edge_frac >= 0 ? frame.edge_frac * cols : cols / 2;
  return { dtS: (c - edgeCol) * (frame.col_span_s / cols), code: chanCode(n, codeAtY(p.y, chanZoom(n))) };
}

// TRLC-LINKS: REQ-DSO-014
function zmZoneToRect(z) { // zone -> on-screen rect {x0,x1,y0,y1} in px, or null
  if (!frame || !frame.cols || !(frame.col_span_s > 0)) return null;
  const cols = frame.cols;
  const edgeCol = frame.edge_frac >= 0 ? frame.edge_frac * cols : cols / 2;
  const spc = frame.col_span_s / cols;
  const span = view.win.b - view.win.a || 1;
  const n = (z.ch || 0) + 1, ya = yFor(chanCode(n, z.code_hi), chanZoom(n)), yb = yFor(chanCode(n, z.code_lo), chanZoom(n));
  // TRLC-LINKS: REQ-DSO-014
  const xOf = dt => ((edgeCol + dt / spc) / (cols - 1) - view.win.a) / span * CW;
  return {
    x0: xOf(Math.min(z.dt_lo_s, z.dt_hi_s)), x1: xOf(Math.max(z.dt_lo_s, z.dt_hi_s)),
    y0: Math.min(ya, yb), y1: Math.max(ya, yb),
  };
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
    g.strokeStyle = hexA(ink("warn", "#f2a63b"), 0.55);
    for (const env of [zm.mask.lo, zm.mask.hi]) {
      g.beginPath();
      let started = false;
      for (let x = 0, k = 0; x < CW; x += 2, k++) {
        const j = js[k];
        if (j < 0 || j >= win) { started = false; continue; }
        const y = yFor(chanCode(mc, env[j]), chanZoom(mc));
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
    zmStatus("zone/mask test the RAW capture — set C" + (ch + 1) + " coupling to DC first");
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
      code_lo: Math.round(Math.min(a.code, b.code)), code_hi: Math.round(Math.max(a.code, b.code)),
      avoid: false, ch,
    };
    // A zone is physically VOLTS: freeze its source codes + vertical context
    // so V/div or offset changes re-map it instead of silently re-aiming it
    // (server ignores the underscore fields).
    const c = zmVctx(ch);
    if (c) { z._sclo = z.code_lo; z._schi = z.code_hi; z._svpc = c.vpc; z._soff = c.off; z._avpc = c.vpc; z._aoff = c.off; }
    zm.zones.push(z);
    zmPushZones();
  }
  redraw();
  return true;
}

// TRLC-LINKS: REQ-DSO-014
function zmPushZones() {
  postOrdered("/api/zones", "zones", zm.zones); // whole lists, the newest last
  zmZoneList();
}

// TRLC-LINKS: REQ-DSO-014
function zmZoneList() {
  const rows = zm.zones.map((z, i) =>
    `<div>z${i + 1} <button class="btn-mini zmm" data-i="${i}">${z.avoid ? "avoid" : "hit"}</button> ` +
    `${eng(z.dt_lo_s, "s", 2)}..${eng(z.dt_hi_s, "s", 2)} · ${z.code_lo}-${z.code_hi} ` +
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

// --- vertical re-anchoring: masks and zones are physically VOLTS ---
// The engine tests raw codes and honestly SKIPS a mask whose vertical
// mapping changed (VdivKey/OffKey identity) — but a skipping test plus a
// stale overlay LOOKS happy. The client owns the volts<->code mapping, so on
// any V/div or offset change it re-maps the frozen volts-space source into
// the new code space and re-installs (same precedent as the REF rescale).
// TRLC-LINKS: REQ-DSO-014
function zmVctx(ch) { // live vertical context; null while frozen/env (no authority)
  if (!frame || frozen || frame.is_env || !(frame.vpc1 > 0)) return null;
  return { vpc: frame["vpc" + (ch + 1)], off: frame["off" + (ch + 1) + "_v"] || 0 };
}

// TRLC-LINKS: REQ-DSO-014
function zmRescale() {
  // TRLC-LINKS: REQ-DSO-014
  const near = (a, b) => Math.abs(a - b) <= Math.abs(b) * 1e-9 + 1e-12;
  let zchg = false;
  for (const z of zm.zones) {
    if (!(z._svpc > 0)) continue;
    const c = zmVctx(z.ch || 0);
    if (!c || (near(c.vpc, z._avpc) && near(c.off, z._aoff))) continue;
    // TRLC-LINKS: REQ-DSO-014
    const map = v => 128 + ((v - 128) * z._svpc - z._soff + c.off) / c.vpc;
    const a = Math.round(map(z._sclo)), b = Math.round(map(z._schi));
    z.code_lo = Math.max(0, Math.min(255, Math.min(a, b)));
    z.code_hi = Math.max(0, Math.min(255, Math.max(a, b)));
    z._avpc = c.vpc; z._aoff = c.off;
    zchg = true;
  }
  if (zchg) zmPushZones();
  const m = zm.mask;
  let mchg = false;
  if (m && m.srcLo && m.svpc > 0) {
    const c = zmVctx(m.ch || 0);
    if (c && !(near(c.vpc, m.avpc) && near(c.off, m.aoff))) {
      // TRLC-LINKS: REQ-DSO-014
      const map = v => 128 + ((v - 128) * m.svpc - m.soff + c.off) / c.vpc;
      for (let j = 0; j < m.win; j++) { // floor/ceil: never shrink the physical envelope
        m.lo[j] = Math.max(0, Math.min(255, Math.floor(map(m.srcLo[j]))));
        m.hi[j] = Math.max(0, Math.min(255, Math.ceil(map(m.srcHi[j]))));
      }
      m.avpc = c.vpc; m.aoff = c.off;
      mchg = true;
      if (m.inflight) m.again = true; // one install at a time: the latest scale follows its answer
      else zmReinstall(m);
    }
  }
  if (zchg || mchg) { zmStatus("re-anchored to the new vertical scale"); redraw(); }
}

// zmReinstall sends the re-scaled mask naming the install it replaces: the
// scope refuses it once its mask changed elsewhere (cleared or replaced on
// the LCD, by a phone, COMPARE's master or another page), and the page then
// lets its copy go rather than bring a cleared mask back.
// TRLC-LINKS: REQ-DSO-014
function zmReinstall(m) {
  m.inflight = true;
  const body = { lo_b64: zmPackMask(m.lo), hi_b64: zmPackMask(m.hi), win: m.win, ch: m.ch || 0, ...m.geometry };
  if (typeof m.gen === "number") body.if_gen = m.gen;
  fetch("/api/mask", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })
    .then((r) => r.json())
    .then((j) => {
      m.inflight = false;
      if (zm.mask !== m) return;
      if (j && j.ok) {
        if (typeof j.gen === "number") { m.gen = j.gen; m.genAt = Date.now(); }
        if (m.again) { m.again = false; zmReinstall(m); }
      } else if (j && j.stale) zmLetGo();
    })
    .catch(() => { m.inflight = false; });
}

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
  scale: "V/div or probe changed — build new", position: "position changed — build new", coupling: "coupling changed — build new",
  trigger: "trigger changed — build new", "time/div": "time/div changed — build new", "no window": "no samples under it",
};

// ---- zone trigger + mask testing (engine-side; this is the config surface) ----
// window property (not const): the scope draw path runs during load BEFORE
// this glue executes — a lexical binding would be a TDZ landmine there.
window.zm = {
  zones: [],      // client copy for rendering + editing: engine-format objects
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

// --- mask build from N raw frames (dilated client-side, uploaded) ---
// TRLC-LINKS: REQ-DSO-014
$("zmBuild").onclick = async () => {
  if (zmRefused("mask", "The mask test")) return;
  if (!st || !st.win_cols) { zmStatus("no window info yet"); return; }
  const N = Math.max(4, Math.min(200, +$("zmN").value || 32));
  const tolT = Math.max(0, Math.min(1048576, Math.floor(+$("zmTolT").value || 0))), tolV = Math.max(0, Math.min(255, +$("zmTolV").value || 0));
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
      if (f["clip" + (ch + 1)]) { zmStatus("mask build failed — C" + (ch + 1) + " is clipped: raise its V/div"); return; }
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
  let gen = null; // this install's number: the scope may clear or replace it later
  try {
    const install = zm.installing = fetch("/api/mask", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ lo_b64: zmPackMask(dLo), hi_b64: zmPackMask(dHi), win, ch, ...frameGeometry }) });
    const response = await install;
    const result = await response.json();
    if (build !== zm.build) return; // cleared, or built again, while it was on its way
    if (!response.ok || !result.ok) throw new Error(result.err || "server rejected mask");
    if (typeof result.gen === "number") gen = result.gen;
  } catch (e) { if (build === zm.build) zmStatus("mask build failed — " + e.message); return; }
  zm.mask = { lo: dLo, hi: dHi, win, ch, posFrac, geometry: frameGeometry, gen, genAt: Date.now() };
  const c = zmVctx(ch);
  if (c) { // frozen source for exact re-mapping on later V/div / offset changes
    zm.mask.srcLo = dLo.slice(); zm.mask.srcHi = dHi.slice();
    // the scale it was built at: one changed since is followed at the next status
    zm.mask.svpc = zm.mask.avpc = vpc || c.vpc; zm.mask.soff = zm.mask.aoff = vpc ? off : c.off;
  }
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

window.zmRescale = zmRescale; // exercised directly by the browser e2e

// --- live meter + failure gallery (driven off the 1 Hz status poll) ---
setInterval(() => {
  if (!st) return;
  // the scope's mask is no longer the one this page installed: cleared or
  // replaced on the LCD, by a phone, COMPARE's master or another page (its
  // count moved past ours), or the app restarted (its count stays behind
  // ours in a status asked for since: a slow one may be older than the mask). Let it go here rather than install it again at
  // the next V/div or offset change.
  const zmm = zm.mask, g = st.mask_gen || 0;
  if (zmm && !zmm.inflight && typeof zmm.gen === "number" && (g > zmm.gen || (g < zmm.gen && statusAsked > zmm.genAt))) zmLetGo();
  // the test mode and the mask as the scope has them, set on the LCD, a phone or another page
  // (not for 3 s after a pick here: the status poll may still show the mode before it)
  const mode = String(st.mask_mode || 0), z = $("zmMode"), picked = typeof performance !== "undefined" && z._userAt && performance.now() - z._userAt < 3000;
  if (z.value !== mode && !picked) z.value = mode;
  const idle = /^(no mask|mask cleared|the scope's mask was cleared|the scope has a mask|re-anchored)/.test($("zmStats").textContent);
  if (!zm.mask && idle && st.mask_set && !/^the scope has a mask/.test($("zmStats").textContent)) zmStatus("the scope has a mask, built on the LCD, a phone or another page");
  else if (!zm.mask && idle && !st.mask_set && /^the scope has a mask/.test($("zmStats").textContent)) zmStatus("no mask — build one from a clean signal first");
  zmRescale();
  if (st.mask_mode > 0 || st.mask_fail > 0 || st.mask_pass > 0) {
    const total = (st.mask_pass || 0) + (st.mask_fail || 0);
    let line = `pass ${st.mask_pass || 0} · FAIL ${st.mask_fail || 0}` +
      (total ? ` · ${((st.mask_fail || 0) / total * 100).toFixed(3)}%` : "") +
      (st.mask_stopped ? " · STOPPED ON FAIL" : "");
    if (st.mask_skip > 0) line += ` · skip ${st.mask_skip}`;
    // a test that only skips is DEAD — say so instead of looking happy
    if (st.mask_mode > 0 && st.mask_why) line = "NOT TESTING: " + (MASK_WHY[st.mask_why] || st.mask_why) + " · " + line;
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
            // Server-supplied CURRENT calibration (exact unless V/div/offset/
            // probe changed since the failure).
            vpc1: r.vpc1 || 1 / 25, vpc2: r.vpc2 || 1 / 25, off1_v: r.off1_v || 0, off2_v: r.off2_v || 0,
            edge_frac: r.edge_x >= 0 ? r.edge_x / r.valid : -1,
            win_frac: Math.min(1, r.win_cols / r.valid), depth: r.valid,
            trigd: true, interp: false, coherent: true, ptp: 0,
          };
          zm.failMark = { frac: r.fail_sample / (r.valid - 1), code: r.fail_code, ch: zm.mask && zm.mask.ch || 0 };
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
