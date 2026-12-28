// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// caps.js — the scope's capabilities (GET /api/caps) as the page reads them,
// and the per-channel helpers every part of the page draws and lists
// channels with (classic script; loaded after app.js and app_ui.js).
//
// The scope's status names its caps' generation ("caps_gen"): the page reads
// /api/caps at the first one and again when it moves (an image switch, a
// variant or probe change that moves a ladder). Until the first are read the
// page stands on CAPS_START.
"use strict";

// CAPS_START is what the page's own markup holds before the scope's caps are
// read, and what fills in what they leave out: two channels of 8-bit codes, 25
// codes a division about code 128, the four trigger types on C1 or C2.
const CAPS_START = Object.freeze({
  caps_gen: 0,
  channels: [{ ch: 0, name: "C1", color: "c1" }, { ch: 1, name: "C2", color: "c2" }],
  codes: { bits: 8, storage: "u8", shift: 0, frac: 0, min: 0, max: 255, mid: 128, codes_per_div: 25, frac_bits_precision: 8 },
  trigger: { types: ["edge", "pulse", "slope", "video"], sources: ["C1", "C2"] },
  features: {},
});

// TRIG_TYPES are the page's trigger types in the order of its #ttype values.
const TRIG_TYPES = ["edge", "pulse", "slope", "video"];
const TRIG_SERIAL = "4"; // and its value while the serial trigger is armed

let caps = CAPS_START;     // the scope's capabilities
let capsServed = false;    // they are read
let capsGenSeen;           // the caps_gen last read
let capsBusy = false;
let capsFlight = null;     // promise of the current /api/caps fetch
let capsReloadPending = false;

// SCOPE_NAME_FALLBACK names the firmware before its caps are read (or when
// they name none).
const SCOPE_NAME_FALLBACK = "open-dso";

// scopeName is the firmware's name as its caps give it (identity.product):
// the page's title and the exports' headers.
// TRLC-LINKS: REQ-DSO-204
function scopeName() {
  const id = caps.identity;
  return (id && id.product) || SCOPE_NAME_FALLBACK;
}

// scopeModel is the instrument's model as its caps give it, "" before.
// TRLC-LINKS: REQ-DSO-204
function scopeModel() {
  const id = caps.identity;
  return (id && id.model) || "";
}

// chanNums is the channels as the page numbers them (1-based, as c1, vpc1, tC1).
// TRLC-LINKS: REQ-DSO-204
function chanNums() { return caps.channels.map((c) => c.ch + 1); }

// chanName is channel n's name ("C3").
// TRLC-LINKS: REQ-DSO-204
function chanName(n) {
  const c = caps.channels[n - 1];
  return chanLabel((c && c.name) || "C" + n);
}

// chanLabel is a channel's name as the page writes it: the C1 of the
// scope's caps and settings reads CH1, as the keys on the front panel do.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-308
function chanLabel(name) { return String(name).replace(/^C(\d+)$/, "CH$1"); }

// scopeText is a text of the scope (a notice, a refusal, a state) with its
// channels named as the page names them; what stands in quotes stays.
// TRLC-LINKS: REQ-DSO-204, REQ-DSO-308
function scopeText(text) {
  return String(text == null ? "" : text).split(/("(?:[^"\\]|\\.)*")/).map((t, i) => (i % 2 ? t : t.replace(/\bC([1-4])\b/g, "CH$1"))).join("");
}

// chanColorCache holds each channel's colour token as computed once.
const chanColorCache = {};
// CHAN_COLOR_FALLBACK colours a channel past the tokens a stylesheet defines.
const CHAN_COLOR_FALLBACK = ["#f5d90a", "#f06cc4", "#4fa8ff", "#5fd35f", "#ff9f1c", "#b98cff", "#35c8e8", "#e8604c"];
// chanColor is channel n's colour: its design token (c1..cN).
// TRLC-LINKS: REQ-DSO-204
function chanColor(n) {
  if (n === 1 && typeof C1COL !== "undefined") return C1COL;
  if (n === 2 && typeof C2COL !== "undefined") return C2COL;
  if (chanColorCache[n]) return chanColorCache[n];
  const c = caps.channels[n - 1], tok = (c && c.color) || "c" + n;
  const v = getComputedStyle(document.body).getPropertyValue("--" + tok).trim() || CHAN_COLOR_FALLBACK[(n - 1) % CHAN_COLOR_FALLBACK.length];
  return (chanColorCache[n] = v);
}

