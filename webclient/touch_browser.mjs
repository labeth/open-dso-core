// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The All settings column of a touch scope in a real browser: it shows the
// drawers of /api/drawers, every kind of control works and shows the scope's
// answer, Undo takes back this page's change by its name, a field somebody
// types in is left alone, no colour scheme moves anything, the
// scope's typeface can be chosen, and in every drawer all texts fit at 1320 and 1600 px
// and with the letters set 0.06 and 0.12 em apart. SHOTS (environment) keeps
// pictures of it. The second argument is what to look at: "use" or "fit". Run
// by TestTouchDrawersBrowser and TestTouchFitBrowser.
import { openScope, run, fitFaults, apartCSS } from "./scope_po.mjs";

run(async (t) => {
  const { page, pageErrors, browser } = await openScope(process.argv[2], { viewport: { width: 1320, height: 900 } });
  t.browser = browser;
  const shots = process.env.SHOTS;
  // TRLC-LINKS: REQ-DSO-418
  const shot = async (name) => { if (shots) await page.screenshot({ path: `${shots}/${name}.png` }); };
  // TRLC-LINKS: REQ-DSO-418
  const at = (key) => `#touchList [data-key="${key}"]`;
  // TRLC-LINKS: REQ-DSO-418
  const text = (sel) => page.evaluate((s) => { const e = document.querySelector(s); return e && (e.value !== undefined && e.tagName !== "BUTTON" ? e.value : e.textContent); }, sel);
  // TRLC-LINKS: REQ-DSO-418
  const on = (key, name) => page.evaluate(([s, n]) => [...document.querySelectorAll(s + " button")].some((b) => b.textContent === n && b.classList.contains("on")), [at(key), name]);
  // TRLC-LINKS: REQ-DSO-418
  const press = (key, name) => page.evaluate(([s, n]) => { const b = [...document.querySelectorAll(s + " button")].find((x) => x.textContent === n); b.focus(); b.click(); }, [at(key), name]);

  await page.waitForFunction(() => caps.ui && caps.ui.drawers);
  // before the column was ever opened: the look controls beside the setups
  await t.until(() => page.evaluate(() => !document.getElementById("skinFace").closest(".r").hidden && !document.getElementById("skinSel").closest(".r").hidden), "the Setups editor offers colours and typefaces", 8000);
  t.ok(await page.evaluate(() => chanNums().every((n) => { const e = document.getElementById("inv" + n); return !e || getComputedStyle(e.parentElement).display === "none"; })), "Invert, which the scope has not, is not offered");
  await page.click("#allBtn");
  await page.waitForSelector(at("ch1/1/1/ch1.vdiv"));
  const served = await (await page.request.get(new URL("/api/drawers", page.url()).href)).json();
  const want = served.drawers.flatMap((d) => d.pages.flatMap((p, i) => p.controls.map((c) => [d.id, i + 1, c.slot, c.row || ""].join("/"))));
  const have = await page.evaluate(() => [...document.querySelectorAll("#touchList .tr")].map((e) => e.dataset.key));
  t.ok(JSON.stringify(want) === JSON.stringify(have) && want.length > 200, `every control of the scope's ${served.drawers.length} drawers stands in the column, in order (${have.length} of ${want.length})`);
  t.ok(await page.evaluate(() => document.getElementById("allList").hidden), "the page's own list is not there beside them");
  await shot("top");

  if (process.argv[3] !== "fit") {
  // a choice, by its name; Undo names it and takes it back
  await press("ch2/1/3/ch2.coupling", "AC");
  await t.until(() => on("ch2/1/3/ch2.coupling", "AC"), "CH2's coupling is AC");
  t.ok(await page.evaluate(() => document.activeElement && document.activeElement.textContent === "AC"), "the button pressed keeps the focus");
  t.ok((await page.getAttribute("#touchUndo", "title")) === "Undo CH2 coupling", "Undo says what it takes back: " + (await page.getAttribute("#touchUndo", "title")));
  await page.click("#touchUndo");
  await t.until(() => on("ch2/1/3/ch2.coupling", "DC"), "Undo gives DC back");
  await page.click("#touchRedo");
  await t.until(() => on("ch2/1/3/ch2.coupling", "AC"), "Redo sets AC again");

  // a number: typed, wrong, stepped
  const pos = at("ch1/1/2/ch1.offset") + " input";
  await page.fill(pos, "-1.5 V"); await page.press(pos, "Enter");
  await t.until(async () => (await text(pos)) === "−1.50 V", "a typed position is shown as the scope writes it");
  await page.fill(pos, "banana"); await page.press(pos, "Enter");
  await t.until(async () => /^Position: /.test(await text("#toast")), "a text that is no number is refused by the setting's name");
  await t.until(async () => (await text(pos)) === "−1.50 V", "and the field shows the scope's value again");
  await page.fill(pos, "2"); await page.waitForTimeout(2500);
  t.ok((await text(pos)) === "2", "a field somebody types in is left alone by the poll");
  await page.press(pos, "Escape");
  t.ok((await text(pos)) === "−1.50 V", "Escape gives the scope's value back");
  const scale = at("ch1/1/1/ch1.vdiv") + " input", was = await text(scale);
  await press("ch1/1/1/ch1.vdiv", "+");
  await t.until(async () => (await text(scale)) !== was, "+ turns the scale on");
  await press("ch1/1/1/ch1.vdiv", "−");
  await t.until(async () => (await text(scale)) === was, "− turns it back");

  // a switch, a list, a link, a button
  await press("display/1/1/view.persist", "Off");
  await t.until(() => on("display/1/1/view.persist", "On"), "a switch switches on");
  await page.selectOption(at("bus/1/1/bus.protocol") + " select", { label: "UART" });
  await t.until(() => page.evaluate((s) => !!document.querySelector(s), at("bus/3/6/bus.trigger_on") + " button:enabled"), "a protocol chosen from the list lights the rows that need one");
  await press("tools/1/3/hd.open.cursors", "Open");
  await t.until(() => page.evaluate(() => document.activeElement.closest(".td")?.dataset.drawer === "cursors"), "a link goes to its drawer");
  await press("readings.1/1/1/hd.channel", "3");
  await t.until(() => page.evaluate(() => document.activeElement.closest(".td")?.dataset.drawer === "readings.3"), "the readings' channel goes to that channel's");
  await press("reference/1/1/hd.reference", "R2");
  await t.until(() => page.evaluate(() => !!document.querySelector('#touchList [data-drawer="reference"] [data-row="cmp.store_b"]')), "R2 shows the second reference");
  await press("reference/1/1/hd.reference", "R1");
  await t.until(() => page.evaluate(() => !!document.querySelector('#touchList [data-drawer="reference"] [data-row="cmp.store_a"]')), "R1 the first");
  t.ok((await page.locator('#touchList [data-drawer="undo"] [data-op="undo"]').count()) >= 5, "the Undo drawer lists the page's steps");
  await page.evaluate(() => document.querySelector('#touchList [data-drawer="undo"]').scrollIntoView());
  await shot("undo");

  t.ok(await page.evaluate(() => { const r = document.querySelector('#touchList [data-row="sys.typeface"]'); return [...r.querySelectorAll("button, input")].some((b) => !b.disabled); }), "the scope's typeface can be chosen");
  t.ok(await page.evaluate(() => { const r = document.querySelector('#touchList [data-row="hd.lock"]'); return !r.querySelector("button").disabled && !r.textContent.includes("Only at the scope"); }), "the page can lock the scope's glass");

  // the filter
  await page.fill("#allFilter", "coupling");
  t.ok((await page.evaluate(() => [...document.querySelectorAll("#touchList .tr")].filter((e) => e.getClientRects().length).map((e) => e.dataset.row).join())) === "ch1.coupling,ch2.coupling,ch3.coupling,ch4.coupling", "the filter finds the four couplings");
  await page.fill("#allFilter", "zzz");
  t.ok(await page.evaluate(() => !document.getElementById("allNone").hidden), "and says when there is nothing");
  await page.fill("#allFilter", "");

  // a skin sets colours and moves nothing (section 18, D3)
  // TRLC-LINKS: REQ-DSO-418
  const boxes = () => page.evaluate(() => JSON.stringify([...document.querySelectorAll('#touchList .td:not([data-drawer="undo"]) *')].filter((e) => e.getClientRects().length).map((e) => { const b = e.getBoundingClientRect(); return [Math.round(b.x * 4), Math.round(b.y * 4 + document.querySelector("#allpane .pb").scrollTop * 4), Math.round(b.width * 4), Math.round(b.height * 4), (e.closest(".tr") || e.closest(".td")).textContent.slice(0, 50)]; })));
  await page.evaluate(() => { document.querySelector("#allpane .pb").scrollTop = 0; });
  for (const [row, names] of [["display/1/2/sys.skin", ["+", "+", "+", "+"]], ["display/1/3/sys.mode", ["+", "+", "+", "−"]]]) {
    for (const n of names) {
      // TRLC-LINKS: REQ-DSO-418
      const skin = () => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--c1") + document.documentElement.dataset.skin);
      const old = await skin();
      const value = await text(at("display/1/2/sys.skin"));
      let before = await boxes();
      for (let i = 0, last = ""; i < 20 && last !== before; i++) { last = before; await page.waitForTimeout(300); before = await boxes(); } // until the page is still
      await press(row, n);
      await t.until(async () => (await skin()) !== old, `${row} ${n}: the page's colours follow`, 6000);
      await page.waitForTimeout(300);
      if (row.endsWith("sys.mode") || (await text(at("display/1/2/sys.skin"))).length === value.length) t.ok(JSON.parse(await boxes()).length === JSON.parse(before).length, `${row} ${n}: as many boxes as before`);
      const moved = await page.evaluate(([a, b]) => { const x = JSON.parse(a), y = JSON.parse(b); return x.filter((q, i) => Math.abs(q[1] - y[i][1]) > 2 || Math.abs(q[3] - y[i][3]) > 2).map((q) => { const z = y[x.indexOf(q)]; return `${q[4]} ${q.slice(0, 4)} / ${z}`; }); }, [before, await boxes()]);
      t.ok(moved.length === 0, `${row} ${n}: nothing moves (${moved.length}: ${moved.slice(0, 6).join("; ")})`);
      await shot("skin-" + n.replace(/\W/g, "") + names.indexOf(n));
    }
  }

  }
  if (process.argv[3] !== "use") {
  // every drawer at both widths and three letter spacings, at the column's
  // narrowest and usual width; then every workspace, view and editor beside it
  const faults = [], begun = Date.now();
  // TRLC-LINKS: REQ-DSO-418
  const look = async (where) => { console.log(`  at ${where}, ${Math.round((Date.now() - begun) / 1000)} s`); for (const f of await page.evaluate(fitFaults, ".pane, .pop, .bar, #strip, #top")) faults.push(`${where}: ${f}`); };
  const views = await page.evaluate(() => WSDEF.map((w) => {
    setWs(w.id);
    const segs = [...document.querySelectorAll('.seg[id^="view"]')].filter((s) => s.getClientRects().length);
    return [w.id, segs.flatMap((s) => [...s.children].filter((b) => !b.disabled).map((b) => [s.id, b.dataset.value]))];
  }));
  for (const [width, em] of [[1320, 0], [1320, 0.06], [1320, 0.12], [1600, 0], [1600, 0.06], [1600, 0.12]]) {
    await page.setViewportSize({ width, height: 900 });
    const style = em ? await page.addStyleTag({ content: apartCSS(em) }) : null, where = `${width} px, ${em} em`;
    await page.evaluate(() => { setWs("scope"); if (document.getElementById("allcol").hidden) allToggle(true); });
    for (const col of [280, 380]) {
      await page.evaluate((w) => { allW = w; allFit(); }, col);
      for (const type of ["Edge", "Pulse width", "Slope", "Video"]) {
        if (type !== "Edge" && em !== 0.12) continue;
        await page.evaluate(([sel, l]) => { const e = document.querySelector(sel); e.selectedIndex = [...e.options].findIndex((o) => o.text === l); e.onchange(); }, [at("trigger/1/1/trig.type") + " select", type]);
        await t.until(async () => (await page.evaluate((sel) => document.querySelector(sel).selectedOptions[0].text, at("trigger/1/1/trig.type") + " select")) === type, `the trigger is ${type}`);
        await page.waitForTimeout(400);
        await look(`${where}, column ${col}, ${type}`);
      }
    }
    if (width === 1320) await shot("fit-" + em);
    await page.evaluate(() => allToggle(false));
    for (const [id, vs] of views) {
      for (const v of vs.length ? vs : [null]) {
        await page.evaluate(([i, w]) => { setWs(i); if (w) document.querySelector(`#${w[0]} > button[data-value="${w[1]}"]`).click(); }, [id, v]);
        await page.waitForTimeout(250);
        await look(`${where}, ${id}${v ? " " + v[1] : ""}`);
        if (em === 0 && width === 1320) await shot("ws-" + id + (v ? "-" + v[1] : ""));
      }
      if (vs.length) await page.evaluate((w) => document.querySelector(`#${w[0]} > button[data-value="${w[1]}"]`).click(), vs[0]);
    }
    for (const ed of ["p-horiz", "p-setups", "p-export"]) {
      await page.evaluate((i) => { setWs("compare"); openEditor(i); }, ed);
      await page.waitForTimeout(250);
      await look(`${where}, ${ed}`);
      if (em === 0 && width === 1320) await shot("ed-" + ed);
      await page.evaluate(() => closeEditor());
    }
    if (style) await style.evaluate((e) => e.remove());
  }
  await page.evaluate(() => { setWs("scope"); allToggle(true); });
  const seen = new Map();
  for (const f of faults) { const k = f.replace(/^.*?: /, ""), n = k.replace(/\d+ (of \d+ )?px/, ""); if (!seen.has(n)) seen.set(n, f); }
  for (const f of [...seen.values()].slice(0, 60)) console.log("  " + f);
  t.ok(faults.length === 0, `every text fits (${faults.length} faults, ${seen.size} different)`);
  if (shots) {
    await page.setViewportSize({ width: 1320, height: 900 });
    for (const d of served.drawers) {
      await page.evaluate((id) => document.querySelector(`#touchList [data-drawer="${id}"]`).scrollIntoView(), d.id);
      await (await page.$("#allcol")).screenshot({ path: `${shots}/drawer-${d.id}.png` });
    }
  }
  }
  t.ok(pageErrors.length === 0, "no page errors: " + pageErrors.join("; "));
});
