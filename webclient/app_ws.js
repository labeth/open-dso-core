// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_ws.js — task workspaces (ADR-TASK-WORKSPACES): SCOPE, BUS, SPECTRUM,
// MEASURE, COMPARE and SOUND over the fixed acquisition strip. One
// instrument: every setting is shared; only the screen view is remembered per
// workspace. Each workspace is the tall plot (#display) with an optional
// lower panel on the left and an inspector column of panels on the right
// (open-dso docs/ux design-system.md, REQ-DSO-308). Owns the layout, the
// contextual editors that open at the top of the inspector, workspace
// switching and "again", the keyboard and the help sheet. Classic script;
// shares app.js globals.
"use strict";

const WSDEF = [
  { id: "scope", name: "SCOPE", alt: "Alt+1", view: "YT",
    blurb: "The plot with its trigger, vertical and acquisition settings and both channels' measurements.",
    again: "Y-T ⇄ X-Y" },
  { id: "bus", name: "BUS", alt: "Alt+2", view: "YT",
    blurb: "Decode a bus, read its packets and trigger on bytes. Opening BUS sends nothing to the scope: Auto-detect is a separate action.",
    again: "choose a view: packets, eye diagram, stream or visual" },
  { id: "spectrum", name: "SPECTRUM", alt: "Alt+3", view: "FFT",
    blurb: "A large FFT with a peak table, harmonics and THD beside a small time trace.",
    again: "choose a view: FFT, waterfall or Bode" },
  { id: "measure", name: "MEASURE", alt: "Alt+4", view: "YT",
    blurb: "Every measurement on both channels with statistics, cursors, the mask test, acquisition, super-resolution and precision.",
    again: "statistics ⇄ all values" },
  { id: "compare", name: "COMPARE", alt: "Alt+5", view: "YT",
    blurb: "References A and B, math and the mask against the live trace, with a live difference readout.",
    again: "review a master (average, REF A, mask, test); Start is a separate press" },
  { id: "sound", name: "SOUND", alt: "Alt+6", view: "SOUND",
    blurb: "Listen to the probe, level meters, a tuner with V/oct tracking, envelope, modulation, the audio spectrum and input against output, from the gap-free audio stream (triggered captures pause while it runs).",
    again: "cycle → envelope → modulation → spectrum → A/B" },
];
const WSBY = Object.fromEntries(WSDEF.map((w) => [w.id, w]));

// Layouts. left: the column under the header — the plot ("display") or a
// pane, one growing item and the others at a pixel size behind a gutter;
// side: the inspector panels in order (natural height, the column scrolls);
// view: the view chooser the plot's toolbar shows; collapsed: panels shut by
// default.
const WS_LAYOUT = {
  scope: { left: [{ display: true, grow: true }], side: ["p-quick", "p-trig", "p-vert", "p-acq"], view: "scopeViewWrap" },
  bus: { left: [{ display: true, grow: true }, { pane: "p-packets", size: 262, min: 90 }], side: ["p-decoder", "p-packet", "p-match"], view: "busViewWrap" },
  spectrum: { left: [{ display: true, grow: true }, { pane: "p-time", size: 172, min: 90 }], side: ["p-peaks", "p-tone", "p-readout"], view: "specViewWrap" },
  measure: { left: [{ display: true, grow: true }, { pane: "p-stats", size: 174, min: 90 }], side: ["p-cursors", "p-mctl", "p-acq", "p-mask", "p-sr", "p-prec"], view: "measViewWrap", collapsed: ["p-sr", "p-prec"] },
  compare: { left: [{ display: true, grow: true }, { pane: "p-diff", size: 126, min: 80 }], side: ["p-refs", "p-math", "p-mask", "p-masterp"], view: "cmpViewWrap" },
  sound: { left: [{ pane: "p-snd-listen", size: 160, min: 110 }, { pane: "p-snd-view", grow: true }, { pane: "p-snd-ctx", size: 150, min: 70 }], side: ["p-snd-na", "p-snd-tuner", "p-snd-meters", "p-snd-read"] },
};
// EDITORS are the contextual panels that open at the top of the inspector.
const EDITORS = ["p-horiz", "p-setups", "p-export", "p-master"];
// PGAP is the gap between columns and panels; MIN_PLOT_W the narrowest the
// left column gets beside All settings.
const PGAP = 5, MIN_PLOT_W = 560;

// The per-workspace screen view and sub-views. Only the view is per workspace:
// the instrument (and its settings) is one.
const WSV = { scope: "YT", bus: "YT", spectrum: "FFT", measure: "YT", compare: "YT", sound: "SOUND" };
const ws = { cur: null, built: {}, lay: {}, maxed: {}, busView: "packets", measView: "stats", flashT: 0, editor: null, editorBack: null };
// Workspace modules (app_bus.js, app_spectrum.js…) register enter/leave/view
// hooks here; setWs and setWsView call them in order. WS_TICKS run once per
// rendered frame (scheduleRender) and must stay cheap.
const WS_HOOKS = [], WS_TICKS = [];
// TRLC-LINKS: REQ-DSO-219
function wsTick(now) { for (const f of WS_TICKS) f(now); }

