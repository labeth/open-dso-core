// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The page against a scope and a network that misbehave, and against a scope
// whose status is not the simulator's (argv[2] = URL, argv[3] = the cases to
// run, comma separated; none runs them all). Each case opens a fresh page and
// changes what the page is answered: a reply that never comes, an error, a
// late one, a status with a real board's fields.
import { openScope, run, SLOW } from "./scope_po.mjs";

const URL = process.argv[2];
const only = (process.argv[3] || "").split(",").filter(Boolean);
const cases = [];
// TRLC-LINKS: REQ-DSO-180
const add = (name, fn) => cases.push([name, fn]);

// statusAs answers /api/status with the scope's own reply changed by edit.
// TRLC-LINKS: REQ-DSO-180
async function statusAs(page, edit) {
  await page.route("**/api/status", async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    edit(j);
    await route.fulfill({ response: r, json: j });
  });
}
// api posts to the scope as another client does.
// TRLC-LINKS: REQ-DSO-180
const api = async (path, body) => (await fetch(URL + path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })).json();

add("hang", async (t, { page }) => {
  // the scope's power or network goes: nothing is refused, nothing answers
  await page.route("**/api/status", () => {});
  await page.route("**/api/frame.bin**", () => {});
  await page.waitForFunction(() => document.body.classList.contains("is-stale"), null, { timeout: 25000 }).catch(() => {});
  t.ok(await page.evaluate(() => document.body.classList.contains("is-stale") && acqState().t === "Disconnected"), "a scope that stops answering is shown as disconnected");
  t.ok((await page.textContent("#quickSub")) === "Last capture", "and the measurements are the last capture's, not this one's");
  await page.unroute("**/api/status");
  await page.unroute("**/api/frame.bin**");
  const seq = await page.evaluate(() => frame.seq);
  await page.waitForFunction((s) => !document.body.classList.contains("is-stale") && frame.seq !== s, seq, { timeout: 25000 }).catch(() => {});
  t.ok(await page.evaluate((s) => !document.body.classList.contains("is-stale") && frame.seq !== s, seq), "and the page picks the scope up again when it is back");
});

add("status500", async (t, { page, pageErrors }) => {
  const before = await page.evaluate(() => st.tdiv_s);
  await page.route("**/api/status", (r) => r.fulfill({ status: 500, json: { ok: false, err: "busy" } }));
  await page.waitForTimeout(2500 * SLOW);
  t.ok(await page.evaluate((b) => st && st.tdiv_s === b, before), "an error reply does not replace the scope's status");
  t.ok(!pageErrors.length, "and nothing throws " + pageErrors.slice(0, 2).join(" | "));
});

add("focus", async (t, { page, po }) => {
  const vals = await page.evaluate(() => [...document.getElementById("tdiv").options].map((o) => +o.value));
  await page.selectOption("#tdiv", String(vals[10]));
  await page.focus("#tdiv");
  await page.waitForTimeout(2500 * SLOW);
  await api("/api/set", { control: "tdiv", value: vals[13] });
  await page.waitForFunction((v) => Math.abs(st.tdiv_s - v) < v * 1e-6, vals[13], { timeout: 15000 });
  await t.until(() => page.evaluate((v) => +document.getElementById("tdiv").value === v, vals[13]), "time/div last set on the page follows a change made at the scope", 4000);
});

add("zoom", async (t, { page }) => {
  // 2 mV/div on the scope is its 10 mV/div range, magnified 5 times
  await statusAs(page, (j) => { j.zoom1 = 5; j.trig_source = 0; j.trig_volts = 0.05; j.off1_v = 0; });
  await page.waitForFunction(() => st && st.zoom1 === 5 && st.trig_volts === 0.05 && frame, null, { timeout: 15000 });
  const r = await page.evaluate(() => { redraw(); shellMarks(); const b = document.querySelector("#marks .lvl").getBoundingClientRect(), s = document.getElementById("scope").getBoundingClientRect();
    const off = frame.off1_v || 0; return { got: b.top + b.height / 2 - s.top, want: Math.max(0, yFor(128 + (st.trig_volts + off) / frame.vpc1, 5) / CH * s.height), vpc: frame.vpc1, off }; });
  t.near(r.got, r.want, 3, "the level's badge stands on the magnified trace");
  // Shift+click sets the level where the pointer is, offset and zoom included
  const sent = page.waitForRequest((q) => q.url().endsWith("/api/set") && q.method() === "POST");
  const want = await page.evaluate(() => { frozen = true; st.off1_v = 0.02; frame.off1_v = 0.02; return (0.25 * 200 / 5) * frame.vpc1 - 0.02; });
  const b = await page.evaluate(() => { const s = document.getElementById("scope").getBoundingClientRect(); return { x: s.left + s.width / 2, y: s.top + s.height * 0.25 * plotH() / CH }; });
  await page.mouse.move(b.x, b.y);
  await page.keyboard.down("Shift"); await page.mouse.down(); await page.mouse.up(); await page.keyboard.up("Shift");
  await sent;
  t.near(await page.evaluate(() => +document.getElementById("lvl").value), want, 0.1 * Math.abs(want) + 0.002, "Shift+click sets the level under the pointer");
});