// chanArr is frame f's display-domain trace of channel n (c<n>).
// TRLC-LINKS: REQ-DSO-204
function chanArr(f, n) { return f ? f["c" + n] : undefined; }

// capturedRange is the stretch [a, b) of frame f's n samples that a decode, a
// spectrum or a detection reads (framecalc's captured): a roll view's longest
// run of captured ones, for what lies on the two sides of a gap is no one
// signal; all n of any other frame.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-018
function capturedRange(f, n) {
  if (!f || !f.held || !f.held.length) return [0, n];
  let best = [0, 0], at = 0;
  for (const [a, b] of [...f.held, [n, n]]) {
    if (a - at > best[1] - best[0]) best = [at, a];
    at = b;
  }
  return best;
}

// capturedPart is channel n's samples of frame f in its capturedRange, the
// same array each time.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-018
function capturedPart(f, n) {
  const src = chanArr(f, n);
  if (!src || !f.held || !f.held.length) return src;
  const parts = f._captured || (f._captured = {});
  if (!parts[n]) { const [a, b] = capturedRange(f, src.length); parts[n] = src.subarray(a, b); }
  return parts[n];
}

// chanVpc and chanOff are frame f's volts per display unit and offset of
// channel n, so (unit − 128)·vpc − off reads the tip's volts.
// TRLC-LINKS: REQ-DSO-204
function chanVpc(f, n) { return (f && f["vpc" + n]) || 1 / 25; }
// TRLC-LINKS: REQ-DSO-204
function chanOff(f, n) { return (f && f["off" + n + "_v"]) || 0; }

// chanShown is whether channel n is drawn.
// TRLC-LINKS: REQ-DSO-204
function chanShown(n) { return !!view["c" + n]; }

// rawFrame reads one reply of the raw feed (/api/frame.bin?raw=1&…): every
// channel in the page's display domain whatever the scope's code format.
// null when the reply does not decode.
// TRLC-LINKS: REQ-DSO-023
async function rawFrame(query) {
  const r = await ask("/api/frame.bin?" + query, {}, ASK_LONG_MS);
  if (!r.ok) throw new Error("http " + r.status);
  return decodeFrameReply(await r.arrayBuffer());
}

// trigSourceChan is the channel number of trigger source index src (0-based
// as the status's trig_source), or 0 for a source that is no channel.
// TRLC-LINKS: REQ-DSO-204
function trigSourceChan(src) {
  const name = (caps.trigger.sources || [])[src | 0];
  const i = caps.channels.findIndex((c) => c.name === name);
  return i >= 0 ? i + 1 : 0;
}

// trigChan is the trigger source's channel number now (1 when unknown).
// TRLC-LINKS: REQ-DSO-204
function trigChan() {
  return trigSourceChan(st ? st.trig_source : 0) || 1;
}

// capsControl is caps' entry for an /api/set control, or null when the
// scope does not list it.
// TRLC-LINKS: REQ-DSO-204
function capsControl(name) {
  return (Array.isArray(caps.controls) && caps.controls.find((c) => c && c.name === name)) || null;
}

// feature is caps' entry for a feature: {ok, why}; a scope that does not
// list it has it.
// TRLC-LINKS: REQ-DSO-204
function feature(name) {
  const f = caps.features && caps.features[name];
  return f || { ok: true };
}

// capsNormalize fills what a served document leaves out from CAPS_START.
// TRLC-LINKS: REQ-DSO-204
function capsNormalize(c) {
  const out = Object.assign({}, CAPS_START, c);
  if (!Array.isArray(out.channels) || !out.channels.length) out.channels = CAPS_START.channels;
  // a name is written into the page's tables: no markup comes with it
  if (out.channels.some((ch) => /[<>&"]/.test(ch.name))) out.channels = out.channels.map((ch) => Object.assign({}, ch, { name: String(ch.name).replace(/[<>&"]/g, "") }));
  out.codes = Object.assign({}, CAPS_START.codes, c.codes);
  out.trigger = Object.assign({}, CAPS_START.trigger, c.trigger);
  if (!Array.isArray(out.trigger.sources) || !out.trigger.sources.length) out.trigger.sources = out.channels.map((ch) => ch.name);
  out.features = c.features || {};
  return out;
}

