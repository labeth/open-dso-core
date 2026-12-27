// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_ui.js — the workspace layout's UI primitives: segmented controls that
// behave like a <select>, mirrors (a second live view of one control, so the
// strip, a pane and All settings can show the same setting without a second
// copy of its logic), popovers, the toast and canvas fitting. Classic script,
// loaded right after app.js; it only touches the DOM it is handed.
"use strict";

// ---- segmented controls -------------------------------------------------------
// <div class="seg" id="cpl1" data-value="0"><button data-value="0">DC</button>…</div>
// segInit gives the element a select-like `value` (string) and makes a click on
// an option set it and fire a bubbling "change", so `el.onchange = …` handlers
// written for a <select> keep working. Left/Right move the choice like a radio
// group. The options are radio buttons inside a radiogroup for assistive tech.
// TRLC-LINKS: REQ-DSO-219
function segInit(el) {
  if (!el || el._seg) return;
  el._seg = true;
  if (!el.getAttribute("role")) el.setAttribute("role", "radiogroup");
  let cur = el.dataset.value != null ? String(el.dataset.value) : null;
  // TRLC-LINKS: REQ-DSO-219
  const opts = () => el.querySelectorAll(":scope > button[data-value]");
  for (const b of opts()) { b.type = "button"; b.setAttribute("role", "radio"); }
  // TRLC-LINKS: REQ-DSO-219
  const paint = () => {
    for (const b of opts()) {
      const on = b.dataset.value === cur;
      b.classList.toggle("on", on);
      b.setAttribute("aria-checked", on ? "true" : "false");
      b.tabIndex = on || (cur === null && b === opts()[0]) ? 0 : -1;
    }
  };
  Object.defineProperty(el, "value", {
    configurable: true,
    // TRLC-LINKS: REQ-DSO-219
    get() { return cur; },
    // TRLC-LINKS: REQ-DSO-219
    set(v) { cur = v == null ? null : String(v); paint(); },
  });
  // TRLC-LINKS: REQ-DSO-219
  const pick = (b) => {
    if (!b || b.disabled) return;
    const changed = b.dataset.value !== cur;
    el.value = b.dataset.value;
    el._userAt = performance.now();
    if (changed || el.hasAttribute("data-retrigger")) el.dispatchEvent(new Event("change", { bubbles: true }));
  };
  el.addEventListener("click", (ev) => {
    const b = ev.target.closest("button[data-value]");
    if (b && b.parentElement === el) pick(b);
  });
  el.addEventListener("keydown", (ev) => {
    if (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight") return;
    const list = [...opts()].filter((b) => !b.disabled);
    const i = list.findIndex((b) => b.dataset.value === cur);
    const j = i < 0 ? 0 : (i + (ev.key === "ArrowRight" ? 1 : -1) + list.length) % list.length;
    ev.preventDefault(); ev.stopPropagation();
    pick(list[j]); list[j].focus();
  });
  paint();
}

// segNext moves a seg to its next option (wrapping) as a user choice — the
// keyboard shortcuts that toggle a two-way setting (AUTO/NORM, C1/C2, slope).
// TRLC-LINKS: REQ-DSO-219
function segNext(el) {
  const list = [...el.querySelectorAll(":scope > button[data-value]")].filter((b) => !b.disabled);
  if (!list.length) return;
  const i = list.findIndex((b) => b.dataset.value === el.value);
  list[(i + 1) % list.length].click();
}

// held tells whether the user has hold of a control, so that no status value is
// written into it: an open list, a field typed in and not yet entered, or a
// change of the last 1.5 s (a status reply that left the device before it
// would flip it back). The focus alone holds nothing: it stays on a control
// long after its use, and what the scope's keys or another page set must show.
// TRLC-LINKS: REQ-DSO-204
function held(el) {
  const now = performance.now();
  if (el._userAt && now - el._userAt < 1500) return true;
  if (!el._holdAt || document.activeElement !== el) return false;
  return (el.tagName !== "SELECT" && el.type !== "range") || now - el._holdAt < 15000; // a list closed without a choice, or a slider let go where it was taken, says nothing
}
for (const ev of ["pointerdown", "keydown", "input", "change", "focusout"]) {
  document.addEventListener(ev, (e) => {
    const el = e.target, tag = el && el.tagName;
    if (tag !== "SELECT" && tag !== "INPUT") return;
    if (ev === "change" || ev === "focusout" || (ev === "keydown" && e.key === "Escape")) el._holdAt = 0;
    else if (ev === "input" || tag === "SELECT") el._holdAt = performance.now();
    if (ev === "change") el._userAt = performance.now();
  }, true);
}

// pressedIn tells whether the pointer is down on a row of a list. A list made
// again then would take the row away and the click with it (a click goes only to
// an element that was there from press to release): the list waits.
let pressedOn = null, presses = 0;
document.addEventListener("pointerdown", (e) => { presses++; pressedOn = e.button ? null : e.target; }, true);
// a release outside the window, or under a menu, is not told: the next move is
document.addEventListener("pointermove", (e) => { if (pressedOn && !e.buttons) pressedOn = null; }, true);
addEventListener("blur", () => { pressedOn = null; });
document.addEventListener("click", () => { pressedOn = null; }, true); // what the click does may write the list
// a busy page takes the next press before the timer of this release: it ends its own press only
for (const ev of ["pointerup", "pointercancel"]) addEventListener(ev, () => { const own = presses; setTimeout(() => { if (own === presses) pressedOn = null; }, 0); }, true);
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
function pressedIn(list) { return !!pressedOn && list.contains(pressedOn); }

// setFromStatus writes an instrument-status value into a control unless the
// user has hold of it.
// TRLC-LINKS: REQ-DSO-219
function setFromStatus(el, v) {
  if (!el || v === undefined || v === null || held(el)) return;
  const s = String(v);
  if (el.value !== s) el.value = s;
}

// ---- mirrors ----------------------------------------------------------------------
// A mirror is a second, live view of a control: it shows the source's value and
// forwards a user edit to the source (setting its value and firing the source's
// own input/change/click), so the source's handler stays the one place a setting
// is applied. The strip holds the sources of the controls that also appear in a
// pane; All settings is built entirely from mirrors.
const MIRRORS = [];
let mirrorRaf = 0;

// TRLC-LINKS: REQ-DSO-219
function mirrorOf(src, opts) {
  opts = opts || {};
  if (typeof src === "string") src = document.getElementById(src);
  if (!src) return document.createElement("span");
  let m;
  const kind = src.classList.contains("seg") ? "seg" : src.tagName === "SELECT" ? "select" : src.tagName === "INPUT" ? "input:" + (src.type || "text") :
    src.tagName === "BUTTON" ? "button" : "text";
  if (kind === "text") { // a readout: its text, live
    m = document.createElement("span");
    m.className = src.className;
    const rec = { m, src, kind, label: null };
    MIRRORS.push(rec);
    mirrorSync(rec);
    return m;
  }
  if (kind === "seg") {
    m = document.createElement("div");
    m.className = src.className;
    for (const b of src.querySelectorAll(":scope > button[data-value]")) {
      const c = document.createElement("button");
      c.dataset.value = b.dataset.value;
      c.innerHTML = b.innerHTML;
      if (b.className) c.className = b.className.replace(/\bon\b/, "").trim();
      for (const a of ["title", "aria-label"]) if (b.getAttribute(a)) c.setAttribute(a, b.getAttribute(a));
      m.appendChild(c);
    }
    m.dataset.value = src.value == null ? "" : src.value;
    segInit(m);
    m.addEventListener("change", (ev) => {
      ev.stopPropagation();
      const b = src.querySelector(`:scope > button[data-value="${CSS.escape(m.value)}"]`);
      if (b) b.click();
    });
  } else if (kind === "select") {
    m = document.createElement("select");
    m.className = src.className;
    m.addEventListener("change", () => {
      src.value = m.value;
      src.dispatchEvent(new Event("change", { bubbles: true }));
    });
    if (src._knob) knobWheel(m, src._knob); // the time/div and V/div wheel rule follows the copy
  } else if (kind.startsWith("input:")) {
    m = document.createElement("input");
    m.type = src.type;
    m.className = src.className;
    for (const a of ["min", "max", "step", "placeholder", "inputMode"]) if (src[a] !== undefined && src[a] !== "") m[a] = src[a];
    if (src.type === "checkbox") {
      m.addEventListener("change", () => { src.checked = m.checked; src.dispatchEvent(new Event("change", { bubbles: true })); });
    } else {
      m.addEventListener("input", () => { src.value = m.value; src.dispatchEvent(new Event("input", { bubbles: true })); });
      // a field that refused or limited what was typed shows its value here too
      // TRLC-LINKS: REQ-DSO-301
      const commit = () => {
        src._bad = m.validity.badInput; // the copy knows of a text that is no number; its value is ""
        src.value = m.value;
        src.dispatchEvent(new Event("change", { bubbles: true }));
        src._bad = false;
        if (m.value !== src.value) m.value = src.value;
      };
      m.addEventListener("change", commit);
      m.addEventListener("keydown", (ev) => { if (ev.key === "Enter") commit(); });
    }
  } else {
    m = document.createElement("button");
    m.type = "button";
    m.className = src.className;
    m.addEventListener("click", () => src.click());
  }
  if (opts.label) m.textContent = opts.label;
  const lab = opts.ariaLabel || src.getAttribute("aria-label") || src.getAttribute("title") || src.textContent.trim();
  if (lab && kind !== "seg") m.setAttribute("aria-label", lab);
  else if (lab) m.setAttribute("aria-label", lab);
  if (src.title && !m.title) m.title = src.title;
  m.classList.add("mirror-of");
  m.dataset.mirrorOf = src.id;
  const rec = { m, src, kind, label: opts.label || null };
  MIRRORS.push(rec);
  mirrorSync(rec);
  return m;
}

// TRLC-LINKS: REQ-DSO-219
function mirrorSync(r) {
  const { m, src, kind } = r;
  if (!src.isConnected) return;
  if (kind === "text") { if (m.textContent !== src.textContent) m.textContent = src.textContent; return; }
  if (kind === "seg") {
    if (m.value !== src.value) m.value = src.value;
    // the source's buttons by value in one query (the first of a value, as a
    // query per button found), each copy written only when it differs
    const byVal = new Map();
    for (const sb of src.querySelectorAll(":scope > button[data-value]")) if (!byVal.has(sb.dataset.value)) byVal.set(sb.dataset.value, sb);
    for (const b of m.querySelectorAll(":scope > button[data-value]")) {
      const sb = byVal.get(b.dataset.value);
      if (sb && b.disabled !== sb.disabled) b.disabled = sb.disabled;
    }
  } else if (kind === "select") {
    if (m.options.length !== src.options.length) {
      m.innerHTML = "";
      for (const o of src.options) { const c = document.createElement("option"); c.value = o.value; m.appendChild(c); }
    }
    // a probe factor renames the V/div list, a mode or depth can go: option by option
    for (let i = 0; i < src.options.length; i++) {
      const o = src.options[i], c = m.options[i];
      if (c.value !== o.value) c.value = o.value;
      if (c.textContent !== o.textContent) c.textContent = o.textContent;
      if (c.disabled !== o.disabled) c.disabled = o.disabled;
    }
    if (!held(m) && m.value !== src.value) m.value = src.value;
    if (m.disabled !== src.disabled) m.disabled = src.disabled;
  } else if (kind.startsWith("input:")) {
    if (kind === "input:checkbox") { if (m.checked !== src.checked) m.checked = src.checked; }
    else {
      for (const a of ["min", "max", "step"]) if (src[a] !== m[a]) m[a] = src[a];
      if (!held(m) && m.value !== src.value) m.value = src.value;
    }
    if (m.disabled !== src.disabled) m.disabled = src.disabled;
  } else {
    const on = src.classList.contains("on");
    if (m.classList.contains("on") !== on) m.classList.toggle("on", on);
    if (src.hasAttribute("aria-pressed")) { const ap = src.getAttribute("aria-pressed"); if (m.getAttribute("aria-pressed") !== ap) m.setAttribute("aria-pressed", ap); }
    if (m.disabled !== src.disabled) m.disabled = src.disabled;
    // a copy labelled "On" is an on/off switch: it says which
    const t = r.label === "On" ? (on ? "On" : "Off") : r.label || src.textContent;
    if (m.textContent !== t) m.textContent = t;
  }
}

// TRLC-LINKS: REQ-DSO-219
function syncMirrors() { mirrorRaf = 0; for (const r of MIRRORS) mirrorSync(r); }
// TRLC-LINKS: REQ-DSO-219
function kickMirrors() { if (!mirrorRaf) mirrorRaf = requestAnimationFrame(syncMirrors); }

// mirrorInit replaces every <span class="mirror" data-src="id" [data-label]>
// placeholder in the page with a mirror of that control.
// TRLC-LINKS: REQ-DSO-219
function mirrorInit(root) {
  for (const ph of (root || document).querySelectorAll("span.mirror[data-src]")) {
    const m = mirrorOf(ph.dataset.src, { label: ph.dataset.label, ariaLabel: ph.dataset.aria });
    if (ph.dataset.cls) m.classList.add(...ph.dataset.cls.split(" "));
    ph.replaceWith(m);
  }
}

// Any user edit anywhere can change a mirrored source: refresh on the next frame.
for (const t of ["click", "change", "input", "keyup"]) document.addEventListener(t, kickMirrors, true);

// ---- popovers -------------------------------------------------------------------
let popOpenEl = null, popAnchor = null;
// TRLC-LINKS: REQ-DSO-219
function popClose() {
  if (!popOpenEl) return;
  popOpenEl.hidden = true;
  if (popAnchor) popAnchor.setAttribute("aria-expanded", "false");
  const back = popAnchor;
  popOpenEl = null; popAnchor = null;
  return back;
}
// TRLC-LINKS: REQ-DSO-219
function popToggle(pop, anchor) {
  if (popOpenEl === pop) { popClose(); return; }
  popClose();
  pop.hidden = false;
  const r = anchor.getBoundingClientRect();
  const w = pop.offsetWidth;
  pop.style.top = Math.round(r.bottom + 6) + "px";
  pop.style.left = Math.round(Math.max(8, Math.min(window.innerWidth - w - 8, r.right - w))) + "px";
  anchor.setAttribute("aria-expanded", "true");
  popOpenEl = pop; popAnchor = anchor;
  const f = pop.querySelector("button:not([disabled]), select, input");
  if (f) f.focus();
}
document.addEventListener("pointerdown", (ev) => {
  if (popOpenEl && !popOpenEl.contains(ev.target) && !(popAnchor && popAnchor.contains(ev.target))) popClose();
}, true);

// ---- toast ------------------------------------------------------------------------
let toastT = 0;
// toast shows a one-line notice at the bottom of the workspace for a few seconds
// (kind "warn" or "err" tints it). It is also an aria-live announcement.
// TRLC-LINKS: REQ-DSO-219
function toast(msg, kind, act) {
  const el = $("toast");
  if (!el) return;
  el.textContent = msg;
  if (act) { // one button: what label says, and the toast goes
    const b = document.createElement("button");
    b.type = "button"; b.className = "btn"; b.textContent = act.label;
    // TRLC-LINKS: REQ-DSO-219
    b.onclick = () => { el.hidden = true; act.run(); };
    el.append(" ", b);
  }
  el.className = "toast" + (kind ? " is-" + kind : "");
  el.hidden = false;
  clearTimeout(toastT);
  toastT = setTimeout(() => { el.hidden = true; }, act ? 10000 : Math.max(2600, Math.min(7000, msg.length * 70)));
}

// ---- canvases -------------------------------------------------------------------
// fitCanvas sizes a card canvas's backing store to its CSS box × devicePixelRatio
// (pane resizes change the box). Returns false while it is not laid out (hidden),
// so the caller skips drawing instead of rendering into a 0×0 store.
// TRLC-LINKS: REQ-DSO-219
function fitCanvas(cv) {
  if (!cv) return false;
  const r = cv.getBoundingClientRect();
  if (r.width < 4 || r.height < 4) return false;
  const d = window.devicePixelRatio || 1;
  const w = Math.round(r.width * d), h = Math.round(r.height * d);
  if (cv.width !== w) cv.width = w;
  if (cv.height !== h) cv.height = h;
  return true;
}

// The time/div and V/div selects step like the scope's knobs and the plot's
// wheel: wheel up = a bigger trace (faster timebase, more sensitive scale).
// TRLC-LINKS: REQ-DSO-219
function knobWheel(el, step) {
  el.addEventListener("wheel", (ev) => {
    const d = ev.deltaY || ev.deltaX;
    if (!d) return;
    ev.preventDefault();
    stepWheel(el, ev, step);
  }, { passive: false });
}

// wheelSteps is how many steps a wheel event turns el, negative up: one for a
// wheel's notch; a trackpad's or a pinch's many small moves add up to one a
// WHEEL_PX, begun again after a rest or the other way.
const WHEEL_PX = 80;
// TRLC-LINKS: REQ-DSO-219
function wheelSteps(el, ev) {
  const d = (ev.deltaY || ev.deltaX) * (ev.deltaMode === 1 ? 33 : ev.deltaMode === 2 ? 400 : 1), w = el._wheel || (el._wheel = { at: 0, sum: 0 });
  if (ev.timeStamp - w.at > 300 || d * w.sum < 0) w.sum = 0;
  w.at = ev.timeStamp;
  if (Math.abs(d) >= WHEEL_PX) { w.sum = 0; return Math.sign(d); }
  w.sum += d;
  const n = Math.trunc(w.sum / WHEEL_PX);
  w.sum -= n * WHEEL_PX;
  return n;
}
// stepWheel turns el by a wheel event with step, a detent at a time.
// TRLC-LINKS: REQ-DSO-219
function stepWheel(el, ev, step) { const n = wheelSteps(el, ev); for (let i = 0; i < Math.abs(n); i++) step(Math.sign(n)); }

// stepAfterAutoset ends an Autoset of this page for a step turned while it
// runs, as a knob of the scope does: the step goes from the value that is back,
// not from one of the sweep's. True when it waits.
// TRLC-LINKS: REQ-DSO-219, REQ-DSO-315
function stepAfterAutoset(step) {
  if (!autosetBusy) return false;
  autosetAsked
    .then(() => fetch("/api/panel", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ end: true }) }))
    .catch(() => {}) // no answer: the sweep's end tells
    .then(() => autosetDone).then((ok) => { if (ok) step(); });
  return true;
}
// TRLC-LINKS: REQ-DSO-219
function stepSelect(sel, dir) {
  if (!sel || !sel.options.length) return;
  if (stepAfterAutoset(() => stepSelect(sel, dir))) return;
  const i = Math.max(0, Math.min(sel.options.length - 1, sel.selectedIndex + dir));
  if (i === sel.selectedIndex) return;
  sel.selectedIndex = i;
  sel.onchange();
  kickMirrors();
}
