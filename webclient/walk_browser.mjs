// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Real-browser e2e: every time/div of a scope, fastest to slowest, with one
// channel on and with both. argv: the URL of the scope's application over the
// simulated board (simdemo/demotest.Timebases), its time/divs, where it rolls.
// At each the page's plot shows the trace the scope's own display shows (the
// same height at the same place, in divisions; a view that rolls: the same
// height, and it moves), and both give the same sample rate.
import { writeFileSync } from "node:fs";
import path from "node:path";
import { openScope, run, SLOW } from "./scope_po.mjs";

const BINS = 40; // places across the screen a trace is measured at

run(async (t) => {
  const url = process.argv[2], tdivs = process.argv[3].split(",").map(Number), rollFrom = Number(process.argv[4]);
  const { page, browser, pageErrors } = await openScope(url);
  t.browser = browser;

  // envelopeOf reads a trace of colour hex back from RGBA pixels: its top and
  // bottom in divisions over the centre at BINS places, null where none lies.
  // A pixel is the trace's when it lies on the line from the ground to its
  // colour; the edges and the outer divisions hold
  // markers and texts, the right edge (right) a slow roll's only samples.
  // TRLC-LINKS: REQ-DSO-298
  const envelopeOf = (px, W, up, plot, hex, bg, BINS, right) => {
    const [gx, gy, gw, gh] = plot, d = [1, 3, 5].map((k, i) => parseInt(hex.slice(k, k + 2), 16) - bg[i]);
    const dd = d[0] * d[0] + d[1] * d[1] + d[2] * d[2], out = [];
    for (let b = 0; b < BINS; b++) {
      let lo = Infinity, hi = -Infinity;
      if (b >= BINS * 0.05 && (right || b < BINS * 0.95))
        for (let x = Math.ceil(gx + b * gw / BINS); x < gx + (b + 1) * gw / BINS; x++)
          for (let y = Math.ceil(gy + gh * 0.17); y < gy + gh * 0.83; y++) {
            const i = ((up ? px.length / 4 / W - 1 - y : y) * W + x) * 4, p = [px[i] - bg[0], px[i + 1] - bg[1], px[i + 2] - bg[2]];
            const c = (p[0] * d[0] + p[1] * d[1] + p[2] * d[2]) / dd;
            if (c < (right ? 0.22 : 0.3) || c > 1.3 || Math.hypot(p[0] - c * d[0], p[1] - c * d[1], p[2] - c * d[2]) > 25) continue;
            const v = 4 - (y - gy + 0.5) / gh * 8;
            if (right === 2 && Math.abs(v) < 0.3) continue; // CH2's zero mark on the right edge
            if (v < lo) lo = v;
            if (v > hi) hi = v;
          }
      out.push(hi < lo ? null : [lo, hi]);
    }
    return out;
  };
  await page.evaluate("window.envelopeOf = " + envelopeOf.toString());

  // TRLC-LINKS: REQ-DSO-298
  const lcd = async () => (await fetch(url + "/walk/lcd")).json();
  // drawTraces draws the page without the trigger's line, whose colour's edge
  // pixels are near a dim CH2: with it a slow roll's trace was as high as the plot.
  // TRLC-LINKS: REQ-DSO-071
  await page.evaluate(() => { window.drawTraces = () => { const was = TRIGZERO; TRIGZERO = "transparent"; try { redraw(); } finally { TRIGZERO = was; } }; });
  // pagePlot is the page's trace of channel n, as drawn now.
  // TRLC-LINKS: REQ-DSO-071
  const pagePlot = (n, right) => page.evaluate(([ch, bins, right]) => {
    drawTraces();
    const gl = GLR.gl, cv = document.getElementById("scope"), px = new Uint8Array(cv.width * cv.height * 4);
    gl.readPixels(0, 0, cv.width, cv.height, gl.RGBA, gl.UNSIGNED_BYTE, px);
    const c = ink("plot"), bg = [1, 3, 5].map((k) => parseInt(c.slice(k, k + 2), 16));
    return envelopeOf(px, cv.width, true, [0, 0, CW, plotH()], chanColor(ch), bg, bins, right);
  }, [n, BINS, right]);
  // gapsOf is how the page draws a roll view's time no capture covered: the
  // plot's columns that lie in it whole, and how many of them show channel
  // n's colour anywhere.
  // TRLC-LINKS: REQ-DSO-010, REQ-DSO-071
  const gapsOf = (n) => page.evaluate((ch) => {
    drawTraces();
    const gl = GLR.gl, cv = document.getElementById("scope"), px = new Uint8Array(cv.width * cv.height * 4);
    gl.readPixels(0, 0, cv.width, cv.height, gl.RGBA, gl.UNSIGNED_BYTE, px);
    const c = ink("plot"), bg = [1, 3, 5].map((k) => parseInt(c.slice(k, k + 2), 16)), len = frame.c1.length;
    let columns = 0, drawn = 0;
    // a stroke is wider than its line: two pixels each side of a gap are not counted
    for (const [a, b] of frame.held || []) for (let x = Math.max(CW * 0.05, Math.ceil(xForCol(a, len)) + 2); x < Math.min(CW * 0.95, xForCol(b - 1, len) - 2); x++) {
      columns++;
      if (envelopeOf(px, cv.width, true, [Math.floor(x), 0, 1, plotH()], chanColor(ch), bg, 1, 9)[0]) drawn++;
    }
    return { columns, drawn };
  }, n);
  // lcdPlot is the same of the scope's display.
  // TRLC-LINKS: REQ-DSO-298
  const lcdPlot = (n, plot, right) => page.evaluate(async ([ch, bins, at, right]) => {
    const im = await createImageBitmap(await (await fetch("/api/screen.png")).blob());
    const cv = new OffscreenCanvas(im.width, im.height), g = cv.getContext("2d");
    g.drawImage(im, 0, 0);
    const px = g.getImageData(0, 0, im.width, im.height).data, c = ink("plot"), bg = [1, 3, 5].map((k) => parseInt(c.slice(k, k + 2), 16));
    return envelopeOf(px, im.width, false, at, chanColor(ch), bg, bins, right);
  }, [n, BINS, plot, right]);
  // spanOf is a trace's lowest and highest point, and how many places show it.
  // TRLC-LINKS: REQ-DSO-298
  const spanOf = (e) => e.reduce((s, b) => b ? { lo: Math.min(s.lo, b[0]), hi: Math.max(s.hi, b[1]), n: s.n + 1 } : s, { lo: 9, hi: -9, n: 0 });
  // apart is how far two traces are apart, in divisions, at the middle place
  // when the places are ordered by that.
  // TRLC-LINKS: REQ-DSO-298
  const apart = (a, b) => {
    const d = a.map((x, i) => x && b[i] ? Math.max(Math.abs(x[0] - b[i][0]), Math.abs(x[1] - b[i][1])) : null).filter((x) => x !== null).sort((x, y) => x - y);
    return d.length ? d[d.length >> 1] : 9;
  };
  // TRLC-LINKS: REQ-DSO-298
  const say = (s) => `${s.lo.toFixed(2)} … ${s.hi.toFixed(2)} div at ${s.n} places`;

  let inGaps = 0;
  for (const chans of [1, 2]) for (const tdiv of tdivs) {
    const rolls = tdiv >= rollFrom * 0.999, name = `${tdiv} s/div, ${chans} channel${chans > 1 ? "s" : ""}`;
    if (process.env.WALK_ONLY && !new RegExp(process.env.WALK_ONLY).test(name)) continue; // while a fault is looked for
    // three periods a screen; slow screens show more of them, or the wait is long
    const right = tdiv >= 2, freq = Math.min(40e6, Math.max(3 / (10 * tdiv), 3));
    const r = await fetch(url + "/walk/set", { method: "POST", body: JSON.stringify({ tdiv, freq, chans }) });
    if (!r.ok) { t.ok(false, `${name}: ${await r.text()}`); continue; }
    let why = "";
    // TRLC-LINKS: REQ-DSO-010, REQ-DSO-071
    const same = async () => {
      const l = await lcd(), p = await page.evaluate(() => ({ tdiv: frame && frame.tdiv_s, on: chanNums().filter((n) => chanShown(n)).length,
        hz: frame && frame.sample_s > 0 ? 1 / (frame.capture_sample_s || frame.sample_s) : 0, text: document.getElementById("tkRate").textContent }));
      if (Math.abs(l.tdiv / tdiv - 1) > 0.01 || l.roll !== rolls || p.on !== chans) { why = `not there yet: LCD ${JSON.stringify(l)}, page ${JSON.stringify(p)}`; return false; }
      if (!(Math.abs(p.hz / l.hz - 1) < 1e-3)) { why = `the LCD says ${l.hz} S/s, the page ${p.hz} (${p.text})`; return false; }
      for (let n = 1; n <= chans; n++) {
        const a = await lcdPlot(n, l.plot, right && n), b = await pagePlot(n, right && n), sa = spanOf(a), sb = spanOf(b);
        why = `CH${n}: LCD ${say(sa)}, page ${say(sb)}, ${apart(a, b).toFixed(2)} div apart`;
        const high = (n === 1 ? 2 : 1.2) * (freq < 3 / (10 * tdiv) * 0.99 ? 0.3 : 0.8);
        // a slower roll's screen does not fill while the walk waits: its places are not counted
        // samples more than a division apart: the display holds each, the page joins them by lines
        const off = 1 / p.hz > tdiv ? 0.6 : 0.3;
        if (sb.hi - sb.lo < high || Math.abs(sa.hi - sb.hi) > off || Math.abs(sa.lo - sb.lo) > off || (tdiv <= 0.5 && Math.abs(sa.n - sb.n) > 3)) return false;
        if (!rolls && apart(a, b) > off) return false;
        if (rolls) {
          const g = await gapsOf(n);
          inGaps += g.columns;
          if (g.drawn) { why += `; the page draws ${g.drawn} of ${g.columns} columns no capture covered`; return false; }
        }
        if (rolls && freq < 3.01 / (10 * tdiv)) { // a few periods a screen: it is seen to move
          let moved = 0;
          for (const ms of [50, 70, 110, 170]) if (moved < 0.1) { await page.waitForTimeout(ms); moved = apart(b, await pagePlot(n, right && n)); }
          if (moved < 0.1) { why += "; the page's roll stands still"; return false; }
        }
      }
      return true;
    };
    let good = false; // a slow roll's screen takes seconds to fill, on a busy host more than it is long
    for (const end = Date.now() + 8000 * SLOW; !good && Date.now() < end;) { good = await same(); if (!good) await page.waitForTimeout(100); }
    t.ok(good, `${name}: ${why}`);
    if (process.env.SHOT_DIR) {
      const at = path.join(process.env.SHOT_DIR, name.replace(/\W+/g, "_"));
      await page.screenshot({ path: at + "-page.png" });
      writeFileSync(at + "-lcd.png", Buffer.from(await (await fetch(url + "/api/screen.png")).arrayBuffer()));
    }
  }
  if (tdivs.some((s) => s >= rollFrom * 0.999) && !process.env.WALK_ONLY) t.ok(inGaps > 0, `the rolls had time no capture covered: ${inGaps} columns of it looked at`);
  // the page's own switch turns the scope's channel, and the scope's keys the page's
  // TRLC-LINKS: REQ-DSO-204
  const chans = async () => (await lcd()).chans;
  await page.evaluate(() => $("tC2").onclick());
  await t.until(async () => (await chans()) === 1, "CH2 switched off on the page is off at the scope", 6000);
  await page.evaluate(() => $("tC2").onclick());
  await t.until(async () => (await chans()) === 2 && await page.evaluate(() => chanShown(2)), "…and on again", 6000);
  t.ok(pageErrors.length === 0, "no page errors: " + pageErrors.slice(0, 3).join("; "));
});