// ---- layout -----------------------------------------------------------------------
// wsBuild makes a workspace's two columns once: the left column's slots and
// gutters, and the inspector.
// TRLC-LINKS: REQ-DSO-308, REQ-DSO-219
function wsBuild(id) {
  if (ws.built[id]) return;
  const L = WS_LAYOUT[id], root = $("ws-" + id);
  const wl = document.createElement("div");
  wl.className = "wl";
  const items = L.left.map((it) => Object.assign({ def: it.size }, it));
  items.forEach((it, i) => {
    if (i) wl.appendChild(makeGutter(id, items, i));
    const slot = document.createElement("div");
    slot.className = "slot" + (it.grow ? " grow" : " lower");
    if (it.pane) slot.dataset.pane = it.pane; else slot.dataset.display = "1";
    it.el = slot;
    wl.appendChild(slot);
  });
  const insp = document.createElement("div");
  insp.className = "insp";
  insp.setAttribute("role", "region");
  insp.setAttribute("aria-label", "Inspector");
  root.append(wl, insp);
  root.classList.toggle("no-insp", !L.side.length);
  ws.lay[id] = { items, wl, insp };
  for (const p of L.collapsed || []) setCollapsed($(p), true);
  ws.built[id] = true;
}

// sizeLeft writes each left-column slot's flex from its size (a pane keeps its
// size across workspace changes: REQ-DSO-308).
// TRLC-LINKS: REQ-DSO-308
function sizeLeft(id) {
  const lay = ws.lay[id];
  if (!lay) return;
  const m = ws.maxed[id];
  for (const it of lay.items) {
    const pane = it.pane && $(it.pane), shut = !!(pane && pane.classList.contains("is-collapsed"));
    const away = !!m && (m === "plot" ? !!it.pane : it.pane !== m);
    it.el.style.display = away ? "none" : "";
    it.el.classList.toggle("is-collapsed", shut);
    it.el.style.flex = it.grow || (m && m === it.pane) ? "1 1 0px" : shut ? "0 0 auto" : "0 0 " + Math.round(Math.max(it.min || 60, it.size)) + "px";
  }
  for (const g of lay.wl.querySelectorAll(":scope > .gut")) g.style.display = m ? "none" : "";
}

// lowerRoom gives a lower panel at least frac of the column while room is
// true (BUS's eye and Visual views) and its own size back after.
// TRLC-LINKS: REQ-DSO-308
function lowerRoom(paneId, room, frac) {
  const id = wsOfPane(paneId), lay = id && ws.lay[id];
  const it = lay && lay.items.find((x) => x.pane === paneId);
  if (!it) return;
  if (room) {
    const col = lay.wl.getBoundingClientRect().height;
    if (it.sizeBefore === undefined) it.sizeBefore = it.size;
    it.size = Math.max(it.size, Math.round(col * (frac || 0.55)));
  } else if (it.sizeBefore !== undefined) { it.size = it.sizeBefore; delete it.sizeBefore; }
  sizeLeft(id);
}

// makeGutter is the separator above left item i: drag, arrows or Home/Enter
// (reset) resize the lower panel; the plot takes the rest.
// TRLC-LINKS: REQ-DSO-308, REQ-DSO-317
function makeGutter(id, items, i) {
  const g = document.createElement("div");
  g.className = "gut";
  g.tabIndex = 0;
  g.setAttribute("role", "separator");
  g.setAttribute("aria-orientation", "horizontal");
  g.setAttribute("aria-label", "Resize the panel below the plot");
  g.title = "Drag to resize, double-click to reset";
  // the item that keeps a pixel size: the one after the gutter unless it grows
  // TRLC-LINKS: REQ-DSO-308
  const sized = () => (items[i].grow ? items[i - 1] : items[i]);
  // TRLC-LINKS: REQ-DSO-308
  const sign = () => (items[i].grow ? 1 : -1); // dragging down grows the item above
  // TRLC-LINKS: REQ-DSO-308
  const setSize = (v) => {
    const it = sized(), col = ws.lay[id].wl.clientHeight;
    it.size = Math.max(it.min || 60, Math.min(col - 200, v));
    sizeLeft(id);
  };
  g.addEventListener("pointerdown", (ev) => {
    if (ev.button !== 0) return;
    ev.preventDefault();
    const y0 = ev.clientY, s0 = sized().el.getBoundingClientRect().height;
    g.classList.add("is-drag");
    try { g.setPointerCapture(ev.pointerId); } catch (e) { /* synthetic pointer */ }
    // TRLC-LINKS: REQ-DSO-308
    const move = (e2) => setSize(s0 + sign() * (e2.clientY - y0));
    // TRLC-LINKS: REQ-DSO-308
    const end = () => { g.removeEventListener("pointermove", move); g.removeEventListener("pointerup", end); g.removeEventListener("pointercancel", end); g.classList.remove("is-drag"); };
    g.addEventListener("pointermove", move); g.addEventListener("pointerup", end); g.addEventListener("pointercancel", end);
  });
  g.addEventListener("dblclick", () => { const it = sized(); it.size = it.def; sizeLeft(id); });
  g.addEventListener("keydown", (ev) => {
    let d = 0;
    if (ev.key === "ArrowUp") d = -1; else if (ev.key === "ArrowDown") d = 1;
    else if (ev.key === "Enter" || ev.key === "Home") { ev.preventDefault(); ev.stopPropagation(); const it = sized(); it.size = it.def; sizeLeft(id); return; }
    if (!d) return;
    ev.preventDefault(); ev.stopPropagation();
    setSize(sized().size + sign() * d * (ev.shiftKey ? 64 : 16));
  });
  return g;
}