// capsFollow reads the scope's caps when its status names a generation the
// page has not read.
// TRLC-LINKS: REQ-DSO-204
async function capsFollow() {
  if (!st || st.caps_gen === capsGenSeen || capsBusy || capsReloadPending) return;
  capsBusy = true;
  const gen = st.caps_gen;
  let got = null;
  const p = (async () => {
    try {
      const r = await fetch("/api/caps", within(STATUS_WAIT_MS)); // without an end, a scope that goes now would never be asked again
      if (r.ok) got = await r.json();
    } catch (e) { /* the next status poll tries again */ }
  })();
  capsFlight = p;
  try { await p; } finally { capsBusy = false; capsFlight = null; }
  if (!got || capsReloadPending) return;
  caps = capsNormalize(got);
  capsServed = true;
  capsGenSeen = got.caps_gen !== undefined ? got.caps_gen : gen;
  capsApply();
}

// capsReload fetches /api/caps now and applies it (for example after a user
// calibration updates a channel's measured probe response), waiting for any
// in-flight fetch first so a stale reply cannot overwrite it.
// TRLC-LINKS: REQ-DSO-204
async function capsReload() {
  capsReloadPending = true;
  while (capsFlight) {
    try { await capsFlight; } catch (e) { /* handled by owner */ }
  }
  capsReloadPending = false;
  let got = null;
  capsBusy = true;
  const p = (async () => {
    try {
      const r = await fetch("/api/caps", within(STATUS_WAIT_MS));
      if (r.ok) got = await r.json();
    } catch (e) { /* the next status poll tries again */ }
  })();
  capsFlight = p;
  try { await p; } finally { capsBusy = false; capsFlight = null; }
  if (!got) { capsGenSeen = undefined; return false; }
  caps = capsNormalize(got);
  capsServed = true;
  capsGenSeen = got.caps_gen !== undefined ? got.caps_gen : (st && st.caps_gen);
  capsApply();
  return true;
}

// CAPS_HOOKS are the page parts that follow the caps' channels themselves
// (math's operands, X-Y's pair, All settings, SOUND…): each is called after
// the channel controls are made or removed.
const CAPS_HOOKS = [];

// chanBuilt is the channels past the second whose controls the page made.
const chanBuilt = new Set();

// capsApply makes the page's channel lists, channel controls and trigger
// choices those of the caps: channels the caps add get their controls, and
// channels a new caps document no longer lists lose theirs.
// TRLC-LINKS: REQ-DSO-204
function capsApply() {
  for (const k of Object.keys(chanColorCache)) delete chanColorCache[k];
  chanStyles();
  const nums = chanNums();
  for (const n of [...chanBuilt].sort((a, b) => b - a)) if (!nums.includes(n)) chanControlsRemove(n);
  for (const n of nums) if (n > 2) chanControls(n);
  chanLayout();
  chanLists();
  trigLists();
  for (const h of CAPS_HOOKS) h();
  // the instrument's name, and why a feature the page shows is missing
  const name = scopeName(), model = scopeModel();
  // the header names the project (open-dso) and, under it, the model
  const sub = $("modelLbl");
  if (sub) { sub.textContent = model || name; sub.title = name + (model ? " on the " + model : ""); }
  document.title = model ? name + " / " + model : name;
  const meas = feature("measure");
  for (const id of ["quickBody", "measBody"]) { const el = $(id); if (el) el.title = meas.ok ? "" : meas.why || ""; }
  if (typeof measDomSig !== "undefined") measDomSig = "";
  capsAcq();
  capsInvert();
  capsSound();
  capsNeeds();
  if (typeof applyStatus === "function" && st) applyStatus();
  if (typeof redraw === "function") redraw();
}

// ---- what the connected scope offers (REQ-DSO-313) ----------------------------

// ACQ_MODES are the #acq options' modes in their value order.
const ACQ_MODES = ["normal", "average", "eres", "peak", "precision"];
// MEM_DEPTHS are the record depths the page knows, smallest first; a
// depth of SRAM_MIN or more needs the external SRAM.
const MEM_DEPTHS = [2048, 6144, 14336, 16384, 20480, 524288, 1048576];
const SRAM_MIN = 524288;

