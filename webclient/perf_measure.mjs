// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Performance figures of the desktop page against a running demo scope
// (cmd/dsodemo): not a pass/fail test, it prints numbers to compare two
// builds measured in turn on the same host.
//
//   node perf_measure.mjs URL [cpu=1,4] [states=scope,bus,...] [secs=6] [profile=1] [gl=vulkan|soft]
//
// Steady states: scope (two channels), bus (UART decoded, packet table),
// spectrum (FFT and peaks), measure (statistics); interaction: level (drag
// the trigger level badge), wheel (zoom), nav (pan the overview), hover
// (the pointer over an FFT), tdiv (timebase steps). cpu lists the CDP CPU
// slowdowns; profile=1 adds each state's costliest functions and largest
// allocators; gl=vulkan (the default) draws on the host's GPU through its
// Vulkan driver (VK_ICD_FILENAMES names that driver's file where the loader
// picks another), gl=soft in software as the browser suites do. The first
// line printed names the renderer: figures of two renderers do not compare.
//
// Columns: fps = display frames; new = captures (on an FFT: spectra) drawn a second; ft = the time
// between display frames (p50/p95/max); long = tasks over 50 ms; gap = from a
// frame reply to the next request (no request waits at the scope then);
// draw = from a frame reply to the end of the draw that shows it; input =
// from the pointer event to the end of the draw that shows it; script,
// style, layout = ms of main-thread work a second; lay/sty = layouts and
// style recalculations a second; dom = DOM mutations a second; alloc = JS
// allocation; gc = collector pauses a second.
import { openScope, findPlaywright } from "./scope_po.mjs";
import { SOURCES, applySource } from "./e2e/demo_sources.mjs";

const URL = process.argv[2];
if (!URL || !findPlaywright()) { console.log("SKIP: needs a URL and playwright"); process.exit(0); }
const opt = Object.fromEntries(process.argv.slice(3).map((a) => a.split("=")));
const CPUS = (opt.cpu || "1,4").split(",").map(Number), SECS = +(opt.secs || 6);
const ALL = ["scope", "bus", "spectrum", "measure", "level", "wheel", "nav", "hover", "tdiv"];
const STATES = opt.states ? opt.states.split(",") : ALL;

// q is the p-quantile of a list.
// TRLC-LINKS: REQ-DSO-180
const q = (a, p) => { if (!a.length) return NaN; const s = [...a].sort((x, y) => x - y); return s[Math.min(s.length - 1, Math.floor(p * s.length))]; };
// TRLC-LINKS: REQ-DSO-180
const f1 = (x) => (Number.isFinite(x) ? x.toFixed(1) : "-");
// TRLC-LINKS: REQ-DSO-180
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