add("order", async (t, { page }) => {
  // the first write of a drag or of quick steps is slow on its way: the last
  // one must still be the one the scope is left with
  let n = 0, seen = [];
  await page.route("**/api/set", async (route) => {
    const b = route.request().postDataJSON();
    if (n++ === 0) await new Promise((r) => setTimeout(r, 1500));
    seen.push(b.value);
    await route.continue();
  });
  await page.evaluate(() => { const e = document.getElementById("tpos"); for (const v of [0.3, 0.4, 0.6]) { e.value = v; e.dispatchEvent(new Event("input", { bubbles: true })); } e.dispatchEvent(new Event("change", { bubbles: true })); });
  await t.until(() => seen.length >= 2, "the drag is sent", 6000);
  await page.waitForTimeout(600);
  t.ok(seen[seen.length - 1] === 0.6, "the last trigger position of a drag is the last the scope gets: " + seen.join(" "));
  n = 0; seen = [];
  const want = await page.evaluate(() => { const e = document.getElementById("tdiv"); e.selectedIndex = 8; for (let i = 0; i < 3; i++) document.getElementById("tdivUp").click(); return +e.value; });
  await t.until(() => seen.length >= 2, "the steps are sent", 6000);
  await page.waitForTimeout(600);
  t.ok(seen[seen.length - 1] === want, "the last of quick time/div steps is the last the scope gets: " + seen.join(" ") + ", want " + want);
});

add("latestatus", async (t, { page }) => {
  // each status answer is a second and a half on its way
  await page.route("**/api/status", async (route) => {
    const r = await route.fetch();
    await new Promise((f) => setTimeout(f, 1500));
    await route.fulfill({ response: r }).catch(() => {});
  });
  await page.waitForRequest((q) => q.url().endsWith("/api/status"));
  await page.waitForTimeout(300);
  const back = await page.evaluate(async () => {
    const from = st.trig_volts, to = from + 0.5;
    const seen = [];
    st.trig_volts = to; sendTrigLevel(to);
    const t0 = performance.now();
    while (performance.now() - t0 < 3000) { if (Math.abs(st.trig_volts - from) < 0.1) seen.push(Math.round(performance.now() - t0)); await new Promise((r) => setTimeout(r, 20)); }
    return seen.length;
  });
  t.ok(!back, "a status that left the scope before the new level does not put the old one back (" + back + " looks)");
});

add("refused", async (t, { page, po }) => {
  const why = "the scope says no to this";
  // TRLC-LINKS: REQ-DSO-180
  const tip = () => page.evaluate(() => { const e = document.getElementById("refuseTip"); return e.hidden ? "" : e.textContent; });
  const posts = [];
  await page.route("**/api/set", (r) => { posts.push(r.request().postDataJSON().control); return r.fulfill({ json: { ok: false, err: why } }); });
  await page.route("**/api/panel", (r) => { posts.push(r.request().postDataJSON().button); return r.fulfill({ json: { ok: false, err: why } }); });
  // a pulse condition is a write like any other
  await page.evaluate(() => { const e = document.getElementById("p-cond"); e.selectedIndex = 1; e.dispatchEvent(new Event("change", { bubbles: true })); });
  await t.until(async () => (await tip()) === why, "a refused pulse condition is said (" + posts + ")", 4000);
  await page.evaluate(() => { document.getElementById("refuseTip").hidden = true; });
  posts.length = 0;
  await page.click("#set50");
  await t.until(async () => (await tip()) === why, "a refused 50 % is said", 4000);
  await page.waitForTimeout(500);
  t.ok(posts.join() === "set50", "and no level of the page's own is sent in its place: " + posts);
});

