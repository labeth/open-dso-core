// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Loads the real page against any scope and prints, as one JSON line, what
// it made of it: the channels it built from caps, the frame wire they name,
// each drawn channel's span in display units and volts per unit, the page
// errors and the API replies that failed, and what a V/div step on C1 did
// to the scope's status. A scope's own harness (a simulator's, a bench's)
// judges the numbers against what it injected. On a scope whose caps list
// its trigger types and settings it also reports the type list (types, how
// many are disabled and the first one's reason), picks the first other type
// the trigger runs and sets its first numeric setting, and reports what it
// sent and what the status then says. Prints SKIP when no browser is available.
import { findPlaywright, pageObject, patient } from "./scope_po.mjs";

const url = process.argv[2];
const pw = findPlaywright();
if (!pw) { console.log("SKIP playwright not found"); process.exit(0); }
const { chromium } = (await import(pw)).default;
let browser;
try {
  browser = await chromium.launch({ headless: true, args: ["--no-sandbox", "--use-gl=egl", "--enable-gpu", "--ignore-gpu-blocklist"] });
} catch (e) { console.log("SKIP " + e.message.split("\n")[0]); process.exit(0); }
const page = patient(await browser.newPage({ viewport: { width: 1400, height: 900 } }));
const errors = [], failed = [];
page.on("pageerror", (e) => errors.push(e.message));
page.on("response", (r) => {
  const u = new URL(r.url());
  // a part the scope lacks answers 404 by design; anything else is a failure
  if (u.pathname.startsWith("/api/") && r.status() >= 400 && r.status() !== 404) failed.push(r.status() + " " + u.pathname);
});
const levels = []; // the trigger levels the page sent
page.on("request", (r) => {
  if (r.method() !== "POST" || !r.url().endsWith("/api/set")) return;
  const b = JSON.parse(r.postData() || "{}");
  if (b.control === "triglevel") levels.push(b.value_v !== undefined ? b.value_v : b.value);
});
// the scope's status now, as the page reads it
// TRLC-LINKS: REQ-DSO-164
const status = () => fetch(url + "/api/status").then((r) => r.json()).catch(() => ({}));
await page.goto(url, { waitUntil: "domcontentloaded" });
await page.waitForFunction(() => typeof frame !== "undefined" && frame && frame.c1 && document.getElementById("tdiv").options.length > 0, null, { timeout: 20000 });
// the caps are applied and the first status has built the trigger's type list,
// however long a busy host takes
const capsDoc = await fetch(url + "/api/caps").then((r) => (r.ok ? r.json() : null)).catch(() => null);
const typed = !!(capsDoc && capsDoc.trigger && capsDoc.trigger.params && capsDoc.trigger.type_avail);
await page.waitForFunction(([has, list]) => (!has || capsServed) && (!list || document.getElementById("trigType")), [!!capsDoc, typed], { timeout: 20000 })
  .catch(() => {}); // what is missing then shows in the report
await page.waitForTimeout(500);
const before = (await status()).vdiv1;
await pageObject(page).click("vdiv1Up");
let after = before;
for (let i = 0; i < 40 && after === before; i++) {
  await page.waitForTimeout(100);
  after = (await status()).vdiv1;
}
// trig is the trigger's type list and a type and setting picked from it,
// or null on a page without the list.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-164
const trig = await (async () => {
  const sel = await page.$("#trigType");
  if (!sel) return null;
  const list = await page.evaluate(() => {
    const opts = [...document.querySelectorAll("#trigType option")];
    const off = opts.filter((o) => o.disabled);
    const pick = opts.find((o) => !o.disabled && !o.selected);
    return { types: opts.length, disabled: off.length, why: off.length ? off[0].title : "", pick: pick ? pick.value : "" };
  });
  if (!list.pick) return list;
  await page.selectOption("#trigType", list.pick);
  let s = {};
  for (let i = 0; i < 40; i++) {
    await page.waitForTimeout(100);
    s = (await status()).trig || {};
    if (s.type === list.pick) break;
  }
  await page.waitForTimeout(400); // the rows of the type are built from the status
  // The rows are rebuilt when the caps or the type move: a setting is
  // named by its data-trig and looked up again for each step.
  // The caps' rows leave out what the panel's own rows show (source, slope,
  // level, holdoff): a type whose only number is its level is set there,
  // in the Trigger panel's level field.
  const setting = await page.evaluate(() => {
    const e = document.querySelector("#trigAll input[type=number][data-trig]");
    return e ? e.dataset.trig : document.getElementById("lvlIn2") ? "level" : "";
  });
  const value = 0.125;
  const own = await page.evaluate((k) => !document.querySelector(`#trigAll [data-trig="${k}"]`), setting);
  levels.length = 0;
  if (setting && own) {
    for (let i = 0; i < 40; i++) {
      await page.evaluate(() => { const r = document.getElementById("p-trig"); if (typeof revealControl === "function") revealControl(document.getElementById("lvlIn2")); return !!r; });
      try {
        await page.locator("#lvlIn2").fill(String(value), { timeout: 2000 });
        await page.locator("#lvlIn2").press("Enter");
      } catch (e) { await page.waitForTimeout(100); continue; }
      await page.waitForTimeout(150);
      s = (await status()).trig || {};
      if (s.params && Math.abs(s.params[setting] - value) < 1e-3) break;
    }
  } else if (setting) {
    const sel = `#trigAll input[data-trig="${setting}"]`;
    for (let i = 0; i < 40; i++) {
      try {
        await page.locator(sel).first().fill(String(value), { timeout: 2000 });
        await page.locator(sel).first().dispatchEvent("change");
      } catch (e) { await page.waitForTimeout(100); continue; }
      await page.waitForTimeout(100);
      s = (await status()).trig || {};
      if (s.params && Math.abs(s.params[setting] - value) < 1e-3) break;
    }
  }
  return { ...list, type: s.type, setting, sent: [...levels], value: s.params ? s.params[setting] : undefined };
})();
const out = await page.evaluate(() => {
  // TRLC-LINKS: REQ-DSO-1004
  const span = (a) => {
    if (!a || !a.length) return null;
    let lo = Infinity, hi = -Infinity;
    for (const v of a) { if (v < lo) lo = v; if (v > hi) hi = v; }
    return { n: a.length, type: a.constructor.name, lo, hi };
  };
  const drawn = Object.fromEntries(chanNums().filter((k) => frame["c" + k]).map((k) => ["c" + k, { ...span(frame["c" + k]), vpc: frame["vpc" + k], off: frame["off" + k + "_v"] }]));
  return { capsServed, chans: chanNums(), wire: caps.wire ? caps.wire.frame[0] : 0, drawn };
});
console.log(JSON.stringify({ ...out, vdiv1: [before, after], trig, errors, failed }));
await browser.close();