// placePanes moves the plot and each pane of a workspace into place. Panes
// shared by two workspaces (Acquisition, Mask test) move to whichever is shown.
// TRLC-LINKS: REQ-DSO-308
function placePanes(id) {
  const L = WS_LAYOUT[id], lay = ws.lay[id];
  for (const it of lay.items) {
    const el = it.pane ? $(it.pane) : $("display");
    if (el && el.parentElement !== it.el) it.el.appendChild(el);
  }
  // the inspector: an open editor first, then the panels in their order
  const want = (ws.editor ? [ws.editor] : []).concat(L.side.map((p) => $(p)).filter(Boolean));
  const have = [...lay.insp.children];
  if (want.length !== have.length || want.some((p, k) => have[k] !== p)) for (const p of want) lay.insp.appendChild(p);
  // the toolbar's view chooser
  const bv = $("barView"), vw = L.view && $(L.view);
  for (const c of [...bv.children]) if (c !== vw) $("panelib").appendChild(c);
  if (vw && vw.parentElement !== bv) bv.appendChild(vw);
  sizeLeft(id);
}

// paneOf is the pane (or editor) an element lies in.
// TRLC-LINKS: REQ-DSO-219
function paneOf(el) { return el ? el.closest(".pane") : null; }

// setCollapsed shuts or opens a panel (its caret); a lower panel gives the
// plot its room while shut.
// TRLC-LINKS: REQ-DSO-308
function setCollapsed(pane, shut) {
  if (!pane) return;
  pane.classList.toggle("is-collapsed", !!shut);
  const c = pane.querySelector(":scope > .ph > .pc");
  if (c) {
    c.textContent = shut ? "▸" : "▾";
    c.setAttribute("aria-expanded", String(!shut));
    c.setAttribute("aria-label", (shut ? "Expand " : "Collapse ") + (pane.dataset.title || "panel"));
  }
  if (ws.cur) sizeLeft(ws.cur);
}

// toggleMax lays the plot ("plot") or a lower panel over the whole workspace:
// the inspector and the other left panels step aside. null restores.
// TRLC-LINKS: REQ-DSO-308, REQ-DSO-317
function toggleMax(what) {
  const id = ws.cur, root = $("ws-" + id);
  if (!root) return;
  const next = what || null;
  ws.maxed[id] = next;
  root.classList.toggle("is-max", !!next);
  sizeLeft(id);
  maxShow();
  maxInert(id);
}

// maxShow has the Maximize button say what the shown workspace is: each has a
// plot of its own that is maximized or not.
// TRLC-LINKS: REQ-DSO-317
function maxShow() {
  const mb = $("maxBtn"), on = ws.maxed[ws.cur] === "plot";
  if (!mb) return;
  mb.setAttribute("aria-pressed", String(on));
  mb.setAttribute("aria-label", on ? "Restore the inspector" : "Maximize the plot");
  mb.title = on ? "Restore the inspector (Esc)" : "Maximize the plot";
  mb.classList.toggle("on", on);
}

// maxInert makes what a maximized item lies over inert (no focus, no clicks).
// TRLC-LINKS: REQ-DSO-317
function maxInert(id) {
  const lay = ws.lay[id];
  if (!lay) return;
  const m = ws.maxed[id];
  lay.insp.inert = !!m;
  for (const it of lay.items) it.el.inert = !!m && (m === "plot" ? !!it.pane : it.pane !== m);
}

// Every pane header gets a caret (collapse) and a click-to-expand while
// collapsed; a lower panel's title maximizes it on a double-click.
// TRLC-LINKS: REQ-DSO-308
function decoratePane(pane) {
  const ph = pane.querySelector(":scope > .ph");
  if (!ph || ph.querySelector(":scope > .pc") || pane.classList.contains("ed")) return; // an editor closes, it does not fold
  const c = document.createElement("button");
  c.type = "button"; c.className = "pc"; c.textContent = "▾";
  c.setAttribute("aria-expanded", "true");
  c.setAttribute("aria-label", "Collapse " + (pane.dataset.title || "panel"));
  ph.insertBefore(c, ph.firstChild);
  c.addEventListener("click", (ev) => { ev.stopPropagation(); setCollapsed(pane, !pane.classList.contains("is-collapsed")); });
  ph.addEventListener("click", (ev) => {
    if (pane.classList.contains("is-collapsed") && !ev.target.closest(".pa")) setCollapsed(pane, false);
  });
  if (pane.classList.contains("lowp")) {
    ph.addEventListener("dblclick", (ev) => {
      if (ev.target.closest(".pa, .pc, button, select, input")) return;
      toggleMax(ws.maxed[ws.cur] === pane.id ? null : pane.id);
    });
    const t = ph.querySelector(".pt");
    if (t) t.title = "Double-click the title to give this panel the whole column (Esc restores)";
  }
}

