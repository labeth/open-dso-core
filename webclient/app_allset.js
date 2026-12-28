// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_allset.js — "All settings" (Ctrl+,): every control of the app in one
// grouped, filterable list beside any workspace. Each row is a live mirror of
// the control (app_ui.js), so an edit here is the same edit as in its pane, and
// its arrow jumps to where the control lives (the pane flashes, the control
// takes focus). Also the top bar's Setups popover and Default setup. Classic
// script; shares app.js globals.
"use strict";

// The catalogue: [id, label, keywords]. Grouped; together with ALL_EXCLUDE it
// names every control in the page (allsettings_browser.mjs checks that).
const ALL_GROUPS = [
  ["Run control", [["run", "Run / Stop", "acquisition start halt space"], ["single", "Single shot", "one capture"], ["autoset", "Autoset", "auto fit"]]],
  ["Timebase & horizontal", [["tdiv", "Time/div", "timebase sweep horizontal scale", ["tdivDn", "tdivUp"]], ["tpos", "Trigger position", "horizontal position delay"],
    ["tposCentre", "Trigger to centre", "position"], ["zoomSeg", "Zoom", "magnify window"], ["rollStream", "Roll mode", "chunked stream slow"]]],
  ["Channel 1", [["tC1", "CH1 display", "show hide on off"], ["vdiv1", "CH1 V/div", "volts scale sensitivity", ["vdiv1Dn", "vdiv1Up"]], ["off1In", "CH1 offset", "position"],
    ["zero1", "CH1 offset to 0 V", "zero"], ["cpl1", "CH1 coupling", "dc ac gnd"], ["probe1", "CH1 probe", "attenuation 10x"],
    ["bwl1", "CH1 bandwidth limit", "20 mhz bwl filter"], ["inv1", "CH1 invert", "upside down polarity"]]],
  ["Channel 2", [["tC2", "CH2 display", "show hide on off"], ["vdiv2", "CH2 V/div", "volts scale sensitivity", ["vdiv2Dn", "vdiv2Up"]], ["off2In", "CH2 offset", "position"],
    ["zero2", "CH2 offset to 0 V", "zero"], ["cpl2", "CH2 coupling", "dc ac gnd"], ["probe2", "CH2 probe", "attenuation 10x"],
    ["bwl2", "CH2 bandwidth limit", "20 mhz bwl filter"], ["inv2", "CH2 invert", "upside down polarity"]]],
  ["Trigger", [["ttype", "Trigger type", "edge pulse slope video"], ["source", "Trigger source", "c1 c2"], ["slope", "Trigger slope", "rising falling edge"],
    ["lvl", "Trigger level", "threshold"], ["set50", "Level to 50 %", "fifty"], ["mode", "Trigger mode", "auto normal norm"], ["force", "Force trigger", ""],
    ["holdoff", "Holdoff", "rearm"], ["p-cond", "Pulse condition", "width qualifier"], ["p-min", "Pulse min width", "qualifier µs"], ["p-max", "Pulse max width", "qualifier µs"],
    ["p-lvl", "Pulse threshold", "qualifier percent"], ["s-cond", "Slope condition", "edge time qualifier"], ["s-min", "Slope min time", "qualifier"], ["s-max", "Slope max time", "qualifier"],
    ["s-lo", "Slope low threshold", "qualifier percent"], ["s-hi", "Slope high threshold", "qualifier percent"], ["v-std", "Video standard", "pal ntsc"],
    ["v-neg", "Video sync", "negative positive polarity"], ["v-line", "Video line", "tv"]]],
  ["Acquisition", [["acq", "Acquisition mode", "normal average eres peak precision"], ["acqn", "Averages / ERes length", "count"], ["memdepth", "Memory depth", "record length deep"],
    ["precisionRate", "Precision rate", "samples per second"]]],
  ["Display", [["viewScope", "Scope view", "y-t x-y xy lissajous"], ["tCursors", "Cursors", "measure time voltage", ["curTime", "curVolt"]], ["tPersist", "Persistence", "afterglow"],
    ["freeze", "Freeze display", "hold"], ["skinSel", "Colours", "skin theme scheme leaf flint birch copper fjord"], ["skinMode", "Colour mode", "skin theme night day dark high contrast"],
    ["skinCvd", "Colour-blind traces", "skin theme red green"], ["skinFace", "Typeface of the scope's display", "font letters text mono serif condensed rounded"]]],
  ["Measure", [["measView", "Measurement view", "statistics values"], ["measCh", "Statistics channels", "c1 c2"], ["statsReset", "Reset statistics", "zero clear"]]],
  ["Spectrum", [["viewSpec", "Spectrum view", "fft waterfall spectrogram bode frequency"], ["fftWin", "FFT window", "hann flat top rectangular amplitude resolution"], ["pkCh", "Peaks channel", "fft"], ["fftN", "Peaks listed", "top count"],
    ["fftClear", "Clear picked peaks", "fft"], ["spgArm", "Waterfall", "spectrogram run"], ["spgCh", "Waterfall channel", "spectrogram"], ["spgFloor", "Waterfall floor", "spectrogram db"],
    ["spgClear", "Clear waterfall", "spectrogram"], ["bodeArm", "Bode / FRA", "frequency response sweep"], ["bodeRef", "Bode reference channel", "fra"],
    ["bodeDut", "Bode DUT channel", "fra"], ["bodeClear", "Clear Bode points", "fra"]]],
  ["Decode (BUS)", [["decProto", "Protocol", "decode uart i2c spi can sent manchester"], ["decDetect", "Auto-detect the bus", "find protocol"], ["busView", "BUS view", "packets log eye stream visual midi dmx keyboard led audio i2s spdif pdm"], ["streamStops", "What stops the scope's stream", "stream trigger error value hand"], ["streamWebDec", "Decode the stream in this browser", "stream decode browser client worker gap-free"],
    ["decScl", "I²C SCL channel", "i2c clock"], ["decSda", "I²C SDA channel", "i2c data"], ["decClk", "Clock channel (SPI, PS/2, SWD, MDIO, SD, PDI, cJTAG, Maple, caliper; Wiegand D0; encoder A; STEP)", ""], ["decData", "Data channel (SPI, PS/2, SWD, MDIO, SD, PDI, cJTAG, Maple, caliper; Wiegand D1; encoder B; DIR)", ""],
    ["decLine", "Decode line", "uart channel"], ["decBaud", "Baud / bit rate", "uart speed"], ["decDataBaud", "CAN FD data rate", "can fd brs speed"], ["decBits", "Data bits", "uart word"], ["decParity", "UART parity", "none even odd"], ["decLayer", "Bus layer", "layer chip flash eeprom rtc itm sbus edid"],
    ["decSentTick", "SENT tick", "ns"], ["decSentNibbles", "SENT nibbles", ""], ["decCpol", "SPI CPOL", "mode"], ["decCpha", "SPI CPHA", "mode"], ["decMsb", "SPI bit order", "msb lsb"],
    ["dsClock", "SPI clock rate", "hz mhz frequency auto"], ["decInverted", "Inverted inputs", "polarity"], ["decAuto", "Auto threshold", "level"], ["decThr", "Decode threshold", "level"],
    ["decFmt", "Decode strip format", "hex ascii string"], ["decStream", "Stream log", "history stitch"], ["decHistClear", "Clear decode log", ""],
    ["decodeCopy", "Copy transcript", "clipboard"], ["decWatch", "Watch decoded windows", "capture review"], ["decWatchErr", "Watch errors", ""],
    ["decWatchMatch", "Watch match", "regex text"], ["capLive", "Back to live (captures)", "review"], ["capCopy", "Copy captures", ""], ["capClear", "Clear captures", ""]]],
  ["Serial trigger", [["stBytes", "Match bytes", "pattern hex trigger on bytes"], ["stInsAny", "Insert any unit (??)", "wildcard"], ["stInsErr", "Insert error (ERR)", ""],
    ["stClear", "Clear match", ""], ["stAddr", "I²C address", "i2c"], ["stRW", "I²C direction", "read write"], ["stArm", "Trigger on match", "arm serial"],
    ["dsStart", "Stream + trigger (retained capture)", "decoded capture"], ["dsRaw", "Download raw capture", ""], ["dsEnd", "End capture session", ""]]],
  ["Eye diagram", [["ejArm", "Eye / jitter", "arm eye diagram tie"], ["ejCh", "Eye channel", ""], ["ejOpt", "Optimize for the eye", "timebase"], ["ejReset", "Reset the eye", ""]]],
  ["Mask & zones", [["zmBuild", "Build mask", "golden"], ["zmN", "Mask captures", "n"], ["zmCh", "Mask channel", ""], ["zmTolT", "Mask time tolerance", "samples"],
    ["zmTolV", "Mask voltage tolerance", "codes"], ["zmMode", "Mask test", "count stop on fail"], ["zmClearStats", "Reset mask counts", "pass fail"],
    ["zmClearMask", "Clear mask", "remove delete"],
    ["zmDraw", "Draw zone", "zone trigger"], ["zmTrig", "Zone trigger", ""], ["zmClearZones", "Clear zones", ""]]],
  ["References & math", [["refSaveA", "Save REF A", "reference"], ["refShowA", "Show REF A", ""], ["refClearA", "Clear REF A", ""], ["refSaveB", "Save REF B", "reference"],
    ["refShowB", "Show REF B", ""], ["refClearB", "Clear REF B", ""], ["masterBtn", "Stack master", "average golden reference mask"], ["masterN", "Master captures", "average count"],
    ["mathFn", "Math function", "c1+c2 c1-c2 product residual"]]],
  ["Super-res", [["srArm", "Super-res stacking", "arm stack"], ["srShow", "View the stack", "review"], ["srAutoGate", "Autogate", "gate"], ["srGate", "Gate markers", ""],
    ["srFit", "Fit model (to REF B)", ""], ["srReset", "Reset the stack", ""], ["srPreset", "Super-res preset", "bandwidth enob"], ["srCh", "Super-res channel", "align"],
    ["srK", "Super-res grid", "factor"], ["srStopMode", "Stop on", "bits stacks time"], ["srStopVal", "Stop target", ""], ["srKernel", "Kernel", "interp cubic drizzle"],
    ["srDither", "Dither", ""], ["srEts", "Clock ETS", "free-run clock"], ["srEtsFreq", "ETS clock frequency", "mhz"], ["srEvt", "Decode-triggered stack", "uart byte"],
    ["srEvtByte", "Decode-trigger byte", ""], ["srComp", "BW compensation", "bandwidth"], ["srCompBw", "BW target", ""], ["srCompMeasure", "Measure probe response", "bandwidth cal chain"], ["srFpga", "FPGA stack", "stacking image"],
    ["srFpgaN", "FPGA records", ""], ["srFpgaMatch", "FPGA shape match", ""], ["srFpgaPts", "FPGA match points", ""], ["srFpgaTol", "FPGA match tolerance", ""]]],
  ["Precision", [["precisionModel", "Fit model", "sine triangle periodic"], ["precisionChannel", "Fit channel", ""], ["precisionFit", "Fit current view", "residual"]]],
  ["Sound", [["sndListen", "Listen", "audio play headphones probe tracer"], ["sndSrc", "Listen source", "c1 c2 stereo a-b difference"],
    ["sndMute", "Mute", "audio"], ["sndVol", "Listen volume", "audio"], ["sndGainMode", "Listen gain", "auto manual normalise"], ["sndGain", "Manual gain", "db"],
    ["sndHP", "High-pass on", "filter"], ["sndHPf", "High-pass cutoff", "filter hz"], ["sndLP", "Low-pass on", "filter"], ["sndLPf", "Low-pass cutoff", "filter hz"],
    ["sndView", "Sound view", "cycle envelope modulation spectrum a/b take"], ["sndCycles", "Cycles drawn", "pitch-locked waveform"], ["sndCh", "Tuned channel", "tuner pitch"],
    ["sndA4", "A4 reference", "tuner pitch 440 432"], ["sndRange", "Tuner range", "bass high"], ["sndSlow", "Tuner smoothing", "fast slow"],
    ["sndRef", "Meter 0 dB", "dbu dbv eurorack line guitar level"], ["sndRead", "Sound readouts", "adsr v/oct drift"], ["sndArm", "Arm the envelope capture", "adsr gate"],
    ["sndGate", "Envelope trigger", "gate signal level"], ["sndGateV", "Envelope trigger level", "volts"], ["sndEnvCV", "Envelope of", "tone cv"],
    ["sndVTake", "Take a V/oct point", "vco tracking cv"], ["sndVUndo", "Undo the last V/oct point", ""], ["sndVClear", "Clear the V/oct table", ""],
    ["sndVAuto", "V/oct points", "automatic by hand"], ["sndDriftOn", "Drift log", "pitch warm-up"], ["sndDriftClear", "Clear the drift log", ""],
    ["sndRun", "Sound RUN/STOP", "take freeze stop live"], ["sndSingle", "Sound SINGLE", "take trigger one shot"], ["sndTrigMode", "Sound trigger mode", "auto normal take"],
    ["sndPre", "Take pre-trigger", "seconds before"], ["sndPost", "Take post-trigger", "seconds after"], ["sndTrigFrom", "Take trigger", "trig edge gate"],
    ["sndLoop", "Take loop", "listen replay"], ["sndSpeed", "Take playback speed", "half quarter slow listen"], ["sndTakeTrig", "Take: trigger to centre", ""],
    ["sndTakeAll", "Take: all of it", "zoom out"]]],
  ["Export & system", [["expFmt", "Export format", "png csv image screenshot data more"], ["eSR", "Export sigrok .sr", "pulseview"], ["eVCD", "Export VCD", "gtkwave"],
    ["eWAV", "Export WAV", "audio"], ["ePrint", "Device screenshot (PRINT)", "lcd"], ["defaultBtn", "Default setup", "reset factory"], ["helpBtn", "Help", "keys mouse"]]],
];
// Controls that are not settings: navigation, menus, dialogs, the read-only
// decode transcript and SOUND's Take the scope (shown only while paused).
const ALL_EXCLUDE = new Set(["decodeText", "tab-scope", "tab-bus", "tab-spectrum", "tab-measure", "tab-compare", "tab-sound", "allBtn", "updBar", "allClose", "allFilter", "helpClose",
  "exportBtn", "setupsBtn", "quickMore", "pkDetect", "streamDetect", "tdivDn", "tdivUp", "vdiv1Dn", "vdiv1Up", "vdiv2Dn", "vdiv2Up", "mYT", "mXY", "mFFT", "mSPG", "mBODE",
  "sndTakeScope", "visFull",
  // the plot's toolbar actions and the editors' own buttons (Position, Setups,
  // Export, a master's and a reference's reviews): navigation and dialogs
  "trigSum", "posBtn", "resetZoom", "maxBtn", "cmpA", "cmpB", "cmpMath", "slotSave", "slotRecall", "slotConfirmNo", "slotConfirmYes",
  "expCancel", "expGo", "ePNG", "eCSV", "mrCancel", "mrStart", "refConfirmNo", "refConfirmYes",
  // the probe-response measurement prompt and its duplicate "Measure again" button
  "srCompRemeasure", "srMeasCh", "srMeasStart", "srMeasCancel",
  // the toolbar's REF A / REF B / Math copy Show REF A, Show REF B and Math
  // the typed copies of a listed setting (the trigger level's fields) and the
  // offsets' hidden ranges behind the offset fields
  "lvlIn", "lvlIn2", "off1", "off2"]);

