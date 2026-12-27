// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_compare.js — the COMPARE workspace: references A and B, math and the mask
// against the live trace, a live difference readout, and the stacked master
// (COMPARE again): average N captures of the trigger source in the device's
// average mode, refuse when the signal does not repeat, store the result as
// REF A, build the mask from it, restore the acquisition so live captures are
// tested raw, and start the mask test with zeroed counters. Classic script;
// shares app.js globals.
"use strict";

let cmpT = 0;

// liveOnRef compares on the reference's own grid, as the LCD compares its
// screen columns: for each stored point the live record's volts at the same
// time from the trigger (the sample there, linear between samples when the
// frame interpolates, as the scope stores a reference), and the reference's
// volts; both NaN where the live record does not reach. Without a trigger on
// either side it maps index-proportionally.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-227
function liveOnRef(r, ch, live) {
  const codes = r["c" + ch];
  const vpcR = r["vpc" + ch], offR = r["off" + ch];
  const vpcL = chanVpc(frame, ch), offL = chanOff(frame, ch);
  const m = codes ? codes.length : 0, n = live.length;
  const lv = new Float64Array(m).fill(NaN), rv = new Float64Array(m).fill(NaN);
  const dtL = frameDtS(frame, n), edgeL = frame.edge_frac >= 0 ? frame.edge_frac * n : -1;
  const timed = r.dt > 0 && r.edge >= 0 && dtL > 0 && edgeL >= 0;
  // the loop's constants in locals: a reference holds a record's points
  const rEdge = r.edge, rDt = r.dt, interp = !!frame.interp, last = n - 1, span = Math.max(1, m - 1);
  for (let j = 0; j < m; j++) {
    const c = codes[j];
    if (c < 0) continue;
    const x = timed ? edgeL + (j - rEdge) * rDt / dtL : j * last / span;
    if (!(x >= 0 && x <= last)) continue;
    // the column's sample, past rounding (x is in [0, n-1]: truncation floors)
    const i = (x + 1e-6) | 0, fr = x - i, f = interp && fr > 0 ? fr : 0;
    const a = live[i], b = i + 1 < n ? live[i + 1] : a;
    if (a < 0 || b < 0) continue;
    lv[j] = ((a + (b - a) * f) - 128) * vpcL - offL;
    rv[j] = (c - 128) * vpcR - offR;
  }
  return { lv, rv };
}

// cmpRender fills the difference readout: for every shown reference and each
// channel it holds, the live trace against it (max |Δ|, RMS Δ, % of samples
// within half a division), or why it cannot compare.
// TRLC-LINKS: REQ-DSO-218
function cmpRender() {
  const rows = [];
  for (const slot of ["A", "B"]) {
    const r = refs[slot];
    if (!r || !r.show) continue;
    for (const ch of refChans(r)) {
      const name = `REF ${slot} vs ${chanName(ch)}`;
      const live = frame && !frame.is_env ? chanArr(frame, ch) || null : null;
      if (!chanShown(ch) || !live) { rows.push([slot, name, chanName(ch) + (live ? " is hidden — show it to compare" : " has no sampled record now")]); continue; }
      if (r.tdiv && frame.tdiv_s && Math.abs(r.tdiv - frame.tdiv_s) > r.tdiv * 1e-6) { rows.push([slot, name, "saved at " + fmtTdiv(r.tdiv) + "/div — set that timebase to compare"]); continue; }
      const vpc = chanVpc(frame, ch);
      const div = (st && st["vdiv" + ch] * probeOf(ch)) || 25 * vpc;
      const { lv, rv } = liveOnRef(r, ch, live);
      const d = refDiff(lv, rv, 0.5 * div);
      if (!d.n) { rows.push([slot, name, "no overlap with the reference in time"]); continue; }
      // below a thousandth of a code is the arithmetic of the time mapping: 0
      const q = vpc * 1e-3, mx = d.maxAbs < q ? 0 : d.maxAbs, rms = d.rms < q ? 0 : d.rms;
      rows.push([slot, name, eng(mx, "V", 3) + " (" + (mx / div).toFixed(2) + " div)", eng(rms, "V", 3), d.pctWithin.toFixed(1) + " %"]);
    }
  }
  let html = rows.map((x) => x.length === 3
    ? `<tr data-ref="${x[0]}"><th class="l ref${x[0].toLowerCase()}">${x[1]}</th><td class="e" colspan="3">${escHTML(x[2])}</td></tr>`
    : `<tr data-ref="${x[0]}"><th class="l ref${x[0].toLowerCase()}">${x[1]}</th><td>${x[2]}</td><td>${x[3]}</td><td>${x[4]}</td></tr>`).join("");
  if (!rows.length) html = `<tr><td class="e" colspan="4">Save and show a reference (REF A / B) to compare the live trace with it — or stack a master (Alt+5 again).</td></tr>`;
  const b = $("diffBody");
  if (b.dataset.sig !== html) { b.dataset.sig = html; b.innerHTML = html; }
}
WS_TICKS.push((now) => { if (ws.cur === "compare" && now - cmpT > 300) { cmpT = now; cmpRender(); } });