// ---- contextual editors -----------------------------------------------------------
// openEditor shows an editor at the top of the inspector (one at a time) and
// focuses it; closeEditor removes it and gives focus back to its opener.
// TRLC-LINKS: REQ-DSO-317, REQ-DSO-308
function openEditor(id, opener) {
  const ed = $(id);
  if (!ed) return;
  if (ws.editor && ws.editor !== ed) closeEditor(true);
  if (ws.cur === "sound") setWs("scope");
  if (ws.maxed[ws.cur]) toggleMax(null);
  ws.editor = ed;
  ws.editorBack = opener || document.activeElement;
  document.body.dataset.editor = id;
  for (const b of document.querySelectorAll("[data-editor]")) if (b.dataset.editor === id) b.setAttribute("aria-expanded", "true");
  placePanes(ws.cur);
  ws.lay[ws.cur].insp.scrollTop = 0;
  for (const h of WS_HOOKS) if (h.editor) h.editor(id, true);
  const first = ed.querySelector(".pb [data-autofocus]") || ed.querySelector(".pb button:not([disabled]):not([hidden]), .pb select, .pb input:not([type=range])");
  if (first) { try { first.focus({ preventScroll: true }); } catch (e) { /* ignore */ } }
}
// TRLC-LINKS: REQ-DSO-317
function closeEditor(silent) {
  const ed = ws.editor;
  if (!ed) return false;
  ws.editor = null;
  delete document.body.dataset.editor;
  for (const b of document.querySelectorAll("[data-editor]")) if (b.dataset.editor === ed.id) b.setAttribute("aria-expanded", "false");
  $("panelib").appendChild(ed);
  for (const h of WS_HOOKS) if (h.editor) h.editor(ed.id, false);
  const back = ws.editorBack;
  ws.editorBack = null;
  if (!silent && back && back.isConnected && back.getClientRects().length) { try { back.focus({ preventScroll: true }); } catch (e) { /* ignore */ } }
  return true;
}
// TRLC-LINKS: REQ-DSO-317
function toggleEditor(id, opener) { if (ws.editor && ws.editor.id === id) closeEditor(); else openEditor(id, opener); }
for (const id of EDITORS) {
  const ed = $(id);
  if (ed) ed.addEventListener("click", (ev) => { if (ev.target.closest("[data-close]")) closeEditor(); });
}

// ---- workspace switching ------------------------------------------------------------
// setWs shows a workspace: its panes, the plot in its column, the view it had,
// and its activity. Settings are untouched (one instrument).
// TRLC-LINKS: REQ-DSO-219, REQ-DSO-308
function setWs(id) {
  if (!WSBY[id] || id === ws.cur) return;
  const prev = ws.cur;
  wsBuild(id);
  const a = document.activeElement;
  const stranded = !!(prev && a && $("ws-" + prev).contains(a));
  if (prev) for (const h of WS_HOOKS) if (h.leave) h.leave(prev, id);
  // an editor belongs to the workspace it was opened in, except Setups and
  // Export, which follow the page
  if (ws.editor && !["p-setups", "p-export"].includes(ws.editor.id)) closeEditor(true);
  if (ws.editor && id === "sound") closeEditor(true);
  ws.cur = id;
  for (const w of WSDEF) {
    $("ws-" + w.id).hidden = w.id !== id;
    const t = $("tab-" + w.id);
    t.setAttribute("aria-selected", String(w.id === id));
    t.tabIndex = w.id === id ? 0 : -1;
  }
  document.body.dataset.ws = id;
  maxShow();
  placePanes(id);
  if (stranded) { try { $("tab-" + id).focus({ preventScroll: true }); } catch (e) { /* ignore */ } }
  popClose();
  applyWsView(id);
  for (const h of WS_HOOKS) if (h.enter) h.enter(id, prev);
  allFit();
  wsDots();
  kickMirrors();
}

// applyWsView puts the screen into this workspace's remembered view.
// TRLC-LINKS: REQ-DSO-219
function applyWsView(id) {
  const v = WSV[id];
  if (id === "scope") $("viewScope").value = v;
  if (id === "spectrum") { $("viewSpec").value = v; anaTools(v); }
  if (id === "sound") { resize(); return; }
  if (view.mode !== v) setMode(v);
  else resize();
}

// setWsView changes the current workspace's view (the view controls, Y/X/F keys
// and "again" all come here) and remembers it for the workspace.
// TRLC-LINKS: REQ-DSO-219
function setWsView(v) {
  const id = ws.cur;
  WSV[id] = v;
  if (v === "XY") readersShow(xyPair);
  applyWsView(id);
  for (const h of WS_HOOKS) if (h.view) h.view(id, v);
  wsDots(); // a view can start or stop a feature (the waterfall runs while shown)
}

// TRLC-LINKS: REQ-DSO-219
function anaTools(v) {
  for (const t of document.querySelectorAll(".anatools")) t.hidden = t.dataset.ana !== v;
}

