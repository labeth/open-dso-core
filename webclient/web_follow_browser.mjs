// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Real-browser e2e: the desktop page follows the scope's own sheet (argv[2] = the app server of a real panel
// controller). Settings changed on the scope (its keys, the phone: here /api/sheets/set) show on the page
// without a reload - the bandwidth limit, the invert, the master's depth and SPECTRUM's peak count - and the page's controls set
// the scope's rows; COMPARE shows the scope's word on whether the trigger source repeats. SKIP/exit 0
// without a browser.
import { openScope, run } from "./scope_po.mjs";

run(async (t) => {
  const app = process.argv[2];
  const { page, po, browser, pageErrors } = await openScope(app, { waitFrame: false }); // the rig sends no frames
  t.browser = browser;
  await page.waitForFunction(() => typeof st !== "undefined" && st && st.panel && st.panel.SheetsSeq !== undefined, null, { timeout: 15000 });
  // TRLC-LINKS: REQ-DSO-211
  const set = (row, value) => page.evaluate(([u, r, v]) => fetch(u + "/api/sheets/set", { method: "POST",
    headers: { "Content-Type": "application/json" }, body: JSON.stringify({ row: r, value: v }) }).then((x) => x.json()), [app, row, value]);
  // TRLC-LINKS: REQ-DSO-211
  const sheet = (row) => page.evaluate(([u, r]) => fetch(u + "/api/sheets").then((x) => x.json()).then((m) => {
    for (const tb of m.Tabs) for (const x of tb.Rows) if (x.ID === r) return x.Value;
    return null;
  }), [app, row]);

  t.ok(await po.isVisible("bwl1") && await po.isVisible("inv2"), "the Vertical pane has the BW limit and Invert rows");
  // the scope changes them: the page follows without a reload
  for (const [row, v] of [["ch1.bwl", 1], ["ch2.invert", 1], ["cmp.master_depth", 16], ["view.peaks", 24]]) {
    const r = await set(row, v);
    t.ok(r && r.OK !== false, `the scope's ${row} set to ${v}: ${JSON.stringify(r).slice(0, 80)}`);
  }
  await t.until(async () => (await po.value("bwl1")) === "1" && (await po.value("inv2")) === "1" && (await po.value("masterN")) === "16" && (await po.value("fftN")) === "24",
    "the page shows the scope's BW limit, invert, master depth and peak count", 6000);
  t.ok(await page.evaluate(() => maxPeaks) === 24, "…and lists that many peaks");
  // the page sets them on the scope
  await po.seg("bwl2", "1");
  await t.until(async () => (await sheet("ch2.bwl")) === 1, "the page's CH2 BW limit reaches the scope's CH2 tab", 4000);
  await po.seg("inv2", "0");
  await t.until(async () => (await sheet("ch2.invert")) === 0, "…and its invert", 4000);
  await page.evaluate(() => { const e = document.getElementById("fftN"); e.value = "12"; e.dispatchEvent(new Event("change")); });
  await t.until(async () => (await sheet("view.peaks")) === 12, "…and its peak count, SPECTRUM's Peaks listed", 4000);
  // the FFT window is the scope's: chosen on either, both take their spectra through it
  // TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
  await set("view.fft_window", 1);
  await t.until(async () => (await po.value("fftWin")) === "1" && await page.evaluate(() => fftWin) === 1, "the scope's flat top window is the page's", 6000);
  await page.evaluate(() => { const e = document.getElementById("fftWin"); e.value = "2"; e.dispatchEvent(new Event("change")); });
  await t.until(async () => (await sheet("view.fft_window")) === 2, "the page's window is the scope's", 4000);
  await set("view.fft_window", 0);
  await t.until(async () => (await page.evaluate(() => fftWin)) === 0, "and back to Hann", 6000);
  // the scope's colour skin is the page's too: chosen on the scope it colours the page and its canvases,
  // nothing moving; chosen on the page it is the scope's own row. The look it starts with is the scope's default
  // TRLC-LINKS: REQ-DSO-323
  const look = () => page.evaluate(() => ({ skin: document.documentElement.dataset.skin || "", bg: getComputedStyle(document.body).backgroundColor,
    trace: chanColor(1), ink: ink("plot"), grid: GRIDCOL, dec: DECCOL.data, comp: COMPCOLS[1][0] }));
  // TRLC-LINKS: REQ-DSO-323
  const boxes = () => page.evaluate(() => JSON.stringify([...document.querySelectorAll("#top *, #wsbody *, #mast *, .pane, .pane *, #scopebox")].map((e) => { const b = e.getBoundingClientRect(); return [e.id || e.tagName, b.x, b.y, b.width, b.height]; })));
  await page.evaluate(() => { setWs("scope"); scheduleRender(); }); // painted once: this rig sends no frames
  await new Promise((r) => setTimeout(r, 500));
  const night = await look(), at = await boxes();
  const start = {}; // the default look, by row
  for (const r of ["sys.skin", "sys.mode", "sys.cvd", "sys.typeface"]) start[r] = await sheet(r);
  const lcd = await page.evaluate(() => st.panel.Display.Skin || "");
  t.ok(night.skin === lcd && start["sys.mode"] === 0 && /^(.*-night)?$/.test(lcd), "the page starts in the scope's default look, in Night: " + JSON.stringify([lcd, start, night]));
  const daySkin = lcd ? lcd.replace(/-night$/, "-day") : "day"; // Leaf's modes go by the mode alone
  t.ok((await set("sys.mode", 1)).OK !== false, "Day chosen on the scope");
  await t.until(async () => (await look()).skin === daySkin && (await po.value("skinMode")) === "1", "the page wears Day, its Mode control shows it", 6000);
  const day = await look();
  for (const k of ["bg", "trace", "ink", "grid", "dec", "comp"]) t.ok(day[k] !== night[k] && day[k] !== "", `Day has its own ${k}: ${night[k]} -> ${day[k]}`);
  const moved = JSON.parse(await boxes()).filter((b, i) => JSON.stringify(b) !== JSON.stringify(JSON.parse(at)[i]));
  t.ok(moved.length === 0, "nothing on the page moved: " + JSON.stringify(moved.slice(0, 4)));
  // TRLC-LINKS: REQ-DSO-323, REQ-DSO-324
  const lists = () => page.evaluate(() => ["skinSel", "skinMode", "skinCvd", "skinFace"].map((id) => [...document.getElementById(id).options].map((o) => o.text).join()).join(" | "));
  t.ok(await lists() === "Leaf,Flint,Birch,Copper,Fjord | Night,Day,High contrast,Dark room | Off,On | Standard,Mono,Serif,Condensed,Rounded", "the controls list the scope's choices: " + await lists());
  // TRLC-LINKS: REQ-DSO-323, REQ-DSO-324
  const pick = (id, v) => page.evaluate(([id, v]) => { const e = document.getElementById(id); e.value = v; e.dispatchEvent(new Event("change")); }, [id, v]);
  for (const [id, row, v, skin] of [["skinSel", "sys.skin", 2, "birch-day"], ["skinCvd", "sys.cvd", 1, "birch-day-cvd"], ["skinMode", "sys.mode", 3, "birch-dark-cvd"], ["skinFace", "sys.typeface", 4, "birch-dark-cvd"]]) {
    await pick(id, String(v));
    await t.until(async () => (await sheet(row)) === v && (await look()).skin === skin, `${id} ${v} chosen on the page is the scope's, which has the page wear ${skin}`, 6000);
    const off = JSON.parse(await boxes()).filter((b, i) => JSON.stringify(b) !== JSON.stringify(JSON.parse(at)[i]));
    t.ok(off.length === 0, "…nothing moved: " + JSON.stringify(off.slice(0, 4)));
  }
  for (const [id, row] of [["skinSel", "sys.skin"], ["skinMode", "sys.mode"], ["skinCvd", "sys.cvd"], ["skinFace", "sys.typeface"]]) await pick(id, String(start[row]));
  await t.until(async () => { for (const r in start) if ((await sheet(r)) !== start[r]) return false; return true; }, "the defaults chosen on the page are the scope's", 6000);
  await t.until(async () => JSON.stringify(await look()) === JSON.stringify(night), "…and the page is as it was", 4000);
  // COMPARE shows the scope's word on the trigger source, as the LCD's caption
  await page.evaluate(() => setWs("compare"));
  await t.until(async () => /^Trigger source CH1/.test(await po.text("cmpRepeat")), "COMPARE shows whether the trigger source repeats", 4000);
  // the scope's own super-res shows on the page's Super-res card and MEASURE's tab while the page's stacker
  // is idle; the rig has no frames to stack, so the status carries a stack here
  const idle = await po.text("srStats");
  await page.route("**/api/status", async (route) => {
    const r = await route.fetch(), j = await r.json();
    await route.fulfill({ response: r, json: { ...j, sr_active: true, sr_status: "31 stk / 4f / 0 rej  +2.8b" } });
  });
  await t.until(async () => /^On the scope: 31 stk \/ 4f \/ 0 rej {2}\+2\.8b/.test(await po.text("srStats")), "the Super-res card shows the scope's stack", 4000);
  await t.until(() => page.evaluate(() => !document.querySelector("#tab-measure .tdot").hidden), "…and MEASURE's tab its dot", 2500);
  await page.unroute("**/api/status");
  await t.until(async () => (await po.text("srStats")) === idle, "the card is idle again when the scope's stack ends: " + idle, 4000);
  // the scope's hardware stream shows in BUS's Packets view: its status and newest transcript lines as its
  // LCD list writes them; entering BUS does not auto-detect the bus meanwhile (the streaming scope is
  // stopped)
  await page.evaluate(() => setWs("scope"));
  await page.route("**/api/status", async (route) => {
    const r = await route.fetch(), j = await r.json();
    await route.fulfill({ response: r, json: { ...j, stream: { state: "STREAM", label: "UART 115200 bit/s C1", units: 50174, errors: 0, lost: 0, lines: 3212,
      units_per_s: 8778, record: false, trigger_line: -1 } } });
  });
  const LINE = "     +5641.2630        48 69 20 55 AA 0F F0 0A 48 69 20 55 AA 0F F0 0A  Hi U....Hi U....";
  await page.route("**/api/stream/window*", (route) => route.fulfill({ json: { Header: "         t ms        hex", Lines: [LINE], Top: 3211, Total: 3212, TriggerLine: -1 } }));
  await page.waitForFunction(() => st && st.stream, null, { timeout: 4000 });
  await page.evaluate(() => setWs("bus"));
  await t.until(async () => /^On the scope: STREAM · UART 115200 bit\/s CH1 · 50174 units · 8\.78 k\/s · err 0 · lost 0$/.test(await po.text("scopeStreamHead")),
    "BUS shows the scope's stream", 4000);
  await t.until(async () => (await po.text("scopeStreamText")).split("\n")[1] === LINE, "…and its newest transcript lines as the LCD writes them", 4000);
  t.ok((await po.text("decDetectMsg")) === "", "entering BUS did not auto-detect beside the stream: " + await po.text("decDetectMsg"));
  await page.unroute("**/api/status");
  await t.until(() => page.evaluate(() => document.getElementById("scopeStream").hidden), "the stream's box goes when the scope's stream ends", 4000);
  // a serial trigger armed on the scope (its keys, the phone) while this page decodes nothing: the page says
  // it is armed, on the scope's protocol and match
  await page.evaluate(() => { const e = document.getElementById("decProto"); e.value = "off"; e.dispatchEvent(new Event("change")); });
  await page.route("**/api/status", async (route) => {
    const r = await route.fetch(), j = await r.json();
    await route.fulfill({ response: r, json: { ...j, serial_mode: 1, serial_backend: "hardware-uart" } });
  });
  await page.route("**/api/serial", (route) => route.request().method() === "GET"
    ? route.fulfill({ json: { ok: true, params: { proto: 1, chA: 0, chB: 1, bytes: [0x48], pattern: [], addr: -1, rw: 2 } } }) : route.continue());
  await t.until(async () => /^Armed on the scope: triggering on 48 in its UART decode/.test(await po.text("stSum")),
    "the page shows the scope's armed serial trigger", 5000);
  t.ok(await page.evaluate(() => document.getElementById("stArm").classList.contains("on")), "…its Trigger on match lit");
  await page.unroute("**/api/status");
  await t.until(() => page.evaluate(() => !document.getElementById("stArm").classList.contains("on")), "…and out when the scope disarms", 5000);
  await page.unroute("**/api/serial");
  t.ok(pageErrors.length === 0, "no page errors: " + pageErrors.join("; "));
});