// allChans makes the catalogue the scope's channels: a "Channel n" group
// for every channel past the second, made from channel 2's (its controls
// are channel 2's copies), groups of channels the scope no longer has
// removed, and X-Y's channel choice when the page offers one. A built list
// is built again.
// TRLC-LINKS: REQ-DSO-219
function allChans() {
  const nums = chanNums(), base = ALL_GROUPS.find(([g]) => g === "Channel 2");
  for (let i = ALL_GROUPS.length - 1; i >= 0; i--) {
    const m = /^Channel (\d+)$/.exec(ALL_GROUPS[i][0]);
    if (m && +m[1] > 2 && !nums.includes(+m[1])) ALL_GROUPS.splice(i, 1);
  }
  for (const n of nums) {
    if (n <= 2 || !base || ALL_GROUPS.some(([g]) => g === "Channel " + n)) continue;
    // TRLC-LINKS: REQ-DSO-219
    const ren = (t) => t.replace(/^(tC|vdiv|off|zero|cpl|probe|bwl|inv)2(Dn|Up|In)?$/, "$1" + n + "$2").replace(/\bCH2\b/g, "CH" + n);
    const list = base[1].map(([id, label, kw, also]) => [ren(id), ren(label), kw].concat(also ? [also.map(ren)] : []));
    const after = ALL_GROUPS.findIndex(([g]) => /^Channel (\d+)$/.test(g) && +g.slice(8) === n - 1);
    ALL_GROUPS.splice(after + 1, 0, ["Channel " + n, list]);
    ALL_EXCLUDE.add("vdiv" + n + "Dn"); ALL_EXCLUDE.add("vdiv" + n + "Up"); ALL_EXCLUDE.add("off" + n);
  }
  const disp = ALL_GROUPS.find(([g]) => g === "Display")[1];
  for (const [id, label] of [["xyX", "X-Y horizontal channel"], ["xyY", "X-Y vertical channel"]]) {
    const at = disp.findIndex((e) => e[0] === id);
    if ($(id) && at < 0) disp.splice(disp.findIndex((e) => e[0] === "viewScope") + 1 + (id === "xyY"), 0, [id, label, "x-y xy lissajous channel"]);
    else if (!$(id) && at >= 0) disp.splice(at, 1);
  }
  if (!feature("invert").ok) for (const [, list] of ALL_GROUPS) { // a scope that cannot invert a trace offers it nowhere
    const at = list.findIndex(([id]) => /^inv\d+$/.test(id));
    if (at >= 0) ALL_EXCLUDE.add(list.splice(at, 1)[0][0]);
  }
  if (!allBuilt) return;
  // the rows are mirrors: the old ones go with their records
  const list = $("allList");
  for (let i = MIRRORS.length - 1; i >= 0; i--) if (list.contains(MIRRORS[i].m)) MIRRORS.splice(i, 1);
  list.replaceChildren();
  allBuilt = false; allIndex = null;
  if (!$("allcol").hidden) { allBuild(); allFilterApply(); }
}
CAPS_HOOKS.push(allChans);

