// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_touch.js — the drawers of a scope with the touch layout (caps.ui.drawers)
// in the All settings column, in place of the page's own list: the drawers,
// names, choices, values and reasons of the scope's screen, which the scope
// sends (GET /api/drawers) and the page writes as they are. Every use of a
// control is one call to the scope (POST), answered with the drawers after it.
// Undo here takes back what this page changed, never what was done at the
// scope. Classic script; shares app.js globals.
"use strict";

const touch = { d: null, ref: 0, rows: new Map(), shape: "", chain: Promise.resolve(), calls: 0, timer: 0, turn: null };

// touchOn reports a scope whose drawers the page shows.
// TRLC-LINKS: REQ-DSO-418
function touchOn() { return !!(caps && caps.ui && caps.ui.drawers); }

// touchKey names a control: its place and its row.
// TRLC-LINKS: REQ-DSO-418
function touchKey(d, p, c) { return [d.id, p + 1, c.slot, c.row || ""].join("/"); }

// touchEl makes an element of a class with a text.
// TRLC-LINKS: REQ-DSO-418
function touchEl(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  if (tag === "button") e.type = "button";
  return e;
}

// touchOpen puts the drawers in the column.
// TRLC-LINKS: REQ-DSO-418
function touchOpen() {
  if (!$("touchList")) {
    const bar = touchEl("div"), busy = touchEl("div", "info o"), list = touchEl("div");
    bar.id = "touchBar"; busy.id = "touchBusy"; list.id = "touchList"; busy.hidden = true;
    for (const [id, name, op] of [["touchUndo", "Undo", "undo"], ["touchRedo", "Redo", "redo"]]) {
      const b = touchEl("button", "btn", name);
      b.id = id; b.disabled = true;
      // TRLC-LINKS: REQ-DSO-418
      b.onclick = () => touchCall({ op, n: 1 });
      bar.append(b);
    }
    $("allFilter").after(bar, busy);
    $("allList").after(list);
  }
  $("allList").hidden = true;
  for (const id of ["touchBar", "touchList"]) $(id).hidden = false;
  $("allSub").textContent = "as on the scope";
  touchPoll();
}

// touchShut gives the column back to the page's own list.
// TRLC-LINKS: REQ-DSO-418
function touchShut() {
  if (!$("touchList")) return;
  for (const id of ["touchBar", "touchBusy", "touchList"]) $(id).hidden = true;
  $("allList").hidden = false;
  $("allSub").textContent = "every setting, grouped";
}

// touchPoll reads the drawers once a second while they show.
// TRLC-LINKS: REQ-DSO-418
async function touchPoll() {
  clearTimeout(touch.timer);
  if (!touchOn() || $("allcol").hidden) return;
  const calls = touch.calls;
  try {
    const r = await fetch("/api/drawers?reference=" + touch.ref, within(STATUS_WAIT_MS));
    const d = r.ok ? await r.json() : null;
    if (d && calls === touch.calls) touchShow(d); // older than a call since: dropped
  } catch (e) { /* the next poll tries again */ }
  clearTimeout(touch.timer);
  touch.timer = setTimeout(touchPoll, touch.d && touch.d.busy ? 300 : 1000);
}

// touchCall has the scope do one thing, after those asked before it.
// TRLC-LINKS: REQ-DSO-418
function touchCall(call) {
  touch.calls++;
  touch.chain = touch.chain.then(async () => {
    if (touch.turn === call) touch.turn = null; // it goes now: later turns are another call
    let r = null;
    try {
      r = await (await fetch("/api/drawers", { ...within(WRITE_WAIT_MS), method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(Object.assign({ reference: touch.ref }, call)) })).json();
    } catch (e) { toast("No answer from the scope: nothing is known to have changed.", "warn"); }
    if (r && !r.ok) toast(r.error, "warn");
    else if (r && r.notice) toast(scopeText(r.notice));
    touch.calls++;
    if (r && r.drawers) touchShow(r, call);
    kickStatus();
    touchPoll();
    return r;
  });
  return touch.chain;
}

// touchTurn steps a control. Steps asked while an earlier call is on its way
// go as one.
// TRLC-LINKS: REQ-DSO-418
function touchTurn(at, n) {
  const t = touch.turn;
  if (t && t.drawer === at.drawer && t.page === at.page && t.slot === at.slot && t.row === at.row) { t.n += n; return; }
  touch.turn = Object.assign({ op: "step", n }, at);
  touchCall(touch.turn);
}

