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

// pendWrap wraps a write (send, sendBody, sheetSet): the control shows
// pending after a short grace until the answer, a refusal restores the
// confirmed value with the scope's reason beside the control, and a lost
// answer reads the status again before a retry is offered.
// TRLC-LINKS: REQ-DSO-301, REQ-DSO-302, REQ-DSO-303
function pendWrap(fn) {
  return async function (...args) {
    if (shell.stale) {
      shellRefuse(pendRecent(), "Not sent: the scope is not connected. Settings are suspended until it is back.");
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
    if (r && r.ok === false && !autosetBusy) {
      const why = r.err || r.error || "";
      if (why) shellRefuse(el, why);
      else if (!r.stale) shellLost(el);
    }
    return r;
  };
}
// TRLC-LINKS: REQ-DSO-301
function pendRecent() { return pend.el && performance.now() - pend.t < 800 ? pend.el : null; }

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
  tip.textContent = why;
  tip.hidden = false;
  if (el && el.getClientRects().length) {
    const r = el.getBoundingClientRect();
    const below = r.bottom + 40 < innerHeight;
    tip.style.left = Math.max(8, Math.min(innerWidth - 340, r.left)) + "px";
    tip.style.top = (below ? r.bottom + 6 : r.top - 34) + "px";
  } else { tip.style.left = "50%"; tip.style.top = "64px"; }
  announce(why);
  clearTimeout(refuseT);
  refuseT = setTimeout(() => { tip.hidden = true; }, Math.max(3200, why.length * 60));
}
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

// ---- connection: the stale picture ---------------------------------------------
const shell = { okAt: performance.now(), failAt: 0, stale: false, frozenSeq: 0, chip: "", sig: {}, rulers: "", marks: {}, editing: null };
// applyStatus runs on every status read: the scope is there.
const _applyStatus = applyStatus;
applyStatus = function () {
  shell.okAt = performance.now();
  if (shell.stale) shellReconnected();
  return _applyStatus.apply(this, arguments);
};
// a status read that fails marks the loss; one that answers, the scope
const _fetch = window.fetch;
window.fetch = function (u) {
  const p = _fetch.apply(this, arguments);
  if (typeof u === "string" && u.startsWith("/api/status")) {
    p.then((r) => { if (r.ok) shell.okAt = performance.now(); else shell.failAt = performance.now(); },
      () => { shell.failAt = performance.now(); });
  }
  return p;
};
// a frame that arrives says the scope is there too
const _applyFrame = applyFrame;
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
    shellStatus();
  }
}
setInterval(shellWatch, 700);
// shellReconnected: the scope answers again. The capabilities and status
// are read again before fresh frames are trusted; nothing sent before the
// loss is sent again.
// TRLC-LINKS: REQ-DSO-303, REQ-DSO-302
function shellReconnected() {
  shell.stale = false;
  pend.session++;
  document.body.classList.remove("is-stale");
  $("stale").hidden = true;
  if (typeof capsGenSeen !== "undefined") capsGenSeen = undefined; // capsFollow reads the caps again
  // the client epoch (REQ-DSO-161) is checked by the next frame request: a
  // page another browser superseded meanwhile is told so, never reclaims
  toast("The scope is back: capabilities and settings were read again.");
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
  if (!st.running) s = { t: "Stopped", c: "is-stop" };
  else if (st.single) s = { t: "Single · armed", c: "is-pend", prev: true };
  else if (st.roll) s = { t: "Running · roll", c: "" };
  else if (st.waiting || (st.norm && !(frame && frame.trigd))) s = { t: "Waiting for trigger", c: "is-pend", prev: !!st.norm };
  else if (frame && frame.trigd) s = { t: "Running · triggered", c: "" };
  else s = { t: "Running · auto", c: "" };
  if (frozen) return { t: "Frozen · " + (st.running ? "running" : "stopped"), c: "is-pend", frozen: true };
  return s;
}

// trigSummary is the toolbar's trigger: type, source, slope and level.
// TRLC-LINKS: REQ-DSO-304
function trigSummary() {
  if (!st) return "—";
  const tc = trigChan(), lvl = Number.isFinite(st.trig_volts) ? eng(st.trig_volts, "V") : "—";
  const type = (st.trig && st.trig.type) || "edge";
  const slope = st.trig_rising ? "↑" : "↓";
  return (type === "edge" ? "Edge " : type.charAt(0).toUpperCase() + type.slice(1) + " ") + chanName(tc) + " " + slope + " " + lvl;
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
    chip.textContent = s.t;
    chip.className = "state " + s.c;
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
  // Run/Stop shows the action; Autoset is its own action, named so
  shellText($("trigSum"), trigSummary());
  shellTb();
  shellTicker(s);
  shellFields();
}