let allBuilt = false, allW = 380;
let allIndex = null;
// TRLC-LINKS: REQ-DSO-219
function allEntries() { const out = []; for (const [g, list] of ALL_GROUPS) for (const e of list) out.push({ group: g, id: e[0], label: e[1], kw: e[2] || "", also: e[3] || [] }); return out; }

// ALL_WHEN says when a control that is shown only in some settings shows: by
// the class or id of the element that hides it.
const ALL_WHEN = [
  [".dec-i2c", "with I²C decoding"], [".dec-spi", "with SPI decoding"], [".dec-clkdata", "with SPI or a clocked two-line bus (PS/2, SWD, MDIO, Wiegand, encoder, stepper, SD, PDI, cJTAG, Maple, caliper)"], [".dec-uart", "with UART decoding"],
  [".dec-can", "with CAN decoding"], [".dec-sent", "with SENT decoding"], [".dec-word", "with UART or Manchester decoding"],
  [".dec-rate", "with a one-line protocol whose rate is a setting (UART, Manchester, CAN, MIL-1553, ARINC, USB, FlexRay, LIN, Modbus)"],
  [".dec-single", "with a one-line protocol"], [".dec-polarity", "with UART, I²C, SPI, SENT, MIL-1553, CAN or FlexRay decoding"],
  ["#decRoles", "once a decode protocol is chosen"], ["#acqnRow", "in Average, ERes or Precision acquisition"],
  ["#precisionRateLabel", "in Precision acquisition"], ["#capLive", "while a captured window is reviewed"],
  ["#srCompRow", "once a probe response is measured"], ["#srCompHint", "when no probe response is measured"],
];

