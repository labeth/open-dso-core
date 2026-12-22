// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_caps_ui.js — the acquisition strip's channel groups as the connected
// scope has them (classic script; loaded after app_controls.js and
// app_shell.js): a channel toggle that only hides the trace on this page
// says Show, and each channel's probe factor and coupling stand beside its
// scale. Writes the DOM only when a value changes.
"use strict";

// COUPLING_NAMES are the status's coupling codes (cpl<n>) as shown.
const COUPLING_NAMES = ["DC", "AC", "GND"];

// The page's showChan, kept: it shows or hides the trace and marks the toggle.
const _showChan = showChan;
// showChan as the scope has the channel: a scope whose status says each
// channel's on/off switches the channel (On/Off); otherwise the toggle only
// shows or hides the trace here, sends nothing, and says Show.
// TRLC-LINKS: REQ-DSO-318
showChan = function (n, on) {
  _showChan(n, on);
  chanToggleLabel(n);
};

// chanToggleLabel names channel n's toggle for what it does.
// TRLC-LINKS: REQ-DSO-318
function chanToggleLabel(n) {
  const tog = $("tC" + n);
  if (!tog) return;
  const served = chanOnServed(n), on = !!view["c" + n];
  const t = served ? (on ? "On" : "Off") : "Show";
  if (tog.textContent !== t) tog.textContent = t;
  const title = served ? "Switch " + chanName(n) + " on or off on the scope (" + n + ")" :
    "Show or hide " + chanName(n) + "'s trace on this page; the scope's channel is not changed (" + n + ")";
  if (tog.title !== title) tog.title = title;
}

// chanHint writes channel n's probe factor and coupling beside its scale.
// TRLC-LINKS: REQ-DSO-318
function chanHint(n) {
  const el = $("chHint" + n);
  if (!el || !st) return;
  const p = probeOf(n), c = COUPLING_NAMES[st["cpl" + n] || 0] || "DC";
  const t = p + "× " + c;
  if (el.textContent !== t) el.textContent = t;
  el.classList.toggle("is-set", p !== 1 || c !== "DC");
  // the scale's own description names them always, also when the hint is
  // the default and not drawn
  const vd = $("vdiv" + n);
  if (vd) { const d = chanName(n) + " scale with a " + t + " probe and coupling"; if (vd.getAttribute("aria-description") !== d) vd.setAttribute("aria-description", d); }
}

// capsUiStatus follows a status read: every channel's toggle and hint.
// TRLC-LINKS: REQ-DSO-318, REQ-DSO-313
function capsUiStatus() {
  for (const n of chanNums()) { chanToggleLabel(n); chanHint(n); }
}

const _applyStatusCaps = applyStatus;
// TRLC-LINKS: REQ-DSO-318, REQ-DSO-313
applyStatus = function () {
  const r = _applyStatusCaps.apply(this, arguments);
  capsUiStatus();
  return r;
};
CAPS_HOOKS.push(capsUiStatus);