// touchShow writes the drawers. What did not change is left as it is, and so
// is a field somebody types in, unless the call was the field's own.
// TRLC-LINKS: REQ-DSO-418
function touchShow(d, call) {
  touch.d = d;
  const list = $("touchList");
  if (!list) return;
  const shape = JSON.stringify(d.drawers.map((x) => [x.id, x.title, x.colour, x.pages.map((p, i) => [p.name, p.controls.map((c) => touchKey(x, i, c))])]));
  const focus = document.activeElement && document.activeElement.dataset ? document.activeElement.dataset.tf : "";
  if (shape !== touch.shape) {
    const shut = new Set([...list.querySelectorAll(".td")].filter((s) => s.querySelector(".agb").dataset.shut).map((s) => s.dataset.drawer));
    const old = touch.rows;
    touch.rows = new Map(); touch.shape = shape;
    list.replaceChildren(...d.drawers.map((x) => touchDrawer(x, shut.has(x.id), old)));
  }
  for (const x of d.drawers) {
    x.pages.forEach((p, i) => { for (const c of p.controls) touchRow(x, i, c, call); });
  }
  touchSteps(d);
  touchFilter();
  if (focus && (!document.activeElement || document.activeElement === document.body)) {
    const e = [...$("allpane").querySelectorAll("[data-tf]")].find((b) => b.dataset.tf === focus);
    if (e) e.focus({ preventScroll: true });
  }
}

// touchDrawer makes one drawer's group with empty rows; a row there was
// before is used again.
// TRLC-LINKS: REQ-DSO-418
function touchDrawer(x, shut, old) {
  const sec = touchEl("section", "ag td"), head = touchEl("button", "agh"), box = touchEl("div", "agb");
  sec.dataset.drawer = x.id;
  if (/^[a-z0-9-]+$/.test(x.colour)) sec.style.setProperty("--td", `var(--${x.colour}, var(--edge))`);
  const mark = touchEl("span"), count = touchEl("span", "agn");
  head.append(mark, touchEl("span", "", x.title), count);
  if (shut) box.dataset.shut = "1";
  // TRLC-LINKS: REQ-DSO-418
  head.onclick = () => { if (box.hidden) delete box.dataset.shut; else box.dataset.shut = "1"; touchFilter(); };
  x.pages.forEach((p, i) => {
    if (p.name) box.append(touchEl("div", "tpage", p.name));
    for (const c of p.controls) {
      const k = touchKey(x, i, c), was = old.get(k), r = was || { el: touchEl("div", "tr"), was: "" };
      r.el.dataset.key = k; r.el.dataset.row = c.row || "";
      touch.rows.set(k, r);
      box.append(r.el);
    }
  });
  sec.append(head, box);
  return sec;
}

// touchRow writes one control into its row when it is another than before.
// TRLC-LINKS: REQ-DSO-418
function touchRow(x, i, c, call) {
  const k = touchKey(x, i, c), r = touch.rows.get(k), now = JSON.stringify(c);
  if (r.was === now) return;
  const f = document.activeElement, mine = call && k === [call.drawer, call.page, call.slot, call.row].join("/");
  if (f && f.tagName === "INPUT" && r.el.contains(f) && f.value !== f.dataset.shown && !mine) return;
  r.was = now;
  r.el.dataset.text = [c.label, x.title, (c.options || []).join(" "), c.row].join(" ").toLowerCase();
  r.el.classList.toggle("off", !!c.off);
  const parts = [];
  if (c.label) parts.push(touchEl("span", "tl", c.label));
  if (c.kind !== "text") {
    const box = touchEl("span", "tc");
    box.append(...touchControl({ drawer: x.id, page: i + 1, slot: c.slot, row: c.row }, k, c));
    parts.push(box);
  }
  if (c.off) parts.push(touchEl("span", "tw", c.off));
  r.el.replaceChildren(...parts);
}

