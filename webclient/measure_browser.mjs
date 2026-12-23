// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Real-browser e2e for the MEASURE workspace (argv[2]=URL of a scope serving a
// 50 % square of 64 samples on C1 at 409.6 kSa/s, 6.4 kHz). The statistics
// table counts every capture (now, mean, min, max, sdev, N, a unit per row),
// Reset and a scale change restart it, the channel choice filters it; MEASURE
// again lists every parameter of both channels; the cursors read out; the
// mask pane builds a mask and counts; Super-res and Precision open from their
// collapsed headers. SKIP/exit 0 without a browser.
import { openScope, run } from "./scope_po.mjs";

run(async (t) => {
  const { page, po, browser, pageErrors } = await openScope(process.argv[2], { viewport: { width: 1600, height: 1000 } });
  t.browser = browser;
  // TRLC-LINKS: REQ-DSO-217
  const stat = (key) => page.evaluate((k) => {
    const r = document.querySelector(`#statsBody tr[data-stat="${k}"]`);
    return r ? { td: [...r.querySelectorAll("td")].map((c) => c.textContent) } : null;
  }, key);

  await page.click("#tab-measure");
  t.ok(await po.isVisible("statsTable") && !(await po.isVisible("valuesTable")), "MEASURE opens on the statistics");
  t.ok(await page.evaluate(() => [...document.querySelectorAll("#statsTable thead th")].map((h) => h.textContent).join("|")) === "Source|Now|Mean|Min|Max|σ|N",
    "columns: source, now, mean, min, max, σ, N");
  t.ok(await page.evaluate(() => document.querySelectorAll("#statsBody tr[data-stat]").length) === 36, "18 parameters × 2 channels (preshoot too)");
  await t.until(async () => { const s = await stat("1:Freq"); return s && +s.td[5] >= 5; }, "N counts the captures", 8000);
  const f = await stat("1:Freq");
  t.ok(f.td.slice(0, 5).every((c) => /\d k?Hz$/.test(c)), "every reading carries its unit (REQ-DSO-311): " + f.td.join(" | "));
  t.near(parseFloat(f.td[1]), 6.4, 0.05, "mean frequency (kHz)");
  t.ok(f.td[2] === f.td[3] && f.td[3] === f.td[1], "identical captures: min = max = mean");
  t.ok(parseFloat(f.td[4]) === 0, "…and sdev 0: " + f.td[4]);
  const d = await stat("1:Duty");
  t.near(parseFloat(d.td[1]), 50, 1, "mean duty (%)");
  const n1 = +f.td[5];
  // the captures come at the host's pace: every count below is waited for
  // TRLC-LINKS: REQ-DSO-217
  const count = async () => +(await stat("1:Freq")).td[5];
  await t.until(async () => (await count()) > n1, "N keeps counting", 3000);
  // a restart makes the readings' statistics anew: the count is no sign of it,
  // as a fast host passes the old one again before the next look
  // TRLC-LINKS: REQ-DSO-312
  const keep = () => page.evaluate(() => { window.oldStat = measStats.get("1:Freq"); });
  // TRLC-LINKS: REQ-DSO-312
  const anew = () => page.evaluate(() => measStats.get("1:Freq") !== window.oldStat);
  // TRLC-LINKS: REQ-DSO-312
  const said = async (why) => (await po.text("measSub")).startsWith("New population: " + why);
  await keep();
  await page.click("#statsReset");
  await t.until(anew, "Reset restarts the statistics", 2000);
  t.ok(await said("reset"), "…and says so");
  await t.until(async () => (await count()) >= 1, "…which count again from there", 3000);
  // a scale change restarts them too: those captures do not belong together
  await t.until(async () => (await count()) >= 3, "…and on", 5000);
  await keep();
  await page.click("#vdiv1Dn");
  await t.until(anew, "a V/div change restarts the statistics", 3000);
  await t.until(() => said("settings changed"), "…and says so", 2000);
  await keep();
  await page.click("#vdiv1Up");
  await t.until(anew, "…and the change back again", 3000);
  // as on the scope, they count only while MEASURE is shown (not every
  // workspace's captures: the FFT's are filtered frames)
  const r0 = +(await stat("1:Freq")).td[5];
  await t.until(async () => +(await stat("1:Freq")).td[5] > r0, "counting in MEASURE", 3000);
  await page.click("#tab-scope");
  // the count itself, read while SCOPE is shown: a frame in flight at the
  // switch may still land, then nothing more
  // TRLC-LINKS: REQ-DSO-217
  const counted = () => page.evaluate(() => { const s = measStats.get("1:Freq"); return s ? s.n : 0; });
  // TRLC-LINKS: REQ-DSO-217
  const captures = async (n) => { const q = await page.evaluate(() => frame.seq); await po.waitFor((k) => frame.seq >= k, q + n, 10000); };
  await captures(2);
  const s0 = await counted();
  await captures(5);
  const s1 = await counted();
  t.ok(s1 === s0, `no counting while SCOPE was shown (${s0} -> ${s1} across 5 captures)`);
  await page.click("#tab-measure");
  const n5 = +(await stat("1:Freq")).td[5];
  await t.until(async () => +(await stat("1:Freq")).td[5] > n5, "…and counting again in MEASURE", 3000);
  // the channel choice
  const nBefore = +(await stat("1:Freq")).td[5];
  await po.seg("measCh", "2");
  await t.until(() => page.evaluate(() => document.querySelectorAll('#statsBody tr[data-stat^="1:"]').length === 0 && document.querySelectorAll('#statsBody tr[data-stat^="2:"]').length === 18),
    "C2 shows only CH2's rows", 2000);
  await po.seg("measCh", "0");
  await t.until(async () => +((await stat("1:Freq")) || { td: [] }).td[5] >= nBefore, "the channel filter keeps the accumulated readings (REQ-DSO-312)", 2000);

  // MEASURE again: every value of both channels
  await page.evaluate(() => document.activeElement.blur());
  await page.keyboard.press("Alt+4");
  t.ok(await po.isVisible("valuesTable") && !(await po.isVisible("statsTable")), "MEASURE again: all values");
  await t.until(() => page.evaluate(() => [...document.querySelectorAll("#measBody [data-meas]")].filter((c) => c.textContent.trim()).length === 36),
    "all 18 parameters of both channels read", 3000);
  // nine and nine side by side, as on the scope: Duty ends the first column, Preshoot the second
  t.ok(await page.evaluate(() => { const r = [...document.querySelectorAll("#measBody tr")].filter((x) => !x.classList.contains("hd"));
    return r.length === 9 && r[7].querySelector("th").textContent === "Duty" && r[8].querySelectorAll("th")[1].textContent === "Preshoot"; }), "all values in two columns of nine");
  t.ok(await page.evaluate(() => /kHz/.test(document.querySelector('#measBody [data-meas="1:Freq"]').textContent)), "with units");
  await page.keyboard.press("Alt+4");
  t.ok(await po.isVisible("statsTable"), "MEASURE again: back to the statistics");

  // cursors
  t.ok(/Cursors are off/.test(await po.text("curBody")), "the Cursors pane says how to turn them on");
  await po.click("tCursors");
  // TRLC-LINKS: REQ-DSO-319
  const facts = () => page.evaluate(() => Object.fromEntries([...document.querySelectorAll("#curBody .fact")].map((r) => [r.querySelector("span").textContent, r.querySelector("b").textContent])));
  await page.evaluate(() => { redraw(); cur.t1 = 0.25; cur.t2 = 0.75; curAnchor("t1"); curAnchor("t2"); updateCursors(); });
  const cu = await facts();
  await t.until(async () => await po.text("curSub") === "Time", "the panel says which cursors are on", 2000);
  t.ok(["A", "B", "Δt", "1/Δt"].every((k) => cu[k]), "the time cursors' readout: A, B, Δt, 1/Δt: " + JSON.stringify(cu));
  t.ok(/^400(\.\d+)? Hz$/.test(cu["1/Δt"]), "1/Δt is the reciprocal of Δt: " + cu["1/Δt"]);
  // half the screen of a 10-division 500 µs/div sweep: 2.5 ms
  t.ok(/^2\.5\d* ms$/.test(cu["Δt"]), "Δt reads half the sweep: " + cu["Δt"]);
  // the cursors stay on the signal: a zoom to the middle half moves them on
  // the screen, the times between them are as they were
  const z = await page.evaluate(() => { userZoomed = true; const a = view.win.a, b = view.win.b, q = (b - a) / 4; view.win.a = a + q; view.win.b = b - q;
    updateCursors(); return { t1: cur.t1, t2: cur.t2, dt: document.querySelectorAll("#curBody .fact b")[2].textContent }; });
  t.ok(/^2\.5\d* ms$/.test(z.dt) && Math.abs(z.t1) < 0.02 && Math.abs(z.t2 - 1) < 0.02, "zoomed 2x, the cursors keep their times (at the screen's edges): " + JSON.stringify(z));
  await page.evaluate(() => { goHome(); cur.t2 = cur.t1; curAnchor("t2"); updateCursors(); });
  t.ok((await facts())["1/Δt"] === "—", "no time between the cursors: 1/Δt is a dash");
  // Voltage: the guides turn, each channel reads on its own scale; only the
  // shown kind has letters on the plot
  await po.click("curVolt");
  await t.until(() => page.evaluate(() => [...document.querySelectorAll("#curBody tbody th")].map((x) => x.textContent).join() === "A,B,ΔV" && [...document.querySelectorAll("#curBody thead th")].map((x) => x.textContent).join() === ",CH1,CH2"),
    "the voltage cursors read A, B and ΔV for each channel", 2000);
  t.ok(await page.evaluate(() => document.querySelectorAll("#marks .curv:not([hidden])").length === 2 && document.querySelectorAll("#marks .cur:not([hidden])").length === 0), "only the voltage cursors' letters show");
  // the letters are operated by keyboard too
  const v0 = await page.evaluate(() => cur.v1);
  await page.focus("#marks .curv:not([hidden])");
  await page.keyboard.press("ArrowDown");
  t.ok(await page.evaluate(() => cur.v1) > v0, "an arrow key on the letter A moves its cursor");
  await po.click("curTime");
  t.ok(await po.text("curSub").then((x) => /^Time/.test(x)) && await po.hasClass("curTime", "on"), "Time brings the time cursors back");
  await po.click("tCursors");

  // the mask pane: build from the live square, test counts
  await po.eval(() => { const e = document.getElementById("zmN"); e.value = "4"; e.dispatchEvent(new Event("change")); });
  await po.click("zmBuild");
  await po.waitFor(() => zm.mask && zm.mask.win > 0, null, 20000);
  await po.seg("zmMode", "1");
  await t.until(async () => /pass \d/.test(await po.text("zmMeter")), "the mask test counts against the built mask", 6000);
  await t.until(() => page.evaluate(() => !document.querySelector("#tab-measure .tdot").hidden), "the MEASURE tab carries a dot while the mask test runs", 2500);
  await po.seg("zmMode", "0");

  // the collapsed panes open
  for (const id of ["p-sr", "p-prec"]) {
    t.ok(await page.evaluate((p) => document.getElementById(p).classList.contains("is-collapsed"), id), `${id} starts collapsed (header only)`);
    await page.click(`#${id} > .ph > .pc`);
    t.ok(await page.evaluate((p) => !document.getElementById(p).classList.contains("is-collapsed") && document.getElementById(p).querySelector(".pb").getClientRects().length > 0, id), `${id} opens from its caret`);
  }
  t.ok(pageErrors.length === 0, "no page errors: " + pageErrors.join("; "));
});
