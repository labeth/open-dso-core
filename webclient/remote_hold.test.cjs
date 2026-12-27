// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// What a held button of the phone runs (remote_ui.js) ends with the hold: a second
// finger on it, a finger lifted where the button does not hear it, a call or a
// switch of tabs leave no step going on. Run by TestNodeJS.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs"), vm = require("node:vm");

// page is remote_ui.js on a stand-in document, whose timers run on at(ms).
// TRLC-LINKS: REQ-DSO-220
function page() {
  let now = 0, ids = 0;
  const timers = new Map();
  // TRLC-LINKS: REQ-DSO-220
  const target = () => {
    const on = {};
    return { on, style: {}, dataset: {}, isConnected: true, children: [], childNodes: [],
      classList: { add() {}, remove() {}, toggle() {}, contains: () => false },
      // TRLC-LINKS: REQ-DSO-220
      addEventListener(ev, f) { (on[ev] = on[ev] || []).push(f); },
      // TRLC-LINKS: REQ-DSO-220
      removeEventListener() {}, setAttribute() {}, getAttribute: () => null, appendChild() {}, append() {}, insertAdjacentHTML() {}, querySelector: () => null, querySelectorAll: () => [],
      // TRLC-LINKS: REQ-DSO-220
      fire(ev, e) { for (const f of on[ev] || []) f(Object.assign({ type: ev, pointerType: "touch", button: 0, clientX: 0, clientY: 0, preventDefault() {}, stopPropagation() {} }, e)); } };
  };
  const document = Object.assign(target(), { createElement: target, createTextNode: target, body: target(), documentElement: target(), getElementById: () => target(), hidden: false });
  const window = target();
  const c = { document, window, navigator: {}, console, performance: { now: () => now }, localStorage: { getItem: () => null, setItem() {} }, location: { search: "" }, matchMedia: () => ({ matches: false, addEventListener() {} }),
    // TRLC-LINKS: REQ-DSO-220
    setTimeout: (f, ms) => { timers.set(++ids, { f, at: now + ms }); return ids; }, clearTimeout: (id) => timers.delete(id), setInterval: () => 0, clearInterval() {}, requestAnimationFrame: () => 0 };
  Object.assign(window, c);
  vm.createContext(c);
  vm.runInContext(fs.readFileSync("remote_ui.js", "utf8"), c);
  // TRLC-LINKS: REQ-DSO-220
  const wait = (ms) => {
    for (const end = now + ms; ;) {
      const due = [...timers].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
      if (!due) { now = end; return; }
      now = due[1].at; timers.delete(due[0]); due[1].f();
    }
  };
  return { RU: window.RU, document, window, target, wait };
}

// each way a hold ends: what the button, the window and the document hear
const ends = {
  "its finger lifted": (p, b) => { p.window.fire("pointerup", { pointerId: 1 }); b.fire("pointerup", { pointerId: 1 }); },
  "a finger lifted beside it": (p) => p.window.fire("pointerup", { pointerId: 2 }),
  "a touch taken away": (p) => p.window.fire("pointercancel", { pointerId: 1 }),
  "the window left": (p) => p.window.fire("blur"),
  "the page hidden": (p) => p.document.fire("visibilitychange"),
};
for (const [how, end] of Object.entries(ends))
  for (const fingers of [1, 2]) {
    const what = how + ", " + fingers + " finger(s) down";
    const p = page(), b = p.target();
    let steps = 0, done = 0;
    p.RU.repeat(b, () => steps++, () => done++);
    for (let id = 1; id <= fingers; id++) b.fire("pointerdown", { pointerId: id });
    p.wait(1000);
    assert.equal(steps, 6, what + ": one hold's steps in a second");
    end(p, b);
    p.wait(5000);
    assert.equal(steps, 6, what + ": steps after it");
    assert.equal(done, 1, what + ": the hold's end is told once");

    const l = page(), lb = l.target();
    let long = 0;
    l.RU.press(lb, { onLong: () => long++ });
    for (let id = 1; id <= fingers; id++) lb.fire("pointerdown", { pointerId: id });
    l.wait(100);
    end(l, lb);
    l.wait(5000);
    assert.equal(long, 0, what + ": no long press of a finger that is gone");
  }
for (const how of ["the window left", "the page hidden"]) {
  const p = page();
  let fired = 0;
  const b = p.RU.holdButton({ label: "Default setup", onConfirm: () => fired++ });
  b.fire("pointerdown", { pointerId: 1 });
  p.wait(500);
  ends[how](p, b);
  p.wait(5000);
  assert.equal(fired, 0, how + ": a hold given up confirms nothing");
  b.fire("pointerdown", { pointerId: 1 });
  p.wait(1500);
  assert.equal(fired, 1, "and the next hold does");
}
console.log("remote hold ok");