// VIEW_LISTS are the workspaces with more than two views: their key again
// lists the views instead of stepping them, as F2 and F3 do on the scope, so
// that one is entered only when it is chosen (Stream starts no stream on the
// way to Visual). act is what the shown view offers beside it.
const VIEW_LISTS = {
  bus: { views: [["packets", "Packets"], ["eye", "Eye diagram"], ["stream", "Stream"], ["visual", "Visual"], ["log", "Log"]], // Log is the page's own: last, the others keep the scope's numbers
    // TRLC-LINKS: REQ-DSO-211
    cur: () => ws.busView,
    // TRLC-LINKS: REQ-DSO-211
    show: (v) => busSetView(v),
    // TRLC-LINKS: REQ-DSO-215
    act: () => (ws.busView === "eye" ? ["Clear eye", () => $("ejReset").click()] : null) },
  spectrum: { views: [["FFT", "FFT"], ["SPG", "Waterfall"], ["BODE", "Bode"]],
    // TRLC-LINKS: REQ-DSO-211
    cur: () => WSV.spectrum,
    // TRLC-LINKS: REQ-DSO-211
    show: (v) => setWsView(v),
    // TRLC-LINKS: REQ-DSO-068
    act: () => (WSV.spectrum === "SPG" ? ["Clear waterfall", () => $("spgClear").click()] : null) },
};
// VIEW_LIST_MS is how long an unused view list stays open (the scope's viewListFor).
const VIEW_LIST_MS = 10000;
let viewListT = 0, viewListBack = null;

// viewListClose closes the list and gives the keys back to what had them: left
// on the tab, Space would no longer be Run/Stop.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-317
function viewListClose() {
  clearTimeout(viewListT);
  const inside = $("wsViews").contains(document.activeElement);
  if (popOpenEl === $("wsViews")) popClose();
  if (!inside) return;
  const b = viewListBack;
  if (b && b !== document.body && b.isConnected && b.offsetParent) b.focus({ preventScroll: true });
  else if (document.activeElement) document.activeElement.blur();
}
// TRLC-LINKS: REQ-DSO-211
function viewListKeep() { clearTimeout(viewListT); viewListT = setTimeout(viewListClose, VIEW_LIST_MS); }

// viewListOpen lists a workspace's views under its tab, the shown one marked
// and focused; its key pressed once more closes the list.
// TRLC-LINKS: REQ-DSO-211
function viewListOpen(id) {
  const pop = $("wsViews"), L = VIEW_LISTS[id];
  if (popOpenEl === pop) { viewListClose(); return; }
  viewListBack = document.activeElement;
  pop.replaceChildren();
  pop.setAttribute("aria-label", WSBY[id].name + " view");
  // TRLC-LINKS: REQ-DSO-211
  const item = (text, key, role, run) => {
    const b = document.createElement("button");
    b.type = "button"; b.className = "btn"; b.setAttribute("role", role); b.tabIndex = -1;
    b.textContent = (key ? key + "  " : "") + text;
    // TRLC-LINKS: REQ-DSO-211
    b.onclick = () => { viewListClose(); run(); };
    pop.appendChild(b);
    return b;
  };
  let at = null;
  L.views.forEach(([v, text], i) => {
    const on = L.cur() === v, b = item(text, String(i + 1), "menuitemradio", () => { if (L.cur() !== v) L.show(v); });
    b.dataset.view = v;
    b.setAttribute("aria-checked", String(on));
    b.classList.toggle("on", on);
    if (on) at = b;
  });
  const act = L.act();
  if (act) item(act[0], "", "menuitem", act[1]);
  popToggle(pop, $("tab-" + id));
  pop.style.left = Math.round($("tab-" + id).getBoundingClientRect().left) + "px";
  (at || pop.firstChild).focus();
  viewListKeep();
}
// Up/Down, Home/End and 1-4 in the list; Esc closes it.
$("wsViews").addEventListener("keydown", (ev) => {
  if (ev.altKey || ev.ctrlKey || ev.metaKey) return; // the workspace keys
  const all = [...$("wsViews").children], i = all.indexOf(document.activeElement);
  const to = { ArrowDown: (i + 1) % all.length, ArrowUp: (i + all.length - 1) % all.length, Home: 0, End: all.length - 1 }[ev.key];
  viewListKeep();
  if (to !== undefined) all[to].focus();
  else if (ev.key === "Escape") viewListClose();
  else if (/^[1-4]$/.test(ev.key) && all[ev.key - 1] && all[ev.key - 1].dataset.view) { if (!ev.repeat) all[ev.key - 1].click(); }
  else if (ev.key === "Tab") { viewListClose(); return; }
  else { if (ev.key.length === 1 && ev.key !== " ") viewListClose(); return; } // a letter is the page's shortcut
  ev.preventDefault(); ev.stopPropagation();
});
$("wsViews").addEventListener("pointermove", viewListKeep);

// "Again": pressing the shown workspace's key once more shows its other view,
// or lists its views where there are more, as F1-F5 do on the scope. COMPARE's again opens the master review and
// changes no view; Start is a separate press after the key is released.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-218
function wsAgain(id) {
  if (id === "scope") setWsView(WSV.scope === "XY" ? "YT" : "XY");
  else if (VIEW_LISTS[id]) viewListOpen(id);
  else if (id === "measure") measSetView(ws.measView === "stats" ? "values" : "stats");
  else if (id === "compare") { if (typeof masterReview === "function") masterReview($("tab-compare"), true); }
  else if (id === "sound") sndNextView();
}