// probe is installed in the page: it times replies, requests, draws and input.
// TRLC-LINKS: REQ-DSO-180
function probe() {
  const P = window.__perf = { on: false };
  // TRLC-LINKS: REQ-DSO-180
  P.reset = () => Object.assign(P, { raf: [], long: [], gap: [], draw: [], input: [], muts: 0, frames: 0, lastRaf: 0, reply: 0, specAt: 0, t0: performance.now(), inputAt: 0 });
  P.reset();
  // TRLC-LINKS: REQ-DSO-180
  const tick = (t) => { if (P.on) { if (P.lastRaf) P.raf.push(t - P.lastRaf); P.lastRaf = t; } requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
  new PerformanceObserver((l) => { if (P.on) for (const e of l.getEntries()) P.long.push(e.duration); }).observe({ entryTypes: ["longtask"] });
  // TRLC-LINKS: REQ-DSO-180
  const live = (u) => typeof u === "string" && u.startsWith("/api/frame.bin?since=");
  // on an FFT what is new is a spectrum: its record comes by a feed of its own
  // TRLC-LINKS: REQ-DSO-180
  const spec = (u) => typeof u === "string" && u.includes("lease=spectrum") && u.includes("raw=1");
  const realFetch = window.fetch;
  let at = 0, src = null;
  // TRLC-LINKS: REQ-DSO-180
  window.fetch = function (u) {
    if (P.on && live(u) && at) { P.gap.push(performance.now() - at); at = 0; }
    const p = realFetch.apply(this, arguments);
    if (!live(u) && !spec(u)) return p;
    if (live(u)) return p; // timed frame by frame (readFrames)
    return p.then((r) => {
      const ab = r.arrayBuffer.bind(r);
      // TRLC-LINKS: REQ-DSO-180
      r.arrayBuffer = async () => { const b = await ab(); P.specAt = performance.now(); return b; };
      return r;
    });
  };
  const read = readFrames;
  // TRLC-LINKS: REQ-DSO-180
  readFrames = (r, got) => read(r, (b) => { at = performance.now(); got(b); });
  const apply = applyFrame, draw = redraw;
  // TRLC-LINKS: REQ-DSO-180
  applyFrame = function (f) { if (P.on && !P.reply && view.mode !== "FFT") { P.reply = at || performance.now(); } P.frames += P.on ? 1 : 0; return apply.apply(this, arguments); };
  // TRLC-LINKS: REQ-DSO-180
  redraw = function () {
    const r = draw.apply(this, arguments), now = performance.now();
    if (P.on && view.mode === "FFT" && specMemo[1].src !== src) { src = specMemo[1].src; if (P.specAt) P.draw.push(now - P.specAt); }
    if (P.on && P.reply) { P.draw.push(now - P.reply); P.reply = 0; }
    if (P.on && P.inputAt) { P.input.push(now - P.inputAt); P.inputAt = 0; }
    return r;
  };
  for (const ev of ["pointermove", "wheel"]) window.addEventListener(ev, (e) => { if (P.on && !P.inputAt) P.inputAt = e.timeStamp; }, { capture: true, passive: true });
}

const GPU = ["--no-sandbox", "--use-gl=angle", "--use-angle=vulkan", "--enable-features=Vulkan", "--enable-gpu", "--ignore-gpu-blocklist"];
const { browser, page, pageErrors } = await openScope(URL, { viewport: { width: 1600, height: 960 }, args: opt.gl === "soft" ? undefined : GPU });
const cdp = await page.context().newCDPSession(page);
await cdp.send("Performance.enable");
await cdp.send("HeapProfiler.enable");
await cdp.send("Profiler.enable");
await page.evaluate(probe);
console.log("GL: " + await page.evaluate(() => { const g = document.createElement("canvas").getContext("webgl"), e = g && g.getExtension("WEBGL_debug_renderer_info"); return e ? g.getParameter(e.UNMASKED_RENDERER_WEBGL) : "?"; }));

// TRLC-LINKS: REQ-DSO-180
const metrics = async () => Object.fromEntries((await cdp.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));

// source puts the demo's generator on signals (or a named source) once.
let sourceNow = "";
// TRLC-LINKS: REQ-DSO-180
async function source(name) {
  if (sourceNow === name) return;
  sourceNow = name;
  SOURCES.start = { signals: { C1: "square,1e3,3,1.5,rise=2e-7", C2: "sine,2.5e3,2,0,noise=0.02" } };
  const why = await applySource(page, name);
  if (why) throw new Error(why);
}

// Each state: how the page gets there, and what happens while it is measured
// (called until the time is up).
let phase = 0;
// TRLC-LINKS: REQ-DSO-180
const boxOf = (sel) => page.evaluate((s) => { const r = document.querySelector(s).getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width, h: r.height }; }, sel);
// TRLC-LINKS: REQ-DSO-180
const toWs = async (w) => { await page.click("#tab-" + w); await wait(300); };
// TRLC-LINKS: REQ-DSO-180
const decodeAs = (proto) => page.evaluate((v) => { $("decProto").value = v; $("decProto").dispatchEvent(new Event("change")); }, proto);
// TRLC-LINKS: REQ-DSO-180
const signalsIn = async (w) => { await source("start"); await toWs(w); };
// grab presses the pointer at the middle of what sel shows, whose box is kept
// for the state's steps.
// TRLC-LINKS: REQ-DSO-180
const grab = async (a, sel, press) => { a.b = await boxOf(sel); await page.mouse.move(a.b.x + a.b.w / 2, a.b.y + a.b.h / 2); if (press) await page.mouse.down(); };
const ACTS = {
  scope: {
    // TRLC-LINKS: REQ-DSO-180
    enter: () => signalsIn("scope"),
  },
  bus: {
    // TRLC-LINKS: REQ-DSO-180
    async enter() { await source("uart"); await toWs("bus"); await decodeAs("uart"); await wait(2500); },
    // TRLC-LINKS: REQ-DSO-180
    async leave() { await decodeAs("off"); await wait(1500); },
  },
  spectrum: {
    // TRLC-LINKS: REQ-DSO-180
    enter: () => signalsIn("spectrum"),
  },
  measure: {
    // TRLC-LINKS: REQ-DSO-180
    enter: () => signalsIn("measure"),
  },
  level: {
    // TRLC-LINKS: REQ-DSO-180
    async enter() { await signalsIn("scope"); await grab(this, '.mk[data-key="lvl"]', true); },
    // TRLC-LINKS: REQ-DSO-180
    async step() { await page.mouse.move(this.b.x + this.b.w / 2, this.b.y + 40 * Math.sin(phase++ / 10)); await wait(4); },
    // TRLC-LINKS: REQ-DSO-180
    async leave() { await page.mouse.move(this.b.x + this.b.w / 2, this.b.y + this.b.h / 2); await page.mouse.up(); await wait(300); },
  },
  wheel: {
    // TRLC-LINKS: REQ-DSO-180
    async enter() { await signalsIn("scope"); await grab(this, "#scope", false); },
    // TRLC-LINKS: REQ-DSO-180
    async step() { await page.mouse.wheel(0, (phase++ >> 5) & 1 ? 60 : -60); await wait(8); },
    // TRLC-LINKS: REQ-DSO-180
    leave: () => page.click("#resetZoom"),
  },
  nav: {
    // TRLC-LINKS: REQ-DSO-180
    async enter() { await signalsIn("scope"); await grab(this, "#nav", true); },
    // TRLC-LINKS: REQ-DSO-180
    async step() { await page.mouse.move(this.b.x + this.b.w * (0.5 + 0.2 * Math.sin(phase++ / 20)), this.b.y + this.b.h * 0.5); await wait(4); },
    // TRLC-LINKS: REQ-DSO-180
    async leave() { await page.mouse.up(); await page.click("#resetZoom"); },
  },
  hover: {
    // TRLC-LINKS: REQ-DSO-180
    async enter() {
      await signalsIn("spectrum"); await grab(this, "#scope", false);
      await page.evaluate(() => { if (!fftCh[1].sel.length && fftCh[1].peaks.length) togglePeakCh(1, fftCh[1].peaks[0].freq); });
    },
    // TRLC-LINKS: REQ-DSO-180
    async step() { await page.mouse.move(this.b.x + this.b.w * (0.5 + 0.3 * Math.sin(phase++ / 20)), this.b.y + this.b.h * 0.5); await wait(4); },
    // TRLC-LINKS: REQ-DSO-180
    leave: () => page.evaluate(() => clearPeaksCh(1)),
  },
};