// memDepthShow shows depth n in the Memory list, as the scope reports it: 0 is
// the scope's own choice, and one the list does not hold is added.
// TRLC-LINKS: REQ-DSO-204
function memDepthShow(md, n) {
  const v = String(n);
  if (![...md.options].some((o) => o.value === v)) {
    const o = document.createElement("option");
    o.value = v; o.textContent = n ? fmtDepth(n) : "Auto";
    md.appendChild(o);
  }
  if (md.value !== v) md.value = v;
}
// End of memDepthShow.

// recordMax is the longest record the scope reports (0: it reports none).
// TRLC-LINKS: REQ-DSO-313
function recordMax() { return (caps.limits && caps.limits.record_max) || 0; }

// capsOnChipOnly reports a scope that records in on-chip memory only: one
// whose longest record is short of the external SRAM's depths.
// TRLC-LINKS: REQ-DSO-313
function capsOnChipOnly() { const m = recordMax(); return m > 0 && m < SRAM_MIN; }

// capsIsDL reports the SDS1000DL+ (its model as its caps name it).
// TRLC-LINKS: REQ-DSO-313
function capsIsDL() { return /DL\+?$/i.test(scopeModel()); }

// fmtDepth is a depth as the Memory list names it (16k, 1M).
// TRLC-LINKS: REQ-DSO-313
function fmtDepth(n) { return n >= 1048576 ? n / 1048576 + "M" : n >= 1024 ? Math.round(n / 1024) + "k" : String(n); }

// soundNA is "" when the scope has SOUND, else why it has not.
// TRLC-LINKS: REQ-DSO-313
function soundNA() {
  const f = feature("sound");
  if (f.ok) return "";
  if (capsIsDL()) return "the SDS1000DL+ has no external SRAM for the gap-free audio stream";
  return f.why || "this scope has no gap-free audio stream";
}

// capsNote is the ticker's short note on what the scope lacks ("" none).
// TRLC-LINKS: REQ-DSO-313
function capsNote() { return capsIsDL() ? "On-chip memory only" : ""; }

// acqPeak shows Peak among the modes as one that cannot be chosen, with the
// reason why, while the scope has no peak detect at its settings ("": it has).
// TRLC-LINKS: REQ-DSO-313
function acqPeak(why) {
  const o = [...$("acq").options].find((x) => x.value === "3");
  if (!o || o._why === why || (caps && caps.acquisition && Array.isArray(caps.acquisition.modes) && !caps.acquisition.modes.includes(ACQ_MODES[3]))) return;
  o._why = why;
  o.disabled = !!why;
  o.title = why && "Peak detect is " + why;
  o.textContent = why ? "Peak (not here)" : "Peak";
}

