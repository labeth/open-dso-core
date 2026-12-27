// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_measure.js — the MEASURE workspace: every measurement parameter on both
// channels with running statistics (now, mean, min, max, standard deviation,
// count), a reset, and the all-values view (MEASURE again). As on the scope's
// MEASURE, the statistics count the captures while MEASURE is shown, and
// restart when the timebase, a scale, an offset, a probe, a coupling, the
// trigger, the acquisition mode or its count, or the invert changes (not every
// workspace's captures - the FFT's filtered frames are another record - nor
// across an offset or trigger change).
// Classic script; shares app.js globals.
"use strict";

const MEAS_UNIT = { Vpp: "V", Vmax: "V", Vmin: "V", Vmean: "V", Vrms: "V", ACrms: "V", Vtop: "V", Vbase: "V", Vampl: "V",
  Freq: "Hz", Period: "s", Duty: "%", Rise: "s", Fall: "s", "+Width": "s", "-Width": "s", Overshoot: "%", Preshoot: "%" };
const measStats = new Map();
let measSeq = -1, measEdge = 0, measKeyCfg = "", measRenderT = 0;
// measNewWhy says why the population last restarted ("": it has not), measNewT
// when. The caption says it until two readings are in and for MEAS_NEW_MS, as
// the LCD's does (statNewFor): by a count of captures alone it was gone, on a
// fast scope, before the next drawing.
let measNewWhy = "", measNewT = 0, measCaptures = 0;
const MEAS_NEW_MS = 4000;
// TRLC-LINKS: REQ-DSO-312
function measNote() { return measCaptures < 2 || performance.now() - measNewT < MEAS_NEW_MS ? measNewWhy : ""; }
// the parameters a live envelope frame takes from its edge windows, as its
// result marks them: the edge shape, the timing of a signal the envelope does
// not resolve; and the mean and RMS, from the samples read with them
const MEAS_WINDOW = [["edge_shape", new Set(["Rise", "Fall", "Overshoot", "Preshoot"])],
  ["window_timing", new Set(["Freq", "Period", "Duty", "+Width", "-Width"])],
  ["window_mean", new Set(["Vmean", "Vrms", "ACrms"])]];

// MEAS_ID is each parameter by the scope's name of it, MEAS_FIELD where a frame's
// measurement block has it.
const MEAS_ID = { Vpp: "pkpk", Vmax: "max", Vmin: "min", Vmean: "mean", Vrms: "rms", ACrms: "acrms", Vtop: "top", Vbase: "base", Vampl: "ampl",
  Freq: "freq", Period: "period", Duty: "duty", Rise: "rise", Fall: "fall", "+Width": "pwid", "-Width": "nwid", Overshoot: "ovsh", Preshoot: "prsh" };
const MEAS_FIELD = { Vpp: "vpp", Vmax: "vmax", Vmin: "vmin", Vmean: "vmean", Vrms: "vrms", ACrms: "vrms_ac", Vtop: "vtop", Vbase: "vbase", Vampl: "vampl",
  Freq: "freq", Period: "period", Duty: "duty", Rise: "rise_s", Fall: "fall_s", "+Width": "pos_width_s", "-Width": "neg_width_s", Overshoot: "overshoot", Preshoot: "preshoot" };

// measSaid is what the scope says of a parameter that is not a plain number
// (measure.Result.Said): its mark ("<", ">", "" for no reading) and why; null for
// one that is. The page decides none of it.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
function measSaid(key, m) { const id = MEAS_ID[key]; return m && m.said && m.said.find((s) => s.id === id) || null; }

// measValue returns a parameter's raw value from a frame's measurement block
// (NaN when the capture cannot give it), the numbers fmtMeas formats.
// TRLC-LINKS: REQ-DSO-217
function measValue(key, m) {
  const s = measSaid(key, m);
  if (!m || s && !s.mark) return NaN;
  const v = key === "Rise" && m.rise_lim_s || key === "Fall" && m.fall_lim_s || m[MEAS_FIELD[key]];
  return Number.isFinite(v) ? v : NaN;
}

// measBound is how a parameter that the record bounds or cuts stands to the
// signal's own: null when it does not, else its mark and why.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
function measBound(key, m) {
  const s = measSaid(key, m);
  return s && (s.why === "Clipped" || s.why === "Too fast") ? s : null;
}

// measReset starts a new population: every count from zero, the spread
// unavailable until two readings.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312
function measReset(why) { measStats.clear(); measCaptures = 0; measNewWhy = why || ""; measNewT = performance.now(); measRenderT = 0; measRender(true); }

// measZeroed is the scope's count of the times its statistics were zeroed by hand.
let measZeroed = -1;
let measOwnZeros = 0; // those of them this page asked for, whose population it has begun already
// measFollowZero begins a new population with the scope's own, zeroed on its panel,
// a phone or another page.
// TRLC-LINKS: REQ-DSO-312
function measFollowZero() {
  if (!st || !st.panel) return;
  const n = st.panel.StatsZeroed || 0, was = measZeroed;
  measZeroed = n;
  if (was < 0 || was === n) return;
  const own = Math.max(0, Math.min(measOwnZeros, n - was));
  measOwnZeros = n < was ? 0 : measOwnZeros - own; // fewer: the scope began anew
  if (n - was !== own) measReset("reset");
}

