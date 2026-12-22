// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The page against a scope and a network that misbehave, and against a scope
// whose status is not the simulator's (argv[2] = URL, argv[3] = the cases to
// run, comma separated; none runs them all). Each case opens a fresh page and
// changes what the page is answered: a reply that never comes, an error, a
// late one, a status with a real board's fields.
import { openScope, run, SLOW } from "./scope_po.mjs";

const URL = process.argv[2];
const only = (process.argv[3] || "").split(",").filter(Boolean);
const cases = [];
// TRLC-LINKS: REQ-DSO-180
const add = (name, fn) => cases.push([name, fn]);

// statusAs answers /api/status with the scope's own reply changed by edit.
// TRLC-LINKS: REQ-DSO-180
async function statusAs(page, edit) {
  await page.route("**/api/status", async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    edit(j);
    await route.fulfill({ response: r, json: j });
  });
}
// api posts to the scope as another client does.
// TRLC-LINKS: REQ-DSO-180
const api = async (path, body) => (await fetch(URL + path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })).json();

add("hang", async (t, { page }) => {
  // the scope's power or network goes: nothing is refused, nothing answers
  await page.route("**/api/status", () => {});
  await page.route("**/api/frame.bin**", () => {});
  await page.waitForFunction(() => document.body.classList.contains("is-stale"), null, { timeout: 25000 }).catch(() => {});
  t.ok(await page.evaluate(() => document.body.classList.contains("is-stale") && acqState().t === "Disconnected"), "a scope that stops answering is shown as disconnected");
  await page.unroute("**/api/status");
  await page.unroute("**/api/frame.bin**");
  const seq = await page.evaluate(() => frame.seq);
  await page.waitForFunction((s) => !document.body.classList.contains("is-stale") && frame.seq !== s, seq, { timeout: 25000 }).catch(() => {});
  t.ok(await page.evaluate((s) => !document.body.classList.contains("is-stale") && frame.seq !== s, seq), "and the page picks the scope up again when it is back");
});

add("status500", async (t, { page, pageErrors }) => {
  const before = await page.evaluate(() => st.tdiv_s);
  await page.route("**/api/status", (r) => r.fulfill({ status: 500, json: { ok: false, err: "busy" } }));
  await page.waitForTimeout(2500 * SLOW);
  t.ok(await page.evaluate((b) => st && st.tdiv_s === b, before), "an error reply does not replace the scope's status");
  t.ok(!pageErrors.length, "and nothing throws " + pageErrors.slice(0, 2).join(" | "));
});

add("focus", async (t, { page, po }) => {
  const vals = await page.evaluate(() => [...document.getElementById("tdiv").options].map((o) => +o.value));
  await page.selectOption("#tdiv", String(vals[10]));
  await page.focus("#tdiv");
  await page.waitForTimeout(2500 * SLOW);
  await api("/api/set", { control: "tdiv", value: vals[13] });
  await page.waitForFunction((v) => Math.abs(st.tdiv_s - v) < v * 1e-6, vals[13], { timeout: 15000 });
  await t.until(() => page.evaluate((v) => +document.getElementById("tdiv").value === v, vals[13]), "time/div last set on the page follows a change made at the scope", 4000);
});

run(async (t) => {
  for (const [name, fn] of cases) {
    if (only.length && !only.includes(name)) continue;
    console.log("-- " + name);
    const o = await openScope(URL, { viewport: { width: 1600, height: 960 } });
    t.browser = o.browser;
    try { await fn(t, o); } catch (e) { t.ok(false, name + " threw: " + (e && e.message)); }
    await o.close();
    t.browser = null;
  }
});
