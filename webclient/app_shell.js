// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_shell.js — the instrument page's furniture around the plot (open-dso
// docs/ux design-system.md): the toolbar's acquisition state, trigger and
// timebase summaries; the rulers and the draggable badges in the plot's
// margins; the ticker under the overview; the typed value fields; the
// pending, refused and lost states of a write; and the stale picture while
// the scope is lost. Classic script; shares app.js globals. Everything here
// writes the DOM only when a value it shows changes.
"use strict";

// ---- pending, refused and lost writes ---------------------------------------
// The control the operator last activated: a write sent within a moment of
// it belongs to it. One activation sends one request; nothing is ever sent
// again by itself (a lost answer reads the status and waits for a press).
const pend = { el: null, t: 0, session: 0 };
// TRLC-LINKS: REQ-DSO-301
function pendCtl(t) {
  if (!t || !t.closest) return null;
  return t.closest(".seg[id], select[id], input[id], button[id]");
}
for (const ev of ["pointerdown", "keydown", "change", "click"]) {
  document.addEventListener(ev, (e) => {
    if (ev === "keydown" && !(e.key === "Enter" || e.key === " " || e.key.startsWith("Arrow") || e.key === "Home" || e.key === "End" || e.key === "PageUp" || e.key === "PageDown")) return;
    const c = pendCtl(e.target);
    if (c) { pend.el = c; pend.t = performance.now(); }
  }, true);
}

const NOT_SENT = "Not sent: the scope is not connected. Settings are suspended until it is back.";

// pendWrap wraps a write (send, sendBody, sheetSet, sendParams): the control shows
// pending after a short grace until the answer, a refusal restores the
// confirmed value with the scope's reason beside the control, and a lost
// answer reads the status again before a retry is offered.
// TRLC-LINKS: REQ-DSO-301, REQ-DSO-302, REQ-DSO-303
function pendWrap(fn) {
  return async function (...args) {
    if (shell.stale) {
      shellRefuse(pendRecent(), NOT_SENT);
      setTimeout(shellConfirmed, 0); // after the control's own handler, which shows what it asked for
      return { ok: false, stale: true };
    }
    const el = pendRecent(), session = pend.session;
    let tm = 0;
    if (el) tm = setTimeout(() => { el.classList.add("is-pending"); el.setAttribute("aria-busy", "true"); }, 120);
    let r;
    try { r = await fn.apply(this, args); } finally {
      clearTimeout(tm);
      if (el) { el.classList.remove("is-pending"); el.removeAttribute("aria-busy"); }
    }
    if (session !== pend.session) return { ok: false, stale: true }; // a reply of the session before a reconnect
    if (r && r.ok === false) {
      const why = r.err || r.error || "";
      if (why) shellRefuse(el, why);
      else if (!r.stale) shellLost(el);
    }
    return r;
  };
}
// TRLC-LINKS: REQ-DSO-301
function pendRecent() { return pend.el && performance.now() - pend.t < 800 ? pend.el : null; }

// shellConfirmed shows what the scope last said on every control: while it is
// lost no status comes to put a refused change back.
// TRLC-LINKS: REQ-DSO-301, REQ-DSO-303
function shellConfirmed() {
  if (!stServed) return;
  st = { ...stServed };
  for (const e of document.querySelectorAll("input, select, .seg")) e._userAt = 0;
  applyStatus();
  if (sheetsRows) sheetsShow(sheetsRows);
}

let refuseT = 0;
// shellRefuse puts the confirmed value back (the next status sets the
// control; its recent edit no longer holds it) and shows the scope's reason
// beside the control.
// TRLC-LINKS: REQ-DSO-301
function shellRefuse(el, why) {
  if (el) {
    el._userAt = 0;
    for (const c of el.querySelectorAll ? el.querySelectorAll("[id]") : []) c._userAt = 0;
    el.classList.add("is-refused");
    setTimeout(() => el.classList.remove("is-refused"), 2600);
  }
  kickStatus();
  const tip = $("refuseTip");
  tip.textContent = scopeText(why);
  tip.hidden = false;
  if (el && el.getClientRects().length) {
    const r = el.getBoundingClientRect();
    const below = r.bottom + 40 < innerHeight;
    tip.style.left = Math.max(8, Math.min(innerWidth - 340, r.left)) + "px";
    tip.style.top = (below ? r.bottom + 6 : r.top - 34) + "px";
  } else { tip.style.left = "50%"; tip.style.top = "64px"; }
  announce(tip.textContent);
  clearTimeout(refuseT);
  refuseT = setTimeout(() => { tip.hidden = true; }, Math.max(3200, why.length * 60));
}
// numTyped is the number field id holds, the one way a number field is read: null
// for one that is empty, no number, or outside its limits (o.min and o.max, else
// the field's own), which is refused with words and shows its value of before
// again (was; without it the last one taken). id may be the field itself, name is
// the setting in the reason. o.int takes whole numbers only, o.blank is what an empty field means
// where that is a choice (Auto), o.clamp takes the limit passed and says so.
// TRLC-LINKS: REQ-DSO-301, REQ-DSO-317
function numTyped(id, name, was, o = {}) {
  const el = typeof id === "string" ? $(id) : id, txt = el.value.trim().replace(",", ".").replace("\u2212", "-");
  const bad = el._bad || el.validity && el.validity.badInput; // a number input gives "" for a text that is no number
  if (txt === "" && !bad && o.blank !== undefined) { el._num = ""; return o.blank; }
  // TRLC-LINKS: REQ-DSO-301
  const lim = (k, none) => o[k] !== undefined ? o[k] : el[k] !== undefined && el[k] !== "" ? +el[k] : none;
  const lo = lim("min", -Infinity), hi = lim("max", Infinity);
  let v = txt === "" || bad ? NaN : Number(txt), why = "";
  const range = Number.isFinite(lo) && Number.isFinite(hi) ? lo + " to " + hi : Number.isFinite(lo) ? lo + " or more" : "up to " + hi;
  if (!Number.isFinite(v)) why = txt === "" && !bad ? "a number is needed" : "that is not a number";
  else if (o.int && !Number.isInteger(v)) why = "a whole number is needed";
  else if (v < lo || v > hi) {
    if (o.clamp) { v = v < lo ? lo : hi; el.value = v; toast(name + " takes " + range + ": set to " + v, "warn"); } else why = range;
  }
  if (!why) { el._num = v; return v; }
  numPut(el, was !== undefined && was !== null && !Number.isNaN(was) ? was : el._num !== undefined ? el._num : el.defaultValue);
  shellRefuse(el, name + " not changed: " + why + ".");
  return null;
}
// numPut shows v in number field id as its value.
// TRLC-LINKS: REQ-DSO-301
function numPut(id, v) { const el = typeof id === "string" ? $(id) : id; el._bad = false; el._num = v; el.value = v; }
// shellLost: no answer came. The status is read again (so the control shows
// what the scope has) and the operator decides whether to press again.
// TRLC-LINKS: REQ-DSO-301, REQ-DSO-302
function shellLost(el) {
  if (el) el._userAt = 0;
  kickStatus();
  if (!shell.stale) toast("No answer from the scope. Its status was read again; press again to retry.", "warn");
}

// TRLC-LINKS: REQ-DSO-317
function announce(msg) { const a = $("announce"); if (a) a.textContent = msg; }

send = pendWrap(send);
sendBody = pendWrap(sendBody);
sheetSet = pendWrap(sheetSet);
sendParams = pendWrap(sendParams);