// cmpRepeat shows the scope's word on the trigger source, as its COMPARE
// caption: whether it repeats (a master or a mask needs it), warn if not. It
// comes with the status, so it follows each status poll.
// TRLC-LINKS: REQ-DSO-218
function cmpRepeat() {
  const el = $("cmpRepeat"), t = scopeText(st && st.trig_repeat);
  const text = t ? t.charAt(0).toUpperCase() + t.slice(1) : "";
  if (el.textContent !== text) el.textContent = text;
  el.classList.toggle("warn", !!(st && st.trig_repeat_warn));
}
// a held (stopped or frozen) capture sends no frames: keep the readout current anyway
setInterval(() => { if (ws.cur === "compare" && performance.now() - cmpT > 900) { cmpT = performance.now(); cmpRender(); } }, 1000);
// TRLC-LINKS: REQ-DSO-218
WS_HOOKS.push({ enter(id) { if (id === "compare") { cmpT = 0; cmpRender(); } } });

// ---- the stacked master ----------------------------------------------------------
const master = { busy: false, abort: false };

// TRLC-LINKS: REQ-DSO-218
function masterSay(t, kind) {
  $("masterStat").textContent = t;
  $("masterStat").className = "sub" + (kind === "warn" ? " warn" : "");
}
// TRLC-LINKS: REQ-DSO-218
function masterUI() {
  const b = $("masterBtn");
  b.textContent = master.busy ? "Cancel master" : "Stack master…";
  b.classList.toggle("on", master.busy);
  wsDots();
}
// TRLC-LINKS: REQ-DSO-218
function masterCancel() { if (master.busy) { master.abort = true; masterSay("cancelling…"); } }
// TRLC-LINKS: REQ-DSO-218
const msleep = (ms) => new Promise((r) => setTimeout(r, ms));
// TRLC-LINKS: REQ-DSO-218
async function masterStatus() { try { st = await readStatus(); applyStatus(); } catch (e) { /* keep the last */ } return st; }

// masterAct runs the scope's Stack master row (stack, or cancel while stacking).
// TRLC-LINKS: REQ-DSO-218
async function masterAct(action) {
  try {
    return await (await fetch("/api/sheets/action", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ row: "cmp.stack_master", action }) })).json();
  } catch (e) { return { ok: false, error: "no answer from the scope" }; }
}

// masterRow is the scope's Stack master row: "stacking", "REF A: 64 x C1" or
// "none"; null when the scope did not answer.
// TRLC-LINKS: REQ-DSO-218
async function masterRow() {
  try {
    const m = await (await fetch("/api/sheets", within(STATUS_WAIT_MS))).json();
    for (const t of m.Tabs) for (const x of t.Rows) if (x.ID === "cmp.stack_master") return x.Text || "";
  } catch (e) { /* the next look */ }
  return null;
}

// loadScopeRef makes the scope's saved reference a (GET /api/refs: its screen
// columns, the tip volts it was saved at, the timebase and the trigger's place
// across the screen, the probes and the setup it was stored at) this page's
// reference slot. A label given names it ("master ×64"); without one a slot
// still holding the same store keeps its label.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-203, REQ-DSO-227
function loadScopeRef(slot, a, label) {
  const ks = refKeys(a), vdiv = a.vdiv || [], off = a.off || [];
  const n = a.cols || (ks.map((k) => a["c" + k]).find(Boolean) || []).length;
  const prev = refs[slot];
  // each channel the reference holds (c1…cN), with the tip volts it was
  // stored at: vdiv[k-1] V a division, 25 display units a division
  const chans = {};
  for (const k of ks) Object.assign(chans, { ["c" + k]: a["c" + k] || null, ["vpc" + k]: (vdiv[k - 1] || 1) / 25, ["off" + k]: off[k - 1] || 0, ["vdiv" + k]: vdiv[k - 1] || 0 });
  refs[slot] = {
    ...chans,
    show: a.show !== false,
    dt: n ? 10 * a.tdiv_s / n : 0,
    edge: n ? a.pos_frac * n : -1, // column x sits x - pos_frac·n columns from the trigger (the LCD's screen)
    tdiv: a.tdiv_s || 0,
    probe: a.probe || [1, 1], setup: a.setup || null,
    gen: a.gen || 0,
    at: a.at || Date.now(), label: label !== undefined ? label : prev && prev.gen === a.gen ? prev.label : "",
  };
  updateRefRows(); redraw();
}