add("axis", async (t, { page }) => {
  // a real scope: 1.0157 V for the 1 V/div step, an offset between divisions
  const bad = await page.evaluate(() => { frozen = true; const out = [];
    for (const [v, o] of [[1.0157 / 25, 0.35], [0.0507 / 25, 0.0123], [5.08 / 25, -3.3], [0.00203 / 25, 0.0004], [101.57 / 25, 151.2], [0.00203 / 25, 1.198], [0.2031 / 25, 0.6357]]) {
      frame.vpc1 = frame.vpc2 = v; frame.off1_v = frame.off2_v = o; view.c1 = view.c2 = true; shell.rulersOk = false; shellMarks(); shellRulers();
      for (const h of ["ruL", "ruR"]) { const H = document.getElementById(h).getBoundingClientRect(), P = document.getElementById("plotwrap").getBoundingClientRect(), S = document.getElementById("scope").getBoundingClientRect();
        const L = [...document.querySelectorAll(`#${h} > i:not([hidden])`)].map((e) => [e.textContent, e.getBoundingClientRect()]);
        const dec = new Set(L.map(([s]) => (s.split(".")[1] || "").length));
        for (const [s, r] of L) if (r.left < P.left - 0.5 || r.right > P.right + 0.5 || (h === "ruL" ? r.right > S.left : r.left < S.right)) out.push(h + " " + s + " outside");
        if (new Set(L.map(([s]) => s)).size < L.length) out.push(h + " reads alike " + L.map((x) => x[0]).join(" "));
        if (dec.size > 1) out.push(h + " mixed decimals " + L.map((x) => x[0]).join(" ")); } }
    frozen = false; return out; });
  t.ok(!bad.length, "every volt label is whole and one axis has one number of decimals: " + bad.slice(0, 6).join("; "));
});

add("sides", async (t, { page }) => {
  await statusAs(page, (j) => { j.trig_source = 0; });
  await page.waitForFunction(() => st && st.trig_source === 0 && frame, null, { timeout: 15000 });
  // TRLC-LINKS: REQ-DSO-180
  const at = () => page.evaluate(() => { redraw(); shellMarks(); const s = document.getElementById("scope").getBoundingClientRect(), o = {};
    for (const e of document.querySelectorAll("#marks > .mk:not([hidden])")) { const r = e.getBoundingClientRect(); o[e.dataset.key] = r.right <= s.left + 1 ? "L" : r.left >= s.right - 1 ? "R" : "in"; } return o; });
  let m = await at();
  t.ok(m.off1 === "L" && m.off2 === "R", "CH1's zero is marked on the left, CH2's on the right " + JSON.stringify(m));
  t.ok(m.lvl === "L", "the level of a CH1 trigger is marked on the left");
  // a level on its channel's zero: both badges are whole, beside each other
  // TRLC-LINKS: REQ-DSO-180
  const apart = await page.evaluate(() => { frozen = true; const l = st.trig_volts; st.trig_volts = 0; redraw(); shellMarks(); const r = (k) => document.querySelector(`#marks > .mk[data-key="${k}"]`).getBoundingClientRect(), a = r("lvl"), b = r("off1"); st.trig_volts = l; return { a: [a.left, a.right], b: [b.left, b.right] }; });
  t.ok(apart.a[1] <= apart.b[0] + 0.5 || apart.b[1] <= apart.a[0] + 0.5, "the level at 0 V stands beside CH1's zero, not over it " + JSON.stringify(apart));
  t.ok((await at()).lvl === "L", "still in the margin");
  await page.evaluate(() => { frozen = false; });
  await page.unroute("**/api/status");
  await statusAs(page, (j) => { j.trig_source = 1; });
  await page.waitForFunction(() => st.trig_source === 1, null, { timeout: 15000 });
  t.ok((await at()).lvl === "R", "the level of a CH2 trigger is marked on the right");
});