// ---- connection: the stale picture ---------------------------------------------
const shell = { okAt: performance.now(), failAt: 0, stale: false, frozenSeq: 0, chip: "", rulersOk: false, lvlY: -99, lvlSide: 0, offY: [], key: new Float64Array(12), frameT: 0 };
// applyStatus follows every status read.
const _applyStatus = applyStatus;
// TRLC-LINKS: REQ-DSO-303
applyStatus = function () {
  if (shell.stale && shell.okAt > shell.failAt) shellReconnected(); // answered: a control set here says nothing of the scope
  const r = _applyStatus.apply(this, arguments);
  if (st) shellNotes();
  return r;
};
// ANSWER_WAIT_MS bounds the wait for the start of an answer to any request that
// names no end of its own: longer than whatever the scope does before it
// answers. What a request holds (a list's "reading" mark, a queue) is let go
// when the scope went meanwhile. A long download has its time.
const ANSWER_WAIT_MS = 60000;
// TRLC-LINKS: REQ-DSO-303
function answeredFetch(u, o) {
  const c = new AbortController(), tm = setTimeout(() => c.abort(), ANSWER_WAIT_MS);
  return _fetch.call(window, u, { ...o, signal: c.signal }).finally(() => clearTimeout(tm));
}
// a status read that fails marks the loss; one that answers, the scope
const _fetch = window.fetch;
// TRLC-LINKS: REQ-DSO-303
window.fetch = function (u, o) {
  const api = typeof u === "string" && u.startsWith("/api/");
  // a page taken over asks nothing more: the scope would refuse it, and be as busy
  if (api && superseded) return Promise.resolve(new Response('{"ok":false,"error":"another browser has the scope"}', { status: 409, headers: { "Content-Type": "application/json" } }));
  // every request says which page sends it: the scope refuses a page taken over
  // TRLC-LINKS: REQ-DSO-161
  if (api && myEpoch) o = { ...o, headers: { ...(o && o.headers), "X-Dso-Epoch": String(myEpoch) } };
  const p = api && !(o && o.signal) ? answeredFetch(u, o) : _fetch.call(this, u, o);
  if (api) p.then((r) => { if (r.status === 409 && r.headers.get("X-Dso-Epoch") === "superseded") showSuperseded(); }, () => {});
  if (typeof u === "string" && u.startsWith("/api/status")) {
    p.then((r) => { if (r.ok) shell.okAt = performance.now(); else shell.failAt = performance.now(); },
      () => { shell.failAt = performance.now(); });
  }
  return p;
};
// a frame that arrives says the scope is there too
const _applyFrame = applyFrame;
// TRLC-LINKS: REQ-DSO-303
applyFrame = function () { shell.okAt = performance.now(); if (shell.stale && st) shellReconnected(); return _applyFrame.apply(this, arguments); };
// TRLC-LINKS: REQ-DSO-303
function shellWatch() {
  // lost: a status read failed and nothing has answered for a while (a slow
  // read under load is not a loss)
  const lost = !!st && shell.failAt > shell.okAt && performance.now() - shell.okAt > 3000 && !document.hidden;
  if (lost && !shell.stale) {
    shell.stale = true;
    pend.session++; // replies to requests sent before now are discarded
    document.body.classList.add("is-stale");
    $("stale").hidden = false;
    $("stale").textContent = "Connection lost · " + (frame ? "frame " + frame.seq + " is shown" : "no frame") + " · settings are suspended";
    shellConfirmed(); // one sent as it went was not answered
    shellStatus();
  }
}
setInterval(shellWatch, 700);
// TRLC-LINKS: REQ-DSO-303
$("updBar").onclick = () => location.reload();
// shellReconnected: the scope answers again. The capabilities and status
// are read again before fresh frames are trusted; nothing sent before the
// loss is sent again.
// TRLC-LINKS: REQ-DSO-303, REQ-DSO-302
function shellReconnected(why) {
  shell.stale = false;
  pend.session++;
  document.body.classList.remove("is-stale");
  $("stale").hidden = true;
  if (typeof capsGenSeen !== "undefined") capsGenSeen = undefined; // capsFollow reads the caps again
  // the client epoch (REQ-DSO-161) is checked by the next frame request: a
  // page another browser superseded meanwhile is told so, never reclaims
  toast(why || "The scope is back: capabilities and settings were read again.");
}

// trigWaits reports a trigger waited for: the scope says so, or, on one that
// has no such field, Normal mode acquires and its record count stands still
// for longer than a record at this timebase takes. The last frame's own mark
// ("triggered") is then of the past.
// TRLC-LINKS: REQ-DSO-304
function trigWaits() {
  if (!st || !st.running) return false;
  if (st.waiting !== undefined) return !!st.waiting;
  if (!st.norm || !(st.frames >= 0) || shell.recs !== st.frames) return false;
  return performance.now() - shell.recsAt > Math.max(1200, 25e3 * (st.tdiv_s || st.displayed_sdiv_s || 0));
}

// ---- acquisition state, trigger and timebase summaries -------------------------
// acqState is the scope's acquisition state, apart from Run/Stop and Single
// (the actions), and apart from Freeze, which holds only this page's picture.
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-305, REQ-DSO-315
function acqState() {
  if (shell.stale) return { t: "Disconnected", c: "is-off" };
  if (!st) return { t: "Connecting…", c: "is-off" };
  if (autosetBusy) return { t: "Autoset · searching", c: "is-pend" };
  let s;
  const ds = st.stream && st.stream.state; // a decoded stream runs, the captures stopped for it
  if (ds === "STREAM") s = { t: "Running · stream", c: "" };
  else if (ds === "START") s = { t: "Stream · starting", c: "is-pend" };
  else if (!st.running) s = { t: shell.oneShot ? "Stopped · single" : "Stopped", c: "is-stop" };
  else if (st.capture_fault) s = { t: "No captures", c: "is-pend", prev: true };
  else if (st.single) s = { t: "Single · waiting", c: "is-pend", prev: true };
  else if (st.roll) s = { t: "Running · roll", c: "" };
  else if (trigWaits() || (st.norm && !(frame && frame.trigd))) s = { t: "Running · waiting", c: "is-pend", prev: !!st.norm };
  else if (frame && frame.trigd) s = { t: "Running · triggered", c: "" };
  else s = { t: "Running · auto", c: "" };
  if (frozen) return { t: "Frozen · " + (st.running ? "running" : "stopped"), c: "is-pend", frozen: true };
  return s;
}

// trigSlope is the running slope: rising, falling, or either where the scope
// has it.
// TRLC-LINKS: REQ-DSO-304
function trigSlope() {
  const s = st.trig && st.trig.params && st.trig.params.slope;
  return s === "either" ? s : st.trig_rising ? "rising" : "falling";
}

// trigSummary is the toolbar's trigger: type, source, slope and level.
// TRLC-LINKS: REQ-DSO-304
function trigSummary() {
  if (!st) return "—";
  const lvl = Number.isFinite(st.trig_volts) ? eng(st.trig_volts, "V") : "—";
  const type = (st.trig && st.trig.type) || "edge";
  return (type === "edge" ? "" : trigTypeLabel(type) + " ") + chanName(trigChan()) + " " + { rising: "↗", falling: "↘", either: "↕" }[trigSlope()] + "  " + lvl;
}

// shellSay shows a short note in the ticker: what just changed.
// TRLC-LINKS: REQ-DSO-310
function shellSay(text) { shell.say = text; shell.sayAt = performance.now(); shell.frameT = 0; if (st) shellStatus(); }