// MEAS_IDS are the readouts' statistics keys ("1:Vpp"), per channel number,
// made once a channel.
const MEAS_IDS = {};
// TRLC-LINKS: REQ-DSO-217
function measIds(ch) { return MEAS_IDS[ch] || (MEAS_IDS[ch] = MEAS_ALL.map((k) => ch + ":" + k)); }

// measAccumulate adds a new reading's values once, and only while MEASURE
// is shown (the population is MEASURE's captures): by the frame measured
// (meas_seq: the server reuses a reading for the frames of the next 100 ms
// while running), and the edge shape by its edge-window read (edge_read:
// carried to the frames between reads).
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312
function measAccumulate() {
  if (!frame || frame.sr_view || ws.cur !== "measure") return;
  // the scope's statKey: what a reading depends on (READ_BY), and what else changes
  // the measured picture: the trigger and the averages
  const cfg = st ? READ_BY.flatMap((b) => !b.st ? [] : b.st.includes("#") ? chanNums().map((n) => st[b.st.replace("#", n)]) : [st[b.st]]).concat([st.scale_gen,
    st.trig_source, st.trig_rising, st.trig_type, capsControl("triglevel") ? st.trig_volts : st.trig_code, st.avg_count]).join("|") : "";
  if (cfg !== measKeyCfg) {
    // a change that alters the readings: a new population, said so (the
    // first one on opening is not a change), of the stopped record read anew too
    const first = measKeyCfg === "";
    measKeyCfg = cfg;
    measStats.clear(); measCaptures = 0;
    if (st && !st.running) measSeq = -1;
    if (!first) { measNewWhy = "settings changed"; measNewT = performance.now(); measRenderT = 0; } // drawn at once
  }
  const seq = frame.meas_seq || frame.seq;
  if (seq === measSeq || !readsNow(frame)) return;
  measSeq = seq;
  const freshEdge = !frame.edge_read || frame.edge_read !== measEdge;
  measEdge = frame.edge_read || 0;
  measCaptures++;
  for (const ch of chanNums()) {
    const m = frame["m" + ch];
    if (!m) continue;
    const ids = measIds(ch);
    for (let j = 0; j < MEAS_ALL.length; j++) {
      const k = MEAS_ALL[j];
      if (!freshEdge && MEAS_WINDOW.some(([flag, set]) => m[flag] && set.has(k))) continue;
      const id = ids[j];
      let s = measStats.get(id);
      if (!s) { s = new RunStats(); measStats.set(id, s); }
      const b = measBound(k, m);
      if (b) s.addBound(b.mark ? measValue(k, m) : NaN, b); else s.add(measValue(k, m));
    }
  }
}

// measFmt is one statistics cell: the value with its unit, a dash when the
// reading is unavailable.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
function measFmt(v, unit, digits) {
  if (!Number.isFinite(v)) return "—";
  if (unit === "%") return v.toFixed(1) + " %";
  return eng(v, unit, digits || 3);
}

// measRows are the statistics table's rows: each one's reading and unit, its
// value cells and the text last written in them.
let measRows = [], measRowsSig = "";
// measRowsBuild makes the rows of channel sel, or of every channel (0): each
// channel's Vpp and frequency lead, what the panel's own height shows.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312
function measRowsBuild(sel) {
  let html = "";
  const lead = ["Vpp", "Freq"], rest = MEAS_ALL.filter((k) => !lead.includes(k));
  for (const keys of [lead, rest]) for (const ch of chanNums()) {
    if (sel && sel !== ch) continue;
    for (const k of keys) html += `<tr data-stat="${ch}:${k}"><th class="l"><span class="cc${ch}">${chanName(ch)}</span> ${k}${chanShown(ch) ? "" : ' <span class="unit">hidden</span>'}</th>` +
      `<td></td><td></td><td></td><td></td><td></td><td class="n"></td></tr>`;
  }
  const body = $("statsBody");
  body.innerHTML = html;
  measRows = [...body.children].map((tr) => ({ id: tr.dataset.stat, unit: MEAS_UNIT[tr.dataset.stat.split(":")[1]], cells: [...tr.querySelectorAll("td")], text: [] }));
}
// measPut writes text in a row's cell i when it changed.
// TRLC-LINKS: REQ-DSO-217
function measPut(r, i, text) { if (r.text[i] !== text) { r.text[i] = text; r.cells[i].textContent = text; } }