add("still", async (t, { page }) => {
  // the readings of the toolbar and the ticker change; what stands beside them,
  // the buttons above all, stays where it is
  const moved = await page.evaluate(() => {
    // TRLC-LINKS: REQ-DSO-180
    clearTimeout(pollTimer); pollStatus = async () => {}; frozen = false;
    // TRLC-LINKS: REQ-DSO-180
    const was = frame.seq, at = () => ["trigSum", "tbSum", "posBtn", "tposCentre", "tkZoom", "tkRate"].map((id) => [id, Math.round(document.getElementById(id).getBoundingClientRect().left)]);
    // TRLC-LINKS: REQ-DSO-180
    const put = (trigd, volts, frac, seq) => { st.running = true; st.norm = false; st.roll = false; st.single = false; st.waiting = false; frame.trigd = trigd; st.trig_volts = volts; st.trig_pos_frac = frac; frame.seq = seq; shell.recsAt = performance.now(); shellStatus(); };
    put(true, -0.385, 1, 123456); const a = at();
    put(false, 1, 0.05, 7); const b = at();
    frame.seq = was;
    return a.filter((x, i) => x[1] !== b[i][1]).map((x) => x[0]);
  });
  t.ok(!moved.length, "a reading that changes width moves nothing beside it: " + moved.join(" "));
});

add("slotsave", async (t, { page }) => {
  t.ok((await api("/api/setup", { op: "save", slot: 3 })).ok, "slot 03 holds a setup");
  const saves = [];
  page.on("request", (q) => { if (q.url().endsWith("/api/setup") && q.method() === "POST") saves.push(q.postDataJSON()); });
  await page.click("#allBtn");
  await page.selectOption("#allSlot", "3");
  await page.click("#allSave");
  await t.until(() => page.evaluate(() => { const c = document.getElementById("slotConfirm"); return !c.hidden && c.getClientRects().length > 0 && /Replace slot 03/.test(c.textContent); }), "Save in All settings asks before it replaces slot 03", 5000);
  t.ok(!saves.length, "and has written nothing: " + JSON.stringify(saves));
  await page.click("#slotConfirmYes");
  await t.until(() => saves.length === 1 && saves[0].slot === 3, "the review's Replace saves it", 5000);
});

add("packetclick", async (t, { page, po }) => {
  // traffic that changes with every capture: the list moves on while a row is pressed
  await po.ws("bus");
  const box = await page.evaluate(() => {
    frozen = true; dcfg.proto = "uart"; dcfg.result = { ok: true, proto: "uart", spans: [], text: "", bytes: [], meta: {} };
    let n = 0;
    // TRLC-LINKS: REQ-DSO-180
    window.next = () => { n++; busPk.replace ? 0 : 0; busPk.rows = Array.from({ length: 6 }, (_, i) => ({ id: n * 10 + i, key: "k" + n + i, bytes: [n & 255, i], byteErr: [], i0: 100 * i, i1: 100 * i + 50, complete: true, spans: [] })); busPk.version++; busRenderTable(); };
    // TRLC-LINKS: REQ-DSO-180
    window.zoomed = null; busZoom = (i) => { window.zoomed = busSelId = busPk.rows[i].id; busRenderedV = -1; busRenderTable(); };
    // TRLC-LINKS: REQ-DSO-180
    computeDecode = () => {}; window.next();
    const r = document.querySelector("#pkBody tr[data-i='1']").getBoundingClientRect();
    return { x: r.left + 40, y: r.top + r.height / 2 };
  });
  await page.mouse.move(box.x, box.y); await page.mouse.down();
  await page.evaluate(() => { for (let i = 0; i < 3; i++) busRenderTable(); busPk.version++; busPk.rows = [{ ...busPk.rows[0], id: 999, key: "new" }, ...busPk.rows]; busRenderTable(); });
  await page.mouse.up();
  const got = await page.evaluate(() => ({ zoomed: window.zoomed, proto: dcfg.proto, rows: [...document.querySelectorAll("#pkBody tr")].map((r) => (r.dataset.id || "") + (r.getAttribute("aria-selected") === "true" ? " selected" : "")) }));
  t.ok(got.zoomed === 11, "a click on a packet selects it although the list changed under the press: " + JSON.stringify(got));
  t.ok(got.rows.includes("11 selected"), "and shows it selected at once");
});

add("watchtext", async (t, { page }) => {
  const r = await page.evaluate(() => { frozen = true; dcfg.proto = "uart"; dcfg.watch = true; dcfg.captures = [{ seq: 1, t: Date.now(), reason: "\u201c<b>\u201d", text: "A<img src=x>B", snap: frame }]; updateCaptureList(); const e = document.querySelector("#captureList .cap"); return { text: e.textContent, tags: e.querySelectorAll("b, img").length }; });
  t.ok(!r.tags && r.text.includes("A<img src=x>B"), "a watch match shows its bytes as text, not as markup: " + JSON.stringify(r));
});