// capsAcq makes the Acquisition panel the scope's: only the modes it reports
// can be chosen (the others stay listed, disabled, with the reason), the
// Memory list offers the depths it can record and names why the deeper ones
// are missing, and an on-chip-only scope says what that costs. Nothing is changed on the scope here: a mode or depth the
// scope holds is shown as it is, never swapped for another.
// TRLC-LINKS: REQ-DSO-313
function capsAcq() {
  const model = scopeModel() || "this scope";
  const acq = $("acq");
  const modes = caps.acquisition && Array.isArray(caps.acquisition.modes) ? caps.acquisition.modes : null;
  if (acq) for (const o of acq.options) {
    delete o._why; // acqPeak looks again
    const m = ACQ_MODES[+o.value], ok = !modes || modes.includes(m);
    o.disabled = !ok;
    o.title = ok ? "" : "Not offered by the " + model;
    o.textContent = o.textContent.replace(/ \(not here\)$/, "") + (ok ? "" : " (not here)");
  }
  const md = $("memdepth"), max = recordMax(), own = (caps.timebase && caps.timebase.depths) || [];
  if (md && !max && own.length) { // a scope that plans its records: its own choice, and its depths
    md.replaceChildren();
    for (const d of [0, ...own]) memDepthShow(md, d);
    memDepthShow(md, (st && st.mem_depth) || 0);
  }
  if (md && max > 0) {
    const was = md.value;
    md.replaceChildren();
    const depths = MEM_DEPTHS.filter((d) => d !== 16384 || max === 16384);
    if (!depths.includes(max)) depths.push(max);
    depths.sort((a, b) => a - b);
    for (const d of depths) {
      const o = document.createElement("option");
      o.value = String(d);
      const ok = d <= max;
      let why = "";
      if (!ok) why = d >= SRAM_MIN ? "needs the external SRAM: the " + model + " records in on-chip memory only" : "longer than the " + model + "'s " + fmtDepth(max) + " record";
      o.textContent = fmtDepth(d) + (d >= SRAM_MIN ? " (SRAM)" : "") + (ok ? "" : " — unavailable");
      o.disabled = !ok;
      o.title = why;
      md.appendChild(o);
    }
    // the scope's depth; before its first status the longest it can record
    memDepthShow(md, st && st.mem_depth !== undefined ? st.mem_depth : md._capsSet ? +was : max);
    md._capsSet = true;
  }
  // the DL+'s memory limits lead its inspector
  const side = WS_LAYOUT.scope.side, first = capsIsDL();
  if ((side[0] === "p-acq") !== first) {
    side.splice(side.indexOf("p-acq"), 1);
    if (first) side.unshift("p-acq"); else side.push("p-acq");
    if (ws.cur === "scope") placePanes("scope");
  }
  const note = $("capsNote");
  if (note) {
    let t = "";
    if (capsIsDL()) t = "DL+ uses on-chip memory. Deep SRAM, BUS Stream and Sound are unavailable. BUS packets remain available.";
    else if (capsOnChipOnly() && md) md.title = "This scope records in on-chip memory (" + fmtDepth(max) + " points); the SRAM depths are unavailable.";
    note.textContent = t;
    note.hidden = !t;
  }
}

// capsInvert leaves the Invert row out on a scope that cannot invert a trace.
// TRLC-LINKS: REQ-DSO-313, REQ-DSO-418
function capsInvert() {
  const show = feature("invert").ok ? "" : "none";
  for (const n of chanNums()) {
    const cell = $("inv" + n) && $("inv" + n).parentElement;
    if (cell) cell.style.display = show;
  }
  const first = $("inv1") && $("inv1").parentElement;
  if (first && first.previousElementSibling) first.previousElementSibling.style.display = show; // the row's name
}

// CAPS_NEEDS are the controls that work on a part not every scope has: the first
// of the features the scope lists says whether it is there.
const CAPS_NEEDS = [
  { sel: "#srFpga, #srFpgaN, #srFpgaMatch, #srFpgaPts, #srFpgaTol", needs: ["fpga_stack", "stacker"] },
  { sel: '#rollStream > button[data-value="1"]', needs: ["streamer"], seg: "rollStream" },
  { sel: "#zmDraw, #zmTrig", needs: ["zones"] },
];

// capsNeeds switches those controls off where the scope has no such part, with
// the scope's reason, and on again where it has.
// TRLC-LINKS: REQ-DSO-313
function capsNeeds() {
  for (const n of CAPS_NEEDS) {
    const f = feature(n.needs.find((x) => caps.features[x]) || n.needs[0]);
    let moved = false;
    for (const el of document.querySelectorAll(n.sel)) {
      if (el._title === undefined) el._title = el.title;
      moved = moved || el.disabled === !!f.ok;
      el.disabled = !f.ok;
      el.title = f.ok ? el._title : "Unavailable: " + (f.why || "this scope has no such part");
    }
    if (moved && n.seg) mirrorRebuild($(n.seg));
  }
}

// capsSound gives SOUND its reason when the scope has no sound: the
// explanation shows where the listening controls usually are, and those
// controls are set aside (inert) rather than offered.
// TRLC-LINKS: REQ-DSO-313
function capsSound() {
  const why = soundNA();
  const na = $("p-snd-na");
  if (na) {
    na.hidden = !why;
    const t = $("sndNA");
    if (t && why) t.textContent = "SOUND is unavailable: " + why + ". Every other workspace works as usual; BUS still decodes packets.";
  }
  for (const p of document.querySelectorAll('[id^="p-snd-"]')) {
    if (p.id === "p-snd-na") continue;
    p.inert = !!why;
    p.classList.toggle("is-na", !!why);
  }
  const tab = $("tab-sound");
  if (tab && typeof WS_DOT_SHOWN !== "undefined") delete WS_DOT_SHOWN.sound; // wsDots writes the tab again
}