// wsKey is a workspace key: the shown one again is wsAgain. Alt+6
// on a scope without SOUND keeps the current workspace and says why.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-313
function wsKey(id) {
  if (id === "sound" && typeof soundNA === "function" && soundNA()) {
    toast("SOUND is unavailable on this scope: " + soundNA() + ".", "warn");
    return;
  }
  if (ws.cur === id) wsAgain(id); else setWs(id);
}

// WS_DOT_SHOWN is each tab's dot state as last written.
const WS_DOT_SHOWN = {};
// wsDots marks a workspace whose feature is active (decoding, a running mask
// test, a shown reference…): a dot on its tab, red when the mask test fails;
// a workspace the scope cannot run is drawn dimmed with its reason.
// TRLC-LINKS: REQ-DSO-219, REQ-DSO-313
function wsDots() {
  // TRLC-LINKS: REQ-DSO-219, REQ-DSO-313
  const set = (id, on, bad, why) => {
    // a tab is written only when its state changes: this runs every second
    const na = id === "sound" && typeof soundNA === "function" ? soundNA() : "";
    const key = (on ? "1" : "0") + (bad ? "1" : "0") + (on && why ? why : "") + na;
    if (WS_DOT_SHOWN[id] === key) return;
    const t = $("tab-" + id);
    if (!t) return;
    WS_DOT_SHOWN[id] = key;
    const dot = t.querySelector(".tdot");
    dot.hidden = !on; dot.classList.toggle("is-bad", !!bad);
    t.classList.toggle("na", !!na);
    if (na) t.setAttribute("aria-description", "unavailable: " + na); else t.removeAttribute("aria-description");
    const w = WSBY[id];
    t.title = (na ? "Unavailable on this scope: " + na + ". " : "") + w.blurb + " Again: " + w.again + "." + (on && why ? " Now: " + why + "." : "") + " Key: " + w.alt + ".";
  };
  const decoding = typeof dcfg !== "undefined" && dcfg.proto !== "off";
  const serial = typeof stArmed === "function" && stArmed();
  set("scope", false);
  set("bus", decoding || serial, false, serial ? "serial trigger armed" : "decoding " + (decoding ? dcfg.proto.toUpperCase() : ""));
  const sgOn = typeof spg !== "undefined" && spg.armed, bdOn = typeof bode !== "undefined" && bode.armed;
  set("spectrum", sgOn || bdOn, false, bdOn ? "Bode armed" : "waterfall running");
  const maskOn = !!(st && st.mask_mode > 0), fails = !!(st && st.mask_fail > 0);
  const srOn = typeof sr !== "undefined" && sr.armed, srScope = !!(st && st.sr_active);
  set("measure", maskOn || srOn || srScope, maskOn && fails, maskOn ? "mask test running" + (fails ? ", " + st.mask_fail + " failures" : "") :
    srOn ? "super-res stacking" : "super-res stacking on the scope");
  const refOn = !!((refs.A && refs.A.show) || (refs.B && refs.B.show)), mathOn = mathFn !== "off";
  const mst = typeof master !== "undefined" && master.busy;
  set("compare", refOn || mathOn || mst, false, mst ? "stacking a master" : refOn ? "references shown" : "math on");
  const listening = typeof snd !== "undefined" && snd.audio.on;
  set("sound", listening, false, "listening");
}
setInterval(wsDots, 1000);

// wsOfPane is the workspace that lays a pane out: the current one when it
// does, else the first that does.
// TRLC-LINKS: REQ-DSO-219
function wsOfPane(pid) {
  // TRLC-LINKS: REQ-DSO-219
  const has = (w) => WS_LAYOUT[w].side.includes(pid) || WS_LAYOUT[w].left.some((it) => it.pane === pid);
  if (ws.cur && has(ws.cur)) return ws.cur;
  return WSDEF.map((w) => w.id).find(has) || null;
}

// VIEW_WS: the workspace whose toolbar shows a view chooser.
const VIEW_WS = Object.fromEntries(Object.entries(WS_LAYOUT).filter(([, L]) => L.view).map(([id, L]) => [L.view, id]));

// revealControl shows the workspace, view and panel where an element lives, so
// it is visible and can take focus (All settings' "go" arrows use it).
// TRLC-LINKS: REQ-DSO-219
function revealControl(el) {
  if (!el) return false;
  if (el.closest("#strip, #top")) return true;
  // a toolbar view chooser: its workspace
  const vw = el.closest("#panelib > .hl, #barView > .hl");
  if (vw && VIEW_WS[vw.id]) {
    if (ws.cur !== VIEW_WS[vw.id]) setWs(VIEW_WS[vw.id]);
    const at = el.closest(".anatools");
    if (at && at.hidden) setWsView(at.dataset.ana);
    return true;
  }
  // the plot's toolbar: a workspace with the plot that shows the control
  if (el.closest("#display")) {
    if (ws.cur === "sound") setWs("scope");
    if (!el.getClientRects().length) setWs("scope");
    return true;
  }
  const pane = paneOf(el);
  if (!pane) return false;
  if (EDITORS.includes(pane.id)) {
    if (ws.editor !== pane) openEditor(pane.id);
  } else {
    const wsId = wsOfPane(pane.id);
    if (!wsId) return false;
    if (ws.editor) closeEditor(true); // an open editor covers the inspector
    if (ws.cur !== wsId) setWs(wsId);
  }
  const bv = el.closest(".bview");
  if (bv && bv.hidden) busSetView(bv.dataset.view);
  if (el.closest("#valuesTable") && ws.measView !== "values") measSetView("values");
  if (!el.getClientRects().length) {
    if (el.closest("#p-peaks") && !el.closest("#bodeTable") && WSV.spectrum === "BODE") setWsView("FFT");
  }
  // SOUND's readouts show one at a time: the one that holds the control
  const read = el.closest("#sndReadAdsr, #sndReadVoct, #sndReadDrift");
  if (read && read.hidden) $("sndRead").querySelector(`button[data-value="${read.id.slice(7).toLowerCase()}"]`).click();
  if (pane.classList.contains("is-collapsed")) setCollapsed(pane, false);
  if (ws.maxed[ws.cur]) toggleMax(null);
  const q = el.closest(".qb");
  if (q && getComputedStyle(q).display === "none") return false;
  return true;
}