// allGo shows where a control lives: its workspace, pane and view (or its
// menu); the pane flashes and the control takes focus. Strip and top-bar
// controls flash in place. A control shown only in some settings (a trigger
// qualifier, a protocol's role) lands on what selects it, or says when it shows
// — its row here edits it either way.
// TRLC-LINKS: REQ-DSO-219
function allGo(id) {
  // the trigger type: the scope's own type list where its caps carry one;
  // "Measure probe response" lives on #srCompRemeasure once a table exists
  const types = $("trigType") || $("ttype");
  const el = id === "ttype" ? types
    : id === "srCompMeasure" && $("srCompHint") && $("srCompHint").hidden && $("srCompRemeasure") ? $("srCompRemeasure")
    : $(id);
  if (!el) return false;
  const label = (allEntries().find((e) => e.id === id) || { label: id }).label;
  if (!revealControl(el)) {
    // a trigger qualifier shows only under its trigger type: land on the type
    const q = el.closest(".qb");
    if (q) { revealControl(types); flash($("p-trig")); (types.querySelector("button.on, button") || types).focus(); toast("That setting shows when the trigger type is " + { "qp-pulse": "Pulse", "qp-slope": "Slope", "qp-video": "Video" }[q.id] + " — pick it here"); return true; }
    return false;
  }
  const pane = el.closest(".pane") || el.closest(".pop") || el.closest(".sg") || el;
  flash(pane);
  if (!el.getClientRects().length) {
    let h = el;
    while (h && h !== pane && !(h.hidden || getComputedStyle(h).display === "none")) h = h.parentElement;
    const w = h && ALL_WHEN.find(([sel]) => h.matches(sel));
    toast(label + " shows " + (w ? w[1] : "when it applies") + ". Its row in All settings edits it now.");
    return true;
  }
  const f = el.classList.contains("seg") ? (el.querySelector("button.on") || el.querySelector("button")) : el;
  try { f.focus({ preventScroll: false }); } catch (e) { /* hidden */ }
  return true;
}