// shellFaults says that a part of the scope failed and began again, or a request
// did, when the status counts one more than before: the scope's own screen says it
// too. One that comes again and again is said once a minute.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-303
function shellFaults() {
  const now = { run: st.run_id, program: st.program_faults || 0, handler: st.handler_panics || 0 }, was = shell.faults;
  shell.faults = now;
  if (!was) return; // those from before the page was opened
  const same = was.run === now.run, t = performance.now(); // else the scope started again, and counts from 0
  for (const [kind, head, what] of [["program", "Part of the scope restarted after a fault", st.last_fault], ["handler", "A request to the scope ended in a fault", st.last_panic]]) {
    if (now[kind] <= (same ? was[kind] : 0)) continue;
    const text = head + (what ? ": " + scopeText(what) : "");
    if (shell.faultSaid === text && t - shell.faultT < 60000) continue;
    shell.faultSaid = text; shell.faultT = t;
    toast(text, "warn");
  }
}

// shellNotes says in the ticker what a status read changed: the trigger's
// place, a channel hidden or shown, a probe factor, a finished single shot.
// It follows the scope, so a change made at the panel is named too.
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-310
function shellNotes() {
  const now = { pos: Math.round((Number.isFinite(st.trig_pos_frac) ? st.trig_pos_frac : 0.5) * 100), single: !!st.single, run: !!st.running, ch: chanNums().map((n) => [n, !!st["on" + n], st["probe" + n] || 1]) };
  // with no frames coming, a setting the plot draws (the level's line, an
  // offset) shows with a redraw of the held picture; so does the stop itself, for
  // the figure that waits for samples (figureWaits)
  now.sig = !!st.running + "|" + st.trig_volts + "|" + st.trig_source + "|" + chanNums().map((n) => st["off" + n + "_v"] + "," + st["vdiv" + n]).join();
  const was = shell.seen;
  shell.seen = now;
  shellFaults();
  // the scope runs other software than when the page was loaded: its scripts
  // are the old ones until it is loaded again
  if (shell.version === undefined) shell.version = st.version;
  const upd = $("updBar"), other = !!st.version && st.version !== shell.version;
  if (upd.hidden === other) { upd.hidden = !other; if (other) { upd.textContent = "The scope was updated to " + st.version + ": press to load its new page"; announce(upd.textContent); } }
  if (shell.recs !== st.frames) { shell.recs = st.frames; shell.recsAt = performance.now(); }
  if (was && was.sig !== now.sig && (!st.running || st.norm)) scheduleRender();
  if (st.running) shell.oneShot = false;
  if (!was || was.ch.length !== now.ch.length) return;
  if (was.single && !st.running) { shell.oneShot = true; return; }
  if (now.pos !== was.pos) return shellSay(now.pos === 50 ? "Trigger centered" : "Pre-trigger " + now.pos + "%");
  now.ch.forEach(([n, on, p], i) => {
    if (on !== was.ch[i][1]) shellSay(chanName(n) + (on ? " shown" : " hidden"));
    else if (p !== was.ch[i][2]) shellSay(p === 1 ? chanName(n) + " · probe 1×" : chanName(n) + " · tip volts at " + p + "×");
  });
}

// shellStatus writes the toolbar, ticker and value fields from the status
// and frame; called per status read and per rendered frame (cheap: only a
// change is written).
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-305, REQ-DSO-310, REQ-DSO-315
function shellStatus() {
  const s = acqState();
  const chip = $("trigChip");
  if (shell.chip !== s.t + s.c) {
    shell.chip = s.t + s.c;
    chip.className = "state " + s.c;
    shellHold(chip, s.t);
    chip.dataset.state = st ? trigState() : "";
  }
  const b = document.body.classList;
  b.toggle("is-autoset", !!autosetBusy);
  b.toggle("is-frozen", !!frozen);
  b.toggle("is-prev", !!s.prev && !frozen);
  // the freeze button names its action
  const fl = $("freeze").querySelector(".lbl");
  if (fl) shellText(fl, frozen ? "Unfreeze" : "Freeze");
  if (frozen && !shell.frozenSeq && frame) shell.frozenSeq = frame.seq;
  if (!frozen) shell.frozenSeq = 0;
  shellHold($("trigSum"), trigSummary());
  shellText($("quickSub"), s.prev && !frozen ? "Previous" : frozen ? "Held frame" : shell.stale ? "Last capture" : "This capture");
  shellText($("trigSub"), st ? chanName(trigChan()) + " · " + trigChoiceLabel(trigSlope()) : "");
  shellTb();
  shellTicker(s);
  shellFields();
}

// shellText writes an element's text only when it changes.
// TRLC-LINKS: REQ-DSO-308
function shellText(el, t) {
  if (!el || el.textContent === t) return;
  el.textContent = t;
  if (el.classList.contains("ps")) el.title = t; // a pane's note may be shortened
}

// shellHold writes a text whose neighbours must stay where they are: the place
// keeps the width of the longest text it has shown, until the window or the
// workspace changes. The width is read only when a text is longer than any before.
// TRLC-LINKS: REQ-DSO-308
function shellHold(el, t) {
  shellText(el, t);
  if (t.length <= (el._long || 0)) return;
  el._long = t.length;
  const w = Math.ceil(el.getBoundingClientRect().width);
  if (w > (el._wide || 0)) { el._wide = w; el.style.minWidth = w + "px"; }
}
const HELD_TEXTS = ["trigChip", "trigSum", "tbSum", "posBtn", "tkView", "tkZoom", "tkRate", "tkFrame"];
// TRLC-LINKS: REQ-DSO-308
function shellHoldNone() { for (const id of HELD_TEXTS) { const el = $(id); el._long = el._wide = 0; el.style.minWidth = ""; } }
addEventListener("resize", shellHoldNone);
document.addEventListener("DOMContentLoaded", () => WS_HOOKS.push({
  // TRLC-LINKS: REQ-DSO-308
  enter() { shellHoldNone(); },
}));

// acqName is what the shown record went through, with the bandwidth that
// leaves, as the scope's head says it: "Avg 16 · 150 kHz" ("" a plain record).
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-308
function acqName(f, s) {
  const avg = /average \d+\/(\d+)/.exec(f.filter || ""), eres = /ERES (\d+)-point/.exec(f.filter || "");
  const name = avg ? "Avg " + avg[1] : eres ? "ERes " + eres[1] :
    s.acq_mode === 1 && s.running ? "Avg " + s.avg_count : s.acq_mode === 2 && s.running ? "ERes " + s.eres_len :
    s.acq_mode === 3 && !s.peak_why ? "Peak" : s.acq_mode === 4 ? "Precision" : "";
  return name && f.bandwidth_hz > 0 ? name + " · " + engTrim(+f.bandwidth_hz.toPrecision(2), "Hz") : name;
}

// shellRate is the shown record's mode, sample rate and depth.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-308
function shellRate() {
  if (view.mode === "BODE" || !frame || !(frame.sample_s > 0)) return "";
  const name = acqName(frame, st);
  return (name ? name + " · " : "") + engTrim(1 / (frame.capture_sample_s || frame.sample_s), "S/s") + "/ch" + (frame.capture_depth > 0 ? " · " + engTrim(frame.capture_depth, "S") : "");
}

// shellZoom is the view's zoom against the whole screen record (1: none).
// TRLC-LINKS: REQ-DSO-310
function shellZoom() {
  if (!frame || view.mode !== "YT" || !(frame.col_span_s > 0)) return 1;
  const hs = homeSpan(frame), w = view.win.b - view.win.a;
  return hs > 0 && w > 0 ? hs / w : 1;
}