// refKeys is the channel numbers a reference as the scope exports it may
// hold: the scope's channels, and any further its vdiv list or a c<n> trace
// names (an export from before a channel change).
// TRLC-LINKS: REQ-DSO-227
function refKeys(a) {
  const ks = new Set([1, 2, ...chanNums()]);
  (a.vdiv || []).forEach((_, i) => ks.add(i + 1));
  for (const k of Object.keys(a)) { const m = /^c(\d+)$/.exec(k); if (m) ks.add(+m[1]); }
  return [...ks].sort((x, y) => x - y);
}

// refChans is the channel numbers whose trace reference r holds.
// TRLC-LINKS: REQ-DSO-227
function refChans(r) {
  const out = [];
  for (const k of Object.keys(r)) { const m = /^c(\d+)$/.exec(k); if (m && r[k]) out.push(+m[1]); }
  return out.sort((x, y) => x - y);
}

// takeScopeRefs makes the scope's two reference slots (GET /api/refs) this
// page's REF A and B: a slot the scope holds no more empties here, a new
// store loads, and the same store only follows its Show. Slots taken from
// an answer to this page's own change match no status tag: the next status
// reads them again (refsFollow sets the tag of its own read after this), or
// the scope going back to the tag before the change would not be followed.
// TRLC-LINKS: REQ-DSO-227
function takeScopeRefs(arr) {
  refsTag = "";
  for (const [i, slot] of [[0, "A"], [1, "B"]]) {
    const a = arr && arr[i], r = refs[slot];
    if (!a || !a.has) { if (r) { refs[slot] = null; updateRefRows(); redraw(); } continue; }
    if (r && r.gen === a.gen && a.gen) {
      if (r.show !== !!a.show) { r.show = !!a.show; updateRefRows(); redraw(); }
      continue;
    }
    loadScopeRef(slot, a);
  }
}

let refsTag = "";
let refsBusy = false;
// refsTaken counts the scope's answers taken (a page's change answers with
// both slots): a read sent before one is older than it and is dropped.
let refsTaken = 0;
// refsFollow reads the scope's references again when its status says they
// changed (stored, shown, hidden or cleared on the LCD, the phone or here).
// TRLC-LINKS: REQ-DSO-227
async function refsFollow(force) {
  const tag = st && st.panel && st.panel.Refs ? JSON.stringify(st.panel.Refs) : "";
  if (refsBusy || (!force && tag === refsTag)) return;
  refsBusy = true;
  const sent = refsTaken;
  try {
    const j = await (await fetch("/api/refs", within(STATUS_WAIT_MS))).json();
    if (j && j.ok && sent === refsTaken) { refsTaken++; takeScopeRefs(j.refs); refsTag = tag; }
  } catch (e) { /* the next status tries again */ } finally { refsBusy = false; }
}
refsFollow(true);

