// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// What a walk through the page's controls found wrong, a case for each, over
// the page of a whole simulated scope (argv[2]: the SDS1102CML+'s demo). Every
// case starts on the page loaded anew. What the page sends is read from its
// POST requests, what the scope took from its status. SKIP/exit 0 without a
// browser.
import { openScope, run } from "./scope_po.mjs";

run(async (t) => {
  const url = process.argv[2];
  const { page, po, browser, pageErrors } = await openScope(url, { viewport: { width: 1600, height: 960 } });
  t.browser = browser;
  let sent = [];
  page.on("request", (r) => { if (r.method() === "POST") sent.push({ path: new URL(r.url()).pathname, body: r.postData() || "" }); });
  // status and post are another client's: they name no epoch
  // TRLC-LINKS: REQ-DSO-180
  const status = async () => (await page.request.get(url + "/api/status")).json();
  // TRLC-LINKS: REQ-DSO-180
  const post = (path, data) => page.request.post(url + path, { data });
  // TRLC-LINKS: REQ-DSO-180
  const tip = () => page.evaluate(() => { const e = document.getElementById("refuseTip"); return e.hidden ? "" : e.textContent; });
  // TRLC-LINKS: REQ-DSO-180
  const walk = async (name, body) => {
    try {
      await page.goto(url, { waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => typeof frame !== "undefined" && frame && frame.c1 && typeof st !== "undefined" && st, null, { timeout: 45000 });
      sent = [];
      await body();
    } catch (e) { t.ok(false, name + ": " + e.message); }
  };

  await walk("W1", async () => {
    const was = await status();
    await page.evaluate(() => document.getElementById("run").focus());
    await post("/api/claim", {});
    await page.waitForSelector("#supersededOverlay", { state: "visible" });
    t.ok(await page.evaluate(() => document.activeElement.textContent) === "Refresh to reclaim", "W1 the way back has the focus");
    await page.evaluate(() => document.activeElement.blur()); // Space on the button would reload
    sent = [];
    for (const k of ["Space", "s", "1", "2", "a", "t", "e"]) await page.keyboard.press(k);
    await po.wait(1000);
    const s = await status();
    t.ok(!sent.length && s.running === was.running && JSON.stringify(s.channels.map((c) => c.on)) === JSON.stringify(was.channels.map((c) => c.on)), "W1 keys on a page taken over send nothing: " + JSON.stringify(sent));
    const r = await page.evaluate(async () => { const x = await fetch("/api/set", { method: "POST", body: JSON.stringify({ control: "run", value: 0 }) }); return [x.status, (await x.json()).ok]; });
    t.ok(r[0] === 409 && r[1] === false && (await status()).running, "W1 and the scope refuses what it sends: " + r);
  });

  // press presses a row of All settings, found by its entry
  // TRLC-LINKS: REQ-DSO-180
  const press = async (entry) => {
    if (await page.evaluate(() => document.getElementById("allcol").hidden)) await page.keyboard.press("Control+,");
    await page.click(`#allList .ar[data-entry="${entry}"] .ac button`);
  };

  await walk("W2", async () => {
    await press("defaultBtn");
    await t.until(() => po.isVisible("slotConfirm"), "W2 Default setup of All settings asks its review");
    t.ok(/power-on settings/.test(await po.text("slotConfirmMsg")), "W2 " + await po.text("slotConfirmMsg"));
    await page.click("#slotConfirmNo");
    t.ok(!sent.some((s) => /defaultsetup/.test(s.body)), "W2 Cancel sends nothing");
  });

  await walk("W3", async () => {
    await press("refSaveA");
    await t.until(() => page.evaluate(() => !!refs.A), "W3 an empty REF A is stored at once", 8000);
    await press("refSaveA");
    await t.until(() => po.isVisible("refConfirm"), "W3 storing over it from All settings asks where it can be seen");
    t.ok(/Replace REF A/.test(await po.text("refConfirmMsg")), "W3 " + await po.text("refConfirmMsg"));
    await page.click("#refConfirmNo");
  });

  t.ok(pageErrors.length === 0, "no page errors: " + pageErrors.join("; "));
});