// shellTb is the hardware time/div and, zoomed, the view's apart from it.
// TRLC-LINKS: REQ-DSO-310
function shellTb() {
  const hw = frame ? (frame.tdiv_s || frame.displayed_sdiv_s) : st ? (st.tdiv_s || st.displayed_sdiv_s) : 0;
  const z = shellZoom();
  const t = hw ? fmtTdiv(hw) + "/div" : "—";
  if (hw && Math.abs(z - 1) > 0.02) shellText($("tbSum"), t + " · view " + fmtTdiv(gridStepS(frame)) + "/div");
  else shellHold($("tbSum"), t);
  const pos = st && Number.isFinite(st.trig_pos_frac) ? Math.round(st.trig_pos_frac * 100) : 50;
  shellHold($("posBtn"), "Position " + pos + "%");
}

const VIEW_NAMES = { YT: "View", XY: "X-Y", FFT: "FFT", SPG: "Waterfall", BODE: "Bode" };
// shellSpan is what the plot shows, beside the view's name: the time across
// it, or an FFT's channel.
// TRLC-LINKS: REQ-DSO-310
function shellSpan() {
  if (view.mode === "FFT" || view.mode === "SPG") return chanName(pkChannel());
  if (view.mode === "XY") return chanName(xyPair[0]) + " · " + chanName(xyPair[1]);
  const s = frame && view.mode === "YT" ? (view.win.b - view.win.a) * (frame.col_span_s || 0) : 0;
  return s > 0 ? engTrim(s, "s") : "";
}
// engTrim is eng to four digits without trailing zeros (5 ms, 1.024 MS/s).
// TRLC-LINKS: REQ-DSO-310, REQ-DSO-311
function engTrim(x, unit) {
  let s = eng(x, unit, 4);
  if (/^-?1000 /.test(s)) s = eng(x * 1.0002, unit, 4); // 999.97 µs reads 1 ms
  return s.replace(/(\.\d*?)0+(?= )/, "$1").replace(/\.(?= )/, "");
}
// shellTicker is the line under the overview: the view, its zoom, a note,
// the sample rate and length of the record shown and the frame's identity
// (fresh, previous, held or stale).
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-305, REQ-DSO-310, REQ-DSO-313
function shellTicker(s) {
  shellText($("tkName"), VIEW_NAMES[view.mode] || view.mode);
  shellHold($("tkView"), shellSpan());
  const z = shellZoom();
  shellHold($("tkZoom"), view.mode === "FFT" ? fftRangeText() : view.mode === "YT" ? "Zoom " + (Math.abs(z - 1) < 0.02 ? "1×" : z >= 1 ? (z < 10 ? +z.toFixed(1) : Math.round(z)) + "×" : "÷" + (1 / z).toFixed(1)) : "");
  shellHold($("tkRate"), shellRate());
  shellFrameNo(s);
  // the note: a warning first, then what the picture is
  let note = "", cls = "";
  const warn = shellWarn();
  if (warn) { note = warn; cls = "is-bad"; }
  else if (shell.stale) { note = "Connection lost · settings suspended"; cls = "is-bad"; }
  else if (frozen) { note = "Frozen · acquisition continues on the scope"; cls = "is-pend"; }
  else if (st.trig_rejected && st.running) { note = "Trigger level at the signal's edge: move it"; cls = "is-pend"; }
  else if (s.prev) { note = st.single ? "Armed · previous frame" : "Waiting · previous frame"; cls = "is-pend"; }
  else if (autosetBusy) { note = "Autoset · searching"; cls = "is-pend"; }
  else if (shell.say && performance.now() - shell.sayAt < 6000) { note = shell.say; cls = "is-say"; }
  else if (shell.oneShot && frame) { note = "Single captured · frame " + frame.seq; cls = "is-say"; }
  else if (typeof capsNote === "function" && capsNote()) { note = capsNote(); cls = "is-pend"; }
  const tn = $("tkNote");
  shellText(tn, note);
  if (tn.className !== "notice " + cls) tn.className = "notice " + cls;
}

// shellFrameNo is the shown frame's identity, the one text that moves with
// every capture.
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-305
function shellFrameNo(s) {
  let fr = "";
  if (frame) {
    if (shell.stale) fr = "Stale frame " + frame.seq;
    else if (frozen) fr = "Held frame " + (shell.frozenSeq || frame.seq);
    else if (s.prev) fr = "Previous frame " + frame.seq;
    else if (st && !st.running) fr = "Final frame " + frame.seq;
    else fr = "Frame " + frame.seq;
  }
  shellHold($("tkFrame"), fr);
}

// shellWarn is a capture-integrity warning, as the status line has it.
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-311
function shellWarn() {
  if (!st) return "";
  if (st.notice) return scopeText(st.notice);
  if (st.stuck_suspect) return "Acquisition degraded · captures incomplete";
  if ((frame && frame.degraded) || st.degraded) return "Degraded capture";
  if (st.adc_fault) return st.adc_fault;
  if (st.sound_held && !(ws.cur === "sound")) return st.sound_held;
  return "";
}

// ---- typed value fields -----------------------------------------------------------
// A value field takes a typed value with an SI prefix (1.5, 200m, -0.3 V),
// steps on the arrow keys and the wheel, commits on Enter or leaving, and
// gives back its value on Esc (before Esc closes anything else). Minus and
// micro are read as any keyboard writes them. With unit, a text in another one
// is no value.
// TRLC-LINKS: REQ-DSO-317
function parseSI(txt, unit) {
  const m = /^\s*([-+]?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?)\s*([GMKkmuµnp]?)\s*([vVwW]|[hH][zZ]|[sS](?:\/[sS])?)?(?:\/[dD][iI][vV])?\s*$/.exec(String(txt).replace(",", ".").replace(/\u2212/g, "-").replace("\u03bc", "µ"));
  if (!m || typeof unit === "string" && m[3] && m[3].toLowerCase() !== unit.toLowerCase()) return NaN;
  const k = { G: 1e9, M: 1e6, K: 1e3, k: 1e3, "": 1, m: 1e-3, u: 1e-6, "µ": 1e-6, n: 1e-9, p: 1e-12 }[m[2]];
  return parseFloat(m[1]) * k;
}

// FIELDS: each value field's reader (the confirmed value), step and commit.
const FIELDS = {
  lvlIn: {
    // TRLC-LINKS: REQ-DSO-301
    get: () => st && st.trig_volts,
    // TRLC-LINKS: REQ-DSO-317
    step: () => vdivTip(trigChan()) / 25,
    // TRLC-LINKS: REQ-DSO-301
    set: (v) => fieldLevel(v),
    unit: "V",
  },
  lvlIn2: {
    // TRLC-LINKS: REQ-DSO-301
    get: () => st && st.trig_volts,
    // TRLC-LINKS: REQ-DSO-317
    step: () => vdivTip(trigChan()) / 25,
    // TRLC-LINKS: REQ-DSO-301
    set: (v) => fieldLevel(v),
    unit: "V",
  },
  off1In: {
    // TRLC-LINKS: REQ-DSO-301
    get: () => st && st.off1_v,
    // TRLC-LINKS: REQ-DSO-317
    step: () => vdivTip(1) / 25,
    // TRLC-LINKS: REQ-DSO-301
    set: (v) => fieldOffset(1, v),
    unit: "V",
  },
  off2In: {
    // TRLC-LINKS: REQ-DSO-301
    get: () => st && st.off2_v,
    // TRLC-LINKS: REQ-DSO-317
    step: () => vdivTip(2) / 25,
    // TRLC-LINKS: REQ-DSO-301
    set: (v) => fieldOffset(2, v),
    unit: "V",
  },
};
// vdivTip is channel n's V/div at the probe tip (the probe applied once).
// TRLC-LINKS: REQ-DSO-318
function vdivTip(n) { return ((st && st["vdiv" + n]) || 1) * probeOf(n); }
// TRLC-LINKS: REQ-DSO-301
function fieldLevel(v) {
  st.trig_volts = v; $("lvl").value = v; $("lvlv").textContent = eng(v, "V");
  sendTrigLevel(v); scheduleRender();
}
// fieldOffset sets channel n's offset (v at the tip; the scope takes it at
// the BNC: the probe factor once).
// TRLC-LINKS: REQ-DSO-318
function fieldOffset(n, v) {
  st["off" + n + "_v"] = v; $("off" + n).value = v; $("off" + n + "v").textContent = eng(v, "V");
  sendChan("offset", n, v / probeOf(n)); scheduleRender();
}
// fmtField is a field's value as typed back: engineering, three digits.
// TRLC-LINKS: REQ-DSO-311
function fmtField(v, unit) { return Number.isFinite(v) ? eng(v, unit) : "—"; }