// chanStyles defines the cc<n> and b<n> colour classes of channels past the two the
// stylesheet has.
// TRLC-LINKS: REQ-DSO-204
function chanStyles() {
  let el = document.getElementById("chanStyles");
  if (!el) { el = document.createElement("style"); el.id = "chanStyles"; document.head.appendChild(el); }
  el.textContent = chanNums().filter((n) => n > 2).map((n) =>
    `.cc${n}{color:${chanColor(n)}} button.cc${n}:not(.on){color:inherit} .seg>button.on.cc${n}{color:${chanColor(n)}} .badge.b${n}{background:${chanColor(n)}}`).join("\n");
}

// CHAN_LISTS are the page's channel choosers: the element, its option
// values' base (0: the channel index, 1: the channel number) and its kind.
const CHAN_LISTS = [
  { id: "ejCh", base: 1 }, { id: "spgCh", base: 1 }, { id: "bodeRef", base: 0 }, { id: "bodeDut", base: 0 },
  { id: "pkCh", base: 1, seg: true }, { id: "measCh", base: 1, seg: true }, { id: "zmCh", base: 0, seg: true },
  { id: "srCh", base: 1 }, { id: "precisionChannel", base: 0 }, { id: "sndCh", base: 0, seg: true },
];

// chanLists gives every channel chooser one option per channel, keeping
// the options that are no channel ("both").
// TRLC-LINKS: REQ-DSO-204
function chanLists() {
  for (const l of CHAN_LISTS) setChanOptions($(l.id), l.base, !!l.seg);
  for (const sel of document.querySelectorAll(".rolesel")) setChanOptions(sel, 1, false);
}

// setChanOptions rewrites el's channel options (values base..base+N-1),
// leaving its other options where they are.
// TRLC-LINKS: REQ-DSO-204
function setChanOptions(el, base, seg) {
  if (!el) return;
  const nums = chanNums(), tag = seg ? "button" : "option";
  // TRLC-LINKS: REQ-DSO-1004
  const isChan = (o) => /^CH?\d+$/.test(o.textContent.trim());
  const have = [...el.querySelectorAll(":scope > " + tag)].filter(isChan);
  if (have.length === nums.length && have.every((o, i) => o.textContent.trim() === chanName(nums[i]))) return;
  const keep = el.value;
  const after = have.length ? have[have.length - 1].nextSibling : null;
  for (const o of have) o.remove();
  for (const n of nums) {
    const o = document.createElement(tag);
    o.textContent = chanName(n);
    if (seg) { o.dataset.value = String(n - 1 + base); o.type = "button"; o.setAttribute("role", "radio"); o.className = "cc" + n; }
    else o.value = String(n - 1 + base);
    el.insertBefore(o, after);
  }
  el.value = keep;
  if (seg) mirrorRebuild(el);
}

// trigLists offers the trigger sources and types the scope has, and holdoffs up to
// its longest.
// TRLC-LINKS: REQ-DSO-204
function trigLists() {
  const src = $("source");
  if (src) {
    const names = caps.trigger.sources;
    const cur = [...src.querySelectorAll(":scope > button")].map((b) => b.textContent.trim());
    if (cur.join() !== names.map(chanLabel).join()) {
      const keep = src.value;
      src.innerHTML = "";
      names.forEach((name, i) => {
        const b = document.createElement("button");
        b.type = "button"; b.setAttribute("role", "radio"); b.dataset.value = String(i); b.textContent = chanLabel(name);
        const n = caps.channels.findIndex((c) => c.name === name) + 1;
        if (n > 0) b.className = "cc" + n;
        src.appendChild(b);
      });
      src.value = keep;
      mirrorRebuild(src);
    }
  }
  const hold = $("holdoff"), most = (caps.trigger.holdoff_s || [])[1];
  if (hold && most > 0) hold.max = String(most);
  const tt = $("ttype");
  if (tt) {
    for (const b of tt.querySelectorAll(":scope > button[data-value]")) {
      if (b.dataset.value === TRIG_SERIAL) continue; // shown while armed in BUS, not picked here
      const name = TRIG_TYPES[+b.dataset.value], ok = caps.trigger.types.includes(name);
      b.disabled = !ok;
      b.title = ok ? "" : "This scope has no " + name + " trigger";
    }
  }
}