// TRLC-LINKS: REQ-DSO-219
function allBuild() {
  allBuilt = true;
  const list = $("allList");
  for (const [g, entries] of ALL_GROUPS) {
    const sec = document.createElement("section");
    sec.className = "ag"; sec.dataset.group = g;
    const head = document.createElement("button");
    head.type = "button"; head.className = "agh"; head.setAttribute("aria-expanded", "true");
    head.innerHTML = `<span>▾</span><span>${g}</span><span class="agn">${entries.length}</span>`;
    const box = document.createElement("div");
    box.className = "agb";
    // TRLC-LINKS: REQ-DSO-219
    head.onclick = () => { box.hidden = !box.hidden; head.setAttribute("aria-expanded", String(!box.hidden)); head.firstChild.textContent = box.hidden ? "▸" : "▾"; };
    sec.append(head, box);
    for (const [id, label, kw, also] of entries) {
      const src = (id === "ttype" && $("trigType")) || $(id); // the scope's own type list, where it has one
      if (!src) continue;
      const row = document.createElement("div");
      row.className = "ar"; row.dataset.entry = id;
      row.dataset.text = (label + " " + g + " " + id + " " + (kw || "")).toLowerCase();
      const l = document.createElement("span");
      l.className = "al"; l.textContent = label; l.title = label;
      const c = document.createElement("span");
      c.className = "ac";
      if (also && also[0]) c.appendChild(mirrorOf(also[0]));
      c.appendChild(mirrorOf(src, { ariaLabel: label }));
      if (also && also[1]) c.appendChild(mirrorOf(also[1]));
      const go = document.createElement("button");
      go.type = "button"; go.className = "go"; go.textContent = "→";
      go.setAttribute("aria-label", "Show " + label + " where it lives");
      go.title = "Show where it lives";
      // TRLC-LINKS: REQ-DSO-219
      go.onclick = () => allGo(id);
      row.append(l, c, go);
      box.appendChild(row);
    }
    list.appendChild(sec);
  }
  // Save/recall setups by slot
  const sec = document.createElement("section");
  sec.className = "ag"; sec.dataset.group = "Setups";
  sec.innerHTML = `<button type="button" class="agh" aria-expanded="true"><span>▾</span><span>Setups</span><span class="agn">20</span></button>` +
    `<div class="agb"><div class="ar" data-text="setup save recall slot memory store load"><span class="al">Setup slot</span><span class="ac">` +
    `<select id="allSlot" aria-label="Setup slot">${Array.from({ length: 20 }, (_, i) => `<option value="${i + 1}">Slot ${i + 1}</option>`).join("")}</select>` +
    `<button type="button" class="xs" id="allSave">Save</button><button type="button" class="xs" id="allRecall">Recall</button></span></div></div>`;
  list.appendChild(sec);
  // TRLC-LINKS: REQ-DSO-219
  $("allSave").onclick = () => {
    // through the Setups editor: it shows the slots, and an occupied one is
    // replaced only after its review
    openEditor("p-setups", $("setupsBtn"));
    setupsPick(+$("allSlot").value, false);
    return setupsSave();
  };
  // TRLC-LINKS: REQ-DSO-219
  $("allRecall").onclick = () => setupOp("recall", +$("allSlot").value);
  syncMirrors();
}

// allIndexOf lists the built sections with their rows and search texts once:
// the list is fixed after allBuild and every keystroke refilters all of it.
// TRLC-LINKS: REQ-DSO-219
function allIndexOf() {
  const out = [];
  for (const sec of $("allList").querySelectorAll(".ag")) {
    const rows = [];
    for (const el of sec.querySelectorAll(".ar")) rows.push({ el, text: el.dataset.text });
    out.push({ sec, rows, cnt: sec.querySelector(".agn"), box: sec.querySelector(".agb") });
  }
  return out;
}

// TRLC-LINKS: REQ-DSO-219
function allFilterApply() {
  if (touchOn()) { if ($("touchList")) touchFilter(); return; }
  const words = $("allFilter").value.toLowerCase().split(/\s+/).filter(Boolean);
  if (!allIndex) allIndex = allIndexOf();
  let shown = 0;
  for (const g of allIndex) {
    let n = 0;
    for (const r of g.rows) {
      let hit = !LOOK_GONE.has(r.el.dataset.entry); // not offered: the scope cannot change it
      for (const w of words) if (!r.text.includes(w)) { hit = false; break; }
      if (r.el.hidden !== !hit) r.el.hidden = !hit;
      if (hit) n++;
    }
    if (g.sec.hidden !== !n) g.sec.hidden = !n;
    if (g.cnt) g.cnt.textContent = words.length ? n + " found" : String(g.rows.length ? n : 0);
    if (words.length && n) g.box.hidden = false;
    shown += n;
  }
  $("allNone").hidden = shown > 0;
  $("allNone").textContent = 'No setting matches "' + $("allFilter").value.trim() + '". Try a shorter word: trig, ch1, decode, cursor.';
}