// TRLC-LINKS: REQ-DSO-317, REQ-DSO-301
function fieldInit(id) {
  const el = $(id), F = FIELDS[id];
  if (!el) return;
  // TRLC-LINKS: REQ-DSO-317
  const commit = () => {
    // the field shows three digits: a text the operator did not change (a
    // bare Enter, or the change event that follows a commit) is not a value
    // they chose, so it sends nothing
    if (el.value === el._shown) return true;
    const v = parseSI(el.value, F.unit);
    if (!Number.isFinite(v)) {
      el.setAttribute("aria-invalid", "true");
      const name = (el.getAttribute("aria-label") || "Value").replace(/ value$/, "");
      shellRefuse(el, name + " not changed: " + (el.value.trim() ? "\"" + el.value.trim() + "\" is not a value in " + F.unit + ", as 200m or 1.5 " + F.unit : "a value is needed") + ".");
      return false;
    }
    el.removeAttribute("aria-invalid");
    if (!st) { shellRefuse(el, NOT_SENT); return false; } // nothing said yet
    el._userAt = performance.now();
    if (v !== F.get()) F.set(v);
    el.value = el._shown = el._orig = fmtField(v, F.unit);
    return true;
  };
  // TRLC-LINKS: REQ-DSO-317
  const stepBy = (d) => {
    const cur = Number.isFinite(parseSI(el.value, F.unit)) ? parseSI(el.value, F.unit) : F.get() || 0, s = F.step();
    const v = Math.round((cur + d * s) / s) * s;
    el.value = fmtField(+v.toPrecision(6), F.unit);
    clearTimeout(el._stepT);
    el._stepT = setTimeout(commit, 220); // a run of steps sends once
  };
  el.addEventListener("focus", () => { el._orig = el._shown = el.value; el.select(); });
  el.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); clearTimeout(el._stepT); commit(); }
    else if (e.key === "Escape") {
      clearTimeout(el._stepT); // a step not sent yet is cancelled too
      if (el.value !== el._orig) { e.preventDefault(); e.stopPropagation(); el.value = el._orig; el.removeAttribute("aria-invalid"); }
      else el.blur();
    } else if (e.key === "ArrowUp" || e.key === "ArrowDown") { e.preventDefault(); stepBy((e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1)); }
  });
  el.addEventListener("change", commit);
  el.addEventListener("wheel", (e) => {
    if (document.activeElement !== el) return;
    e.preventDefault();
    const n = wheelSteps(el, e);
    if (n) stepBy(-n * (e.shiftKey ? 10 : 1));
  }, { passive: false });
}
for (const id of Object.keys(FIELDS)) fieldInit(id);

// shellFields shows each field's confirmed value unless it is being edited.
// TRLC-LINKS: REQ-DSO-301
function shellFields() {
  for (const id in FIELDS) {
    const el = $(id);
    if (!el || (el._userAt && performance.now() - el._userAt < 1500)) continue;
    const focused = document.activeElement === el;
    if (focused && el.value !== el._shown) continue; // being edited
    if (!focused) el.removeAttribute("aria-invalid"); // left with a text that is no value: its own is back
    const t = fmtField(FIELDS[id].get(), FIELDS[id].unit);
    if (el.value !== t) { el.value = t; if (focused) { el._shown = el._orig = t; el.select(); } }
  }
}

// ---- rulers and badges ---------------------------------------------------------
// The plot's margins carry the rulers (CH1 volts left, CH2 right, time
// below) and the badges that move what they mark: each channel's offset,
// the trigger level and position, and the cursors. They are DOM elements
// positioned by transform, rewritten only when their place or text changes.
const box = { w: 0, h: 0 };
const ro = new ResizeObserver(() => { const r = $("scopebox").getBoundingClientRect(); box.w = r.width; box.h = r.height; shell.rulersOk = false; });
ro.observe($("scopebox"));

// The rulers' inputs as last drawn: numbers in one array, so a frame that
// moves nothing costs a comparison and no text or DOM work. Times go in as
// what decides the labels' places (the trigger's place in the view and the
// view's length), which a trigger-locked picture keeps from frame to frame.
const RU = { now: new Float64Array(20), was: new Float64Array(20), pool: new Map() };

// ruLabel writes label k of a ruler (its text, place and class), reusing the
// elements; ruEnd hides the ones past the last.
// TRLC-LINKS: REQ-DSO-308
function ruLabel(host, k, text, x, y, cls) {
  let p = RU.pool.get(host);
  if (!p) RU.pool.set(host, p = []);
  let e = p[k];
  if (!e) { e = p[k] = document.createElement("i"); host.appendChild(e); }
  if (e.hidden) e.hidden = false;
  if (e.textContent !== text) e.textContent = text;
  const t = `translate(${x.toFixed(1)}px,${y.toFixed(1)}px)`;
  if (e.style.transform !== t) e.style.transform = t;
  if (e.className !== cls) e.className = cls;
}
// TRLC-LINKS: REQ-DSO-308
function ruEnd(host, k) { const p = RU.pool.get(host); if (p) for (; k < p.length; k++) if (!p[k].hidden) p[k].hidden = true; }

// RU_UNITS: the prefix a ruler's labels share, chosen from its largest value.
const RU_UNITS = [[1e9, "G"], [1e6, "M"], [1e3, "k"], [1, ""], [1e-3, "m"], [1e-6, "µ"], [1e-9, "n"], [1e-12, "p"]];
// TRLC-LINKS: REQ-DSO-308
function ruUnit(max) { return RU_UNITS.find((u) => max >= u[0] * 0.999) || RU_UNITS[RU_UNITS.length - 1]; }
// ruNum is a label in the ruler's unit: no more digits than it needs, and
// where the lines are step apart enough to tell two of them.
// TRLC-LINKS: REQ-DSO-308
function ruNum(v, k, step) {
  const x = v / k;
  if (Math.abs(x) < 1e-6 && !(step > 0 && Math.abs(v) > step / 2)) return "0";
  const d = step > 0 ? Math.floor(Math.log10(Math.abs(v))) - Math.floor(Math.log10(step)) + 2 : 4;
  return String(+x.toPrecision(Math.max(4, Math.min(12, d))));
}

// ruDecimals is the number of decimals one volt axis' labels share: enough to
// tell a twentieth of a division, fewer when the values are round or a label
// would outgrow the margin (five characters; a sixth where two divisions
// would read alike without it).
// TRLC-LINKS: REQ-DSO-308
function ruDecimals(lo, step, k, steps) {
  const v = [], u = step / k;
  for (let i = 0; i <= steps; i++) v.push(lo / k + i * u);
  let d = Math.max(0, Math.min(4, Math.ceil(-Math.log10(u / 20) - 1e-9)));
  // TRLC-LINKS: REQ-DSO-308
  const round = (n) => v.every((x) => Math.abs(x - +x.toFixed(n)) < u * 1e-3);
  // TRLC-LINKS: REQ-DSO-308
  const long = (n) => Math.max(...v.map((x) => x.toFixed(n).length));
  while (d > 0 && (round(d - 1) || (long(d) > 5 && (long(d) > 6 || 10 ** (1 - d) <= u / 2)))) d--;
  return d;
}