add("png", async (t, { page }) => {
  // the picture carries what gives it a scale: the axes' numbers and the badges
  const r = await page.evaluate(async () => {
    frozen = true; shellMarks();
    let href = "";
    // TRLC-LINKS: REQ-DSO-180
    HTMLAnchorElement.prototype.click = function () { href = this.href; };
    document.getElementById("ePNG").click();
    const im = new Image(); im.src = href; await im.decode();
    const c = document.createElement("canvas"); c.width = im.width; c.height = im.height;
    const g = c.getContext("2d"); g.drawImage(im, 0, 0);
    const w = document.getElementById("plotwrap").getBoundingClientRect(), k = im.width / w.width;
    // TRLC-LINKS: REQ-DSO-180
    const lit = (e) => { const b = e.getBoundingClientRect(), d = g.getImageData((b.left - w.left) * k, (b.top - w.top) * k, b.width * k, b.height * k).data; let n = 0; for (let i = 0; i < d.length; i += 4) if (d[i] + d[i + 1] + d[i + 2] > 200) n++; return n; };
    return { w: im.width, h: im.height, label: lit(document.querySelector("#ruL > i:not([hidden])")), badge: lit(document.querySelector("#marks .off")), href: href.length };
  });
  t.ok(r.label > 10 && r.badge > 50, "the PNG shows the axis' numbers and the channel badges: " + JSON.stringify(r));
});

add("autosetfail", async (t, { page }) => {
  await page.route("**/api/panel", (r) => r.fulfill({ json: { ok: false, err: "stop the stream first" } }));
  await page.click("#autoset");
  await t.until(() => page.evaluate(() => /Autoset did not finish: stop the stream first/.test(document.getElementById("toast").textContent)), "an Autoset the scope refuses says why", 5000);
  t.ok(await page.evaluate(() => !autosetBusy), "and the controls are free again");
});

add("stoppedtdiv", async (t, { page }) => {
  // stopped, the picture keeps its own time/div; the control is what the scope is set to
  // TRLC-LINKS: REQ-DSO-180
  const sel = () => page.evaluate(() => +document.getElementById("tdiv").value);
  await page.evaluate(() => { if (st.running) document.getElementById("run").click(); });
  await t.until(() => page.evaluate(() => !st.running), "stopped", 10000);
  await page.evaluate(() => { for (const id of ["tdivUp", "tdivUp"]) document.getElementById(id).click(); });
  const want = await sel();
  await t.until(() => page.evaluate((w) => st.tdiv_set_s === w, want), "the scope takes the time/div while stopped", 10000);
  await page.waitForTimeout(3000);
  t.ok((await sel()) === want, "while stopped the time/div control stays at the scope's setting: " + (await sel()) + ", set " + want);
  await page.evaluate(() => { document.getElementById("tdivDn").click(); document.getElementById("tdivDn").click(); document.getElementById("run").click(); });
});

add("badtext", async (t, { page }) => {
  await page.click("#lvlIn"); await page.keyboard.type("abc"); await page.keyboard.press("Enter");
  t.ok((await page.getAttribute("#lvlIn", "aria-invalid")) === "true", "a text that is no value is marked");
  await page.focus("#run");
  await t.until(() => page.evaluate(() => document.getElementById("lvlIn").value !== "abc"), "the field gives its value back on leaving", 8000);
  t.ok((await page.getAttribute("#lvlIn", "aria-invalid")) === null, "and is no longer marked as wrong");
});

add("nostream", async (t, { page }) => {
  // the simulated board has no gap-free stream: the capture that needs one is not offered
  await t.until(() => page.evaluate(() => capsServed && feature("streamer").ok === false), "the scope has no stream", 10000);
  const r = await page.evaluate(() => ({ off: document.getElementById("dsStart").disabled, title: document.getElementById("dsStart").title, msg: document.getElementById("dsStatus").textContent }));
  t.ok(r.off && /no gap-free stream/.test(r.title) && r.msg === r.title, "Stream + trigger is off and says why: " + JSON.stringify(r));
});