// allFit keeps the workspace at least as wide as its panes need.
// TRLC-LINKS: REQ-DSO-219
function allFit() {
  if ($("allcol").hidden || !ws.cur) return;
  const inner = $("wsbody").clientWidth - 12;
  const need = MIN_PLOT_W + (WS_LAYOUT[ws.cur].side.length ? 326 + PGAP : 0);
  const w = Math.max(280, Math.min(allW, inner - PGAP - need, 640));
  $("allcol").style.width = w + "px";
}

// TRLC-LINKS: REQ-DSO-219
function allToggle(force) {
  const open = force === undefined ? $("allcol").hidden : !!force;
  $("allcol").hidden = !open; $("allgut").hidden = !open;
  document.body.classList.toggle("alldock", open);
  shellHoldNone(); // the toolbar's readings take their room anew
  if (open && touchOn()) touchOpen(); // the drawers of the scope's screen (app_touch.js)
  else if (open) { touchShut(); if (!allBuilt) allBuild(); }
  $("allBtn").classList.toggle("on", open);
  $("allBtn").setAttribute("aria-pressed", String(open));
  if (open) { allFit(); syncMirrors(); $("allFilter").focus(); }
}
// TRLC-LINKS: REQ-DSO-219
$("allBtn").onclick = () => allToggle();
// TRLC-LINKS: REQ-DSO-219
$("allClose").onclick = () => allToggle(false);
$("allFilter").addEventListener("input", allFilterApply);
$("allFilter").addEventListener("keydown", (ev) => { if (ev.key === "Escape" && $("allFilter").value) { $("allFilter").value = ""; allFilterApply(); ev.stopPropagation(); } });
$("allgut").addEventListener("pointerdown", (ev) => {
  if (ev.button !== 0) return;
  ev.preventDefault();
  const x0 = ev.clientX, w0 = $("allcol").getBoundingClientRect().width;
  try { $("allgut").setPointerCapture(ev.pointerId); } catch (e) { /* synthetic */ }
  // TRLC-LINKS: REQ-DSO-219
  const move = (e2) => { allW = Math.max(280, Math.min(640, w0 - (e2.clientX - x0))); allFit(); };
  // TRLC-LINKS: REQ-DSO-219
  const end = () => { $("allgut").removeEventListener("pointermove", move); $("allgut").removeEventListener("pointerup", end); };
  $("allgut").addEventListener("pointermove", move); $("allgut").addEventListener("pointerup", end);
});
$("allgut").addEventListener("keydown", (ev) => {
  if (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight") return;
  ev.preventDefault();
  allW = Math.max(280, Math.min(640, allW + (ev.key === "ArrowLeft" ? 1 : -1) * (ev.shiftKey ? 64 : 16)));
  allFit();
});
window.addEventListener("resize", allFit);

// ---- setups ------------------------------------------------------------------------
// The Setups editor (open-dso docs/ux, Setups): the scope's 20 numbered setup
// slots (the same store as the front panel's SAVE/RECALL and SCPI *SAV/*RCL)
// as a 5 x 4 grid, each marked empty, occupied or unknown; the picked slot's
// facts; Save (Replace over an occupied slot, after a review) and Recall.
// Nothing here is ever sent again by itself: a lost answer reads the slots
// and the status again and waits for a fresh press.
const setups = { slots: null, pick: 1, confirm: null, armed: false, keyHeld: false };
const SLOT_N = 20;

// slotLabel is a slot's two-digit name.
// TRLC-LINKS: REQ-DSO-307
function slotLabel(n) { return String(n).padStart(2, "0"); }

// slotState is "empty", "occupied" or "unknown" (the slots could not be read).
// TRLC-LINKS: REQ-DSO-307
function slotState(n) {
  if (!setups.slots) return "unknown";
  const s = setups.slots.find((x) => x.slot === n);
  return !s ? "unknown" : s.used ? "occupied" : "empty";
}

// setupsRead reads every slot's occupancy; false when the scope did not say.
// TRLC-LINKS: REQ-DSO-307, REQ-DSO-306
async function setupsRead() {
  const read = setups.read = (setups.read || 0) + 1;
  try {
    const j = await (await fetch("/api/setup", within(STATUS_WAIT_MS))).json();
    if (read !== setups.read) return !!setups.slots; // one asked for since (after a save) counts
    if (j && j.ok && Array.isArray(j.slots)) { setups.slots = j.slots; return true; }
    setups.slots = null;
    setups.err = (j && j.err) || "setup memory is not available on this scope";
  } catch (e) { if (read === setups.read) { setups.slots = null; setups.err = "no answer from the scope"; } }
  return false;
}

// setupsRefresh reads the slots again and shows them.
// TRLC-LINKS: REQ-DSO-307
async function setupsRefresh() {
  await setupsRead();
  setupsShow();
}

// setupsShow writes the grid and the picked slot's facts and actions.
// TRLC-LINKS: REQ-DSO-307
function setupsShow() {
  for (const b of $("setSlots").children) {
    const n = +b.dataset.slot, state = slotState(n), sel = n === setups.pick;
    b.classList.toggle("used", state === "occupied");
    b.classList.toggle("unk", state === "unknown");
    b.setAttribute("aria-selected", String(sel));
    b.tabIndex = sel ? 0 : -1;
    b.setAttribute("aria-label", "Slot " + slotLabel(n) + ", " + state);
  }
  const n = setups.pick, state = slotState(n), s = setups.slots && setups.slots.find((x) => x.slot === n);
  $("slotName").textContent = "Slot " + slotLabel(n);
  $("slotState").textContent = state === "occupied" ? "Occupied" : state === "empty" ? "Empty" : "Unknown";
  $("slotState").className = state === "occupied" ? "acc" : state === "unknown" ? "o" : "";
  $("slotSum").textContent = state === "occupied" ? (scopeText(s.summary) || "a saved setup") : state === "empty" ? "—" : "not read";
  const tb = st ? (st.tdiv_s || st.displayed_sdiv_s) : 0;
  $("slotNow").textContent = tb ? fmtTdiv(tb) + "/div" : "—";
  $("setSub").textContent = setups.slots ? "Device · 20 slots" : "Slots unknown";
  const save = $("slotSave"), rec = $("slotRecall");
  save.textContent = state === "empty" ? "Save " + slotLabel(n) : "Replace";
  save.title = state === "empty" ? "Save the current settings in slot " + slotLabel(n) : "Replace slot " + slotLabel(n) + " with the current settings (asks first)";
  rec.textContent = "Recall " + slotLabel(n);
  rec.disabled = state === "empty";
  rec.title = state === "empty" ? "Slot " + slotLabel(n) + " is empty: there is nothing to recall" : "Restore the settings saved in slot " + slotLabel(n);
  if (!setups.confirm && !setups.msg) {
    $("slotInfo").textContent = !setups.slots ? "The slots could not be read (" + (setups.err || "unknown") + "). Their occupancy is read again before any write." :
      "Recall restores instrument settings. Captured waveforms stay separate.";
  }
}

// setupsPick picks slot n (the grid is a listbox: arrows move, Home/End).
// TRLC-LINKS: REQ-DSO-307, REQ-DSO-317
function setupsPick(n, focus) {
  setups.pick = Math.max(1, Math.min(SLOT_N, n));
  setups.msg = "";
  if (setups.confirm) setupsConfirmClose(false);
  setupsShow();
  if (focus) $("setSlots").children[setups.pick - 1].focus();
}

// setupOp saves or recalls one slot, once. A refusal or a lost answer says
// so and reads the slots and status again; it is never sent again by itself.
// TRLC-LINKS: REQ-DSO-307, REQ-DSO-302
async function setupOp(op, slot) {
  if (typeof shell !== "undefined" && shell.stale) { setupsSay("Not sent: the scope is not connected.", true); return false; }
  let j = null;
  try {
    const r = await fetch("/api/setup", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ op, slot }) });
    j = await r.json().catch(() => ({}));
    if (!r.ok || !j.ok) {
      setupsSay((op === "save" ? "Slot " + slotLabel(slot) + " was not saved: " : "Slot " + slotLabel(slot) + " was not recalled: ") + (j.err || "setup memory is not available on this scope"), true);
      await setupsRefresh();
      return false;
    }
  } catch (e) {
    setupsSay("No answer from the scope. The slots and settings were read again; press again to retry.", true);
    kickStatus();
    await setupsRefresh();
    return false;
  }
  await setupsRead();
  if (op === "save") setupsSay("Slot " + slotLabel(slot) + " now holds the current settings.");
  else {
    // every control follows the scope's status again: no recent edit holds one
    for (const el of document.querySelectorAll("[id]")) if (el._userAt) el._userAt = 0;
    kickStatus();
    setupsSay("Slot " + slotLabel(slot) + "'s settings were restored. No waveform was recalled; the plot shows the next capture.");
  }
  setupsShow();
  return true;
}