// touchControl makes what a control is worked with.
// TRLC-LINKS: REQ-DSO-418
function touchControl(at, k, c) {
  const off = !!c.off, name = c.label || "";
  // TRLC-LINKS: REQ-DSO-418
  const button = (text, cls, id, use) => {
    const b = touchEl("button", cls, text);
    b.dataset.tf = k + "#" + id; b.disabled = off; b.onclick = use;
    return b;
  };
  // TRLC-LINKS: REQ-DSO-418
  const value = () => {
    const v = touchEl("span", "tv" + (c.none ? " none" : c.stale ? " old" : ""), c.text);
    if (c.stale) v.title = "Of an earlier record";
    return v;
  };
  const choose = at.row === "hd.reference" ? (n) => { touch.ref = n - 1; touch.calls++; touchPoll(); }
    : at.row === "hd.channel" ? (n) => touchGo("readings." + n)
      : (n) => touchCall(Object.assign({ op: "choose", n }, at));
  switch (c.kind) {
    case "stepper": {
      // TRLC-LINKS: REQ-DSO-418
      const step = (text, n, word) => {
        const b = button(text, "btn tq", word, () => touchTurn(at, n));
        b.setAttribute("aria-label", name + ", " + word); b.title = word;
        return b;
      };
      return [step("−", -1, "less"), c.typed ? touchField(at, k, c) : value(), step("+", 1, "more")];
    }
    case "bytes": return [touchField(at, k, c)];
    case "choice": return c.options.map((o, n) => {
      const b = button(o, "btn" + (c.on === n + 1 ? " on" : ""), n, () => choose(n + 1));
      b.setAttribute("aria-pressed", String(c.on === n + 1)); b.setAttribute("aria-label", name + ": " + o);
      return b;
    });
    case "list": {
      const s = touchEl("select");
      s.append(...c.options.map((o, n) => new Option(o, String(n + 1), false, c.on === n + 1)));
      if (!c.on) s.selectedIndex = -1;
      s.disabled = off; s.dataset.tf = k; s.setAttribute("aria-label", name);
      // TRLC-LINKS: REQ-DSO-418
      s.onchange = () => { const n = s.selectedIndex + 1; touch.rows.get(k).was = ""; choose(n); }; // a refusal shows the old one again
      return [s];
    }
    case "switch": {
      const b = button(c.on ? "On" : "Off", "btn" + (c.on ? " on" : ""), "switch", () => choose(c.on ? 0 : 1));
      b.setAttribute("role", "switch"); b.setAttribute("aria-checked", String(!!c.on)); b.setAttribute("aria-label", name);
      return c.text ? [value(), b] : [b];
    }
    case "action": case "remove": return c.options.filter((o) => o).map((o) => {
      const n = c.options.indexOf(o), b = button(o, "btn" + (c.kind === "remove" ? " danger" : ""), n, () => touchCall(Object.assign({ op: "press", n: n + 1 }, at)));
      if (name) b.setAttribute("aria-label", name + ": " + o);
      return b;
    });
    case "link": {
      const b = button("Open", "btn", "open", () => touchGo(c.to));
      b.setAttribute("aria-label", "Open " + name);
      return [b];
    }
    case "gauge": {
      if (c.none) return [value()];
      const g = touchEl("span", "tg"), fill = touchEl("i");
      fill.style.width = Math.round(100 * Math.max(0, Math.min(1, c.part || 0))) + "%";
      g.setAttribute("aria-hidden", "true"); g.append(fill);
      return [g, value()];
    }
  }
  return c.text ? [value()] : [];
}

// touchField is a value that can be typed: Enter or leaving it sets it, Escape
// gives the scope's back.
// TRLC-LINKS: REQ-DSO-418
function touchField(at, k, c) {
  const f = touchEl("input", "tv");
  f.type = "text"; f.autocomplete = "off"; f.spellcheck = false;
  f.value = f.dataset.shown = c.text || ""; f.disabled = !!c.off; f.dataset.tf = k + "#field";
  f.style.width = `calc(${Math.max(8, f.value.length + 2)}ch + ${(f.value.length * 0.13).toFixed(2)}em + 14px)`;
  f.setAttribute("aria-label", c.label);
  // TRLC-LINKS: REQ-DSO-418
  const send = () => {
    if (f.value === f.dataset.shown) return;
    const text = f.value;
    f.dataset.shown = text; touch.rows.get(k).was = "";
    touchCall(Object.assign({ op: "text", text }, at));
  };
  f.onblur = send;
  // TRLC-LINKS: REQ-DSO-418
  f.onkeydown = (ev) => {
    if (ev.key === "Enter") { ev.preventDefault(); send(); }
    if (ev.key === "Escape" && f.value !== f.dataset.shown) { ev.stopPropagation(); f.value = f.dataset.shown; f.select(); }
  };
  return f;
}