// ruSide labels one side with channel n's volts at each division line.
// TRLC-LINKS: REQ-DSO-308
function ruSide(host, head, n, right, ph) {
  const on = n && view["c" + n] && frame["vpc" + n];
  let k = 0, unit = "";
  if (on) {
    // inverted, the volts are those drawn (up is positive), their zero the trace's
    const vpc = frame["vpc" + n], off = (chanInv(n) ? -1 : 1) * (frame["off" + n + "_v"] || 0), z = chanZoom(n), sub = gridSubV();
    const lo = -100 / z * vpc - off, hi = 100 / z * vpc - off, u = ruUnit(Math.max(Math.abs(lo), Math.abs(hi)));
    unit = u[1] + "V";
    const step = 25 / z * vpc / sub, w = view.vwin, i0 = sub > 1 ? Math.max(0, Math.ceil(w.a * DIVY * sub)) : 0;
    const i1 = sub > 1 ? Math.min(DIVY * sub, Math.floor(w.b * DIVY * sub)) : DIVY;
    const dec = ruDecimals(lo + i0 * step, step, u[0], i1 - i0);
    for (let i = i0; i <= i1; i++) {
      const y = yFor(128 + (i / sub - DIVY / 2) * 25, 1) / CH * box.h;
      // the badges stand where they mark: a label under one is left out
      if (y < -2 || y > ph + 2 || badgeAt(right ? 1 : 0, y, 13)) continue;
      const v = (lo + i * step) / u[0];
      ruLabel(host, k++, (Math.abs(v) < 0.5 * 10 ** -dec ? 0 : v).toFixed(dec), 0, y - 6, "");
    }
  }
  ruEnd(host, k);
  shellText(head, on ? n + " · " + unit : "");
  const c = on ? chanColor(n) : "";
  if (head.style.color !== c) head.style.color = c;
}

// TRLC-LINKS: REQ-DSO-308, REQ-DSO-310, REQ-DSO-320
function shellRulers() {
  const yt = view.mode === "YT" && !!frame, fft = view.mode === "FFT" && !!frame;
  const nums = chanNums(), n1 = nums[0], n2 = nums[1] || 0, a = RU.now, w = view.win;
  a.fill(0);
  a[0] = yt ? 1 : fft ? 2 : 0; a[1] = box.w; a[2] = box.h; a[3] = view.vwin.a; a[4] = view.vwin.b; a[5] = decLaneOn() ? 1 : 0;
  if (yt) {
    const span = w.b - w.a;
    a[6] = Math.round(((frame.edge_frac >= 0 ? frame.edge_frac : 0.5) - w.a) / span * 2e3); // half a pixel
    a[7] = span * frame.col_span_s; a[8] = frame.tdiv_s;
    a[9] = view["c" + n1] ? frame["vpc" + n1] : 0; a[10] = frame["off" + n1 + "_v"]; a[11] = (chanInv(n1) ? -1 : 1) * chanZoom(n1);
    if (n2) { a[12] = view["c" + n2] ? frame["vpc" + n2] : 0; a[13] = frame["off" + n2 + "_v"]; a[14] = (chanInv(n2) ? -1 : 1) * chanZoom(n2); }
    a[15] = Math.round(shell.lvlY); a[16] = shell.lvlSide;
    if (nums.length > 2) { a[17] = Math.round(shell.offY[nums[2]]); a[18] = Math.round(shell.offY[nums[3]]); }
  } else if (fft) { a[6] = view.fwin.a; a[7] = view.fwin.b; a[8] = displayNyq(); }
  let same = shell.rulersOk;
  for (let i = 0; i < a.length; i++) {
    const v = a[i], o = RU.was[i];
    // the view's length is a product of floats: a millionth is no change
    if (v !== o && !(i === 7 && Math.abs(v - o) < 1e-6 * Math.abs(o)) && !(v !== v && o !== o)) { same = false; RU.was[i] = v; }
  }
  if (same) return;
  shell.rulersOk = true;
  $("rulers").classList.toggle("no-time", !yt && !fft);
  const H = box.h, ph = CH > 0 ? plotH() / CH * H : H, L = $("ruL"), R = $("ruR"), B = $("ruB");
  if (yt) { ruSide(L, $("ruUL"), n1, false, ph); ruSide(R, $("ruUR"), n2, true, ph); }
  else {
    let k = 0;
    if (fft) for (; k <= 8; k++) ruLabel(L, k, String(-10 * k), 0, k * H / 8 - 6, "ax");
    ruEnd(L, k); ruEnd(R, 0);
    shellText($("ruUL"), fft ? "dB" : ""); $("ruUL").style.color = "";
    shellText($("ruUR"), "");
  }
  let k = 0, unit = "";
  // TRLC-LINKS: REQ-DSO-308, REQ-DSO-320
  const at = (x, text, cls) => { // the end labels stay inside the plot's width
    const wd = text.length * 6.6;
    ruLabel(B, k++, text, Math.max(0, Math.min(box.w - wd, x - wd / 2)), 0, cls);
  };
  if (yt && frame.tdiv_s > 0 && frame.col_span_s > 0) {
    const span = w.b - w.a, step = gridStepS(frame), dt = step / frame.col_span_s, anchor = frame.edge_frac >= 0 ? frame.edge_frac : 0.5;
    const nLo = Math.ceil((w.a - anchor) / dt - 1e-3), nHi = Math.floor((w.b - anchor) / dt + 1e-3);
    const u = ruUnit(Math.max(Math.abs(nLo), Math.abs(nHi)) * step), every = Math.max(1, Math.ceil((nHi - nLo + 1) / 13));
    unit = u[1] + "s";
    for (let i = Math.ceil(nLo / every) * every; i <= nHi; i += every) at((anchor + i * dt - w.a) / span * box.w, ruNum(i * step, u[0], step), i ? "" : "o");
  } else if (fft) {
    const nyq = a[8], f0 = view.fwin.a * nyq, f1 = view.fwin.b * nyq, step = freqStep(f1 - f0), u = ruUnit(Math.max(f1, 1));
    unit = u[1] + "Hz";
    if (step > 0) for (let i = Math.ceil(f0 / step - 1e-3); i * step <= f1 + step * 1e-3; i++) at((i * step - f0) / (f1 - f0) * box.w, ruNum(i * step, u[0], step), "");
  }
  ruEnd(B, k);
  shellText($("ruUB"), unit);
}

// MARKS: the badges, made once.
const MARKS = {};
// TRLC-LINKS: REQ-DSO-317
function markEl(key, cls, label, aria) {
  let el = MARKS[key];
  if (el) return el;
  el = document.createElement("button");
  el.type = "button";
  el.className = "mk " + cls;
  el.textContent = label;
  el.setAttribute("aria-label", aria);
  el.dataset.key = key;
  el._pos = "";
  $("marks").appendChild(el);
  MARKS[key] = el;
  markWire(el, key);
  return el;
}

// markPlace puts a badge at (x, y) px of #plotwrap, or hides it; title makes
// its tip, asked for only when the badge moved or its value is another (at
// the plot's edge, or with another probe factor, it stands still).
// TRLC-LINKS: REQ-DSO-308
function markPlace(el, show, x, y, title, value) {
  const px = show ? Math.round(x) : -1e6, py = show ? Math.round(y) : 0;
  if (el._x === px && el._y === py && el._value === value) return;
  el._x = px; el._y = py; el._value = value;
  if (el.hidden === show) el.hidden = !show;
  if (show) { el.style.transform = `translate(${px}px,${py}px)`; if (title) el.title = title(); }
}