// TRLC-LINKS: REQ-DSO-219
function flash(el) {
  if (!el) return;
  el.classList.remove("is-flash"); void el.offsetWidth; el.classList.add("is-flash");
  clearTimeout(ws.flashT);
  ws.flashT = setTimeout(() => el.classList.remove("is-flash"), 1500);
}

// ---- keyboard ---------------------------------------------------------------------
// One keydown handler for the whole app. Alt+1..6 are matched on the key CODE so
// macOS Option+digit (which types a symbol) works too; F1-F5 are deliberately
// not bound (F5 is the browser's reload). A held key is one press. Single
// letters are ignored while typing, and Space/Enter keep their meaning on a
// focused control. Esc: an uncommitted edit first (the field's own handler
// stops the event), then the editor or menu, then a maximized pane.
// TRLC-LINKS: REQ-DSO-317, REQ-DSO-211, REQ-DSO-204
function wsKeydown(e) {
  if (superseded) return; // another browser has the scope: only "Refresh to reclaim" is left here
  const k = e.key;
  if (k === "Escape") {
    if ($("help").classList.contains("show")) { toggleHelp(false); e.preventDefault(); return; }
    if (popOpenEl) { const b = popClose(); if (b) b.focus(); e.preventDefault(); return; }
    if (!$("ejBigWrap").classList.contains("hidden")) { $("ejBigWrap").classList.add("hidden"); e.preventDefault(); return; }
    if (typeof master !== "undefined" && master.busy) { masterCancel(); e.preventDefault(); return; }
    if (ws.editor) { closeEditor(); e.preventDefault(); return; }
    if (ws.maxed[ws.cur]) { toggleMax(null); e.preventDefault(); return; }
    return;
  }
  const dg = /^(?:Digit|Numpad)([1-6])$/.exec(e.code || "");
  if (dg && e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
    // while typing, an Option+digit that produces a character belongs to the field
    if (editableFocused() && k.length === 1 && !/^[1-6]$/.test(k)) return;
    e.preventDefault();
    if (e.repeat) return; // auto-repeat of a held key changes nothing
    wsKey(WSDEF[+dg[1] - 1].id);
    return;
  }
  if (e.ctrlKey && !e.altKey && !e.metaKey && k === ",") { e.preventDefault(); allToggle(); return; }
  if ($("help").classList.contains("show")) return;
  if (editableFocused() || e.ctrlKey || e.metaKey || e.altKey) return;
  const t = e.target;
  if ((k === " " || k === "Enter") && t && t.closest && t.closest("button, [role=tab], [role=radio], [role=separator], [role=option], a, summary, input[type=checkbox], input[type=radio], .mk")) return;
  if (t && t.closest && t.closest("#marks .mk") && k.startsWith("Arrow")) return; // a focused marker steps itself
  const key = k.length === 1 ? k.toLowerCase() : k;
  const m = KEYMAP.find((x) => x.key === key || x.key === k);
  if (m) { e.preventDefault(); if (!e.repeat || key === "ArrowLeft" || key === "ArrowRight") m.run(); }
}
window.addEventListener("keydown", wsKeydown);

// Roving focus on the tab list: arrows, Home and End switch workspace.
$("wstabs").addEventListener("keydown", (ev) => {
  const i = WSDEF.findIndex((w) => $("tab-" + w.id) === ev.target);
  if (i < 0) return;
  let j = -1;
  if (ev.key === "ArrowRight") j = (i + 1) % WSDEF.length;
  else if (ev.key === "ArrowLeft") j = (i + WSDEF.length - 1) % WSDEF.length;
  else if (ev.key === "Home") j = 0;
  else if (ev.key === "End") j = WSDEF.length - 1;
  if (j < 0) return;
  ev.preventDefault(); ev.stopPropagation();
  setWs(WSDEF[j].id);
  $("tab-" + WSDEF[j].id).focus();
});
for (const w of WSDEF) $("tab-" + w.id).addEventListener("click", () => { if (ws.cur !== w.id) wsKey(w.id); });