// stackMaster has the scope stack its master, as COMPARE's key again does on
// the LCD: the scope averages the trigger source while running (or refuses,
// saying how to fix the trigger), stores REF A, builds the mask in the live
// captures' geometry and starts the test. This page takes the scope's REF A
// as its own, and its mask pane follows the scope's mask. Averaging through
// SINGLE instead reads a full record per capture on the SRAM image: 64 captures
// take about 15 minutes. The button again, or Esc, cancels.
// TRLC-LINKS: REQ-DSO-218
async function stackMaster() {
  if (master.busy) { masterCancel(); return; }
  if (ws.cur !== "compare") setWs("compare");
  const N = Math.max(2, +$("masterN").value || 64);
  // TRLC-LINKS: REQ-DSO-218
  const refuse = (why) => { masterSay("Master refused: " + why, "warn"); toast("Master refused: " + why, "warn"); };
  master.busy = true; master.abort = false; masterUI();
  try {
    await fetch("/api/sheets/set", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ row: "cmp.master_depth", value: N }) });
    const r = await masterAct("stack");
    if (!r.ok) { refuse(scopeText(r.error || r.notice || "the scope did not start it")); return; }
    const t0 = Date.now();
    let text = "stacking";
    while (text === "stacking" || text === null) {
      if (master.abort) { await masterAct("cancel"); masterSay("Master cancelled."); return; }
      if (Date.now() - t0 > 120000) { await masterAct("cancel"); refuse("the scope's average did not complete in two minutes: the trigger source must repeat."); return; }
      masterSay("The scope is averaging " + N + " captures for the master… " + Math.round((Date.now() - t0) / 1000) + " s");
      await msleep(400);
      text = await masterRow();
    }
    const m = /^REF A: (\d+) x C(\d)/.exec(text);
    if (!m) { // the scope stopped the stack: its notice says why
      const s = await masterStatus();
      refuse(scopeText(s && s.panel && s.panel.Notice) || "the scope stopped the stack");
      return;
    }
    const j = await (await fetch("/api/refs", within(STATUS_WAIT_MS))).json().catch(() => null);
    const a = j && j.ok && j.refs && j.refs[0];
    if (a && a.has) { refsTaken++; loadScopeRef("A", a, "master ×" + m[1]); } // newer than any read still on its way
    const mask = feature("mask");
    masterSay("Master ×" + m[1] + " of " + chanName(+m[2]) + " stored as REF A on the scope and here; " + (mask.ok ?
      "the scope builds the mask from the live captures after it and tests them." :
      "no mask test follows: " + (mask.why || "this scope runs none") + "."));
    toast("Master ×" + m[1] + ": REF A stored, the scope's mask test runs");
    await masterStatus();
  } catch (e) {
    masterSay("Master failed: " + (e && e.message ? e.message : e), "warn");
  } finally {
    master.busy = false; master.abort = false;
    masterUI();
  }
}
// ---- reviews: a separate activation after the opening one is released -------
// releaseGate arms btn (Start, Replace) only after the activation that opened
// its review has been released: a key held, auto-repeated or still down, or
// the pointer press that opened it, never reaches the confirming button.
// byKey: the review was opened from the keyboard (a key is still down).
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-306
function releaseGate(btn, byKey) {
  const g = { armed: !byKey, off: null };
  btn.dataset.armed = g.armed ? "1" : "";
  // TRLC-LINKS: REQ-DSO-306
  const arm = () => { g.armed = true; btn.dataset.armed = "1"; g.off(); };
  // TRLC-LINKS: REQ-DSO-306
  g.off = () => { window.removeEventListener("keyup", arm, true); window.removeEventListener("pointerup", arm, true); };
  if (!g.armed) { window.addEventListener("keyup", arm, true); window.addEventListener("pointerup", arm, true); }
  return g;
}
// openedByKey: the event that opened a review came from a key (a click a key
// fires has detail 0).
// TRLC-LINKS: REQ-DSO-306
function openedByKey(ev) { return !ev || ev.type === "keydown" || (ev.type === "click" && ev.detail === 0); }

// gateGuard makes a confirming button ignore auto-repeated keys and any
// activation before its gate is armed.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-306
function gateGuard(btn, gateOf, run) {
  btn.addEventListener("keydown", (e) => { if (e.repeat && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); e._repeat = true; } });
  btn.addEventListener("click", (e) => {
    const g = gateOf();
    if (!g || !g.armed) { e.preventDefault(); return; }
    run();
  });
}

// ---- the master review (COMPARE again, or Stack master…) ---------------------
let mrGate = null;
// masterReview opens "Start master?" at the top of the inspector: what it
// replaces (REF A), the trigger source and the depth, with the focus on
// Cancel. Start takes effect only on its own activation after the opening key
// or press is released; Cancel and Esc write nothing. Opening it changes no
// view; while a master runs it says so and offers nothing to start.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-306, REQ-DSO-302
function masterReview(opener, fromKey) {
  if (ws.cur !== "compare") setWs("compare");
  const ev = window.event;
  const byKey = !!fromKey || openedByKey(ev);
  $("mrSrc").textContent = st ? chanName(trigChan()) : "—";
  $("mrN").textContent = (+$("masterN").value || 64) + " captures";
  const a = refs.A;
  $("mrRef").textContent = a ? (a.label || refChans(a).map(chanName).join("+") || "stored") + " · replaced" : "empty";
  $("mrStart").disabled = master.busy;
  $("mrNote").textContent = master.busy ? "A master is running: Esc or Cancel master stops it." :
    byKey ? "Start waits for the key to be released: a held key never starts it." : "Cancel writes nothing.";
  if (mrGate) mrGate.off();
  mrGate = releaseGate($("mrStart"), byKey);
  openEditor("p-master", opener || $("masterBtn"));
  $("mrCancel").focus({ preventScroll: true });
}
gateGuard($("mrStart"), () => mrGate, () => {
  if (master.busy) return; // never a second master over a running one
  if (mrGate) mrGate.off();
  mrGate = null;
  closeEditor();
  stackMaster();
});
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-306
$("masterBtn").onclick = (e) => { if (master.busy) masterCancel(); else masterReview($("masterBtn"), openedByKey(e)); };
$("masterBtn").dataset.editor = "p-master";
WS_HOOKS.push({
  // TRLC-LINKS: REQ-DSO-306
  editor(id, open) { if (id === "p-master" && !open && mrGate) { mrGate.off(); mrGate = null; } },
});

