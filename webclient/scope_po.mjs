// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Shared Playwright page-object + harness for the scope web-UI acceptance suite.
// Every `<path>_browser.mjs` driver imports this so a DOM-id or launch change is
// fixed in ONE place (the audit's #1 e2e finding: the drivers duplicated setup).
//
// It self-locates a Playwright install across dev-machine layouts and SKIPs
// (prints "SKIP: ...", the caller exits 0) when the browser is unavailable — so
// `go test ./...` stays green on hosts/CI without node+Playwright.
//
// Usage in a driver:
//   import { openScope, run } from "./scope_po.mjs";
//   run(async (t) => {                      // t: {ok, near, until, browser?}
//     const { page, po, browser } = await openScope(process.argv[2]);
//     t.browser = browser;
//     await po.setMode("FFT");             // SPECTRUM workspace, FFT view
//     t.ok(await po.isVisible("peakTable"), "the peak table shows in SPECTRUM");
//   });
import { appendFileSync, existsSync, readdirSync } from "node:fs";
import { execSync } from "node:child_process";
import path from "node:path";
import { availableParallelism, getPriority, loadavg } from "node:os";

// SLOW is how much longer a wait may last on a busy host: the load per CPU,
// twice that for a run at a lower priority (nice), which gets what the others
// leave: 1 to 10, read when the driver starts. It lengthens deadlines only; a
// condition met early ends its wait as before.
export const SLOW = Math.max(1, Math.min(10, loadavg()[0] / availableParallelism() * (getPriority() > 0 ? 2 : 1)));

// BROWSER_LOG_DIR (environment) keeps each driver's lines as they come, with the
// seconds since its start and the host's load: a test killed at its time limit
// shows nothing of its driver's output, which it collects to the end.
if (process.env.BROWSER_LOG_DIR) {
  const file = path.join(process.env.BROWSER_LOG_DIR, path.basename(process.argv[1] || "driver", ".mjs") + "-" + process.pid + ".log"), log = console.log;
  const keep = (...a) => appendFileSync(file, `${process.uptime().toFixed(1)}s load ${loadavg()[0].toFixed(0)} ${a.join(" ")}\n`);
  console.log = (...a) => { log(...a); keep(...a); };
  keep("SLOW " + SLOW.toFixed(1) + " " + process.argv.slice(2).join(" ")); // the file only: a driver's own output may be read as JSON
}

// ---- Playwright discovery (identical policy to the original drivers) ---------
// TRLC-LINKS: REQ-DSO-180
export function findPlaywright() {
  const cands = [];
  if (process.env.PLAYWRIGHT_DIR) cands.push(path.join(process.env.PLAYWRIGHT_DIR, "playwright/index.js"));
  const home = process.env.HOME || "";
  for (const base of [path.join(home, "ws"), path.join(home, "src"), path.join(home, "projects")]) {
    try { for (const d of readdirSync(base)) cands.push(path.join(base, d, "node_modules/playwright/index.js")); } catch {}
  }
  cands.push(path.join(home, "node_modules/playwright/index.js"));
  try { cands.push(path.join(execSync("npm root -g", { encoding: "utf8" }).trim(), "playwright/index.js")); } catch {}
  return cands.find(existsSync) || null;
}