add("dockbar", async (t, { page, po }) => {
  // All settings docked leaves the plot narrower: its toolbar still fits, every tool in reach
  for (const vp of [{ width: 1600, height: 960 }, { width: 1320, height: 800 }]) {
    await page.setViewportSize(vp);
    for (const id of ["scope", "bus", "spectrum", "measure", "compare"]) {
      await po.ws(id);
      const r = await page.evaluate(async () => {
        allToggle(true); goHome(); { const w = (view.win.b - view.win.a) * 0.35; view.win.a += w; view.win.b -= w; } shellStatus();
        await new Promise((r) => setTimeout(r, 400));
        const bar = document.getElementById("bar"), d = document.getElementById("display"), end = d.getBoundingClientRect().right;
        const kids = [...bar.querySelectorAll("button, #tbSum, #trigChip")].filter((e) => e.getClientRects().length);
        const out = kids.filter((e) => e.getBoundingClientRect().right > end + 1).map((e) => e.id || e.textContent);
        const boxes = kids.map((e) => [e.id || e.textContent, e.getBoundingClientRect()]).sort((a, b) => a[1].left - b[1].left);
        // TRLC-LINKS: REQ-DSO-180
        const hit = (p, q) => p.left < q.right - 1 && q.left < p.right - 1 && p.top < q.bottom - 1 && q.top < p.bottom - 1;
        const over = boxes.filter(([, b], i) => boxes.some(([, c], k) => k > i && hit(b, c)) || b.bottom > bar.getBoundingClientRect().bottom).map(([n]) => n);
        const cut = document.getElementById("tbSum"), spill = cut.scrollWidth > cut.clientWidth + 1 && getComputedStyle(cut).overflowX === "visible";
        d.scrollLeft = 200;
        const moved = d.scrollLeft; d.scrollLeft = 0;
        return { w: Math.round(d.clientWidth), out, over, spill, moved };
      });
      t.ok(!r.out.length && !r.over.length && !r.spill && !r.moved, vp.width + " " + id + ": the toolbar fits beside All settings: " + JSON.stringify(r));
    }
  }
});

add("maskslow", async (t, { page, po }) => {
  // a status asked for before the mask was installed answers seconds later: the mask stays
  await po.ws("measure");
  let asked = 0;
  await page.route("**/api/status*", async (r) => { const re = await r.fetch(); asked++; await new Promise((ok) => setTimeout(ok, 6000)); await r.fulfill({ response: re }); });
  await t.until(() => asked > 0, "a status is on its way", 10000);
  const kept = await page.evaluate(async () => {
    st.mask_gen = 1; const n = 64;
    zm.mask = { lo: new Array(n).fill(1), hi: new Array(n).fill(2), win: n, gen: 2, genAt: Date.now() };
    await new Promise((r) => setTimeout(r, 4500));
    return !!zm.mask;
  });
  t.ok(kept, "a late status does not take the mask just built away");
  await page.unroute("**/api/status*");
  await t.until(() => page.evaluate(() => !zm.mask), "a status asked for since, without the mask, does", 20000);
});

