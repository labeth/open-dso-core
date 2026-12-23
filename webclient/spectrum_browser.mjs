// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Real-browser e2e for the SPECTRUM workspace (argv[2]=URL of a scope serving a
// 50 % square of 64 samples on C1 and a small sine on C2). The FFT is large; the
// peak table lists the square's peaks in frequency order with level (dBV),
// level relative to the largest and harmonic number (H1, H3 … H9; H11 and up
// are past H10); the readout gives the THD of H2..H10 (≈ 42.9 %); the small
// time trace draws; a row click picks a peak; the peaks channel and count are
// settings; SPECTRUM again cycles FFT → spectrogram → Bode → FFT.
// SKIP/exit 0 without a browser.
import { openScope, run } from "./scope_po.mjs";

run(async (t) => {
  const { page, po, browser, pageErrors } = await openScope(process.argv[2], { viewport: { width: 1600, height: 1000 } });
  t.browser = browser;
  // TRLC-LINKS: REQ-DSO-216
  const table = () => page.evaluate(() => [...document.querySelectorAll("#fftBody tr.pk")].map((r) => ({
    f: +r.dataset.freq, cells: [...r.querySelectorAll("td")].map((c) => c.textContent),
  })));
  // TRLC-LINKS: REQ-DSO-216
  const readout = () => page.evaluate(() => Object.fromEntries([...document.querySelectorAll("#roBody tr")].map((r) => [r.querySelector("th").textContent, r.querySelector("td").textContent])));

  await page.click("#tab-spectrum");
  t.ok(await page.evaluate(() => view.mode) === "FFT", "SPECTRUM opens on the FFT");
  const sc = await page.evaluate(() => { const r = document.getElementById("scope").getBoundingClientRect(); return { w: r.width, h: r.height }; });
  t.ok(sc.w > 900 && sc.h > 450, `the FFT is large (${Math.round(sc.w)}×${Math.round(sc.h)})`);
  await t.until(async () => (await table()).length === 8, "the peak table lists the 8 strongest peaks", 6000);
  const T = await table();
  t.ok(T.every((r, i) => i === 0 || r.f > T[i - 1].f), "rows are in frequency order");
  // the first column names the harmonic; a peak past H10 carries its rank (#n)
  const harm = T.map((r) => r.cells[0]).join(",");
  t.ok(harm === "H1,H3,H5,H7,H9,#6,#7,#8", "Harmonic names the odd harmonics up to H9 (H11+ are past H10, their rank shown): " + harm);
  const f0 = T[0].f;
  t.ok(T.slice(0, 5).every((r, i) => Math.abs(r.f - (2 * i + 1) * f0) < f0 * 0.01), "the harmonics sit on 1, 3, 5, 7, 9 × the fundamental");
  // a peak the resolution bandwidth cannot tell from DC is no harmonic
  const low = await po.eval(() => {
    const spec = specMemo[1].spec, was = spec.rbwHz;
    spec.rbwHz = fftCh[1].peaks[0].freq * 1.5;
    updateFFTListCh(1);
    const names = [...document.querySelectorAll("#fftBody .ph")].slice(0, 2).map((e) => e.textContent), cut = [...document.querySelectorAll("#fftBody .ph")].some((e) => e.scrollWidth > e.clientWidth);
    spec.rbwHz = was;
    updateFFTListCh(1);
    return { names, cut };
  });
  t.ok(low.names.join(",") === "< RBW,H1" && !low.cut, "a peak below the resolution bandwidth is named so and the next is H1: " + JSON.stringify(low));
  t.ok(parseFloat(T[0].cells[3]) === 0 && /dB$/.test(T[0].cells[3]), "the fundamental is the largest (Relative 0 dB): " + T[0].cells[3]);
  t.near(parseFloat(T[1].cells[3]), 20 * Math.log10(1 / 3), 0.3, "H3 is a third of H1 (Rel −9.5 dB)");
  // level: (4/π)·60 codes × 1/25 V per code, rms = 6.7 dBV
  t.near(parseFloat(T[0].cells[2]), 20 * Math.log10(4 / Math.PI * 60 / 25 / Math.SQRT2), 0.3, "the fundamental's level in dBV");
  // the readout refreshes on the workspace's tick, up to 400 ms after the table
  await t.until(async () => { const r = await readout(); return /^CH1/.test(r.Source || "") && /harm\./.test(r.THD || ""); },
    "the readout fills in", 3000);
  const ro = await readout();
  t.ok(/^CH1/.test(ro.Source || ""), "the readout names the source channel");
  t.near(parseFloat(ro.THD), 42.88, 1.0, "THD of H2..H10 of the square (≈ 42.9 %)");
  t.ok(/· 4 harm\./.test(ro.THD), "…counting the four listed harmonics: " + ro.THD);
  t.ok(/Hz/.test(ro["Visible range"] || "") && ro.Window === "Hann" && /Hz/.test(ro.Resolution || "") && /S\/s/.test(ro.Rate || ""), "the readout gives the range, window, resolution and rate: " + JSON.stringify(ro));

  // the small time trace draws both channels
  const lit = await page.evaluate(() => {
    drawMiniTrace();
    const cv = document.getElementById("tracecv"), gl = cv._glbox && cv._glbox.R.gl;
    if (!gl) return -1;
    const px = new Uint8Array(cv.width * cv.height * 4);
    gl.readPixels(0, 0, cv.width, cv.height, gl.RGBA, gl.UNSIGNED_BYTE, px);
    let k = 0;
    for (let i = 0; i < px.length; i += 4) if (px[i] + px[i + 1] + px[i + 2] > 150) k++;
    return k;
  });
  t.ok(lit > 300, "the small time trace is drawn: " + lit + " lit pixels");

  // pick a peak; the picked line reads it; Clear
  await page.click("#fftBody tr.pk:nth-child(2)");
  await t.until(() => page.evaluate(() => document.querySelector("#fftBody tr.pk:nth-child(2)").classList.contains("is-sel")), "a row click picks that peak", 2000);
  t.ok(/dBV.*Relative.* dB/.test(await po.text("fftSel")), "the picked peak's line reads its level: " + await po.text("fftSel"));
  await po.click("fftClear");
  t.ok(/^No tone picked/.test(await po.text("fftSel")), "Clear drops the picks");

  // settings: how many peaks, which channel
  await po.eval(() => { const e = document.getElementById("fftN"); e.value = "3"; e.dispatchEvent(new Event("change")); });
  await t.until(async () => (await table()).length === 3, "top: 3 lists three peaks", 3000);
  await t.until(async () => /· 2 harm\./.test((await readout()).THD || ""), "…and the THD counts what is listed", 3000);
  await po.eval(() => { const e = document.getElementById("fftN"); e.value = "8"; e.dispatchEvent(new Event("change")); });
  await po.seg("pkCh", "2");
  // C2: a 30-code sine of 6.006 cycles in the record, 409.6 kSa/s: 1.20 kHz
  await t.until(async () => { const tb = await table(); const top = tb.find((r) => parseFloat(r.cells[3]) === 0); return top && Math.abs(top.f - 1201) < 200; },
    "the channel choice lists C2's peaks: its sine at 1.2 kHz is the largest", 3000);
  await t.until(async () => /^CH2/.test((await readout()).Source || ""), "…and the readout follows it", 3000);
  await po.seg("pkCh", "1");

  // the window: each reads the same level (the fundamental lies between two
  // bins), with its own resolution, as the scope's FFT
  const lvl0 = parseFloat((await table()).find((r) => r.cells[0] === "H1").cells[2]), res = [ro.Resolution];
  for (const [v, name] of [["1", "Flat top"], ["2", "Rectangular"], ["0", "Hann"]]) {
    await po.setSelect("fftWin", v);
    await t.until(async () => (await readout()).Window === name && Math.abs(parseFloat(((await table()).find((r) => r.cells[0] === "H1") || { cells: [] }).cells[2]) - lvl0) < 0.15,
      name + ": the readout names it and the fundamental reads the same level", 4000);
    res.push((await readout()).Resolution);
  }
  t.ok(parseFloat(res[1]) > 2 * parseFloat(res[0]) && parseFloat(res[2]) < parseFloat(res[0]) && res[3] === res[0], "the resolution is the window's: " + res.join(", "));

  // SPECTRUM again: its views, one entered only when it is chosen
  await page.evaluate(() => document.activeElement.blur());
  await page.keyboard.press("Alt+3");
  t.ok(await po.isVisible("wsViews") && await page.evaluate(() => view.mode) === "FFT", "SPECTRUM again lists the views and changes nothing yet");
  await page.keyboard.press("2");
  t.ok(await page.evaluate(() => view.mode) === "SPG" && await po.hasClass("spgArm", "on"), "…2: the waterfall, running");
  await t.until(async () => /Waterfall/.test(Object.keys(await readout()).join()), "…its rows counted in the readout", 4000);
  await page.keyboard.press("Alt+3");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  t.ok(await page.evaluate(() => view.mode) === "BODE" && !(await po.hasClass("spgArm", "on")), "…down, Enter: Bode (the waterfall stops)");
  t.ok(await po.isVisible("bodeTable") && !(await po.isVisible("peakTable")), "…the peak pane lists Bode points instead of peaks");
  await page.keyboard.press("Alt+3");
  await page.keyboard.press("1");
  t.ok(await page.evaluate(() => view.mode) === "FFT" && await po.isVisible("peakTable"), "…1: back to the FFT and its peaks");
  t.ok(pageErrors.length === 0, "no page errors: " + pageErrors.join("; "));
});