// ---- run(): the driver skeleton — SKIP/exit-0 policy + ALL PASS protocol -----
// Wraps a driver body so every driver reports identically to its Go wrapper:
// "SKIP: ..."+exit 0 when the browser is absent, "ALL PASS"+exit 0 on success,
// exit 1 (with FAIL lines) otherwise. `t.ok(cond,msg)` / `t.near(a,b,tol,msg)`.
// TRLC-LINKS: REQ-DSO-180
export async function run(body) {
  const URL = process.argv[2];
  if (!URL) { console.log("SKIP: no URL argument"); process.exit(0); }
  const pwPath = findPlaywright();
  if (!pwPath) { console.log("SKIP: playwright not installed"); process.exit(0); }
  if (!process.env.PLAYWRIGHT_BROWSERS_PATH && process.env.HOME)
    process.env.PLAYWRIGHT_BROWSERS_PATH = path.join(process.env.HOME, ".cache/ms-playwright");

  let fails = 0;
  const t = {
    // TRLC-LINKS: REQ-DSO-180
    ok: (c, m) => { console.log((c ? "ok  - " : "FAIL- ") + m); if (!c) fails++; },
    // TRLC-LINKS: REQ-DSO-180
    near: (a, b, tol, m) => { const c = Math.abs(a - b) <= tol; console.log((c ? "ok  - " : "FAIL- ") + `${m} (got ${a}, want ${b}±${tol})`); if (!c) fails++; },
    // Poll-convergent assertion. The UI mirrors /api/status once a second, so
    // state a control applied optimistically can be reverted for one poll
    // period by a stale in-flight status reply (the same tiny race exists
    // against the real device). Assert by retrying until the state converges
    // instead of racing the poll; the deadline keeps real failures loud.
    // TRLC-LINKS: REQ-DSO-180
    until: async (fn, m, ms = 3000) => {
      const end = Date.now() + ms * SLOW;
      let c = !!(await fn());
      while (!c && Date.now() < end) { await new Promise((r) => setTimeout(r, 50)); c = !!(await fn()); }
      t.ok(c, m);
    },
    browser: null,
  };
  try {
    await body(t);
  } catch (e) {
    console.log("FAIL- driver threw:", e && e.message ? e.message : e);
    fails++;
  } finally {
    if (t.browser) { try { await t.browser.close(); } catch {} }
  }
  console.log(fails ? `\n${fails} FAILED` : "\nALL PASS");
  process.exit(fails ? 1 : 0);
}

// patient lengthens a page's own deadlines by SLOW, and lets a route's handler
// outlive its route.
// TRLC-LINKS: REQ-DSO-180
export function patient(page) {
  page.setDefaultTimeout(30000 * SLOW);
  const wait = page.waitForFunction.bind(page);
  // TRLC-LINKS: REQ-DSO-180
  page.waitForFunction = (fn, arg, o) => wait(fn, arg, o && o.timeout ? { ...o, timeout: o.timeout * SLOW } : o);
  // A handler still at work when its route is removed or its page closes has no
  // one left to answer: its error would end the driver between two checks.
  const route = page.route.bind(page);
  // TRLC-LINKS: REQ-DSO-180
  page.route = (glob, fn, o) => route(glob, async (r, q) => {
    try { await fn(r, q); } catch (e) { if (!/already handled|has been closed|context disposed|aborted/i.test(e.message)) throw e; }
  }, o);
  return page;
}

// ---- openScope(): launch + page-object over the REAL ui.html -----------------
// TRLC-LINKS: REQ-DSO-180
export async function openScope(url, opts = {}) {
  const pwPath = findPlaywright();
  const { chromium } = (await import(pwPath)).default;
  // The whole UI (scope, nav, analysis cards) is WebGL. Headless Chromium's
  // default GL backend (SwiftShader-GL) drops the context under sustained
  // rendering; --use-gl=egl selects the stable ANGLE-Vulkan backend so the
  // contexts survive and pixel reads work. opts.args picks another (a perf run
  // on the host's own GPU).
  const browser = await chromium.launch({
    headless: true,
    args: opts.args || ["--no-sandbox", "--use-gl=egl", "--enable-gpu", "--ignore-gpu-blocklist"],
  });
  const page = await browser.newPage({ viewport: opts.viewport || { width: 1400, height: 900 } });
  patient(page);
  const pageErrors = [];
  page.on("pageerror", (e) => pageErrors.push(e.message));
  // generous: a loaded host takes a while to start Chromium and parse the page
  await page.goto(url, { waitUntil: "domcontentloaded", timeout: 60000 });
  // Wait for the first real frame unless the caller wants the bare page.
  if (opts.waitFrame !== false)
    await page.waitForFunction(() => typeof frame !== "undefined" && frame && frame.c1, null, { timeout: 45000 });
  // TRLC-LINKS: REQ-DSO-180
  return { browser, page, pageErrors, po: pageObject(page), close: () => browser.close() };
}