add("armlate", async (t, { page, po }) => {
  // the arm gets no answer within the page's 20 s and the operator cancels it:
  // the disarm follows, and the arm that reaches the scope after it, late, is
  // taken back
  // TRLC-LINKS: REQ-DSO-180
  const mode = async () => (await (await fetch(URL + "/api/status")).json()).serial_mode || 0;
  await po.ws("bus");
  await po.waitFor(() => !busDetecting, null, 20000);
  await po.setSelect("decProto", "uart");
  await page.evaluate(() => { const e = document.getElementById("stBytes"); e.value = "55"; e.dispatchEvent(new Event("change", { bubbles: true })); });
  // both presses are made in the page, the second as the arm goes out: a click
  // from here can take a busy browser longer than the 20 s the arm is given,
  // and would then be a new arm. The link is held to be up: a lost one is
  // another case (what is pressed then is not sent).
  await page.evaluate(() => {
    const was = window.fetch;
    window.armSent = [];
    setInterval(() => { shell.failAt = 0; }, 200);
    // TRLC-LINKS: REQ-DSO-180
    window.fetch = function (u, o) {
      const b = u === "/api/set" && o && o.body ? JSON.parse(o.body) : {};
      if (b.control !== "serialmode") return was.apply(this, arguments);
      armSent.push(b.value);
      if (b.value !== 1 || window.armLate) return was.apply(this, arguments);
      window.armLate = b; // on its way: no answer before its time is up
      setTimeout(() => document.getElementById("stArm").click(), 300);
      return new Promise((_, no) => o.signal.addEventListener("abort", () => no(o.signal.reason)));
    };
    document.getElementById("stArm").click();
  });
  // TRLC-LINKS: REQ-DSO-180
  const sent = () => page.evaluate(() => armSent.join());
  await t.until(() => page.evaluate(() => window.armLate), "the arm is sent", 30000);
  await t.until(async () => (await sent()) === "1,0", "the cancel reaches the scope though the arm got no answer", 40000);
  t.ok((await sent()) === "1,0", "one arm, one disarm: " + await sent());
  await t.until(async () => !(await page.evaluate(() => stArmed())), "the page shows it off", 5000);
  const late = await page.evaluate(() => window.armLate);
  await api("/api/set", late); // the arm arrives after all
  t.ok(await mode() === 1, "the late arm has armed the scope");
  await t.until(async () => (await mode()) === 0, "and is taken back", 15000);
  t.ok((await sent()) === "1,0,0", "with one more disarm and no arm: " + await sent());
  // one armed at the scope itself with another match is left alone, and shown
  await api("/api/serial", { ...(await (await fetch(URL + "/api/serial")).json()).params, bytes: [0x66] });
  await api("/api/set", { control: "serialmode", value: 1 });
  await t.until(() => page.evaluate(() => stArmed()), "a trigger armed at the scope shows as armed", 15000);
  await page.waitForTimeout(3000);
  t.ok(await mode() === 1, "and stays");
  await api("/api/set", { control: "serialmode", value: 0 });
});

add("bodeslow", async (t, { page }) => {
  // the scope answers Bode's Arm after 6 s: the statuses read meanwhile still have the old state
  await page.route("**/api/set", async (r) => { await new Promise((ok) => setTimeout(ok, 6000)); await r.continue(); });
  const seen = await page.evaluate(async () => {
    const b = document.getElementById("bodeArm"), out = [];
    b.click();
    const asked = statusAsked, t0 = performance.now();
    while (performance.now() - t0 < 5000 || (statusAsked === asked && performance.now() - t0 < 60000)) { await new Promise((r) => setTimeout(r, 100)); out.push(b.textContent); }
    return [...new Set(out)].join();
  });
  t.ok(seen === "Stop", "Bode's Arm stays as pressed until the scope has answered: " + seen);
  await t.until(() => page.evaluate(() => st.bode_mode > 0), "the scope is armed", 15000);
  await page.unroute("**/api/set");
  await api("/api/set", { control: "bodemode", value: 0, lo: 0, hi: 1 });
  await t.until(() => page.evaluate(() => document.getElementById("bodeArm").textContent === "Arm"), "and disarmed at the scope it shows so", 10000);
});

add("autosethang", async (t, { page }) => {
  // the scope goes while the page waits for its AUTO: the controls come free
  await page.route("**/api/status", () => {});
  await page.click("#autoset");
  await t.until(() => page.evaluate(() => !autosetBusy && /Autoset did not finish/.test(document.getElementById("toast").textContent)), "an Autoset whose status never comes ends and says so", 15000);
});

add("capshang", async (t, { page }) => {
  // the capabilities are asked for as the scope goes: they are asked for again
  let n = 0;
  await page.route("**/api/caps", (r) => (n++ === 0 ? undefined : r.continue()));
  await page.evaluate(() => { capsGenSeen = undefined; });
  await t.until(() => n >= 2, "the capabilities are asked for again after a request that was never answered", 25000);
  await t.until(() => page.evaluate(() => capsGenSeen !== undefined), "and taken", 10000);
});

add("sheetorder", async (t, { page }) => {
  // the scope's own rows and SOUND's settings: the first write is slow on its way
  for (const [path, set, val] of [["/api/sheets/set", (v) => sheetSet("view.peaks", v), (b) => b.value], ["/api/sound", (v) => sndSet({ a4: v }), (b) => b.settings && b.settings.a4]]) {
    const seen = [];
    let n = 0;
    await page.route("**" + path, async (route) => {
      if (route.request().method() !== "POST") return route.continue();
      const v = val(route.request().postDataJSON());
      if (n++ === 0) await new Promise((r) => setTimeout(r, 1500));
      seen.push(v);
      await route.fulfill({ json: { ok: true } });
    });
    for (const v of [441, 442, 443]) await page.evaluate(`(${set})(${v}); 0`);
    await t.until(() => seen.length >= 2, path + ": the settings are sent", 8000);
    await page.waitForTimeout(600);
    t.ok(seen.join() === "441,443", path + ": the last of quick settings is the last the scope gets: " + seen);
    await page.unroute("**" + path);
  }
});