// mirrorRebuild makes the mirrors of a segmented control again (their
// options are copies of the source's, taken when they were made).
// TRLC-LINKS: REQ-DSO-219
function mirrorRebuild(src) {
  if (typeof MIRRORS === "undefined") return;
  for (let i = MIRRORS.length - 1; i >= 0; i--) {
    const r = MIRRORS[i];
    if (r.src !== src || r.kind !== "seg" || !r.m.isConnected) continue;
    MIRRORS.splice(i, 1);
    const m = mirrorOf(src, { label: r.label });
    for (const c of r.m.classList) if (!m.classList.contains(c) && c !== "on") m.classList.add(c);
    r.m.replaceWith(m);
  }
}

// chanRename rewrites channel 2's names in a copied subtree for channel n:
// element ids and mirror sources (tC2, vdiv2Dn, off2v…), labels and titles
// ("CH2", "C2") and colour classes (cc2).
// TRLC-LINKS: REQ-DSO-204
function chanRename(root, n) {
  const idRe = /^(tC|vdiv|off|zero|cpl|probe|bwl|inv|chHint)2(Dn|Up|v|In)?$/;
  // TRLC-LINKS: REQ-DSO-1004
  const txt = (s) => s.replace(/\bCH2\b/g, "CH" + n).replace(/\bC2\b/g, "C" + n).replace(/◂2\b/g, "◂" + n);
  const els = [root, ...root.querySelectorAll("*")];
  for (const el of els) {
    if (el.id && idRe.test(el.id)) el.id = el.id.replace(idRe, "$1" + n + "$2");
    for (const a of ["aria-label", "title"]) if (el.hasAttribute(a)) el.setAttribute(a, txt(el.getAttribute(a)));
    if (el.classList.contains("cc2")) { el.classList.remove("cc2"); el.classList.add("cc" + n); }
    if (el.dataset.src && idRe.test(el.dataset.src)) el.dataset.src = el.dataset.src.replace(idRe, "$1" + n + "$2");
    if (el.dataset.mirrorOf && idRe.test(el.dataset.mirrorOf)) {
      // a mirror is made again from its placeholder once its source exists
      const ph = document.createElement("span");
      ph.className = "mirror";
      ph.dataset.src = el.dataset.mirrorOf.replace(idRe, "$1" + n + "$2");
      if (/^tC/.test(ph.dataset.src)) ph.dataset.label = "On";
      el.replaceWith(ph);
      continue;
    }
    if (el.classList.contains("b2")) { el.classList.remove("b2"); el.classList.add("b" + n); }
    if (el.classList.contains("badge") && el.textContent.trim() === "2") { el.textContent = String(n); continue; }
    // every text of its own (a label beside a badge too)
    for (const t of el.childNodes) if (t.nodeType === 3 && t.nodeValue.trim()) t.nodeValue = txt(t.nodeValue);
  }
}