// ---- help sheet ---------------------------------------------------------------------
let helpBack = null;
// TRLC-LINKS: REQ-DSO-219, REQ-DSO-204
function toggleHelp(force) {
  const el = $("help");
  const show = force === undefined ? !el.classList.contains("show") : !!force;
  if (show === el.classList.contains("show")) return;
  if (show) {
    // TRLC-LINKS: REQ-DSO-219, REQ-DSO-204
    const esc = (s) => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;");
    // TRLC-LINKS: REQ-DSO-219, REQ-DSO-204
    const rows = (arr) => arr.map((x) => `<tr><td><kbd>${esc(x.label)}</kbd></td><td>${esc(x.desc)}</td></tr>`).join("");
    // three columns: the workspaces, the keys, the mouse
    $("helpBody").innerHTML =
      `<tr><th colspan="2" class="cap">Workspaces</th></tr>` +
      WSDEF.map((w) => `<tr><td><kbd>${w.alt}</kbd></td><td><b>${w.name}</b> <span class="dim">${esc(w.blurb)} Again: ${esc(w.again)}.</span></td></tr>`).join("");
    $("helpKeys").innerHTML = `<tr><th colspan="2" class="cap">Keys</th></tr>` +
      rows([{ label: "Alt+1 – 6", desc: "Workspace; the shown workspace's key again shows its other view or lists its views" },
        { label: "Ctrl+,", desc: "All settings" }]) + rows(KEYMAP) +
      rows([{ label: "Esc", desc: "Cancel an edit, then close an editor or menu, then restore a maximized plot; cancel a master" },
        { label: "Arrows", desc: "On a value field or a plot marker: step it (Shift: ten steps)" }]);
    $("helpMouse").innerHTML = `<tr><th colspan="2" class="cap">Mouse</th></tr>` +
      MOUSEMAP.map((x) => `<tr><td class="ml">${esc(x.label)}</td><td>${esc(x.desc)}</td></tr>`).join("");
    helpBack = document.activeElement;
    el.classList.add("show");
    $("helpClose").focus();
  } else {
    el.classList.remove("show");
    if (helpBack && helpBack.isConnected) { try { helpBack.focus({ preventScroll: true }); } catch (e) { /* ignore */ } }
    helpBack = null;
  }
}
$("help").addEventListener("click", (e) => { if (e.target.id === "help") toggleHelp(false); }); // backdrop closes
// TRLC-LINKS: REQ-DSO-219, REQ-DSO-204
$("helpClose").onclick = () => toggleHelp(false);
// TRLC-LINKS: REQ-DSO-219, REQ-DSO-204
$("helpBtn").onclick = () => toggleHelp();
// a modal: Tab stays on the sheet's control instead of wandering behind it
$("help").addEventListener("keydown", (e) => { if (e.key === "Tab") { e.preventDefault(); $("helpClose").focus(); } });

// ---- view controls ---------------------------------------------------------------------
// TRLC-LINKS: REQ-DSO-219
$("viewScope").onchange = () => { const v = $("viewScope").value; if (ws.cur !== "scope") setWs("scope"); setWsView(v); };
// TRLC-LINKS: REQ-DSO-219
$("viewSpec").onchange = () => { if (ws.cur === "spectrum") setWsView($("viewSpec").value); else { WSV.spectrum = $("viewSpec").value; setWs("spectrum"); } };
// TRLC-LINKS: REQ-DSO-308
$("maxBtn").onclick = () => toggleMax(ws.maxed[ws.cur] === "plot" ? null : "plot");

// Y / X / F reach the workspace that owns the view.
// TRLC-LINKS: REQ-DSO-219, REQ-DSO-204
function keyView(v) {
  if (v === "FFT") { WSV.spectrum = "FFT"; if (ws.cur === "spectrum") setWsView("FFT"); else setWs("spectrum"); return; }
  if (v === "XY") { if (ws.cur !== "scope") setWs("scope"); setWsView("XY"); return; }
  // Y-T: every time-domain workspace already shows it; only SCOPE has X-Y, and
  // SPECTRUM is the frequency domain, so leave it for SCOPE.
  if (ws.cur === "scope") setWsView("YT");
  else if (ws.cur === "spectrum") { WSV.scope = "YT"; setWs("scope"); }
}

// stripFit makes the acquisition strip fit the window with whatever font the
// system gives and whatever its controls show: it takes the first step at
// which nothing passes the strip's end, the last being a second row
// (design/base.css).
// TRLC-LINKS: REQ-DSO-308
function stripFit() {
  const s = $("strip"), steps = ["fit1", "fit2", "fit3", "fit4"];
  s.classList.remove(...steps);
  for (const c of steps) {
    if (s.scrollWidth <= s.clientWidth) return;
    s.classList.add(c);
  }
}

// TRLC-LINKS: REQ-DSO-219
function wsInit() {
  for (const p of document.querySelectorAll("#panelib > .pane")) decoratePane(p);
  setWs("scope");
  stripFit();
  // what the strip shows changes its width (a channel's "10× AC" hint, the
  // trigger type's name): fitted before anything else sees it, not at the next
  // frame, which a busy page draws late
  const mo = new MutationObserver(() => { stripFit(); mo.takeRecords(); }); // its own steps are no change
  mo.observe($("strip"), { subtree: true, childList: true, characterData: true, attributes: true });
  if (typeof ResizeObserver === "function") {
    const ro = new ResizeObserver(() => { stripFit(); mo.takeRecords(); }); // the window, a font come late
    ro.observe($("strip"));
    for (const g of document.querySelectorAll("#strip > .sg")) ro.observe(g);
  } else addEventListener("resize", stripFit);
}