// shellText writes an element's text only when it changes.
// TRLC-LINKS: REQ-DSO-308
function shellText(el, t) { if (el && el.textContent !== t) el.textContent = t; }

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
  let t = hw ? fmtTdiv(hw) + "/div" : "—";
  if (hw && Math.abs(z - 1) > 0.02) t += " · view " + eng(hw / z, "s") + "/div";
  shellText($("tbSum"), t);
  const pos = st && Number.isFinite(st.trig_pos_frac) ? Math.round(st.trig_pos_frac * 100) : 50;
  shellText($("posBtn"), "Position " + pos + "%");
}

const VIEW_NAMES = { YT: "Y-T", XY: "X-Y", FFT: "FFT", SPG: "Spectrogram", BODE: "Bode" };
// shellTicker is the line under the overview: the view, its zoom, a note,
// the sample rate and the frame's identity (fresh, previous, held or stale).
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-305, REQ-DSO-310, REQ-DSO-313
function shellTicker(s) {
  shellText($("tkView"), VIEW_NAMES[view.mode] || view.mode);
  const z = shellZoom();
  shellText($("tkZoom"), view.mode === "YT" ? "Zoom " + (Math.abs(z - 1) < 0.02 ? "1×" : z >= 1 ? (z < 10 ? +z.toFixed(1) : Math.round(z)) + "×" : "÷" + (1 / z).toFixed(1)) : "");
  const rate = frame && frame.sample_s > 0 ? eng(1 / frame.sample_s, "Sa/s") : "";
  shellText($("tkRate"), rate);
  let fr = "";
  if (frame) {
    if (shell.stale) fr = "Stale frame " + frame.seq;
    else if (frozen) fr = "Held frame " + (shell.frozenSeq || frame.seq);
    else if (s.prev) fr = "Previous frame " + frame.seq;
    else if (st && !st.running) fr = "Final frame " + frame.seq;
    else fr = "Frame " + frame.seq;
  }
  shellText($("tkFrame"), fr);
  // the note: a warning first, then what the picture is
  let note = "", cls = "";
  const warn = shellWarn();
  if (warn) { note = warn; cls = "is-bad"; }
  else if (shell.stale) { note = "Connection lost · settings suspended"; cls = "is-bad"; }
  else if (frozen) { note = "Frozen · acquisition continues on the scope"; cls = "is-pend"; }
  else if (s.prev) { note = st.single ? "Armed · previous frame" : "Waiting · previous frame"; cls = "is-pend"; }
  else if (autosetBusy) { note = "Autoset · searching"; cls = "is-pend"; }
  else if (typeof capsNote === "function" && capsNote()) note = capsNote();
  const tn = $("tkNote");
  shellText(tn, note);
  if (tn.className !== "notice " + cls) tn.className = "notice " + cls;
}

// shellWarn is a capture-integrity warning, as the status line has it.
// TRLC-LINKS: REQ-DSO-304, REQ-DSO-311
function shellWarn() {
  if (!st) return "";
  if (st.stuck_suspect) return "Acquisition degraded · captures incomplete";
  if ((frame && frame.degraded) || st.degraded) return "Degraded capture";
  if (st.adc_fault) return st.adc_fault;
  if (st.sound_held && !(ws.cur === "sound")) return st.sound_held;
  return "";
}

// ---- typed value fields -----------------------------------------------------------
// A value field takes a typed value with an SI prefix (1.5, 200m, -0.3 V),
// steps on the arrow keys and the wheel, commits on Enter or leaving, and
// gives back its value on Esc (before Esc closes anything else).
// TRLC-LINKS: REQ-DSO-317
function parseSI(txt) {
  const m = /^\s*([-+]?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?)\s*([GMkmuµnp]?)\s*[a-zA-Z/]*\s*$/.exec(String(txt).replace(",", "."));
  if (!m) return NaN;
  const k = { G: 1e9, M: 1e6, k: 1e3, "": 1, m: 1e-3, u: 1e-6, "µ": 1e-6, n: 1e-9, p: 1e-12 }[m[2]];
  return parseFloat(m[1]) * k;
}

