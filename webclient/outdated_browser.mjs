// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Real-browser e2e: no paint of the page shows a setting beside numbers of the
// one before. argv: the URL of a scope's application whose settings change
// outside the page, by an SCPI line posted to /outside. Each setting of READ_BY
// (app_core.js) the scope has is changed there and back, running and stopped;
// at every paint and after every task the page's control is noted with its
// readings, and what record they are of.
import { openScope, run, SLOW } from "./scope_po.mjs";

// how each setting is changed over SCPI, there and back, and the control that
// shows it. told: a stopped record's numbers change with it.
const CHANGES = {
  probe: { id: "probe1", lines: ["C1:ATTN 10", "C1:ATTN 1"], told: true },
  invert: { id: "inv1", lines: ["C1:INVS ON", "C1:INVS OFF"], told: true },
  coupling: { id: "cpl1", lines: ["C1:CPL A1M", "C1:CPL D1M"], told: true },
  vdiv: { id: "vdiv1", lines: ["C1:VDIV 2V", "C1:VDIV 1V"] },
  offset: { id: "off1v", lines: ["C1:OFST 1V", "C1:OFST 0V"] },
  bwlimit: { id: "bwl1", lines: ["C1:BWL ON", "C1:BWL OFF"] },
  tdiv: { id: "tdiv", lines: ["TDIV 5US", "TDIV 2US"] },
  acqmode: { id: "acq", lines: ["ACQW AVERAGE,16", "ACQW SAMPLING"] },
  // no control of the page's own, or none on this scope: they come with scale_gen
  eres: null, impedance: null, skew: null,
};

run(async (t) => {
  const url = process.argv[2];
  const { page, browser, pageErrors } = await openScope(url);
  t.browser = browser;
  // TRLC-LINKS: REQ-DSO-311
  const outside = async (line) => { const r = await fetch(url + "/outside", { method: "POST", body: line }); if (!r.ok) throw new Error(line + ": " + r.status); };
  const listed = await page.evaluate(() => READ_BY.map((b) => b.set));
  t.ok(listed.every((s) => s in CHANGES), `every setting of READ_BY is known here: ${listed}`);

  await page.evaluate(() => {
    // seenNow is the control and the readings as they stand in the document
    // TRLC-LINKS: REQ-DSO-311
    window.seenNow = (id) => {
      const el = document.getElementById(id), cells = [...document.querySelectorAll('#quickBody [data-meas^="1:"]')].map((c) => c.textContent);
      return { shown: el.value ?? el.textContent, cells: cells.join(" "), blank: cells.every((c) => c === "—"), of: frame.scale_gen || 0 };
    };
    // watch notes what stands at each paint and between the tasks until stopped
    // TRLC-LINKS: REQ-DSO-311
    window.watch = (id) => {
      const w = window.watched = { on: true, seen: [], n: 0 }, ch = new MessageChannel();
      // TRLC-LINKS: REQ-DSO-311
      const note = () => {
        const s = seenNow(id), k = JSON.stringify(s);
        w.n++;
        if (k !== w.last) { w.last = k; w.seen.push(s); }
      };
      // after the paint's own callbacks: a message follows them
      ch.port1.onmessage = note;
      // TRLC-LINKS: REQ-DSO-311
      const paint = () => { if (!w.on) return; ch.port2.postMessage(0); requestAnimationFrame(paint); };
      requestAnimationFrame(paint);
      // TRLC-LINKS: REQ-DSO-311
      const task = () => { if (!w.on) return; note(); setTimeout(task, 0); };
      task();
    };
  });

  // settled waits for readings of the settings the status names, that stand.
  // TRLC-LINKS: REQ-DSO-311
  const settled = async (id) => {
    let was = "", at = Date.now(), last = null;
    for (const end = Date.now() + 8000 * SLOW; Date.now() < end; await page.waitForTimeout(50)) {
      const s = await page.evaluate((i) => ({ ...seenNow(i), now: readsNow(frame) && !!st && !setWrites.size, gen: st && st.scale_gen }), id);
      last = s;
      const k = s.shown + "|" + s.blank;
      if (k !== was || !s.now || s.blank) { was = k; at = Date.now(); } else if (Date.now() - at > 1300) return s; // more than a status poll
    }
    console.log(`  no readings that stand: ${JSON.stringify(last)}`);
    return null;
  };

  // captures keeps the page's next capture back until the returned function runs,
  // as a slow sweep does: here one came before the status that names the setting,
  // and no old number had the time to stand under it.
  // TRLC-LINKS: REQ-DSO-311
  const captures = async () => {
    let go, asked; const gate = new Promise((ok) => { go = ok; }), waits = new Promise((ok) => { asked = ok; });
    await page.route("**/api/frame.bin*", async (route) => { asked(); await gate; await route.continue(); });
    await waits; // what was under way has come
    return async () => { go(); await page.unroute("**/api/frame.bin*"); };
  };

  let blanks = 0;
  for (const running of [true, false]) {
    if (!running) { await outside("STOP"); await t.until(() => page.evaluate(() => st && !st.running), "the page says that the scope stopped", 10000); }
    for (const set of listed) {
      const c = CHANGES[set];
      if (!c) continue;
      let from = await settled(c.id);
      for (const line of c.lines) {
        const name = `${running ? "running" : "stopped"}, ${line}`;
        if (!from) { t.ok(false, `${name}: no readings before it`); from = await settled(c.id); continue; }
        const release = running && !c.told ? await captures() : null;
        await page.evaluate((id) => watch(id), c.id);
        await outside(line);
        const changed = await page.waitForFunction(([id, was]) => seenNow(id).shown !== was, [c.id, from.shown], { timeout: 15000 }).then(() => true, () => false);
        if (release) await release();
        const to = await settled(c.id);
        const { seen, n } = await page.evaluate(() => { watched.on = false; return watched; });
        t.ok(changed && to && to.shown !== from.shown, `${name}: the page shows it (${from.shown}, then ${to && to.shown}) and readings (${n} looks)`);
        if (!to) { from = null; continue; }
        blanks += seen.some((s) => s.blank) ? 1 : 0;
        // the numbers before are told by their text where the setting changes a
        // stopped record's, and by the record they are of where it needs a new one
        const old = seen.filter((s) => !s.blank && s.shown === to.shown && (c.told ? s.cells === from.cells && to.cells !== from.cells : running && s.of < to.of && s.of <= from.of));
        t.ok(!old.length, `${name}: no numbers of before under it${old.length ? `: ${JSON.stringify(old[0])}` : ""}`);
        const early = c.told ? seen.filter((s) => !s.blank && s.shown === from.shown && s.cells === to.cells && to.cells !== from.cells) : [];
        t.ok(!early.length, `${name}: nor its numbers under the setting before${early.length ? `: ${JSON.stringify(early[0])}` : ""}`);
        if (c.told) t.ok(to.cells !== from.cells, `${name}: the numbers change with it (${from.cells} | ${to.cells})`);
        else if (running) t.ok(to.of > from.of, `${name}: a record of the new settings (${from.of}, then ${to.of})`);
        else t.ok(seen.every((s) => !s.blank), `${name}: the stopped record keeps its numbers`);
        from = to;
      }
    }
  }
  t.ok(blanks > 0, `the readings were blank between the two in ${blanks} changes`);
  t.ok(!pageErrors.length, `no page error ${pageErrors.slice(0, 2)}`);
});
