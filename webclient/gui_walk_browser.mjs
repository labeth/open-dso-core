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
  const tip = () => page.evaluate(() => { const e = document.getElementById("refuseTip"); return e.hidden ? window.told || "" : e.textContent; });
  // hush hides the reason shown; one shown after it is kept for tip, for it hides
  // itself after some seconds, which may be over before a loaded PC looks
  // TRLC-LINKS: REQ-DSO-180
  const hush = () => page.evaluate(() => {
    const e = document.getElementById("refuseTip");
    e.hidden = true; window.told = "";
    if (window.toldBy) return;
    window.toldBy = new MutationObserver(() => { if (!e.hidden) window.told = e.textContent; });
    window.toldBy.observe(e, { attributes: true, attributeFilter: ["hidden"], childList: true });
  });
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

  await walk("W4", async () => {
    // type types into a field and leaves it; told is the reason shown
    // TRLC-LINKS: REQ-DSO-180
    const type = async (sel, text) => {
      await hush();
      await page.evaluate((s) => { document.querySelector(s).scrollIntoView({ block: "center" }); }, sel);
      await page.focus(sel);
      await page.keyboard.press("Control+a");
      await page.keyboard.press("Delete");
      if (text) await page.keyboard.type(text);
      sent = [];
      await page.keyboard.press("Tab");
      await po.wait(200);
    };
    // TRLC-LINKS: REQ-DSO-180
    const settings = () => sent.filter((s) => s.path === "/api/set" || s.path === "/api/sheets/set");
    await post("/api/set", { control: "holdoff", value: 0.002 });
    await t.until(async () => (await po.value("holdoff")) === "0.002", "W4 the scope's holdoff shows");
    for (const text of ["", "-", "-1"]) {
      await type("#holdoff", text);
      t.ok(!settings().length && /Holdoff not changed/.test(await tip()) && (await po.value("holdoff")) === "0.002",
        `W4 a holdoff of "${text}" is refused, the old one back: ` + JSON.stringify([settings(), await tip(), await po.value("holdoff")]));
    }
    t.ok((await status()).holdoff_s === 0.002, "W4 the scope keeps its holdoff");
    // the copy in All settings
    await page.keyboard.press("Control+,");
    await type('#allList .ar[data-entry="holdoff"] .ac input', "");
    t.ok(!settings().length && /Holdoff not changed/.test(await tip()) && await page.evaluate(() => document.querySelector('#allList .ar[data-entry="holdoff"] .ac input').value) === "0.002",
      "W4 nor from All settings: " + await tip());
    // a qualifier's limit, wherever this scope shows it
    await page.evaluate(() => { const e = document.getElementById("p-min"); e.value = "1.5"; e.dispatchEvent(new Event("change")); });
    await t.until(async () => Math.abs((await status()).trig_qual.pulse_min_ns - 1500) < 1, "W4 a pulse limit typed is set");
    await po.wait(1500);
    sent = [];
    await page.evaluate(() => { const e = document.getElementById("p-min"); e.value = ""; e.dispatchEvent(new Event("change")); });
    await po.wait(300);
    t.ok(!settings().length && /Pulse min not changed/.test(await tip()) && +(await po.value("p-min")) === 1.5, "W4 an emptied one is not: " + await tip());
    const r = await (await post("/api/set", { control: "holdoff", value: -1 })).json();
    t.ok(r.ok === false && !!r.err && (await status()).holdoff_s === 0.002, "W4 the scope refuses a negative one too: " + JSON.stringify(r));
  });

  await walk("W5", async () => {
    await page.evaluate(() => curSet("t"));
    // drawn counts the frames the cursors are drawn on in a second
    // TRLC-LINKS: REQ-DSO-180
    const drawn = () => page.evaluate(async () => {
      const draw = drawCursors; let n = 0;
      // TRLC-LINKS: REQ-DSO-180
      drawCursors = () => { n++; draw(); };
      redraw(); await new Promise((r) => setTimeout(r, 1000));
      drawCursors = draw;
      return n;
    });
    t.ok(await drawn() > 0, "W5 SCOPE draws the cursors that are on");
    await page.evaluate(() => { setWs("spectrum"); setWsView("FFT"); });
    t.ok(await drawn() === 0, "W5 SPECTRUM's FFT, which has no cursors, draws none");
  });

  await walk("W6", async () => {
    const was = await po.value("vdiv1"), cpl = await po.value("cpl1");
    await page.route("**/api/**", (r) => r.abort());
    await page.waitForFunction(() => shell.stale, null, { timeout: 20000 });
    const other = await page.evaluate(() => [...document.getElementById("vdiv1").options].find((o) => !o.selected).value);
    await page.selectOption("#vdiv1", other);
    await po.seg("cpl1", cpl === "1" ? "0" : "1").catch(() => page.evaluate((v) => { const e = document.getElementById("cpl1"); e.value = v; e.dispatchEvent(new Event("change", { bubbles: true })); }, cpl === "1" ? "0" : "1"));
    await t.until(async () => (await po.value("vdiv1")) === was && (await po.value("cpl1")) === cpl, "W6 without a connection the controls show what the scope last had: " + was);
    await page.unroute("**/api/**");
  });

  await walk("W5b", async () => {
    await page.evaluate(() => { curSet("t"); setWs("spectrum"); setWsView("FFT"); });
    await po.wait(500);
    const b = await page.locator("#scope").boundingBox();
    const at = await page.evaluate(() => cur.t1);
    await page.mouse.move(b.x + at * b.width, b.y + b.height / 2);
    await page.mouse.down();
    t.ok(await page.evaluate(() => !cur.drag), "W5 a press on the FFT takes hold of no cursor");
    await page.mouse.up();
  });

  await walk("W7", async () => {
    for (const [how, hide] of [["the plot maximised", () => toggleMax("plot")], ["Setups open", () => openEditor("p-setups", document.getElementById("setupsBtn"))]]) {
      await page.evaluate(hide);
      t.ok(!(await po.isVisible("p-trig")) || how !== "Setups open", "W7 the Trigger panel is hidden with " + how);
      await page.click("#trigSum");
      await t.until(async () => await po.isVisible("p-trig") && await page.evaluate(() => !document.getElementById("p-trig").closest("[inert]") && document.getElementById("p-trig").contains(document.activeElement)),
        "W7 the trigger summary shows it with " + how);
    }
  });

  await walk("W8", async () => {
    // TRLC-LINKS: REQ-DSO-180
    const says = () => page.evaluate(() => document.getElementById("maxBtn").getAttribute("aria-label") + "/" + document.getElementById("maxBtn").classList.contains("on"));
    await page.click("#maxBtn");
    t.ok(await says() === "Restore the inspector/true", "W8 SCOPE maximised: " + await says());
    await page.evaluate(() => setWs("measure"));
    t.ok(await says() === "Maximize the plot/false", "W8 MEASURE is not: " + await says());
    await page.evaluate(() => setWs("scope"));
    t.ok(await says() === "Restore the inspector/true", "W8 SCOPE still is: " + await says());
  });

  await walk("W9", async () => {
    // the browser takes the touch of a badge's drag away: a synthetic pointer
    const r = await page.evaluate(async () => {
      const el = markEl("lvl"), b = el.getBoundingClientRect(), x = b.left + b.width / 2, y = b.top + b.height / 2;
      // TRLC-LINKS: REQ-DSO-180
      el.setPointerCapture = nav.setPointerCapture = () => {};
      // TRLC-LINKS: REQ-DSO-180
      const ev = (to, type, cx, cy) => to.dispatchEvent(new PointerEvent(type, { bubbles: true, cancelable: true, pointerId: 77, button: 0, clientX: cx, clientY: cy }));
      const was = st.trig_volts;
      ev(el, "pointerdown", x, y); ev(el, "pointermove", x, y - 60);
      const dragged = st.trig_volts;
      ev(el, "pointercancel", x, y - 60);
      const back = st.trig_volts, slider = +document.getElementById("lvl").value;
      userZoomed = true; view.win.a = 0.4; view.win.b = 0.6;
      const n = nav.getBoundingClientRect(), nx = n.left + n.width / 2, ny = n.top + n.height / 2;
      ev(nav, "pointerdown", nx, ny); ev(nav, "pointercancel", nx, ny);
      const a = view.win.a;
      ev(nav, "pointermove", nx + 100, ny);
      return { was, dragged, back, slider, panned: view.win.a - a };
    });
    await po.wait(400);
    t.ok(r.dragged !== r.was && r.back === r.was && !sent.some((s) => /triglevel/.test(s.body)), "W9 a level drag taken away sets nothing: " + JSON.stringify([r, sent]));
    t.ok(r.panned === 0, "W9 nor does the overview strip pan on: " + r.panned);
  });

  await walk("W10", async () => {
    await page.route("**/api/status", async (route) => {
      const r = await route.fetch(), j = await r.json();
      await route.fulfill({ response: r, json: { ...j, trig: { type: "setup_hold" } } });
    });
    await t.until(async () => (await page.textContent("#trigCap")) === "Setup hold", "W10 the strip names a trigger type past the first four");
    await page.unroute("**/api/status");
    await t.until(async () => (await page.textContent("#trigCap")) === "Edge", "W10 and Edge again");
  });

  await walk("W11a", async () => {
    const r = await page.evaluate(() => [["\u2212200 mV", "V"], ["5 \u03bcs", "s"], ["5 \u00b5s", "s"], ["100 Hz", "V"], ["1.5", "V"], ["2 kHz"]].map((a) => parseSI(...a)));
    // TRLC-LINKS: REQ-DSO-180
    const near = (a, b) => (b === null ? !Number.isFinite(a) : Math.abs(a - b) <= 1e-12 * Math.abs(b));
    t.ok(r.every((v, i) => near(v, [-0.2, 5e-6, 5e-6, null, 1.5, 2000][i])), "W11a a minus sign and a Greek mu are read, another unit is not: " + JSON.stringify(r));
    const was = (await status()).trig_volts;
    await page.click("#lvlIn"); await page.keyboard.type("100 Hz"); await page.keyboard.press("Enter");
    await t.until(async () => /Trigger level not changed: "100 Hz" is not a value in V/.test(await tip()), "W11a a refused text is said in words: " + await tip());
    t.ok(!sent.some((s) => /triglevel/.test(s.body)) && (await status()).trig_volts === was, "W11a and sets nothing");
  });

  await walk("W11b", async () => {
    await page.evaluate(() => { setWs("bus"); busSetView("log"); viewListOpen("bus"); });
    const l = await page.evaluate(() => [...document.querySelectorAll("#wsViews [role=menuitemradio]")].map((b) => b.dataset.view + (b.getAttribute("aria-checked") === "true" ? "*" : "")).join(" "));
    t.ok(l === "packets eye stream visual log*", "W11b BUS's list has every view of the page, the shown one marked: " + l);
  });

  await walk("W11c", async () => {
    await page.evaluate(() => { document.getElementById("tC2").click(); });
    await t.until(async () => (await status()).channels[1].on === false, "W11c CH2 is off");
    await page.evaluate(() => { document.getElementById("precisionChannel").value = "1"; document.getElementById("precisionFit").click(); });
    await t.until(async () => /^CH2 is off/.test((await page.textContent("#precisionFitResult")).replace(/^[^C]*(?=CH2 is off)/, "")), "W11c a fit on a channel that is off says so: " + await page.textContent("#precisionFitResult"));
    // W11d: its peak table too, whether or not the frame still carries it
    await page.evaluate(() => { setWs("spectrum"); setWsView("FFT"); document.getElementById("pkCh").value = "2"; pkShow(); });
    await t.until(async () => /^CH2 is off/.test(await page.textContent("#fftBody")), "W11d the peak table of a channel that is off says so: " + await page.textContent("#fftBody"));
    await post("/api/set", { control: "on", ch: 1, value: 1 });
  });

  await walk("W11e", async () => {
    // TRLC-LINKS: REQ-DSO-180
    const put = (id, v) => page.evaluate(([i, x]) => { document.getElementById("refuseTip").hidden = true; const e = document.getElementById(i); e.value = x; for (const k of ["input", "change"]) e.dispatchEvent(new Event(k, { bubbles: true })); }, [id, v]);
    await page.evaluate(() => { setWs("bus"); const e = document.getElementById("decProto"); e.value = "uart"; e.dispatchEvent(new Event("change", { bubbles: true })); });
    await put("decBits", "12");
    t.ok(await po.value("decBits") === "9" && await page.evaluate(() => dcfg.bits) === 9 && /Data bits takes 5 to 9: set to 9/.test(await po.text("toast")), "W11e data bits past the range are limited, shown and said: " + await po.text("toast"));
    const baud = await page.evaluate(() => dcfg.baud);
    await put("decBaud", "20");
    t.ok(+(await po.value("decBaud")) === baud && /Baud not changed: 50 or more/.test(await tip()), "W11e a baud the scope does not take is refused in words: " + await tip());
    await put("decWatchMatch", "/[/");
    t.ok(/Watch matches nothing/.test(await tip()), "W11e an expression that is none is said: " + await tip());
    await put("decWatchMatch", "/48/");
    t.ok(await page.getAttribute("#decWatchMatch", "aria-invalid") === "false" && !(await tip()), "W11e and a good one is taken");
  });

  await walk("W11f", async () => {
    const r = await page.evaluate(() => {
      const e = document.getElementById("spgFloor"), other = [...e.options].find((o) => +o.value !== -60).value, held = !spg.sg;
      e.value = other; e.dispatchEvent(new Event("change", { bubbles: true }));
      setWs("spectrum"); setWsView("SPG");
      return { held, other: +other, floor: spgEnsure().floorDb };
    });
    t.ok(r.held && r.floor === r.other, "W11f a waterfall floor chosen before the waterfall was shown is its floor: " + JSON.stringify(r));
  });

  await walk("W11g", async () => {
    // TRLC-LINKS: REQ-DSO-180
    const copy = (ok) => page.evaluate(async (yes) => {
      // TRLC-LINKS: REQ-DSO-180
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: () => Promise.reject(new Error("no")) } });
      // TRLC-LINKS: REQ-DSO-180
      document.execCommand = () => yes;
      document.getElementById("decodeCopy").click();
      await new Promise((r) => setTimeout(r, 100));
      return document.getElementById("decodeCopy").textContent;
    }, ok);
    t.ok(await copy(false) === "Not copied" && /did not copy/.test(await po.text("toast")), "W11g a copy that failed is not called copied");
    t.ok(await copy(true) === "Copied", "W11g one that went well is");
  });

  await walk("W11h", async () => {
    const r = await page.evaluate(async () => {
      const out = [];
      for (const id of ["lvl", "off1"]) {
        const e = document.getElementById(id);
        e.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
        e.dispatchEvent(new Event("input", { bubbles: true }));
        const held = lvlDragging || offDragging;
        e.dispatchEvent(new PointerEvent("pointerup", { bubbles: true }));
        await new Promise((done) => setTimeout(done, 50));
        out.push(held && !lvlDragging && !offDragging);
      }
      return out;
    });
    t.ok(r.every((x) => x), "W11h a slider let go where it began follows the scope again: " + r);
    await post("/api/set", { control: "offset", ch: 0, value: 0.5 });
    await t.until(() => page.evaluate(() => Math.abs(+document.getElementById("off1").value - st.off1_v) < 0.05 && Math.abs(st.off1_v) > 0.1), "W11h and shows an offset set at the scope");
  });

  await walk("P4", async () => {
    // TRLC-LINKS: REQ-DSO-180
    const set = (id, v) => page.evaluate(([i, x]) => { const e = document.getElementById(i); e.value = x; e.dispatchEvent(new Event("change", { bubbles: true })); }, [id, v]);
    await set("v-line", "600");
    await t.until(async () => (await status()).trig_qual.video_line === 600, "P4 line 600 with PAL");
    await set("v-std", "1");
    await t.until(async () => { const q = (await status()).trig_qual; return q.video_std === 1 && q.video_line === 525; }, "P4 NTSC has 525 lines: the line follows");
    t.ok(await po.value("v-line") === "525" && /set to 525/.test(await po.text("toast")), "P4 and that is shown and said: " + await po.text("toast"));
  });

  await walk("S7", async () => {
    // the phone's Sound tab, a scope that refuses
    const phone = await browser.newPage({ viewport: { width: 390, height: 844 } });
    try {
      await phone.route("**/api/set", (route) => route.fulfill({ json: { ok: false, err: "a stream is on" } }));
      await phone.goto(url + "/remote");
      await phone.click('[data-tabbar="sound"]');
      await phone.click(".snd-single");
      await phone.waitForFunction(() => /a stream is on/.test(document.body.textContent), null, { timeout: 5000 });
      t.ok(true, "S7 a refused SINGLE is told on the phone");
      t.ok(await phone.evaluate(() => [...document.querySelectorAll(".snd-seg .seg-b")].map((b) => b.textContent).join()) === "CH1,CH2,CH1,CH2,Stereo", "S6 the Sound tab names CH1 and CH2");
    } finally { await phone.close(); }
  });


  await walk("S10", async () => {
    // what the page writes of its own
    const r = await page.evaluate(async () => {
      const was = st.band, out = {};
      st.band = "env";
      document.getElementById("srArm").onclick(); out.sr = document.getElementById("srStats").textContent;
      document.getElementById("ejArm").onclick(); out.eye = document.getElementById("ejStats").textContent;
      st.band = was;
      out.short = [...document.querySelectorAll("option, button, [title]")].flatMap((e) => [e.title, e.children.length ? "" : e.textContent]).filter((x) => /\bC[1-4]\b/.test(x || ""));
      out.cents = document.getElementById("sndCents").textContent;
      return out;
    });
    t.ok(/faster time\/div/.test(r.sr) && r.eye === r.sr && !/band|env/.test(r.sr), "S10 ARM at a time/div without samples says so in plain words: " + r.sr + " | " + r.eye);
    t.ok(!r.short.length, "W11i no name or title on the page says C1: " + r.short.slice(0, 5).join(" | "));
    t.ok(/ cents$/.test(r.cents), "S10 cents are written out: " + r.cents);
  });


  t.ok(pageErrors.length === 0, "no page errors: " + pageErrors.join("; "));
});