// ---- storing over an occupied reference ---------------------------------------
let refPending = null, refGate = null, refAsk = "";
// refStore stores the screen as REF slot: an empty slot at once; an occupied
// one after the inline review names it and what replaces it, focus on Cancel.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-227
function refStore(slot, ev) {
  if (!refs[slot]) { refConfirmClose(); saveRef(slot); return; }
  refReview(slot, "Replace", " with the scope's screen now?", ev);
}
// refReview asks before REF slot is lost: act names what is done, the rest of the
// question follows what it holds.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-203
function refReview(slot, act, rest, ev) {
  // from All settings too: the review shows in COMPARE's panel
  revealControl($("refSave" + slot));
  if (ws.maxed[ws.cur]) toggleMax(null);
  refPending = slot;
  refAsk = act;
  const r = refs[slot];
  $("refConfirmMsg").textContent = act + " REF " + slot + " (" + (r.label || refChans(r).map(chanName).join("+") || "stored") + ")" + rest;
  $("refConfirmYes").textContent = act + " " + slot;
  if (refGate) refGate.off();
  refGate = releaseGate($("refConfirmYes"), openedByKey(ev));
  $("refConfirm").hidden = false;
  $("refConfirmNo").focus({ preventScroll: true });
}
// TRLC-LINKS: REQ-DSO-306
function refConfirmClose(back) {
  const slot = refPending;
  refPending = null;
  if (refGate) { refGate.off(); refGate = null; }
  $("refConfirm").hidden = true;
  if (back && slot) $((refAsk === "Clear" ? "refClear" : "refSave") + slot).focus({ preventScroll: true });
}
// TRLC-LINKS: REQ-DSO-306
for (const slot of ["A", "B"]) $("refSave" + slot).onclick = (e) => refStore(slot, e);
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-203
for (const slot of ["A", "B"]) $("refClear" + slot).onclick = (e) => { if (refs[slot]) refReview(slot, "Clear", " on the scope, the phone and here?", e); };
// TRLC-LINKS: REQ-DSO-306
$("refConfirmNo").onclick = () => refConfirmClose(true);
gateGuard($("refConfirmYes"), () => refGate, () => {
  const slot = refPending;
  refConfirmClose(true);
  if (!slot) return;
  if (refAsk === "Clear") refAct(slot, "clear"); else saveRef(slot);
});
$("refConfirm").addEventListener("keydown", (e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); refConfirmClose(true); } });

// ---- the toolbar's REF A / REF B / Math ------------------------------------------
let cmpLastMath = "c1-c2";
// cmpBar keeps the toolbar's toggles on what is shown.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-203
function cmpBar() {
  for (const [id, on, dis] of [["cmpA", !!(refs.A && refs.A.show), !refs.A], ["cmpB", !!(refs.B && refs.B.show), !refs.B], ["cmpMath", mathFn !== "off", false]]) {
    const b = $(id), v = String(on);
    if (b.getAttribute("aria-pressed") !== v) b.setAttribute("aria-pressed", v);
    if (b.disabled !== dis) b.disabled = dis;
  }
  $("cmpA").title = refs.A ? "Show or hide REF A" : "REF A is empty: Store A in the References panel";
  $("cmpB").title = refs.B ? "Show or hide REF B" : "REF B is empty: Store B in the References panel";
}
for (const slot of ["A", "B"]) {
  // TRLC-LINKS: REQ-DSO-203
  $("cmp" + slot).onclick = () => { const r = refs[slot]; if (r) refAct(slot, r.show ? "hide" : "show"); };
}
// TRLC-LINKS: REQ-DSO-203
$("cmpMath").onclick = () => {
  const el = $("mathFn");
  if (mathFn !== "off") cmpLastMath = mathFn;
  el.value = mathFn !== "off" ? "off" : cmpLastMath;
  el.dispatchEvent(new Event("change"));
  cmpBar();
};
$("mathFn").addEventListener("change", () => { if ($("mathFn").value !== "off") cmpLastMath = $("mathFn").value; cmpBar(); });
setInterval(() => { if (ws.cur === "compare") cmpBar(); }, 300);
WS_HOOKS.push({
  // TRLC-LINKS: REQ-DSO-203
  enter(id) { if (id === "compare") cmpBar(); },
});