// FIELDS: each value field's reader (the confirmed value), step and commit.
const FIELDS = {
  lvlIn: { get: () => st && st.trig_volts, step: () => vdivTip(trigChan()) / 25, set: (v) => fieldLevel(v), unit: "V" },
  lvlIn2: { get: () => st && st.trig_volts, step: () => vdivTip(trigChan()) / 25, set: (v) => fieldLevel(v), unit: "V" },
  off1In: { get: () => st && st.off1_v, step: () => vdivTip(1) / 25, set: (v) => fieldOffset(1, v), unit: "V" },
  off2In: { get: () => st && st.off2_v, step: () => vdivTip(2) / 25, set: (v) => fieldOffset(2, v), unit: "V" },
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
    const v = parseSI(el.value);
    if (!Number.isFinite(v)) { el.setAttribute("aria-invalid", "true"); return false; }
    el.removeAttribute("aria-invalid");
    el._userAt = performance.now();
    if (v !== F.get()) F.set(v);
    el.value = fmtField(v, F.unit);
    return true;
  };
  // TRLC-LINKS: REQ-DSO-317
  const stepBy = (d) => {
    const cur = Number.isFinite(parseSI(el.value)) ? parseSI(el.value) : F.get() || 0, s = F.step();
    const v = Math.round((cur + d * s) / s) * s;
    el.value = fmtField(+v.toPrecision(6), F.unit);
    clearTimeout(el._stepT);
    el._stepT = setTimeout(commit, 220); // a run of steps sends once
  };
  el.addEventListener("focus", () => { el._orig = el.value; el.select(); });
  el.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); if (commit()) el._orig = el.value; }
    else if (e.key === "Escape") {
      if (el.value !== el._orig) { e.preventDefault(); e.stopPropagation(); el.value = el._orig; el.removeAttribute("aria-invalid"); }
      else el.blur();
    } else if (e.key === "ArrowUp" || e.key === "ArrowDown") { e.preventDefault(); stepBy((e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1)); }
  });
  el.addEventListener("change", commit);
  el.addEventListener("wheel", (e) => {
    if (document.activeElement !== el) return;
    e.preventDefault();
    stepBy((e.deltaY < 0 ? 1 : -1) * (e.shiftKey ? 10 : 1));
  }, { passive: false });
}
for (const id of Object.keys(FIELDS)) fieldInit(id);

// shellFields shows each field's confirmed value unless it is being edited.
// TRLC-LINKS: REQ-DSO-301
function shellFields() {
  for (const id in FIELDS) {
    const el = $(id);
    if (!el || document.activeElement === el || (el._userAt && performance.now() - el._userAt < 1500)) continue;
    const t = fmtField(FIELDS[id].get(), FIELDS[id].unit);
    if (el.value !== t) el.value = t;
  }
}

// ---- rulers and badges ---------------------------------------------------------
// The plot's margins carry the rulers (CH1 volts left, CH2 right, time
// below) and the badges that move what they mark: each channel's offset,
// the trigger level and position, and the cursors. They are DOM elements
// positioned by transform, rewritten only when their place or text changes.
const box = { w: 0, h: 0 };
const ro = new ResizeObserver(() => { const r = $("scopebox").getBoundingClientRect(); box.w = r.width; box.h = r.height; shell.rulers = ""; });
ro.observe($("scopebox"));