// paneOverflows walks every workspace and names each thing in a pane that its
// pane cuts off or whose text needs more than its box. steps are the window's
// width and how far apart the letters are set, in em: a system font wider than
// this machine's. A text that ends in an ellipsis and a box that scrolls in
// itself are meant to.
// TRLC-LINKS: REQ-DSO-308, REQ-DSO-204
export async function paneOverflows(page, steps = [[1320, 0], [1600, 0], [1320, 0.12]]) {
  const was = page.viewportSize(), found = [];
  const [first, all] = await page.evaluate(() => [ws.cur, WSDEF.map((w) => w.id)]);
  for (const [width, em] of steps) {
    const style = em ? await page.addStyleTag({ content: `.pane, .pane * { letter-spacing: ${em}em !important; }` }) : null;
    await page.setViewportSize({ width, height: 900 });
    for (const id of all) {
      await page.evaluate((i) => setWs(i), id);
      await page.waitForTimeout(150);
      const over = await page.evaluate(paneOverflowsNow);
      found.push(...over.map((f) => `${id}, ${width} px, letters ${em} em apart: ${f}`));
    }
    if (style) await style.evaluate((e) => e.remove());
  }
  await page.setViewportSize(was);
  await page.evaluate((i) => setWs(i), first);
  return found;
}

// paneOverflowsNow runs in the page: what the panes on screen cut off now.
// TRLC-LINKS: REQ-DSO-308
function paneOverflowsNow() {
  const out = [], scrolls = (e) => !e.classList.contains("pb") && /auto|scroll/.test(getComputedStyle(e).overflowX);
  // TRLC-LINKS: REQ-DSO-308
  const name = (e) => {
    const x = e.closest("[id]"), text = e.textContent.trim().replace(/\s+/g, " ").slice(0, 16);
    return `#${x ? x.id : ""}${x === e ? "" : ` ${e.tagName.toLowerCase()}.${e.className}`} "${text}"`;
  };
  // TRLC-LINKS: REQ-DSO-308
  const walk = (e, end) => {
    if (e.matches("svg, .visually-hidden") || !e.getClientRects().length) return;
    const cs = getComputedStyle(e);
    if (cs.visibility === "hidden" || cs.position === "absolute") return;
    const past = e.getBoundingClientRect().right - end, own = !/^(INPUT|CANVAS|TEXTAREA|SELECT)$/.test(e.tagName);
    if (past > 1) out.push(`${name(e)} ends ${Math.round(past)} px past its pane`);
    else if (own && cs.display !== "inline" && cs.textOverflow !== "ellipsis" && !scrolls(e) && e.scrollWidth > e.clientWidth + 1) {
      out.push(`${name(e)} needs ${e.scrollWidth} of ${e.clientWidth} px`);
    }
    if (own && !scrolls(e)) for (const c of e.children) walk(c, end);
  };
  for (const p of document.querySelectorAll(".pane")) {
    if (p.getClientRects().length) for (const c of p.children) walk(c, p.getBoundingClientRect().right);
  }
  return out;
}