// measRender draws the statistics table, a row per channel and parameter
// ("CH1 Vpp"): now, mean, min, max, σ (a dash until two readings) and the
// count — only while MEASURE shows it, and at most four times a second. The
// channel filter only chooses the rows: the readings stay accumulated.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312
function measRender(force) {
  const cnt = $("measCount");
  if (cnt && cnt.textContent !== String(measCaptures)) cnt.textContent = String(measCaptures);
  if (ws.cur !== "measure" || ws.measView !== "stats") return;
  const now = performance.now();
  if (!force && now - measRenderT < 250) return;
  measRenderT = now;
  const sel = +$("measCh").value || 0;
  // the rows are built when the channels shown change; a reading rewrites the
  // text of the cells it changes
  let sig = String(sel);
  for (const ch of chanNums()) sig += "|" + chanName(ch) + (chanShown(ch) ? "" : "-");
  if (sig !== measRowsSig) { measRowsSig = sig; measRowsBuild(sel); }
  const rows = measRows.length;
  for (const r of measRows) {
    const s = measStats.get(r.id), n = s ? s.n : 0, u = r.unit;
    // a bound among the readings: their mean, extremes and spread are not known
    const off = s && s.bounds ? s.boundWhy : "";
    measPut(r, 0, s ? (Number.isFinite(s.last) ? s.lastMark : "") + measFmt(s.last, u) : "—");
    measPut(r, 1, off || (n ? measFmt(s.mean, u) : "—"));
    measPut(r, 2, n && !off ? measFmt(s.min, u) : "—");
    measPut(r, 3, n && !off ? measFmt(s.max, u) : "—");
    measPut(r, 4, n > 1 && !off ? measFmt(s.sdev(), u, 2) : "—");
    measPut(r, 5, String(n + (s ? s.bounds : 0)));
  }
  const who = sel ? chanName(sel) : "Both channels";
  let sub = who + " · " + rows + " readings · " + (measCaptures ? measCaptures + (measCaptures === 1 ? " capture" : " captures") : "waiting for captures");
  const why = measNote();
  if (why) sub = "New population: " + why + " · " + sub;
  if ($("measSub").textContent !== sub) $("measSub").textContent = sub;
}

// valuesRoom gives All values its nine rows' height (REQ-DSO-312: every value
// without scrolling) and Statistics its own size back.
// TRLC-LINKS: REQ-DSO-308, REQ-DSO-312
function valuesRoom() {
  if (ws.cur !== "measure") return;
  const col = ws.lay.measure.wl.getBoundingClientRect().height;
  lowerRoom("p-stats", ws.measView === "values" && col > 560, 262 / Math.max(col, 1));
}

// measSetView switches the measurements pane between statistics and all values
// (MEASURE again).
// TRLC-LINKS: REQ-DSO-217
function measSetView(v) {
  ws.measView = v;
  $("measView").value = v;
  $("statsTable").hidden = v !== "stats";
  $("valuesTable").hidden = v !== "values";
  $("measTitle").textContent = v === "stats" ? "Statistics" : "All values";
  valuesRoom();
  if (v === "values") { $("measSub").textContent = "this capture"; updateMeas(); }
  else measRender(true);
}
// TRLC-LINKS: REQ-DSO-217
$("measView").onchange = () => { if (ws.cur !== "measure") setWs("measure"); measSetView($("measView").value); };
// TRLC-LINKS: REQ-DSO-217
$("measCh").onchange = () => measRender(true); // a filter: the readings stay accumulated (REQ-DSO-312)
// TRLC-LINKS: REQ-DSO-217
$("statsReset").onclick = () => {
  measReset("reset");
  toast("Statistics restarted: a new population");
  // the scope's own begin anew too; a scope without a panel has none
  if (!st || !st.panel) return;
  measOwnZeros++;
  fetch("/api/sheets/action", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ row: "meas.stats", action: "zero" }), ...within(WRITE_WAIT_MS) })
    // TRLC-LINKS: REQ-DSO-312
    .then((r) => { if (!r.ok) throw Error("it answered " + r.status); })
    // TRLC-LINKS: REQ-DSO-312
    .catch((e) => { measOwnZeros = Math.max(0, measOwnZeros - 1); toast("The scope's own statistics go on: " + (/^it /.test(e.message) ? e.message : "no answer from it"), "warn"); });
};
// TRLC-LINKS: REQ-DSO-217
$("quickMore").onclick = () => { setWs("measure"); if (ws.measView !== "stats") measSetView("stats"); };

// TRLC-LINKS: REQ-DSO-217
WS_HOOKS.push({ enter(id) { if (id === "measure") { measSetView(ws.measView); updateCursors(); } } });
// measCurSub names the cursors' state in the Cursors panel's header: the
// cursors keep their signal coordinates (app_core.js curSync), so the panel
// reads A, B, Δt, 1/Δt and each channel's ΔV even with a cursor off screen.
// TRLC-LINKS: REQ-DSO-319
function measCurSub() {
  const el = $("curSub");
  if (!el) return;
  let t = "Off";
  if (view.cursors) {
    const t0 = curShows("t"), off = (t0 && [cur.t1, cur.t2].some((x) => x < 0 || x > 1)) || (curShows("v") && [cur.v1, cur.v2].some((y) => y < 0 || y > 1));
    t = (view.mode === "XY" ? "On" : t0 ? "Time" : "Voltage") + (off ? " · one outside the view" : "");
  }
  if (el.textContent !== t) el.textContent = t;
}
WS_TICKS.push(() => { measFollowZero(); measAccumulate(); measRender(false); if (ws.cur === "measure") measCurSub(); });