// setupsSay puts a result in the editor's note and announces it.
// TRLC-LINKS: REQ-DSO-307
function setupsSay(msg, warn) {
  setups.msg = msg;
  const i = $("slotInfo");
  i.textContent = msg;
  i.classList.toggle("o", !!warn);
  toast(msg, warn ? "warn" : undefined);
  clearTimeout(setups.msgT);
  setups.msgT = setTimeout(() => { setups.msg = ""; i.classList.remove("o"); setupsShow(); }, 9000);
}

// setupsConfirm opens the review for a replacing write: it names the slot
// (or the default setup) and the consequence; the focus is on Cancel, and
// the labelled action takes effect only on a separate activation after the
// one that opened the review is released.
// TRLC-LINKS: REQ-DSO-306
function setupsConfirm(kind, msg, yes) {
  setups.confirm = { kind, slot: setups.pick };
  $("slotConfirmMsg").textContent = msg;
  $("slotConfirmYes").textContent = yes;
  $("slotConfirm").hidden = false;
  $("slotActs").hidden = true;
  setups.armed = false;
  // a press released already (a click, Space) arms at once; a held Enter
  // arms on its release
  if (!setups.keyHeld) setTimeout(() => { setups.armed = true; }, 0);
  $("slotConfirmNo").focus();
}
// TRLC-LINKS: REQ-DSO-306
function setupsConfirmClose(refocus) {
  const c = setups.confirm;
  setups.confirm = null;
  $("slotConfirm").hidden = true;
  $("slotActs").hidden = false;
  if (refocus && c) (c.kind === "default" ? $("defaultBtn") : $("slotSave")).focus();
}

// setupsSave saves in the picked slot: the occupancy is read again first;
// an occupied (or still unknown) slot is replaced only after the review.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-307
async function setupsSave() {
  const n = setups.pick;
  await setupsRead();
  setupsShow();
  const state = slotState(n);
  if (state === "empty") { await setupOp("save", n); return; }
  setupsConfirm("save", state === "occupied"
    ? "Replace slot " + slotLabel(n) + "? Its saved setup (" + (scopeText((setups.slots.find((x) => x.slot === n) || {}).summary) || "settings") + ") is overwritten with the current settings. This cannot be undone."
    : "Slot " + slotLabel(n) + "'s occupancy could not be read. Saving may overwrite a stored setup. Replace it?", "Replace " + slotLabel(n));
}