// during runs a state's action until ms pass.
// TRLC-LINKS: REQ-DSO-180
async function during(a, ms) { const end = Date.now() + ms; if (!a.step) return wait(ms); while (Date.now() < end) await a.step(); }

// topFns sums a CPU or heap profile's self figures per function.
// TRLC-LINKS: REQ-DSO-180
function topFns(entries, unit, n = 14) {
  const by = new Map();
  let all = 0;
  for (const [cf, v] of entries) { const k = `${cf.functionName || "(anon)"} ${cf.url.split("/").pop()}:${cf.lineNumber + 1}`; by.set(k, (by.get(k) || 0) + v); all += v; }
  return [...by].sort((a, b) => b[1] - a[1]).slice(0, n).map(([k, v]) => `      ${f1(v)} ${unit}  ${k}`).join("\n");
}

// allocated sums a heap sampling profile's bytes per call frame.
// TRLC-LINKS: REQ-DSO-180
function allocated(node, out = []) { out.push([node.callFrame, node.selfSize]); for (const c of node.children) allocated(c, out); return out; }

// TRLC-LINKS: REQ-DSO-180
async function measure(name, cpu) {
  const a = ACTS[name];
  await a.enter();
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: cpu });
  await during(a, 1200);
  // the timing, undisturbed by the counters below
  await page.evaluate(() => { __perf.reset(); __perf.on = true; });
  const m0 = await metrics();
  if (opt.profile) await cdp.send("Profiler.start");
  await during(a, SECS * 1000);
  const prof = opt.profile ? (await cdp.send("Profiler.stop")).profile : null;
  const m1 = await metrics();
  const p = await page.evaluate(() => { __perf.on = false; return { ...__perf, secs: (performance.now() - __perf.t0) / 1000 }; });
  // allocation, collector and DOM counts in a run of their own
  await cdp.send("HeapProfiler.startSampling", { samplingInterval: 16384, includeObjectsCollectedByMajorGC: true, includeObjectsCollectedByMinorGC: true });
  await page.evaluate(() => { __perf.muts = 0; __perf.mo = new MutationObserver((l) => { __perf.muts += l.length; }); __perf.mo.observe(document, { subtree: true, childList: true, attributes: true, characterData: true }); });
  const gc = [];
  // TRLC-LINKS: REQ-DSO-180
  const onData = (d) => { for (const e of d.value) if (e.name === "MinorGC" || e.name === "MajorGC") gc.push(e.dur / 1000); };
  cdp.on("Tracing.dataCollected", onData);
  await cdp.send("Tracing.start", { transferMode: "ReportEvents", traceConfig: { includedCategories: ["devtools.timeline"] } });
  const t2 = Date.now();
  await during(a, 3000);
  const secs2 = (Date.now() - t2) / 1000;
  const done = new Promise((r) => cdp.once("Tracing.tracingComplete", r));
  await cdp.send("Tracing.end"); await done;
  cdp.off("Tracing.dataCollected", onData);
  const muts = await page.evaluate(() => { __perf.mo.disconnect(); return __perf.muts; });
  const heap = allocated((await cdp.send("HeapProfiler.stopSampling")).profile.head);
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
  if (a.leave) await a.leave();

  // TRLC-LINKS: REQ-DSO-180
  const per = (k) => (m1[k] - m0[k]) / p.secs;
  // TRLC-LINKS: REQ-DSO-180
  const sum = (l) => l.reduce((x, y) => x + y, 0);
  console.log([name.padEnd(9), (cpu + "x").padEnd(3), `fps ${f1(p.raf.length / p.secs)}`, `new ${f1(p.draw.length / p.secs)}`, `ft ${f1(q(p.raf, 0.5))}/${f1(q(p.raf, 0.95))}/${f1(q(p.raf, 1))}`,
    `long ${p.long.length}`, `gap ${f1(q(p.gap, 0.5))}/${f1(q(p.gap, 0.95))}`, `draw ${f1(q(p.draw, 0.5))}/${f1(q(p.draw, 0.95))}`, `input ${f1(q(p.input, 0.5))}/${f1(q(p.input, 0.95))}`,
    `script ${f1(1000 * per("ScriptDuration"))}`, `style ${f1(1000 * per("RecalcStyleDuration"))}`, `layout ${f1(1000 * per("LayoutDuration"))}`, `task ${f1(1000 * per("TaskDuration"))}`,
    `lay/sty ${f1(per("LayoutCount"))}/${f1(per("RecalcStyleCount"))}`, `dom ${f1(muts / secs2)}`, `alloc ${f1(sum(heap.map((h) => h[1])) / secs2 / 1e6)} MB/s`, `gc ${f1(sum(gc) / secs2)} ms/s max ${f1(Math.max(0, ...gc))}`].join("  "));
  if (prof) {
    const id = new Map(prof.nodes.map((n) => [n.id, n.callFrame])), us = prof.timeDeltas;
    console.log("    self time, ms a second:\n" + topFns(prof.samples.map((s, i) => [id.get(s), us[i] / 1000 / p.secs]), "ms/s", 24));
    console.log("    allocation, kB a second:\n" + topFns(heap.map(([cf, v]) => [cf, v / 1000 / secs2]), "kB/s"));
  }
}