// touchGo opens a drawer's group and brings it into view.
// TRLC-LINKS: REQ-DSO-418
function touchGo(id) {
  const sec = [...$("touchList").children].find((s) => s.dataset.drawer === id);
  if (!sec) return;
  $("allFilter").value = "";
  delete sec.querySelector(".agb").dataset.shut;
  touchFilter();
  sec.scrollIntoView({ block: "start" });
  flash(sec);
  sec.querySelector(".agh").focus({ preventScroll: true });
}

// touchSteps writes Undo, Redo and the steps in the Undo drawer.
// TRLC-LINKS: REQ-DSO-418
function touchSteps(d) {
  for (const [id, word, l] of [["touchUndo", "Undo", d.done], ["touchRedo", "Redo", d.undone]]) {
    const b = $(id);
    b.disabled = !l.length;
    b.title = l.length ? word + " " + l[0].name : "Nothing to " + word.toLowerCase();
    b.setAttribute("aria-label", b.title);
  }
  $("touchBusy").hidden = !d.busy; $("touchBusy").textContent = d.busy || "";
  const sec = [...$("touchList").children].find((s) => s.dataset.drawer === "undo");
  if (!sec) return;
  const box = sec.querySelector(".agb"), now = JSON.stringify([d.done, d.undone]);
  if (box.dataset.steps === now) return;
  box.dataset.steps = now;
  // TRLC-LINKS: REQ-DSO-418
  const lines = (l, op, word) => l.map((x, i) => {
    const b = touchEl("button", "btn flat tstep");
    b.append(touchEl("span", "", x.name));
    if (x.from || x.to) b.append(touchEl("span", "tv", (x.from || "—") + " →"), touchEl("span", "tv", x.to || "—"));
    b.dataset.tf = op + i; b.dataset.op = op; b.title = word + (i ? " this and the " + (i === 1 ? "one" : i) + " after it" : " this");
    // TRLC-LINKS: REQ-DSO-418
    b.onclick = () => touchCall({ op, n: i + 1 });
    return b;
  });
  const parts = [touchEl("div", "tpage", "What this page changed; the scope's own steps are on its screen")];
  if (d.undone.length) parts.push(touchEl("div", "tpage", "Undone"), ...lines(d.undone, "redo", "Do again").reverse());
  if (d.done.length) parts.push(touchEl("div", "tpage", "Done"), ...lines(d.done, "undo", "Undo"));
  if (parts.length === 1) parts.push(touchEl("div", "tpage", "Nothing yet"));
  box.replaceChildren(...parts);
}

// touchFilter shows the rows that have every word typed, and all without one.
// A group its reader shut stays shut until a word is found in it.
// TRLC-LINKS: REQ-DSO-418
function touchFilter() {
  const words = $("allFilter").value.toLowerCase().split(/\s+/).filter(Boolean);
  let shown = 0;
  for (const sec of $("touchList").children) {
    const box = sec.querySelector(".agb"), head = sec.querySelector(".agh"), rows = [...box.querySelectorAll(".tr")];
    let n = 0;
    for (const r of rows) {
      const hit = words.every((w) => (r.dataset.text || "").includes(w));
      if (r.hidden !== !hit) r.hidden = !hit;
      if (hit) n++;
    }
    for (const p of box.querySelectorAll(".tpage")) p.hidden = words.length > 0;
    const undo = sec.dataset.drawer === "undo", hide = words.length > 0 && !n && !(undo && words.every((w) => "undo redo".includes(w)));
    sec.hidden = hide;
    box.hidden = !words.length && !!box.dataset.shut;
    head.setAttribute("aria-expanded", String(!box.hidden));
    head.firstChild.textContent = box.hidden ? "▸" : "▾";
    head.lastChild.textContent = undo ? "" : words.length ? n + " found" : String(rows.length);
    shown += hide ? 0 : 1;
  }
  $("allNone").hidden = shown > 0 || !words.length;
  if (!$("allNone").hidden) $("allNone").textContent = 'No setting matches "' + $("allFilter").value.trim() + '". Try a shorter word: trig, coupling, decode, cursor.';
}

// A scope that has, or no longer has, the touch layout changes an open column.
// Many channels' lists make the page's bars fuller (touch.css).
CAPS_HOOKS.push(() => { document.body.classList.toggle("many", $("strip").classList.contains("is-n")); if (!$("allcol").hidden) allToggle(true); });
