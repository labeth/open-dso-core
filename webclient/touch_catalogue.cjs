// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The drawers as app_touch.js puts them on the page, without a browser: reads
// the answers of /api/drawers (a JSON list) on stdin, shows them one after the
// other in a small stand-in for the page, and writes what stands there after
// each: every row's place, label, value, buttons, which is on, what is dim and
// why. Run by webtest.DrawersCatalogue.
"use strict";
const fs = require("node:fs"), path = require("node:path"), vm = require("node:vm");

// Node is the little of an element that app_touch.js uses.
class Node {
  // TRLC-LINKS: REQ-DSO-418
  constructor(tag) {
    Object.assign(this, { tagName: tag.toUpperCase(), children: [], dataset: {}, attrs: {}, own: "", className: "", hidden: false, disabled: false, value: "", parent: null });
    this.style = {
      // TRLC-LINKS: REQ-DSO-418
      setProperty() {},
    };
  }
  // TRLC-LINKS: REQ-DSO-418
  get textContent() { return this.children.length ? this.children.map((c) => c.textContent).join("") : this.own; }
  // TRLC-LINKS: REQ-DSO-418
  set textContent(t) { this.children = []; this.own = String(t); }
  // TRLC-LINKS: REQ-DSO-418
  get firstChild() {
    return this.children[0];
  }

  // TRLC-LINKS: REQ-DSO-418
  get lastChild() {
    return this.children[this.children.length - 1];
  }

  // TRLC-LINKS: REQ-DSO-418
  get classList() {
    const l = this.className.split(" ").filter(Boolean);
    return {
      // TRLC-LINKS: REQ-DSO-418
      toggle: (c, on) => { this.className = [...l.filter((x) => x !== c), ...(on ? [c] : [])].join(" "); },
      // TRLC-LINKS: REQ-DSO-418
      contains: (c) => l.includes(c),
    };
  }
  // TRLC-LINKS: REQ-DSO-418
  append(...l) { for (const c of l) { if (c.parent) c.parent.children = c.parent.children.filter((x) => x !== c); c.parent = this; this.children.push(c); } }
  // TRLC-LINKS: REQ-DSO-418
  replaceChildren(...l) { for (const c of this.children) c.parent = null; this.children = []; this.append(...l); }
  // TRLC-LINKS: REQ-DSO-418
  after(...l) { byId.pane.append(...l); }
  // TRLC-LINKS: REQ-DSO-418
  setAttribute(k, v) { this.attrs[k] = v; }
  // TRLC-LINKS: REQ-DSO-418
  contains(e) { for (let x = e; x; x = x.parent) if (x === this) return true; return false; }
  // TRLC-LINKS: REQ-DSO-418
  querySelectorAll(sel) {
    const out = [], want = sel.startsWith(".") ? (e) => e.classList.contains(sel.slice(1)) : (e) => e.tagName === sel.toUpperCase();
    // TRLC-LINKS: REQ-DSO-418
    const walk = (e) => { for (const c of e.children) { if (want(c)) out.push(c); walk(c); } };
    walk(this);
    return out;
  }
  // TRLC-LINKS: REQ-DSO-418
  querySelector(sel) { return this.querySelectorAll(sel)[0] || null; }
}

const byId = { pane: new Node("div") };
for (const id of ["allFilter", "allList", "allcol", "allNone", "allSub"]) byId[id] = new Node("div");
// TRLC-LINKS: REQ-DSO-418
const find = (id) => byId[id] || ["div", "button"].flatMap((t) => byId.pane.querySelectorAll(t)).find((e) => e.id === id) || null;
// TRLC-LINKS: REQ-DSO-418
const nothing = () => {};
const page = {
  $: find, CAPS_HOOKS: [], caps: { ui: { drawers: true } }, console, clearTimeout: nothing, setTimeout: nothing, toast: nothing, kickStatus: nothing, allToggle: nothing,
  // TRLC-LINKS: REQ-DSO-418
  fetch: () => Promise.reject(new Error("no scope")),
  document: {
    activeElement: null, body: null,
    // TRLC-LINKS: REQ-DSO-418
    createElement: (t) => new Node(t),
  },
  // TRLC-LINKS: REQ-DSO-418
  Option: function (text, value, def, on) {
    const o = new Node("option");
    o.textContent = text; o.value = value; o.selected = !!on;
    return o;
  },
};
vm.createContext(page);
vm.runInContext(fs.readFileSync(path.join(__dirname, "app_touch.js"), "utf8"), page);
vm.runInContext("touchOpen()", page);

const out = [];
for (const d of JSON.parse(fs.readFileSync(0, "utf8"))) {
  page.sent = d;
  vm.runInContext("touchShow(sent)", page);
  const rows = [];
  for (const sec of find("touchList").children) {
    let name = "";
    for (const e of sec.querySelector(".agb").children) {
      if (e.classList.contains("tpage")) { name = e.textContent; continue; }
      if (!e.classList.contains("tr")) continue;
      // TRLC-LINKS: REQ-DSO-418
      const text = (cls) => { const x = e.querySelector(cls); return x ? x.textContent : ""; };
      const field = e.querySelector("input"), buttons = e.querySelectorAll("button"), opts = e.querySelectorAll("option");
      const used = [...buttons, ...e.querySelectorAll("select"), ...(field ? [field] : [])];
      rows.push({
        drawer: sec.dataset.drawer, title: sec.querySelector(".agh").children[1].textContent, page: name, key: e.dataset.key, row: e.dataset.row,
        label: text(".tl"), why: text(".tw"), value: field ? field.value : text(".tv"), typed: !!field, list: opts.length > 0,
        buttons: (opts.length ? opts : buttons).map((b) => b.textContent),
        on: opts.length ? opts.findIndex((o) => o.selected) + 1 : buttons.findIndex((b) => b.classList.contains("on")) + 1,
        dim: used.length > 0 && used.every((x) => x.disabled), named: used.every((x) => (x.attrs["aria-label"] || x.textContent) !== ""),
      });
    }
  }
  out.push(rows);
}
console.log(JSON.stringify(out));