// tdivSteps presses the timebase step: the time until the page shows the
// value asked for (the control and a frame painted) and until a capture at
// it is drawn.
// TRLC-LINKS: REQ-DSO-180
async function tdivSteps(cpu) {
  await source("start"); await toWs("scope");
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: cpu });
  const shown = [], drawn = [];
  for (let i = 0; i < 12; i++) {
    const r = await page.evaluate(async (dn) => {
      // TRLC-LINKS: REQ-DSO-180
      const frameDone = () => new Promise((res) => requestAnimationFrame(() => setTimeout(res, 0)));
      const el = $("tdiv"), was = el.value, t0 = performance.now();
      $(dn ? "tdivDn" : "tdivUp").click();
      while (el.value === was && performance.now() - t0 < 3000) await frameDone();
      await frameDone();
      const s = performance.now() - t0, want = +el.value;
      while (!(frame && Math.abs(frame.tdiv_s - want) < want * 1e-3) && performance.now() - t0 < 5000) await frameDone();
      return [s, performance.now() - t0];
    }, i % 2 === 0);
    shown.push(r[0]); drawn.push(r[1]);
    await wait(500);
  }
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
  console.log(`${"tdiv".padEnd(9)} ${(cpu + "x").padEnd(3)}  press to value shown ${f1(q(shown, 0.5))}/${f1(q(shown, 0.95))}  press to its first capture drawn ${f1(q(drawn, 0.5))}/${f1(q(drawn, 0.95))}`);
}

try {
  await source("start");
  await wait(1000);
  console.log("scope: " + await page.evaluate(() => `${st.fps.toFixed(0)} captures/s at ${st.tdiv_s} s/div, ${frame.c1.length} columns, canvas ${CW}x${CH}`));
  for (const cpu of CPUS) for (const s of STATES) { if (s === "tdiv") await tdivSteps(cpu); else await measure(s, cpu); }
  if (pageErrors.length) console.log("PAGE ERRORS: " + pageErrors.join(" | "));
} finally { await browser.close(); }