// setupsRecall restores the picked slot; an empty slot is refused.
// TRLC-LINKS: REQ-DSO-307
async function setupsRecall() {
  const n = setups.pick;
  if (slotState(n) === "empty") { setupsSay("Slot " + slotLabel(n) + " is empty: there is nothing to recall.", true); return; }
  await setupOp("recall", n);
}

// TRLC-LINKS: REQ-DSO-307, REQ-DSO-317
(function setupsInit() {
  const grid = $("setSlots");
  for (let n = 1; n <= SLOT_N; n++) {
    const b = document.createElement("button");
    b.type = "button"; b.dataset.slot = String(n); b.textContent = slotLabel(n);
    b.setAttribute("role", "option");
    grid.appendChild(b);
  }
  grid.addEventListener("click", (ev) => { const b = ev.target.closest("[data-slot]"); if (b) setupsPick(+b.dataset.slot, true); });
  grid.addEventListener("dblclick", (ev) => { const b = ev.target.closest("[data-slot]"); if (b && slotState(+b.dataset.slot) !== "empty") setupsRecall(); });
  grid.addEventListener("keydown", (ev) => {
    const d = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -5, ArrowDown: 5 }[ev.key];
    if (d) { ev.preventDefault(); ev.stopPropagation(); setupsPick(setups.pick + d, true); }
    else if (ev.key === "Home") { ev.preventDefault(); setupsPick(1, true); }
    else if (ev.key === "End") { ev.preventDefault(); setupsPick(SLOT_N, true); }
  });
  // TRLC-LINKS: REQ-DSO-306
  $("slotSave").onclick = () => setupsSave();
  // TRLC-LINKS: REQ-DSO-306
  $("slotRecall").onclick = () => setupsRecall();
  // Cancel writes nothing
  // TRLC-LINKS: REQ-DSO-306
  $("slotConfirmNo").onclick = () => setupsConfirmClose(true);
  // TRLC-LINKS: REQ-DSO-306
  $("slotConfirmYes").onclick = async () => {
    const c = setups.confirm;
    if (!c || !setups.armed) return; // the opening press is not the confirming one
    setupsConfirmClose(false);
    if (c.kind === "default") await defaultSetup();
    else { await setupOp("save", c.slot); $("slotSave").focus(); }
  };
  const ed = $("p-setups");
  // a held key is one press: auto-repeat activates nothing in the editor
  ed.addEventListener("keydown", (ev) => {
    if (ev.repeat && (ev.key === "Enter" || ev.key === " ")) { ev.preventDefault(); ev.stopPropagation(); }
    if (ev.key === "Escape" && setups.confirm) { ev.preventDefault(); ev.stopPropagation(); setupsConfirmClose(true); }
  }, true);
  document.addEventListener("keydown", (ev) => { if (ev.key === "Enter" || ev.key === " ") setups.keyHeld = true; }, true);
  document.addEventListener("keyup", (ev) => {
    if (ev.key === "Enter" || ev.key === " ") { setups.keyHeld = false; if (setups.confirm && !setups.armed) setTimeout(() => { setups.armed = true; }, 0); }
  }, true);
  // the review arms on a pointer press's release too
  document.addEventListener("pointerup", () => { if (setups.confirm && !setups.armed) setTimeout(() => { setups.armed = true; }, 0); }, true);
})();

// TRLC-LINKS: REQ-DSO-307
$("setupsBtn").dataset.editor = "p-setups";
// TRLC-LINKS: REQ-DSO-307
$("setupsBtn").onclick = () => toggleEditor("p-setups", $("setupsBtn"));
// The Setups editor takes the Trigger panel's place while it is open, reads
// the slots when it opens and drops an open review when it closes.
WS_HOOKS.push({
  // TRLC-LINKS: REQ-DSO-307
  editor(id, open) {
    if (id !== "p-setups") return;
    $("p-trig").hidden = open;
    if (open) { setups.msg = ""; setupsShow(); setupsRefresh(); $("setSlots").children[setups.pick - 1].focus(); }
    else if (setups.confirm) setupsConfirmClose(false);
  },
});

// Default setup is the front panel's DEFAULT SETUP key: one implementation,
// after the same review as a replacing save.
// TRLC-LINKS: REQ-DSO-306
$("defaultBtn").onclick = () => {
  // from All settings too: the review shows in the Setups editor
  if (!(ws.editor && ws.editor.id === "p-setups")) openEditor("p-setups", $("setupsBtn"));
  setupsConfirm("default",
  "Return the instrument to its power-on settings? Every current setting (timebase, channels, trigger, acquisition) is replaced. Saved slots are kept.", "Default setup");
};
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-302
async function defaultSetup() {
  const asked = await panelAsk("defaultsetup");
  if (asked.ok) {
    for (const el of document.querySelectorAll("[id]")) if (el._userAt) el._userAt = 0;
    setupsSay("Default setup applied: the power-on settings are restored.");
    setTimeout(goHome, 400);
    if (typeof stFollowScope === "function") stFollowScope(); // the match it cleared, not this page's
  } else setupsSay(asked.none ? "Default setup is not available on this scope." : "Default setup was not applied.", true);
  $("defaultBtn").focus();
}