add("heldview", async (t, { page }) => {
  // a held picture keeps the magnification and inversion it was taken with
  // TRLC-LINKS: REQ-DSO-180
  const look = () => page.evaluate(() => { shell.rulersOk = false; redraw(); shellMarks(); shellRulers(); return JSON.stringify([chanZoom(1), chanInv(1), [...document.querySelectorAll("#ruL > i:not([hidden])")].map((e) => e.textContent)]); });
  await page.click("#freeze");
  const was = await look();
  await statusAs(page, (j) => { j.zoom1 = 5; j.inv1 = true; });
  await page.waitForFunction(() => st.zoom1 === 5 && st.inv1, null, { timeout: 15000 });
  const now = await look();
  t.ok(now === was, "a frozen picture is drawn as it was taken: " + was + " then " + now);
  await page.click("#freeze");
  await t.until(() => page.evaluate(() => chanZoom(1) === 5 && chanInv(1)), "the live one as the scope is set", 5000);
});

add("deepzoom", async (t, { page }) => {
  const bad = await page.evaluate(() => { frozen = true; view.c1 = true; const out = [];
    for (const h of [1, 0.5, 0.2, 0.11, 0.05, 0.013, 0.004]) for (const at of [0.1, 0.431, 0.8]) {
      view.vwin.a = at; view.vwin.b = Math.min(1, at + h); if (h === 1) view.vwin.a = 0;
      shell.rulersOk = false; redraw(); shellMarks(); shellRulers();
      const L = [...document.querySelectorAll("#ruL > i:not([hidden])")].map((e) => e.textContent);
      if (L.length < 1 || new Set(L).size < L.length || gridSubV() * DIVY * (view.vwin.b - view.vwin.a) < 1.99) out.push(h + "@" + at + ": " + L.join(" "));
    }
    view.vwin.a = 0; view.vwin.b = 1; frozen = false; redraw(); return out; });
  t.ok(!bad.length, "however far the voltage is zoomed the axis has labels that differ: " + bad.join("; "));
});

add("units", async (t, { page }) => {
  const r = await page.evaluate(() => ["3K", "3k", "200 mV", "1.5V", "-0.3", "200mV/div", "2 kHz", "3 foo", "3Q"].map(parseSI));
  t.ok(JSON.stringify(r) === JSON.stringify([3000, 3000, 0.2, 1.5, -0.3, 0.2, 2000, null, null]), "a prefix is read in either case, and a text that is no unit is no value: " + JSON.stringify(r));
});

add("updated", async (t, { page }) => {
  // the scope comes back with other software: this page's scripts are the old ones
  t.ok(await page.isHidden("#updBar"), "the page of the scope's own software says nothing");
  await statusAs(page, (j) => { j.version = "9.9<img src=x>"; });
  await t.until(() => page.isVisible("#updBar"), "a scope that was updated is said, with a way to load its page", 8000);
  t.ok(await page.evaluate(() => !document.querySelector("#line img, #updBar img")), "the version is text");
  await page.evaluate(() => { window.oldPage = true; });
  await Promise.all([page.waitForEvent("load", { timeout: 60000 }), page.click("#updBar")]);
  await page.waitForFunction(() => typeof st !== "undefined" && st && frame, null, { timeout: 60000 });
  t.ok(await page.evaluate(() => !window.oldPage && /^9\.9/.test(st.version) && document.getElementById("updBar").hidden), "pressing it loads the page again, which is then the scope's own");
});

run(async (t) => {
  for (const [name, fn] of cases) {
    if (only.length && !only.includes(name)) continue;
    console.log("-- " + name);
    const o = await openScope(URL, { viewport: { width: 1600, height: 960 } });
    t.browser = o.browser;
    await o.page.waitForFunction(() => st && frame, null, { timeout: 60000 }); // a case starts on a live picture
    try { await fn(t, o); } catch (e) { t.ok(false, name + " threw: " + (e && e.message)); }
    await o.page.unrouteAll({ behavior: "ignoreErrors" });
    await o.close();
    t.browser = null;
  }
});