// ---- the page-object: intent methods over the UI, no per-driver DOM knowledge -
// The UI is six task workspaces (SCOPE, BUS, SPECTRUM, MEASURE, COMPARE,
// SOUND) over a fixed instrument strip: each the tall plot with a lower panel
// and an inspector column; a control lives in one workspace's pane or in a
// contextual editor (Position, Setups, Export, Start master). reveal()
// brings it on screen the way All settings' arrows do (workspace, view, pane).
// TRLC-LINKS: REQ-DSO-180
export function pageObject(page) {
  // TRLC-LINKS: REQ-DSO-180
  const $ = (id) => "#" + id;
  // TRLC-LINKS: REQ-DSO-180
  const reveal = (id) => page.evaluate((i) => { const el = document.getElementById(i); return !!el && revealControl(el); }, id);
  const po = {
    page,
    // workspaces: click the tab (Alt+1..5 works too)
    // TRLC-LINKS: REQ-DSO-180
    ws: async (id) => { await page.click("#tab-" + id); await page.waitForFunction((w) => ws.cur === w, id, { timeout: 4000 }); },
    // TRLC-LINKS: REQ-DSO-180
    curWs: () => page.evaluate(() => ws.cur),
    reveal,
    // the screen view: Y-T / X-Y are SCOPE's, FFT / spectrogram / Bode SPECTRUM's
    // TRLC-LINKS: REQ-DSO-180
    setMode: async (m) => {
      const spec = ["FFT", "SPG", "BODE"].includes(m);
      await po.ws(spec ? "spectrum" : "scope");
      await po.seg(spec ? "viewSpec" : "viewScope", m);
      await page.waitForFunction((mm) => view.mode === mm, m, { timeout: 4000 });
    },
    // a segmented control: click the option with that value
    // TRLC-LINKS: REQ-DSO-180
    seg: async (id, value) => { await reveal(id); await page.click(`#${id} > button[data-value="${value}"]`); },
    // TRLC-LINKS: REQ-DSO-180
    toggle: async (id) => { await reveal(id); await page.click($(id)); },
    // TRLC-LINKS: REQ-DSO-180
    // a strip step (±) a many-channel strip hides for room (its list is
    // there) is pressed through the DOM: the same step reaches the scope
    click: async (id) => {
      await reveal(id);
      if (await page.evaluate((i) => { const el = document.getElementById(i); return !!el && el.classList.contains("stb") && !el.getClientRects().length && (el.click(), true); }, id)) return;
      await page.click($(id));
    },
    // an Export entry: open the Export editor (it holds the frame), choose the
    // format, then press Download (PNG, CSV) or the entry under More
    // TRLC-LINKS: REQ-DSO-180, REQ-DSO-314
    exportClick: async (id) => {
      if ((await page.getAttribute("#exportBtn", "aria-expanded")) !== "true") await page.click("#exportBtn");
      await page.waitForFunction(() => ws.editor && ws.editor.id === "p-export", null, { timeout: 4000 });
      const fmt = id === "ePNG" ? "png" : id === "eCSV" ? "csv" : "more";
      await page.click(`#expFmt > button[data-value="${fmt}"]`);
      await page.click(fmt === "more" ? $(id) : "#expGo");
    },
    // form controls
    // TRLC-LINKS: REQ-DSO-180
    setSelect: async (id, value) => { await reveal(id); await page.selectOption($(id), String(value)); },
    // TRLC-LINKS: REQ-DSO-180
    isVisible: (id) => page.evaluate((i) => { const el = document.getElementById(i); return !!el && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== "hidden"; }, id),
    // TRLC-LINKS: REQ-DSO-180
    fill: (id, value) => page.fill($(id), String(value)),
    // a range/slider: set value + fire input+change so listeners run
    // TRLC-LINKS: REQ-DSO-180
    setRange: (id, value) => page.evaluate(([i, v]) => {
      const el = document.getElementById(i); el.value = String(v);
      el.dispatchEvent(new Event("input", { bubbles: true }));
      el.dispatchEvent(new Event("change", { bubbles: true }));
    }, [id, value]),
    // queries
    // TRLC-LINKS: REQ-DSO-180
    isCardVisible: (id) => page.evaluate((i) => {
      const el = document.getElementById(i);
      return !!el && getComputedStyle(el).display !== "none";
    }, id),
    // TRLC-LINKS: REQ-DSO-180
    text: (id) => page.evaluate((i) => { const el = document.getElementById(i); return el ? el.textContent.trim() : null; }, id),
    // TRLC-LINKS: REQ-DSO-180
    value: (id) => page.evaluate((i) => { const el = document.getElementById(i); return el ? el.value : null; }, id),
    // TRLC-LINKS: REQ-DSO-180
    statusLine: () => po.text("line"),
    // TRLC-LINKS: REQ-DSO-180
    count: (sel) => page.locator(sel).count(),
    // TRLC-LINKS: REQ-DSO-180
    eval: (fn, arg) => page.evaluate(fn, arg),
    // TRLC-LINKS: REQ-DSO-180
    hasClass: (id, cls) => page.evaluate(([i, c]) => document.getElementById(i)?.classList.contains(c), [id, cls]),
    // TRLC-LINKS: REQ-DSO-180
    wait: (ms) => page.waitForTimeout(ms),
    // TRLC-LINKS: REQ-DSO-180
    waitFor: (fn, arg, timeout = 8000) => page.waitForFunction(fn, arg, { timeout }),
    // TRLC-LINKS: REQ-DSO-180
    screenshot: (p) => page.screenshot({ path: p }),
  };
  return po;
}