const PAD = { l: 38, r: 42, t: 24, b: 27 };
// chanSide is the margin a channel's badge, axis and trigger level stand in, as
// on the scope's screen: 0 the left (C1, C3), 1 the right (C2, C4).
// TRLC-LINKS: REQ-DSO-308
function chanSide(n) { return n % 2 ? 0 : 1; }
// badgeAt tells whether a badge of margin side stands within d px of y; skip
// (a channel, or 0 for the level) is not looked at, below counts only the
// channels before it.
// TRLC-LINKS: REQ-DSO-308
function badgeAt(side, y, d, skip, below) {
  let n = 0;
  if (skip !== 0 && shell.lvlSide === side && Math.abs(shell.lvlY - y) < d) n++;
  const ys = shell.offY;
  for (const c of chanNums()) if (c !== skip && !(below && c > skip) && chanSide(c) === side && Math.abs(ys[c] - y) < d) n++;
  return n;
}

// shellMarks places every badge for the current frame and view.
// TRLC-LINKS: REQ-DSO-308, REQ-DSO-317, REQ-DSO-319
function shellMarks() {
  if (!box.w) return;
  const yt = view.mode === "YT" && !!frame && !!st;
  const H = box.h, W = box.w, ph = CH > 0 ? plotH() / CH * H : H;
  // channel offsets and the trigger level, each in its channel's margin: the
  // margin's full width, or side by side where two would cover each other
  const ys = shell.offY;
  for (const n of chanNums()) {
    const on = yt && view["c" + n] && frame["vpc" + n];
    ys[n] = on ? yFor(chanCode(n, 128 + (mk && mk.kind === "off" + n && mk.v !== undefined ? mk.v : frame["off" + n + "_v"] || 0) / frame["vpc" + n]), chanZoom(n)) / CH * H : NaN;
    if (on) ys[n] = Math.max(0, Math.min(ph, ys[n]));
  }
  let showL = false, ly = 0;
  if (yt && Number.isFinite(st.trig_volts)) { ly = levelY(st.trig_volts) / CH * H; showL = true; }
  const cly = Math.max(0, Math.min(ph, ly));
  shell.lvlY = showL ? cly : -99;
  shell.lvlSide = chanSide(trigChan());
  // slot is a badge's place across its margin: the level first, then the channels in order
  // TRLC-LINKS: REQ-DSO-308, REQ-DSO-317, REQ-DSO-319
  const slot = (side, y, skip) => (side ? PAD.l + W + 5 : 2) + (badgeAt(side, y, 17, skip, true) % 2) * 17;
  for (const n of chanNums()) {
    const el = markEl("off" + n, "off", String(n), chanName(n) + " offset: arrow keys move it");
    const col = chanColor(n);
    if (el._col !== col) { el._col = col; el.style.background = col; }
    const cy = ys[n], on = cy === cy, side = chanSide(n);
    markClass(el, "is-edge", on && (cy === 0 || cy === ph));
    markClass(el, "is-half", on && badgeAt(side, cy, 17, n) > 0);
    markPlace(el, on, slot(side, cy, n), PAD.t + cy - 8, () => chanName(n) + " offset " + eng((frame && frame["off" + n + "_v"]) || 0, "V") + " (drag, or arrow keys)", frame ? frame["off" + n + "_v"] : 0);
  }
  // trigger level, in the margin of its source's channel
  const lv = markEl("lvl", "lvl", "T", "Trigger level: arrow keys move it");
  markClass(lv, "is-edge", cly !== ly);
  markClass(lv, "is-half", showL && badgeAt(shell.lvlSide, cly, 17, 0) > 0);
  markPlace(lv, showL, shell.lvlSide ? PAD.l + W + 5 : 2, PAD.t + cly - 8, () => "Trigger level " + (st ? eng(st.trig_volts, "V") : "") + " (drag, or arrow keys)", st ? st.trig_volts : 0);
  // trigger position, top margin
  const tp = markEl("tpos", "tpos", "T", "Trigger position: arrow keys move it");
  let showT = false, tx = 0;
  if (yt) {
    let frac = frame.edge_frac >= 0 ? frame.edge_frac : (Number.isFinite(st.trig_pos_frac) ? st.trig_pos_frac : 0.5);
    if (tposDrag !== null) frac += (tposDrag - tposNow()) * tposSpan();
    showT = frac >= view.win.a && frac <= view.win.b;
    tx = (frac - view.win.a) / (view.win.b - view.win.a) * W;
  }
  markPlace(tp, showT, PAD.l + tx - 9, 1, () => "Trigger position (drag, or arrow keys)");
  // cursors: a letter beside each guide of the kind that shows, inside the
  // plot; B steps aside where A and B meet
  const cOn = view.cursors && (view.mode === "YT" || view.mode === "XY") && !!frame;
  const tOn = cOn && curShows("t"), vOn = cOn && curShows("v");
  const xa = cur.t1 * W, xb = cur.t2 * W, ya = cur.v1 * H, yb = cur.v2 * H;
  // TRLC-LINKS: REQ-DSO-319
  const right = (x) => (x + 22 > W ? x - 20 : x + 3);
  // TRLC-LINKS: REQ-DSO-319
  const below = (y) => (y + 22 > ph ? y - 20 : y + 3);
  markPlace(markEl("t1", "cur", "A", "Time cursor A: arrow keys move it"), tOn && cur.t1 >= 0 && cur.t1 <= 1, PAD.l + right(xa), PAD.t + 3);
  markPlace(markEl("t2", "cur", "B", "Time cursor B: arrow keys move it"), tOn && cur.t2 >= 0 && cur.t2 <= 1, PAD.l + right(xb), PAD.t + (Math.abs(xa - xb) < 20 ? 23 : 3));
  markPlace(markEl("v1", "curv", "A", "Voltage cursor A: arrow keys move it"), vOn && ya >= 0 && ya <= ph, PAD.l + W - 21, PAD.t + below(ya));
  markPlace(markEl("v2", "curv", "B", "Voltage cursor B: arrow keys move it"), vOn && yb >= 0 && yb <= ph, PAD.l + W - (Math.abs(ya - yb) < 20 ? 41 : 21), PAD.t + below(yb));
}
// markClass sets a class only when it changes.
// TRLC-LINKS: REQ-DSO-308
function markClass(el, c, on) { if (el["_" + c] !== on) { el["_" + c] = on; el.classList.toggle(c, on); } }

// tposNow is the trigger's position on the screen as the scope has it, and
// tposSpan the part of the record one screen is.
// TRLC-LINKS: REQ-DSO-317
function tposNow() { return Number.isFinite(st.trig_pos_frac) ? st.trig_pos_frac : 0.5; }
// TRLC-LINKS: REQ-DSO-317
function tposSpan() { return frame.is_env ? 1 : homeSpan(frame) || 1; }

