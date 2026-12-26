// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Real-browser e2e for All settings (argv[2]=URL): every control of the page is
// in its catalogue or named as navigation (ALL_EXCLUDE); every row's arrow
// shows its control where it lives — workspace, view, pane or menu — or says
// when it shows; a row's edit is the control's edit and follows edits made
// elsewhere; the filter finds settings by words; the Setups editor saves and
// recalls slot 3, replaces only after a review, and Default setup asks first
// (the Go wrapper checks the store).
// SKIP/exit 0 without a browser.
import { openScope, run } from "./scope_po.mjs";

run(async (t) => {
  const { page, po, browser, pageErrors } = await openScope(process.argv[2], { viewport: { width: 1600, height: 1000 } });
  t.browser = browser;
  const posts = [];
  page.on("request", (r) => {
    if (r.method() === "POST" && /\/api\/(set|setup)\b/.test(r.url())) { try { posts.push(JSON.parse(r.postData() || "{}")); } catch { /* ignore */ } }
  });

  // ---- the catalogue names every control ---------------------------------------
  const cat = await page.evaluate(() => {
    const listed = new Set();
    for (const [, list] of ALL_GROUPS) for (const e of list) { listed.add(e[0]); for (const a of e[3] || []) listed.add(a); }
    const unlisted = [], gone = [];
    for (const el of document.querySelectorAll("[id]")) {
      if (!el.matches("button, select, input, textarea, .seg")) continue;
      if (el.closest("#allcol")) continue; // All settings' own rows
      if (!listed.has(el.id) && !ALL_EXCLUDE.has(el.id)) unlisted.push(el.id);
    }
    for (const id of listed) if (!document.getElementById(id)) gone.push(id);
    return { unlisted, gone, n: listed.size };
  });
  t.ok(cat.unlisted.length === 0, "every control is in All settings or named as navigation" + (cat.unlisted.length ? " — not listed: " + cat.unlisted.join(", ") : ""));
  t.ok(cat.gone.length === 0, `every one of the ${cat.n} catalogue ids exists` + (cat.gone.length ? " — missing: " + cat.gone.join(", ") : ""));

  // ---- the column ------------------------------------------------------------------
  await page.click("#allBtn");
  t.ok(await po.isVisible("allcol") && await po.hasClass("allBtn", "on"), "the All settings button opens the column beside the workspace");
  const entries = await page.evaluate(() => allEntries().map((e) => e.id));
  const rows = await page.evaluate(() => document.querySelectorAll("#allList .ar[data-entry]").length);
  t.ok(rows === entries.length, `one row per setting (${rows} of ${entries.length})`);
  t.ok(await page.evaluate(() => document.body.scrollWidth <= window.innerWidth + 1), "the page does not scroll sideways with the column open");
  // nor where the system's font is wider than this machine's (letters set
  // apart stand in for it), and the strip still shows every control whole
  for (const em of [0, 0.06, 0.12]) {
    const wide = await page.addStyleTag({ content: `#strip, #strip * { letter-spacing: ${em}em !important; }` });
    for (const width of [1600, 1500, 1440, 1400, 1320]) {
      await page.setViewportSize({ width, height: 1000 });
      await page.waitForTimeout(120);
      const over = await page.evaluate((apart) => {
        const end = document.getElementById("strip").getBoundingClientRect();
        const out = [...document.querySelectorAll("#strip button, #strip select, #strip input")].filter((e) => {
          const b = e.getBoundingClientRect();
          return b.width > 0 && (b.right > end.right + 1 || b.left < end.left - 1 || b.bottom > end.bottom + 1);
        }).map((e) => e.id || e.textContent);
        const l = document.getElementById("lvlIn"), was = l.value; // the level with its unit
        l.value = "-3.29 mV"; if (!apart && l.scrollWidth > l.clientWidth) out.push("the level's unit is cut"); l.value = was;
        if (document.body.scrollWidth > window.innerWidth + 1) out.push("the page scrolls to " + document.body.scrollWidth);
        return out;
      }, em);
      t.ok(over.length === 0, `${width} px, letters ${em} em apart: the strip fits` + (over.length ? " — " + over.join(", ") : ""));
    }
    await wide.evaluate((e) => e.remove());
  }
  await page.setViewportSize({ width: 1600, height: 1000 });
  // …and it is fitted with the change that widens it (a channel's hint, the
  // trigger type's name), not a frame later: a busy page draws that frame late
  const late = await page.evaluate(async () => {
    const h = document.getElementById("chHint1"), was = [h.textContent, h.className], out = [];
    h.classList.add("is-set");
    for (let n = 1; n <= 60; n++) {
      h.textContent = "8".repeat(n);
      await Promise.resolve(); // no frame between
      if (document.body.scrollWidth > window.innerWidth) out.push(n + " letters: " + document.body.scrollWidth);
    }
    [h.textContent, h.className] = was;
    return out;
  });
  t.ok(late.length === 0, "the strip fits with the change itself" + (late.length ? " — " + late.slice(0, 6).join(", ") : ""));

  // decoding on (UART): the BUS rows' controls show
  await po.eval(() => { const e = document.getElementById("decProto"); e.value = "uart"; e.dispatchEvent(new Event("change")); });

  // ---- every arrow shows its control -----------------------------------------------
  const bad = [];
  for (const [n, id] of entries.entries()) {
    console.log(`..  - arrow ${n + 1} of ${entries.length}: ${id}`); // a control that hangs the page is named by the last line
    // in one step in the page, 211 times: a click from here waits for several
    // frames, which took a busy host half an hour. The arrow has to be where a
    // pointer reaches it, as for a click from here.
    const hit = await page.evaluate((i) => {
      const tt = document.getElementById("toast"); tt.hidden = true; tt.textContent = "";
      const go = document.querySelector(`#allList .ar[data-entry="${i}"] .go`);
      go.scrollIntoView({ block: "center" });
      const b = go.getBoundingClientRect(), at = document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2);
      go.click();
      return go.contains(at) ? "" : (at && (at.id || at.className)) || "nothing";
    }, id);
    if (hit) bad.push(`${id} (its arrow is under ${hit})`);
    await page.waitForTimeout(40);
    const r = await page.evaluate((i) => {
      const el = (i === "ttype" && document.getElementById("trigType")) || document.getElementById(i), a = document.activeElement, tt = document.getElementById("toast");
      return {
        vis: el.getClientRects().length > 0 && getComputedStyle(el).visibility !== "hidden",
        focused: a === el || el.contains(a), disabled: !!el.disabled, said: tt.hidden ? "" : tt.textContent,
      };
    }, id);
    if (!((r.vis && (r.focused || r.disabled)) || / shows (when|with|in|once|while) /.test(r.said)))
      bad.push(`${id} (shown ${r.vis}, focused ${r.focused}${r.said ? ', said "' + r.said + '"' : ""})`);
  }
  t.ok(bad.length === 0, `every row's arrow shows its control or says when it shows (${entries.length} rows)` + (bad.length ? " — " + bad.join("; ") : ""));
  // SOUND shows one readout at a time: the arrow opens the one with the control
  for (const [id, read] of [["sndVTake", "voct"], ["sndDriftClear", "drift"], ["sndArm", "adsr"]]) {
    const got = await page.evaluate((i) => {
      document.querySelector(`#allList .ar[data-entry="${i}"] .go`).click();
      return { shown: document.getElementById(i).getClientRects().length > 0, read: document.getElementById("sndRead").value };
    }, id);
    t.ok(got.shown && got.read === read, `the arrow to ${id} opens the ${read} readout (${JSON.stringify(got)})`);
  }
  // a control shown only under a protocol says so
  await page.locator('#allList .ar[data-entry="decScl"] .go').click();
  t.ok(/I²C SCL channel shows with I²C decoding/.test(await po.text("toast")), "an I²C role's arrow says it shows with I²C decoding");
  await page.locator('#allList .ar[data-entry="p-min"] .go').click();
  t.ok(/trigger type is Pulse/.test(await po.text("toast")) && await page.evaluate(() => (document.getElementById("trigType") || document.getElementById("ttype")).contains(document.activeElement)),
    "a pulse qualifier's arrow lands on the trigger type and says Pulse: " + await po.text("toast") + " / " + await page.evaluate(() => (document.activeElement.id || document.activeElement.outerHTML).slice(0, 90)));
  await page.locator('#allList .ar[data-entry="expFmt"] .go').click();
  t.ok(await po.isVisible("p-export") && await page.evaluate(() => document.getElementById("expFmt").contains(document.activeElement)),
    "the Export format's arrow opens the Export editor on it");
  await page.keyboard.press("Escape");
  t.ok(!(await po.isVisible("p-export")), "Esc closes the Export editor");

  // ---- a row edits its control, and follows edits made elsewhere -------------------
  await po.eval(() => { const e = document.getElementById("allFilter"); e.value = ""; e.dispatchEvent(new Event("input")); });
  await page.locator('#allList .ar[data-entry="cpl1"] .ac button[data-value="1"]').click();
  await t.until(async () => (await po.value("cpl1")) === "1", "CH1 coupling AC in its row sets the Vertical pane's coupling");
  await t.until(() => posts.some((p) => p.control === "coupling" && p.ch === 0 && p.value === 1), "…and the scope is told (CH1 coupling = AC)", 3000);
  await page.locator('#allList .ar[data-entry="cpl1"] .ac button[data-value="0"]').click();
  await po.seg("mode", "1");
  await t.until(() => page.evaluate(() => document.querySelector('#allList .ar[data-entry="mode"] .ac .seg button.on')?.dataset.value === "1"),
    "the Trigger mode row follows a change made in the strip", 2500);
  await po.seg("mode", "0");
  await po.click("allBtn"); await po.click("allBtn"); // reopen: the column keeps working after a toggle
  const tdivRow = page.locator('#allList .ar[data-entry="tdiv"] .ac select');
  const tdivNow = await po.value("tdiv");
  const tdivOpts = await tdivRow.evaluate((s) => [...s.options].map((o) => o.value));
  const other = tdivOpts.find((v) => v !== tdivNow && +v >= 1e-6 && +v <= 1e-3);
  await tdivRow.selectOption(other);
  await t.until(async () => (await po.value("tdiv")) === other, "a Time/div row choice sets the strip's timebase", 3000);

  // ---- the filter --------------------------------------------------------------------
  await page.fill("#allFilter", "trig level");
  const shown = await page.evaluate(() => [...document.querySelectorAll("#allList .ar[data-entry]")].filter((r) => !r.hidden && !r.closest(".ag").hidden).map((r) => r.dataset.entry));
  t.ok(shown.includes("lvl") && shown.length < 6, `"trig level" finds the trigger level (${shown.join(", ")})`);
  await page.fill("#allFilter", "zzzz");
  t.ok(await po.isVisible("allNone") && /No setting matches/.test(await po.text("allNone")), "a word that matches nothing says so");
  await page.fill("#allFilter", "");
  await page.click("#allClose");
  t.ok(!(await po.isVisible("allcol")), "Close hides the column");

  // ---- Setups: the editor at the top of the inspector (REQ-DSO-306, 307) ---------------
  await page.click("#setupsBtn");
  t.ok(await po.isVisible("p-setups") && (await page.getAttribute("#setupsBtn", "aria-expanded")) === "true", "Setups opens its editor");
  t.ok(!(await po.isVisible("p-trig")), "…in the Trigger panel's place");
  t.ok(await page.evaluate(() => document.querySelectorAll("#setSlots [data-slot]").length) === 20, "20 slots");
  // The picked slot says what it holds, as the scope's FILE tab: an empty one
  // cannot be recalled, saving over a used one replaces it after a review.
  // TRLC-LINKS: REQ-DSO-307
  const slot = async (n) => {
    await page.click(`#setSlots [data-slot="${n}"]`);
    return page.evaluate(() => ({ state: document.getElementById("slotState").textContent, sum: document.getElementById("slotSum").textContent,
      save: document.getElementById("slotSave").textContent, recall: !document.getElementById("slotRecall").disabled }));
  };
  await t.until(async () => (await slot(20)).sum === "MEASURE  20us/div  CH1^ 1.37V  CH1 1V CH2 1V  UART",
    "slot 20 shows the setup it holds", 3000);
  const s20 = await slot(20);
  t.ok(s20.state === "Occupied" && s20.save === "Replace" && s20.recall, "a used slot: Occupied, Replace and Recall: " + JSON.stringify(s20));
  const empty = await slot(3);
  t.ok(empty.state === "Empty" && empty.save === "Save 03" && !empty.recall, "an empty slot: Save, no Recall: " + JSON.stringify(empty));
  await page.click("#slotSave");
  await t.until(async () => /Slot 03 now holds the current settings/.test(await po.text("toast")), "Save slot 3 stores the setup", 3000);
  await t.until(async () => { const s3 = await slot(3); return s3.sum === "SCOPE  1ms/div  CH1^ 0V  CH1 1V CH2 1V" && s3.recall && s3.save === "Replace"; },
    "slot 3 then shows its setup and can be recalled", 3000);
  // replacing it asks first; Cancel writes nothing (the Go wrapper checks one save)
  // TRLC-LINKS: REQ-DSO-180
  const nSetup = () => posts.filter((p) => p.op === "save").length;
  const saves = nSetup();
  await page.click("#slotSave");
  await t.until(() => po.isVisible("slotConfirm"), "Save over an occupied slot opens a review", 3000);
  t.ok(/Replace slot 03\?/.test(await po.text("slotConfirmMsg")) && await page.evaluate(() => document.activeElement.id) === "slotConfirmNo",
    "the review names slot 03 and the focus is on Cancel");
  await page.click("#slotConfirmNo");
  await po.wait(400);
  t.ok(!(await po.isVisible("slotConfirm")) && nSetup() === saves, "Cancel closes the review and writes nothing");
  await page.click("#slotRecall");
  await t.until(async () => /settings were restored\. No waveform was recalled/.test(await po.text("toast")), "Recall slot 3 restores its settings and says no waveform was", 3000);
  // Default setup: the same review, then the scope's key
  await page.click("#defaultBtn");
  t.ok(await po.isVisible("slotConfirm") && await page.evaluate(() => document.activeElement.id) === "slotConfirmNo", "Default setup asks first, focus on Cancel");
  await page.click("#slotConfirmYes");
  await t.until(async () => /Default setup/.test(await po.text("toast")), "Default setup answers (this test server has no panel key for it)", 3000);
  await page.keyboard.press("Escape");
  t.ok(!(await po.isVisible("p-setups")) && await po.isVisible("p-trig"), "Esc closes the Setups editor and the Trigger panel is back");
  t.ok(await page.evaluate(() => document.activeElement.id) === "setupsBtn", "…and the focus goes back to Setups");

  t.ok(pageErrors.length === 0, "no page errors: " + pageErrors.join("; "));
});