// chanControls adds channel n's controls (n > 2), made from channel 2's:
// its group in the strip and its column in the Vertical pane, wired as
// channels 1 and 2 are.
// TRLC-LINKS: REQ-DSO-204
function chanControls(n) {
  if ($("tC" + n)) return;
  const strip = document.querySelector('.sg[aria-label="CH2"]');
  if (strip) {
    const g = strip.cloneNode(true);
    g.setAttribute("aria-label", "CH" + n);
    chanRename(g, n);
    let last = strip;
    while (last.nextElementSibling && /^CH\d+$/.test(last.nextElementSibling.getAttribute("aria-label") || "")) last = last.nextElementSibling;
    last.after(g);
  }
  const vg = document.querySelector("#p-vert .vg") || document.querySelector(".vg");
  if (vg) {
    const cols = (vg._cols = vg._cols || 3);
    const kids = [...vg.children];
    // channel 2's cell of each row, copied after the row's last
    for (let r = kids.length / cols - 1; r >= 0; r--) {
      const cell = kids[r * cols + 2].cloneNode(true);
      chanRename(cell, n);
      cell.dataset.ch = String(n);
      kids[r * cols + cols - 1].after(cell);
    }
    vg._cols = cols + 1;
  }
  // its offset slider and readout, which the value field and the plot's
  // badge drive (kept out of sight beside channel 2's)
  const o2 = $("off2"), o2v = $("off2v");
  if (o2 && o2v && !$("off" + n)) {
    const o = o2.cloneNode(true), ov = o2v.cloneNode(true);
    chanRename(o, n); chanRename(ov, n);
    const host = o2v.parentElement;
    host.append(o, ov);
  }
  chanBuilt.add(n);
  view["c" + n] = true;
  // its key shows and hides it, as 1 and 2 do channels 1 and 2
  if (n <= 9 && typeof KEYMAP !== "undefined" && !KEYMAP.some((k) => k.key === String(n))) {
    const at = KEYMAP.findIndex((k) => k.key === String(n - 1));
    // TRLC-LINKS: REQ-DSO-204
    KEYMAP.splice(at + 1, 0, { key: String(n), label: String(n), desc: "Show / hide channel " + n, run: () => $("tC" + n).click() });
  }
  for (const el of document.querySelectorAll(`[id$="${n}"].seg`)) segInit(el);
  mirrorInit();
  if (typeof wireChannel === "function") wireChannel(n);
}

// chanControlsRemove takes channel n's controls away (a caps document that
// no longer lists it): its strip group, its Vertical column, its key, its
// mirrors and its display state.
// TRLC-LINKS: REQ-DSO-204
function chanControlsRemove(n) {
  const gone = [];
  const strip = document.querySelector(`.sg[aria-label="CH${n}"]`);
  if (strip) gone.push(strip);
  for (const id of ["off" + n, "off" + n + "v"]) if ($(id)) gone.push($(id));
  const vg = document.querySelector("#p-vert .vg") || document.querySelector(".vg");
  if (vg) {
    const cells = vg.querySelectorAll(`:scope > [data-ch="${n}"]`);
    if (cells.length) { gone.push(...cells); vg._cols = (vg._cols || 3) - 1; }
  }
  // the mirrors of its controls (in All settings too) and the mirrors in it go
  // TRLC-LINKS: REQ-DSO-204
  const inGone = (el) => gone.some((g) => g.contains(el));
  if (typeof MIRRORS !== "undefined") {
    for (let i = MIRRORS.length - 1; i >= 0; i--) {
      const r = MIRRORS[i];
      if (inGone(r.src) || inGone(r.m)) { if (!inGone(r.m)) r.m.remove(); MIRRORS.splice(i, 1); }
    }
  }
  for (const el of gone) el.remove();
  if (typeof KEYMAP !== "undefined") {
    const at = KEYMAP.findIndex((k) => k.key === String(n) && /channel \d+$/.test(k.desc));
    if (at >= 0) KEYMAP.splice(at, 1);
  }
  delete view["c" + n];
  chanBuilt.delete(n);
}

// chanLayout sizes the Vertical pane's grid to its channels: the label
// column and one equal column each. Past two channels the grid is marked
// "vg-n", whose segmented controls wrap in their cell instead of overflowing
// it (design/base.css).
// TRLC-LINKS: REQ-DSO-204
function chanLayout() {
  const vg = document.querySelector("#p-vert .vg") || document.querySelector(".vg");
  if (!vg) return;
  const cols = vg._cols || 3;
  vg.style.gridTemplateColumns = cols > 3 ? "minmax(58px, max-content)" + " minmax(0, 1fr)".repeat(cols - 1) : "";
  vg.classList.toggle("vg-n", cols > 3);
  // the strip gives more channels room: their steppers step aside (the
  // V/div list and the wheel remain)
  const strip = $("strip");
  if (strip) strip.classList.toggle("is-n", cols > 3);
  $("quickBody").classList.toggle("is-n", chanNums().length > 2);
}

if (typeof module !== "undefined") {
  // TRLC-LINKS: REQ-DSO-1004
  module.exports = { CAPS_START, TRIG_TYPES, capsNormalize, setCaps: (c, served) => { caps = c; capsServed = served; } };
}