// markWire makes a badge draggable with the pointer and steppable with the
// arrow keys (Shift: ten steps), sending once when the drag or the run of
// steps ends — the same moves and commits the plot's own drags use.
// TRLC-LINKS: REQ-DSO-317, REQ-DSO-319
function markWire(el, key) {
  // TRLC-LINKS: REQ-DSO-317
  const begin = () => {
    if (key === "lvl") { mk = { kind: "level" }; lvlDragging = true; return true; }
    if (key.startsWith("off")) { const n = +key.slice(3); mk = { kind: key, vpc: frame["vpc" + n], zoom: chanZoom(n) }; offDragging = true; return true; }
    if (key === "tpos") return true;
    cur.drag = key; return true;
  };
  // TRLC-LINKS: REQ-DSO-317, REQ-DSO-319
  const moveTo = (clientX, clientY) => {
    const ev = { clientX, clientY };
    if (key === "tpos") {
      const r = scope.getBoundingClientRect(), x = Math.max(0, Math.min(1, (clientX - r.left) / r.width));
      const frac = view.win.a + x * (view.win.b - view.win.a), edge = frame.edge_frac >= 0 ? frame.edge_frac : tposNow();
      // the position is a part of the screen, the plot's place one of the record
      tposDrag = Math.max(0, Math.min(1, tposNow() + (frac - edge) / tposSpan()));
      $("tpos").value = tposDrag; $("tposv").textContent = Math.round(tposDrag * 100) + " %";
      scheduleRender();
      return;
    }
    if (mk) moveMarker(ev); else if (cur.drag) moveCursor(ev);
  };
  // TRLC-LINKS: REQ-DSO-317
  const end = () => {
    if (key === "tpos") {
      if (tposDrag === null) return; // not moved
      $("tpos").value = tposDrag; tposDrag = null;
      $("tpos").dispatchEvent(new Event("input", { bubbles: true })); $("tpos").dispatchEvent(new Event("change", { bubbles: true }));
      return;
    }
    if (mk) { commitMarker(); lvlDragging = offDragging = false; mk = null; }
    if (cur.drag) { curAnchor(cur.drag); cur.drag = null; }
  };
  el.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || !frame) return;
    e.preventDefault();
    el.setPointerCapture(e.pointerId);
    const now = { ...st }, at = cur.at && cur.at[key], place = cur[key];
    begin();
    // TRLC-LINKS: REQ-DSO-317
    const mv = (e2) => moveTo(e2.clientX, e2.clientY);
    // TRLC-LINKS: REQ-DSO-317
    const off = () => { el.removeEventListener("pointermove", mv); el.removeEventListener("pointerup", up); el.removeEventListener("pointercancel", lost); };
    // TRLC-LINKS: REQ-DSO-317
    const up = () => { off(); end(); };
    // a touch the browser takes away sets nothing: the value of before is back
    // TRLC-LINKS: REQ-DSO-317
    const lost = () => {
      off();
      if (mk && mk.v !== undefined) { const k = mk.kind === "level" ? "trig_volts" : mk.kind + "_v"; st[k] = now[k]; }
      if (cur.drag) { cur[key] = place; if (cur.at) cur.at[key] = at; cur.drag = null; }
      lvlDragging = offDragging = false; mk = null; tposDrag = null;
      applyStatus(); scheduleRender();
    };
    el.addEventListener("pointermove", mv); el.addEventListener("pointerup", up); el.addEventListener("pointercancel", lost);
  });
  el.addEventListener("keydown", (e) => {
    const vert = key === "lvl" || key.startsWith("off") || key[0] === "v";
    const d = vert ? { ArrowUp: -1, ArrowDown: 1 }[e.key] : { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!d || !frame) return;
    e.preventDefault(); e.stopPropagation();
    const r = scope.getBoundingClientRect();
    const step = (e.shiftKey ? 10 : 1) * (vert ? r.height / (DIVY * 5) : r.width / (DIVX * 5)); // a fifth of a division
    if (!el._stepping) {
      // a run of steps accumulates from where the badge was, not from where
      // it is drawn (the next frame may not have placed it yet)
      const b = el.getBoundingClientRect();
      el._kx = b.left + b.width / 2; el._ky = b.top + b.height / 2;
      // a cursor's badge stands beside its line
      if (cur[key] !== undefined) { if (vert) el._ky = r.top + cur[key] * r.height; else el._kx = r.left + cur[key] * r.width; }
      begin(); el._stepping = true;
    }
    if (vert) el._ky += d * step; else el._kx += d * step;
    const cx = el._kx, cy = el._ky;
    moveTo(vert ? r.left + r.width / 2 : (key[0] === "t" && key !== "tpos" ? Math.max(r.left, Math.min(r.right, cx)) : cx), cy);
    scheduleRender();
    clearTimeout(el._stepT);
    el._stepT = setTimeout(() => { el._stepping = false; end(); }, 300);
  });
}

// shellFrame follows a drawn frame: the summaries, the rulers and the badges.
// TRLC-LINKS: REQ-DSO-308
function shellFrame() {
  // the summaries follow a status read; between two, only what a frame or the
  // view itself moves is looked at, and the frame's number ten times a second
  const k = shell.key, f = frame, m = view.mode;
  let same = true;
  // TRLC-LINKS: REQ-DSO-304
  const put = (i, v) => { if (k[i] !== v) { k[i] = v; same = false; } };
  put(0, f ? (f.trigd ? 1 : 0) + (f.degraded ? 2 : 0) + 4 : 0);
  put(1, f ? f.tdiv_s || f.displayed_sdiv_s || 0 : 0); put(2, f ? f.sample_s || 0 : 0); put(3, f ? Math.fround((view.win.b - view.win.a) * (f.col_span_s || 0)) : 0);
  put(4, m === "YT" ? 1 : m === "XY" ? 2 : m === "FFT" ? 3 : m === "SPG" ? 4 : 5); put(5, m === "FFT" ? view.fwin.a : 0); put(6, m === "FFT" ? view.fwin.b : 0);
  put(7, (frozen ? 1 : 0) + (autosetBusy ? 2 : 0) + (shell.stale ? 4 : 0) + (st && st.running ? 8 : 0) + (st && st.single ? 16 : 0));
  put(8, st ? st.trig_volts || 0 : 0); put(9, m === "FFT" ? displayNyq() : 0); put(10, shell.sayAt && performance.now() - shell.sayAt < 6000 ? 1 : 0);
  const now = performance.now();
  if (!same) { shell.frameT = now; shellStatus(); }
  else if (now - shell.frameT > 100) { shell.frameT = now; shellFrameNo(acqState()); }
  shellMarks(); shellRulers();
}

// ---- toolbar actions -----------------------------------------------------------
// TRLC-LINKS: REQ-DSO-308
$("trigSum").onclick = () => {
  if (ws.cur !== "scope") setWs("scope");
  // a plot over the whole workspace and the Setups editor hide the panel
  if (ws.maxed[ws.cur]) toggleMax(null);
  if (ws.editor) closeEditor(true);
  const p = $("p-trig");
  setCollapsed(p, false);
  p.scrollIntoView({ block: "nearest" });
  flash(p);
  const f = p.querySelector("select, button, input");
  if (f) f.focus({ preventScroll: true });
};
// TRLC-LINKS: REQ-DSO-308, REQ-DSO-317
$("posBtn").onclick = () => toggleEditor("p-horiz", $("posBtn"));
$("posBtn").dataset.editor = "p-horiz";
// Reset zoom: the whole record again; the view only (no acquisition change).
// TRLC-LINKS: REQ-DSO-310
$("resetZoom").onclick = () => {
  if (view.mode === "FFT") fftSpan();
  else goHome();
  shellSay("Zoom reset");
};
// Freeze holds this page's picture only; Unfreeze sends nothing (no Run).
// TRLC-LINKS: REQ-DSO-305
$("freeze").addEventListener("click", () => { shell.frozenSeq = frozen && frame ? frame.seq : 0; shellStatus(); });

// the refusal tip lives on the page
(function () {
  const t = document.createElement("div");
  t.id = "refuseTip"; t.className = "refuse-tip"; t.hidden = true; t.setAttribute("role", "alert");
  document.body.appendChild(t);
})();