// TRLC-LINKS: REQ-DSO-308, REQ-DSO-310
function shellRulers() {
  const yt = view.mode === "YT" && !!frame;
  const chs = chanNums().slice(0, 2);
  const parts = [view.mode, box.w, box.h, view.vwin.a, view.vwin.b, view.win.a, view.win.b, decLaneOn()];
  if (yt) {
    parts.push(frame.tdiv_s, frame.col_span_s, frame.edge_frac);
    for (const n of chs) parts.push(view["c" + n], frame["vpc" + n], frame["off" + n + "_v"], st && st["zoom" + n]);
  }
  const sig = parts.join("|");
  if (sig === shell.rulers) return;
  shell.rulers = sig;
  $("rulers").classList.toggle("no-time", !yt);
  const H = box.h, ph = CH > 0 ? plotH() / CH * H : H;
  // one side's volts at each division line
  // TRLC-LINKS: REQ-DSO-308
  const side = (el, ul, n) => {
    let html = "";
    const on = yt && n && view["c" + n] && frame["vpc" + n];
    if (on) {
      const vpc = frame["vpc" + n], off = frame["off" + n + "_v"] || 0, z = (st && st["zoom" + n]) || 1;
      for (let i = 0; i <= DIVY; i++) {
        const code = 128 + (i - DIVY / 2) * 25;
        const y = yFor(code, 1) / CH * H;
        if (y < -2 || y > ph + 2) continue;
        const volts = ((128 + (code - 128) / z) - 128) * vpc - off;
        html += `<i style="transform:translateY(${(y - 5).toFixed(1)}px)">${engShort(volts)}</i>`;
      }
    }
    el.innerHTML = html;
    ul.textContent = on ? chanName(n) + " · V" : "";
  };
  side($("ruL"), $("ruUL"), chs[0]);
  side($("ruR"), $("ruUR"), chs[1]);
  let tb = "";
  if (yt && frame.tdiv_s > 0 && frame.col_span_s > 0) {
    const w = view.win, span = w.b - w.a, dt = frame.tdiv_s / frame.col_span_s, anchor = frame.edge_frac >= 0 ? frame.edge_frac : 0.5;
    const nLo = Math.ceil((w.a - anchor) / dt), nHi = Math.floor((w.b - anchor) / dt);
    const every = Math.max(1, Math.ceil((nHi - nLo + 1) / 12));
    for (let k = nLo; k <= nHi; k++) {
      if ((k - nLo) % every) continue;
      const x = (anchor + k * dt - w.a) / span * box.w;
      tb += `<i style="transform:translateX(${(x - 14).toFixed(1)}px)">${engShort(k * frame.tdiv_s)}</i>`;
    }
  }
  $("ruB").innerHTML = tb;
  $("ruUB").textContent = yt ? "s" : "";
}
// engShort is a ruler label: engineering, no unit, no trailing zeros.
// TRLC-LINKS: REQ-DSO-308
function engShort(x) {
  if (!Number.isFinite(x)) return "";
  if (Math.abs(x) < 1e-15) return "0";
  const t = eng(x, "", 3).trim();
  return t.replace(" ", "").replace(/\.0+(?=[a-zµ]?$)|(\.\d*?)0+(?=[a-zµ]?$)/i, "$1");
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

// markPlace puts a badge at (x, y) px of #plotwrap, or hides it.
// TRLC-LINKS: REQ-DSO-308
function markPlace(el, show, x, y, title) {
  const pos = show ? x.toFixed(0) + "," + y.toFixed(0) : "-";
  if (el._pos === pos) return;
  el._pos = pos;
  el.hidden = !show;
  if (show) el.style.transform = `translate(${x.toFixed(0)}px, ${y.toFixed(0)}px)`;
  if (title !== undefined && el.title !== title) el.title = title;
}

const PAD = { l: 38, r: 42, t: 24, b: 27 };
// shellMarks places every badge for the current frame and view.
// TRLC-LINKS: REQ-DSO-308, REQ-DSO-317, REQ-DSO-319
function shellMarks() {
  if (!box.w) return;
  const yt = view.mode === "YT" && !!frame && !!st;
  const H = box.h, W = box.w, ph = CH > 0 ? plotH() / CH * H : H;
  // channel offsets, left margin
  for (const n of chanNums()) {
    const el = markEl("off" + n, "off", String(n), chanName(n) + " offset: arrow keys move it");
    if (el.style.background !== chanColor(n)) el.style.background = chanColor(n);
    const on = yt && view["c" + n] && frame["vpc" + n];
    let y = 0;
    if (on) y = yFor(128 + (frame["off" + n + "_v"] || 0) / frame["vpc" + n], (st["zoom" + n]) || 1) / CH * H;
    const cy = Math.max(0, Math.min(ph, y));
    el.classList.toggle("is-edge", cy !== y);
    markPlace(el, on, 2 + ((n - 1) % 2) * 18, PAD.t + cy - 8.5, chanName(n) + " offset " + eng(frame && frame["off" + n + "_v"] || 0, "V") + " (drag, or arrow keys)");
  }
  // trigger level, right margin
  const lv = markEl("lvl", "lvl", "T", "Trigger level: arrow keys move it");
  let showL = false, ly = 0;
  if (yt && Number.isFinite(st.trig_volts)) {
    const tc = trigChan(), vpc = frame["vpc" + tc] || 1 / 25, off = frame["off" + tc + "_v"] || 0;
    ly = yFor(128 + (st.trig_volts + off) / vpc, 1) / CH * H;
    showL = true;
  }
  const cly = Math.max(0, Math.min(ph, ly));
  lv.classList.toggle("is-edge", cly !== ly);
  markPlace(lv, showL, 0, PAD.t + cly - 8.5, "Trigger level " + (st ? eng(st.trig_volts, "V") : "") + " (drag, or arrow keys)");
  // trigger position, top margin
  const tp = markEl("tpos", "tpos", "T", "Trigger position: arrow keys move it");
  let showT = false, tx = 0;
  if (yt) {
    const frac = frame.edge_frac >= 0 ? frame.edge_frac : (Number.isFinite(st.trig_pos_frac) ? st.trig_pos_frac : 0.5);
    showT = frac >= view.win.a && frac <= view.win.b;
    tx = (frac - view.win.a) / (view.win.b - view.win.a) * W;
  }
  markPlace(tp, showT, PAD.l + tx - 8.5, 4, "Trigger position (drag, or arrow keys)");
  // cursors: time cursors on the top edge, voltage cursors on the left
  const cOn = view.cursors && (view.mode === "YT" || view.mode === "XY") && !!frame;
  for (const k of ["t1", "t2"]) {
    const el = markEl(k, "cur", k === "t1" ? "A" : "B", "Time cursor " + (k === "t1" ? "A" : "B") + ": arrow keys move it");
    const x = cur[k] * W, inside = cur[k] >= 0 && cur[k] <= 1;
    markPlace(el, cOn && inside, PAD.l + x - 8.5, 4);
  }
  for (const k of ["v1", "v2"]) {
    const el = markEl(k, "curv", k === "v1" ? "A" : "B", "Voltage cursor " + (k === "v1" ? "A" : "B") + ": arrow keys move it");
    const y = cur[k] * H, inside = y >= 0 && y <= ph;
    markPlace(el, cOn && inside, W + PAD.l + 4, PAD.t + y - 8.5);
  }
}

// markWire makes a badge draggable with the pointer and steppable with the
// arrow keys (Shift: ten steps), sending once when the drag or the run of
// steps ends — the same moves and commits the plot's own drags use.
// TRLC-LINKS: REQ-DSO-317, REQ-DSO-319
function markWire(el, key) {
  // TRLC-LINKS: REQ-DSO-317
  const begin = () => {
    if (key === "lvl") { mk = { kind: "level", vpc: (frame && frame["vpc" + trigChan()]) || 1 / 25, off: (frame && frame["off" + trigChan() + "_v"]) || 0 }; lvlDragging = true; return true; }
    if (key.startsWith("off")) { const n = +key.slice(3); mk = { kind: key, vpc: frame["vpc" + n], zoom: (st && st["zoom" + n]) || 1 }; offDragging = true; return true; }
    if (key === "tpos") return true;
    cur.drag = key; return true;
  };
  // TRLC-LINKS: REQ-DSO-317, REQ-DSO-319
  const moveTo = (clientX, clientY) => {
    const ev = { clientX, clientY };
    if (key === "tpos") {
      const r = scope.getBoundingClientRect(), x = Math.max(0, Math.min(1, (clientX - r.left) / r.width));
      const frac = view.win.a + x * (view.win.b - view.win.a);
      $("tpos").value = Math.max(0, Math.min(1, frac)); $("tposv").textContent = Math.round(+$("tpos").value * 100) + " %";
      return;
    }
    if (mk) moveMarker(ev); else if (cur.drag) moveCursor(ev);
  };
  // TRLC-LINKS: REQ-DSO-317
  const end = () => {
    if (key === "tpos") { $("tpos").dispatchEvent(new Event("input")); $("tpos").dispatchEvent(new Event("change")); return; }
    if (mk) { commitMarker(); lvlDragging = offDragging = false; mk = null; }
    if (cur.drag) { curAnchor(cur.drag); cur.drag = null; }
  };
  el.addEventListener("pointerdown", (e) => {
    if (e.button !== 0 || !frame) return;
    e.preventDefault();
    el.setPointerCapture(e.pointerId);
    begin();
    // TRLC-LINKS: REQ-DSO-317
    const mv = (e2) => moveTo(e2.clientX, e2.clientY);
    // TRLC-LINKS: REQ-DSO-317
    const up = () => { el.removeEventListener("pointermove", mv); el.removeEventListener("pointerup", up); el.removeEventListener("pointercancel", up); end(); };
    el.addEventListener("pointermove", mv); el.addEventListener("pointerup", up); el.addEventListener("pointercancel", up);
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
function shellFrame() { shellStatus(); shellRulers(); shellMarks(); }

// ---- toolbar actions -----------------------------------------------------------
// TRLC-LINKS: REQ-DSO-308
$("trigSum").onclick = () => {
  if (ws.cur !== "scope") setWs("scope");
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
  if (view.mode === "FFT") { view.fwin.a = 0; view.fwin.b = 1; redraw(); }
  else goHome();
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
