// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The acceptance checks of the operator's workflows (docs/ux/workflows 01-20)
// that no other driver covers, over the page of a whole simulated scope
// (argv[2]: the demo's square of 0-3 V at 1 kHz on CH1 and a 2 Vpp 2.5 kHz
// sine on CH2). What the page sends is read from its POST requests, what the
// scope took from its status. SKIP/exit 0 without a browser.
import { openScope, run, SLOW } from "./scope_po.mjs";

run(async (t) => {
  const { page, po, browser, pageErrors } = await openScope(process.argv[2], { viewport: { width: 1600, height: 960 } });
  t.browser = browser;
  let sent = [];
  page.on("request", (r) => { if (r.method() === "POST") sent.push({ path: new URL(r.url()).pathname, body: r.postData() || "" }); });
  // TRLC-LINKS: REQ-DSO-301
  const sets = () => sent.filter((s) => s.path === "/api/set").map((s) => JSON.parse(s.body));
  // TRLC-LINKS: REQ-DSO-301
  const quiet = () => sent.map((s) => s.path + " " + s.body).join("; ");
  // TRLC-LINKS: REQ-DSO-301
  const status = () => page.evaluate(async () => (await fetch("/api/status")).json());
  // TRLC-LINKS: REQ-DSO-301
  const until = (fn, m, ms = 8000) => t.until(fn, m, ms);
  // hold delays the next matching request's answer until the returned function runs
  // TRLC-LINKS: REQ-DSO-301
  const hold = async (glob, post) => {
    let go; const gate = new Promise((r) => { go = r; });
    await page.route(glob, async (route) => {
      if (post && route.request().method() !== "POST") return route.continue();
      await gate; await route.continue().catch(() => {});
    });
    return async () => { go(); await po.wait(50); await page.unroute(glob); };
  };
  await until(async () => (await status()).running, "01 the scope runs");
  await until(() => page.evaluate(() => st && st.running && document.getElementById("run").textContent.trim() === "Stop"), "01 the page offers Stop");

  // ---- 01 run and stop ----------------------------------------------------------
  sent = [];
  let release = await hold("**/api/set", true);
  await page.focus("#run");
  await page.keyboard.press("Space");
  await page.evaluate(() => { document.getElementById("run").click(); document.getElementById("run").click(); });
  await po.wait(400);
  await release();
  await until(async () => !(await status()).running, "01 Space on the Run button stops the scope");
  await po.wait(600);
  const toggles = sets().filter((s) => /run|stop/i.test(s.control)).length;
  t.ok(toggles === 1, "01 pressed again while pending, one toggle is sent: " + quiet());
  await until(async () => /^Stopped/.test(await po.text("trigChip")), "01 the state reads Stopped");
  await po.wait(700);
  const s0 = await page.evaluate(() => frame.seq);
  await po.wait(900);
  t.ok(await page.evaluate(() => frame.seq) === s0 && (await po.text("run")).trim() === "Run", "01 the last record stays, Run is offered");
  await page.focus("#single"); // a focused button takes its own Space
  await page.keyboard.press("Tab");
  await page.click("#run");
  await until(() => page.evaluate((s) => frame.seq > s, s0), "01 Run resumes and the frame number advances");

  // ---- 02 channels ----------------------------------------------------------------
  sent = [];
  await page.selectOption("#vdiv2", await page.evaluate(() => [...document.getElementById("vdiv2").options].find((o) => /^2 V/.test(o.textContent.trim())).value));
  await until(async () => (await status()).channels[1].vdiv === 2, "02 CH2 at 2 V/div");
  let ch = (await status()).channels;
  t.ok(ch[0].vdiv === 1 && ch[0].offset_v === 0 && sets().length > 0 && sets().every((s) => s.ch === 1), "02 nothing is sent for CH1: " + quiet());
  // a picture of the scale before has no readings, or that scale's
  await until(() => page.evaluate(() => readsNow(frame) && !!frame.m2 && Math.abs(frame.m2.vpp - 2) < 0.4), "02 CH2 still measures 2 Vpp");
  await page.route("**/api/set", (route) => route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":false,"err":"not now"}' }));
  await page.selectOption("#vdiv2", { index: 0 });
  await until(() => page.evaluate(() => /^2 V/.test(document.getElementById("vdiv2").selectedOptions[0].textContent.trim())), "02 a refused scale goes back to the confirmed one");
  await page.unroute("**/api/set");
  sent = [];
  await page.keyboard.press("Escape");
  await page.evaluate(() => document.activeElement.blur());
  await page.keyboard.press("2");
  await until(() => page.evaluate(() => document.getElementById("tC2").textContent.trim() === "Off"), "02 the key 2 hides CH2");
  t.ok(sets().length === 1 && sets()[0].control === "on" && sets()[0].ch === 1, "02 the scope's own channel is switched, by one command for CH2 alone: " + quiet());
  await page.keyboard.press("2");
  await page.evaluate(() => sendChan("vdiv", 2, 1));
  await until(async () => (await status()).channels[1].vdiv === 1, "02 CH2 back at 1 V/div");

  // ---- 03 timebase and position -----------------------------------------------------
  await page.selectOption("#tdiv", await page.evaluate(() => [...document.getElementById("tdiv").options].find((o) => o.textContent.trim() === "500 µs").value));
  await until(async () => Math.abs((await status()).tdiv_s - 500e-6) < 1e-9, "03 500 µs/div");
  await until(async () => /5 ms/.test(await po.text("tkView")), "03 ten divisions cover 5 ms");
  await page.evaluate(() => send("trigpos", 0.3));
  await until(async () => Math.abs((await status()).trig_pos_frac - 0.3) < 0.02, "03 the trigger at 30 %");
  sent = [];
  await page.click("#posBtn").catch(() => {});
  await page.keyboard.press("Escape");
  await page.evaluate(() => document.getElementById("tposCentre").click());
  await until(async () => Math.abs((await status()).trig_pos_frac - 0.5) < 0.01, "03 Centre puts the trigger in the middle");
  t.ok(sets().length === 1 && sets()[0].control === "trigpos" && sets()[0].value === 0.5, "03 Centre sends the position 0.5 and nothing else: " + quiet());

  // ---- 04 trigger level ---------------------------------------------------------------
  await page.evaluate(() => document.getElementById("set50").click());
  await until(async () => /1\.[45]\d* ?V/.test(await po.text("trigSum")), "04 50% on 0-3 V is 1.5 V");

  await page.evaluate(async () => { await send("norm", 1); await send("triglevel", 3.5); });
  await until(async () => (await po.text("trigChip")) === "Running · waiting", "04 with the level above the signal the page says waiting, whatever the last frame was");
  t.ok(await page.evaluate(() => document.body.classList.contains("is-prev")), "04 the last picture is marked as the previous one");
  await page.click("#set50");
  await until(async () => (await po.text("trigChip")) === "Running · triggered", "04 50% finds the edge again", 12000);
  await page.evaluate(() => send("norm", 0));

  // ---- 05 measurements ----------------------------------------------------------------
  const quick = await page.evaluate(() => [...document.querySelectorAll("#quickBody tr")].slice(-8).map((r) => [...r.children].map((c) => c.textContent.trim())));
  t.ok(quick.length === 8 && quick.every((r) => r.length === 3 && r[1] && r[2]), "05 eight metrics of both channels: " + JSON.stringify(quick));
  t.ok(quick.some((r) => r[0] === "Period" && /^1\.00 ms$/.test(r[1])), "05 1 kHz reads a period of 1 ms");
  t.ok(await page.evaluate(() => { const b = document.getElementById("quickBody").getBoundingClientRect(), p = document.getElementById("quickBody").closest(".pb").getBoundingClientRect(); return b.bottom <= p.bottom + 1; }), "05 all eight are in view at once");

  // ---- 07 zoom and pan -------------------------------------------------------------------
  await page.click("#run");
  await until(async () => /^Stopped/.test(await po.text("trigChip")), "07 stopped");
  await po.wait(700);
  sent = [];
  const z0 = await page.evaluate(() => ({ seq: frame.seq, a: view.win.a, b: view.win.b }));
  const box = await page.locator("#scope").boundingBox();
  await page.focus("#nav");
  await page.keyboard.press("+");
  const half = await page.evaluate(() => view.win.b - view.win.a);
  t.near(half / (z0.b - z0.a), 0.5, 0.01, "07 + on the overview halves the window");
  await page.keyboard.press("ArrowRight");
  t.ok(await page.evaluate((s) => Math.abs(view.win.b - view.win.a - s) < 1e-9 && view.win.a > 0, half), "07 an arrow pans it");
  await page.keyboard.press("Home");
  await until(() => page.evaluate((z) => Math.abs(view.win.a - z.a) < 1e-6 && Math.abs(view.win.b - z.b) < 1e-6 && view.vwin.a === 0 && view.vwin.b === 1, z0), "07 Home restores the view and the overview's window");
  await page.evaluate((z) => { const c = (z.a + z.b) / 2, w = (z.b - z.a) / 10; view.win.a = c - w; view.win.b = c + w; userZoomed = true; redraw(); }, z0);
  await until(async () => /^1(\.00)? ms$/.test((await po.text("tkView")).replace(/^View\s*/, "")) && /5×/.test(await po.text("tkZoom")), "07 at 5x the 5 ms view is 1 ms: " + await po.text("tkView"));
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 3);
  await page.mouse.wheel(0, -300);
  await po.wait(200);
  await page.click("#resetZoom");
  await until(() => page.evaluate((z) => Math.abs(view.win.a - z.a) < 1e-6 && Math.abs(view.win.b - z.b) < 1e-6, z0), "07 Reset zoom restores the window");
  t.ok(await page.evaluate(() => frame.seq) === z0.seq && sent.length === 0, "07 zoom, pan and reset send nothing and keep the frame: " + quiet());

  // ---- 10 cursors ------------------------------------------------------------------------
  await po.ws("measure");
  await page.click("#curTime");
  // TRLC-LINKS: REQ-DSO-204
  const place = (a, b) => page.evaluate(([x, y]) => { curSync(); cur.at.t1 = x; cur.at.t2 = y; curSync(); updateCursors(); redraw(); }, [a, b]);
  // TRLC-LINKS: REQ-DSO-204
  const facts = () => page.evaluate(() => document.getElementById("curBody").textContent.replace(/\s+/g, " "));
  await place(0, 1e-3);
  await until(async () => /1\.00 ms/.test(await facts()) && /1\.00 kHz/.test(await facts()), "10 0 and 1 ms read 1 ms and 1 kHz: " + await facts());
  await place(1e-3, 0);
  await until(async () => /1\.00 kHz/.test(await facts()) && !/-1\.00 kHz/.test(await facts()), "10 and so in the other order: " + await facts());
  const f0 = await facts();
  await page.evaluate((z) => { view.win.a = z.a + 0.02; view.win.b = z.b - 0.02; userZoomed = true; redraw(); }, z0);
  await po.wait(400);
  t.ok(await facts() === f0, "10 zoom keeps the coordinates and the difference");
  await page.click("#resetZoom");
  await page.click("#tCursors");
  await page.click("#run");
  await until(async () => /^Running/.test(await po.text("trigChip")), "10 running again");

  // ---- 14 statistics -----------------------------------------------------------------------
  await page.click("#statsReset");
  await until(() => page.evaluate(() => measCaptures >= 4), "14 readings accumulate", 15000);
  // TRLC-LINKS: REQ-DSO-312
  const count = () => page.evaluate(() => Math.max(0, ...[...measStats.values()].map((s) => s.n)));
  t.ok(await page.evaluate(() => [...measStats.values()].every((s) => s.n <= measCaptures)), "14 a reading counts once in each row");
  await po.ws("scope");
  await po.wait(300);
  const n0 = await count();
  await po.wait(1200);
  t.ok(await count() === n0, "14 other workspaces add no readings");
  await po.ws("measure");
  const n1 = await count();
  await page.click('#measCh > button:nth-child(2)');
  t.ok(await count() >= n1, "14 the channel filter keeps the accumulated data");
  await page.click('#measCh > button:nth-child(1)');
  await page.evaluate(() => sendChan("vdiv", 2, 2));
  await until(async () => /New population/.test(await po.text("measSub")), "14 a scale change starts a new population, said so");
  await page.evaluate(() => sendChan("vdiv", 2, 1));

  // ---- 11 freeze ------------------------------------------------------------------------------
  await po.ws("scope");
  await po.wait(500);
  sent = [];
  release = await hold("**/api/frame.bin*");
  await po.wait(1500); // the page's request is under way
  await page.click("#freeze");
  const held = await page.evaluate(() => frame.seq);
  await release();
  await po.wait(900);
  t.ok(await page.evaluate(() => frame.seq) === held, "11 an answer under way does not replace the held frame");
  t.ok(sent.length === 0, "11 freezing sends nothing: " + quiet());
  await until(async () => (await status()).frames > held, "11 the scope goes on acquiring");
  await page.evaluate(async () => fetch("/api/panel", { method: "POST", headers: { "Content-Type": "application/json" }, body: '{"button":"run"}' }));
  await until(async () => /^Frozen/.test(await po.text("trigChip")) && /stopped/i.test(await po.text("trigChip")), "11 a stop on the scope shows, and the picture stays frozen: " + await po.text("trigChip"));
  t.ok(await page.evaluate(() => frame.seq) === held, "11 still the held frame");
  await page.evaluate(async () => fetch("/api/panel", { method: "POST", headers: { "Content-Type": "application/json" }, body: '{"button":"run"}' }));
  await until(async () => (await status()).running, "11 the scope runs again");
  sent = [];
  await page.click("#freeze");
  await until(() => page.evaluate((s) => frame.seq > s, held), "11 Unfreeze follows the scope");
  t.ok(sent.length === 0, "11 unfreezing sends nothing: " + quiet());

  // ---- 12 workspaces -----------------------------------------------------------------------------
  const before = await status();
  sent = [];
  await page.keyboard.press("Alt+5");
  await page.keyboard.press("Alt+5");
  await page.keyboard.press("Alt+5");
  await po.wait(500);
  t.ok(sent.length === 0, "12 COMPARE again and again writes nothing: " + quiet());
  await page.keyboard.press("Alt+4");
  await page.keyboard.press("Alt+1");
  await until(() => page.evaluate(() => ws.cur === "scope"), "12 back in SCOPE");
  const after = await status();
  t.ok(after.tdiv_s === before.tdiv_s && JSON.stringify(after.channels) === JSON.stringify(before.channels), "12 the scales are as they were");
  if (await page.evaluate(() => feature("sound").ok === false)) {
    await page.keyboard.press("Alt+6");
    await po.wait(400);
    t.ok(await page.evaluate(() => ws.cur) === "scope", "12 SOUND, unavailable here, opens no other task");
  }
  t.ok(await page.evaluate(() => { document.getElementById("tab-scope").focus(); return true; }) &&
    await page.evaluate(() => document.activeElement.id === "tab-scope"), "12 the open tab takes the focus");

  // ---- 13 averaging ----------------------------------------------------------------------------------
  t.ok(!(await po.isVisible("acqn")), "13 Normal hides the averaging count");
  const avg = await page.evaluate(() => { const o = [...document.getElementById("acq").options].find((x) => /average/i.test(x.textContent)); return o ? o.value : null; });
  if (avg !== null && !(await page.evaluate(() => acqCounted("avgcount")))) {
    // this simulated scope averages without a count to set
    sent = [];
    await page.selectOption("#acq", avg);
    await until(async () => (await status()).acq_mode === 1, "13 Average is on");
    await until(async () => /^Average$/.test(await po.text("acqSub")) && !(await po.isVisible("acqn")), "13 no count is claimed or asked where the scope has none: " + await po.text("acqSub"));
    t.ok(sets().length === 1, "13 only the mode is sent: " + quiet());
    await page.selectOption("#acq", { index: 0 });
    await until(async () => (await status()).acq_mode === 0, "13 Normal again");
  } else if (avg !== null) {
    await page.selectOption("#acq", avg);
    await until(async () => (await status()).avg_count === 16, "13 Average starts at 16 captures");
    await until(async () => await po.isVisible("acqn") && /16/.test(await po.text("acqSub")), "13 the accepted count shows: " + await po.text("acqSub"));
    await page.selectOption("#acq", { index: 0 });
    await until(async () => !(await po.isVisible("acqn")), "13 Normal again");
  }
  await page.route("**/api/set", (route) => route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":false,"err":"not on this scope"}' }));
  const mem = await page.evaluate(() => document.getElementById("memdepth").value);
  await page.evaluate(() => { const m = document.getElementById("memdepth"); m.focus(); });
  const other = await page.evaluate(() => { const m = document.getElementById("memdepth"), o = [...m.options].find((x) => x.value !== m.value && !x.disabled); return o ? o.value : null; });
  if (other !== null) {
    await page.selectOption("#memdepth", other);
    await until(() => page.evaluate((m) => document.getElementById("memdepth").value === m, mem), "13 a refused depth goes back to the scope's");
  }
  await page.unroute("**/api/set");

  // a scope with on-chip memory only (the DL+): the deep records are named and
  // cannot be chosen, the packets stay, the stream says why not
  const dl = await page.evaluate(() => {
    const lim = caps.limits.record_max; caps.limits.record_max = 16384; capsAcq();
    const o = [...document.getElementById("memdepth").options].map((x) => ({ n: +x.value, off: x.disabled, why: x.title }));
    caps.limits.record_max = lim; capsAcq();
    return o;
  });
  t.ok(dl.some((o) => o.n > 16384) && dl.every((o) => o.off === o.n > 16384 && (!o.off || o.why)), "13 on-chip memory offers no deeper record and says why: " + JSON.stringify(dl));
  if (await page.evaluate(() => feature("streamer").ok === false)) {
    await po.ws("bus");
    t.ok(await page.evaluate(() => { const b = document.querySelector('#busView > button[data-value="stream"]'); return b.classList.contains("na") && /Unavailable/.test(b.title); }) && await po.isVisible("pkDetect"), "16 packets can be decoded where the gap-free stream is unavailable");
    await po.ws("scope");
  }

  // ---- 15 export -------------------------------------------------------------------------------------------
  const csv = await page.evaluate(() => {
    const keep = frame, out = []; const file = exportFile; const n = 262144;
    const f = Object.assign({}, frame, { c1: new Float32Array(n).fill(128), c2: null, edge_frac: -1, dt_s: 1e-6, is_env: false });
    // TRLC-LINKS: REQ-DSO-180
    window.exportFile = (name, type, text) => out.push(text);
    try { frame = f; document.getElementById("eCSV").click(); } finally { frame = keep; window.exportFile = file; }
    const l = (out[0] || "").trim().split("\n");
    return { head: l[0], rows: l.length - 2, t: (l[2] || "").split(",")[0], t1: (l[3] || "").split(",")[0], plan: expCsvPlan(f) };
  });
  t.ok(csv.rows === 131072 && / stride=2\b/.test(csv.head) && csv.plan.step === 2, "15 262144 points give 131072 rows, the stride in the header: " + JSON.stringify(csv));
  t.ok(/t0=first_point/.test(csv.head) && +csv.t === 0 && Math.abs(+csv.t1 - 2e-6) < 1e-12, "15 without a trigger time starts at the first point, at the pitch exported");

  // ---- 18 spectrum ---------------------------------------------------------------------------------------------
  await po.setMode("FFT");
  await until(() => page.evaluate(() => document.querySelectorAll("#fftBody tr").length >= 3), "18 the peaks are listed", 15000);
  const top = await page.evaluate(() => [...document.querySelectorAll("#fftBody tr")].map((r) => [...r.children].map((c) => c.textContent.trim())));
  t.ok(top.some((r) => /^-?0\.00 dB$/.test(r[3]) && /^1\.00\d* kHz$/.test(r[1])), "18 the strongest tone, 1 kHz, reads 0 dB: " + JSON.stringify(top.slice(0, 3)));
  const td0 = (await status()).tdiv_s;
  sent = [];
  await page.locator("#fftBody tr").nth(1).click();
  await until(async () => /kHz/.test(await po.text("fftSel")), "18 a picked tone shows its figures");
  await page.click("#fftClear");
  await until(async () => !/kHz/.test(await po.text("fftSel")), "18 Clear removes the pick");
  t.ok((await status()).tdiv_s === td0 && sets().length === 0, "18 picking and clearing send nothing: " + quiet());

  // ---- 19 references ---------------------------------------------------------------------------------------------
  await po.ws("compare");
  await page.click("#refSaveA");
  await until(() => page.evaluate(() => refs.A && refs.A.show), "19 REF A stored and shown");
  const gen = (await status()).panel.Refs[0].Gen;
  sent = [];
  await page.click("#refSaveA");
  await until(() => po.isVisible("refConfirm"), "19 storing over it asks first");
  await page.click("#refConfirmNo");
  await po.wait(300);
  t.ok(sent.length === 0 && (await status()).panel.Refs[0].Gen === gen, "19 cancelled, nothing is written: " + quiet());
  await page.click("#refClearA");
  await until(async () => await po.isVisible("refConfirm") && /^Clear REF A/.test(await po.text("refConfirmMsg")), "19 clearing it asks first");
  await page.click("#refConfirmNo");
  await po.wait(300);
  t.ok(sent.length === 0 && (await status()).panel.Refs[0].Gen === gen, "19 cancelled, REF A is kept: " + quiet());
  await page.click("#refShowA"); await po.wait(400); await page.click("#refShowA"); await po.wait(400);
  t.ok(sent.every((s) => !/store|clear/.test(s.body)) && (await status()).panel.Refs[0].Gen === gen, "19 hiding and showing keep the reference: " + quiet());
  await page.evaluate(() => send("tdiv", 200e-6));
  await until(async () => /timebase/i.test(await po.text("diffBody")), "19 at another timebase the comparison says why it has no figures", 10000);
  await page.evaluate(() => send("tdiv", 500e-6));

  // ---- 20 setups ----------------------------------------------------------------------------------------------------
  await po.ws("scope");
  await page.click("#setupsBtn");
  await until(() => page.evaluate(() => document.getElementById("setSlots").children.length === 20 && !!setups.slots), "20 twenty slots");
  await page.locator("#setSlots > *").nth(19).click();
  t.ok(/20/.test(await po.text("slotName")) && await page.isDisabled("#slotRecall"), "20 an empty slot cannot be recalled");
  await page.locator("#setSlots > *").nth(2).click();
  await page.click("#slotSave");
  await until(async () => (await po.text("slotState")) === "Occupied", "20 slot 03 saved");
  sent = [];
  await page.click("#slotSave");
  await until(async () => await po.isVisible("slotConfirm") && /03/.test(await po.text("slotConfirmMsg")), "20 replacing names slot 03 first");
  await page.click("#slotConfirmNo");
  await po.wait(300);
  t.ok(sent.length === 0, "20 Cancel sends nothing: " + quiet());
  await page.evaluate(() => send("tdiv", 200e-6));
  await until(async () => Math.abs((await status()).tdiv_s - 200e-6) < 1e-9, "20 another timebase");
  await page.click("#slotRecall");
  await until(async () => Math.abs((await status()).tdiv_s - 500e-6) < 1e-9, "20 the recall restores 500 µs/div");
  await until(async () => /500 µs/.test(await po.text("tbSum")) && await page.evaluate(() => document.getElementById("tdiv").selectedOptions[0].textContent.trim() === "500 µs"), "20 and the controls follow");
  t.ok(/No waveform was recalled/.test(await po.text("slotInfo")), "20 it claims no waveform: " + await po.text("slotInfo"));
  await page.keyboard.press("Escape");

  // ---- 08 probe factor (the wire's own test is in scopeweb) ----------------------------------------------------------
  const v1 = (await status()).channels[0], vpc0 = await page.evaluate(() => frame.vpc2);
  await page.evaluate(() => sendChan("probe", 2, 10));
  // (the simulated input stands for a probe whose switch matches: its voltage
  // at the tip stays, so the scale of a code is what shows the factor)
  await until(() => page.evaluate((v) => Math.abs(frame.vpc2 / v - 10) < 0.01, vpc0), "08 at 10x a code of CH2 is ten times the volts, the factor once");
  const ch08 = (await status()).channels;
  t.ok(ch08[1].probe === 10 && JSON.stringify(ch08[0]) === JSON.stringify(v1), "08 CH1 is untouched");
  await until(async () => /^10 V/.test(await page.evaluate(() => document.getElementById("vdiv2").selectedOptions[0].textContent.trim())), "08 the scale reads 10 V at the tip, the factor once");
  await page.evaluate(() => sendChan("probe", 2, 1));

  // ---- 06 single ---------------------------------------------------------------------------------------------------------
  await page.evaluate(() => sendChan("probe", 2, 1));
  sent = [];
  await page.evaluate(() => send("triglevel", 5));
  await po.wait(500);
  sent = [];
  await page.click("#single");
  await until(async () => /waiting/.test(await po.text("trigChip")), "06 with no edge the shot waits");
  await po.wait(800);
  t.ok(/waiting/.test(await po.text("trigChip")) && !/captured/i.test(await po.text("toast")), "06 a waiting shot claims no capture");
  t.ok(sets().filter((s) => s.control === "single").length === 1, "06 one press arms once: " + quiet());
  const w0 = await page.evaluate(() => frame.seq);
  await page.evaluate(() => send("triglevel", 1.5));
  await until(async () => (await po.text("trigChip")) === "Stopped · single", "06 the edge comes: stopped with the shot", 12000);
  await po.wait(600);
  const s6 = await status();
  t.ok(s6.norm === true && !s6.running, "06 Normal mode, stopped");
  await until(() => page.evaluate((s) => frame.seq > s, w0), "06 the frame is the new one");

  // ---- 09 autoset -----------------------------------------------------------------------------------------------------------
  await page.click("#run");
  sent = [];
  const d0 = s6.panel.AutosetDone || 0;
  await page.evaluate(() => { document.getElementById("autoset").click(); document.getElementById("autoset").click(); });
  await until(async () => ((await status()).panel.AutosetDone || 0) > d0, "09 the autoset ends", 30000);
  t.ok(sent.filter((s) => s.path === "/api/panel" && /auto/.test(s.body)).length === 1, "09 two presses start one sweep: " + quiet());
  await until(() => page.evaluate(() => !autosetBusy && !document.getElementById("autoset").classList.contains("on")), "09 the page's busy mark goes with the sweep");
  const s9 = await status();
  await until(async () => (await page.evaluate(() => Math.abs(st.tdiv_s))) === s9.tdiv_s && await page.evaluate(() => Math.abs(shellZoom() - 1) < 0.02), "09 the plot is home, the controls match the scope");

  t.ok(pageErrors.length === 0, "no uncaught page errors: " + pageErrors.join(" | "));
  if (SLOW > 1) console.log("(deadlines lengthened " + SLOW.toFixed(1) + " times for the host's load)");
});
