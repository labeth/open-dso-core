// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// What super-resolution says when it stops, and the byte a decode trigger is
// given.
"use strict";
const fs = require("node:fs"), path = require("node:path"), vm = require("node:vm"), assert = require("node:assert/strict");
const src = fs.readFileSync(path.join(__dirname, "app_superres.js"), "utf8");

// fn is a function of app_superres.js as it stands there.
// TRLC-LINKS: REQ-DSO-019
const fn = (name) => new RegExp("function " + name + "\\([^]*?\\n}\\n").exec(src)[0];

// A stop leaves the figures of the run, an equivalent-time one's too, with the
// reason behind them.
for (const [ets, figures] of [[true, "ETS figures"], [false, "stack figures"]]) {
  const els = {}, c = { sr: { ets, st: ets ? null : { frames: 3 }, etsSt: ets ? { frames: 3 } : null, dither: {} } };
  const classList = {
    // TRLC-LINKS: REQ-DSO-019
    remove() {},
  };
  // TRLC-LINKS: REQ-DSO-019
  c.$ = (id) => els[id] ||= { textContent: "", classList };
  // TRLC-LINKS: REQ-DSO-019
  c.srStatus = (t) => { c.$("srStats").textContent = t; };
  // TRLC-LINKS: REQ-DSO-019
  c.srUpdateStats = () => c.srStatus(c.sr.st ? "stack figures" : "waiting for frames…");
  // TRLC-LINKS: REQ-DSO-019
  c.srEtsUpdateStats = () => c.srStatus("ETS figures");
  // TRLC-LINKS: REQ-DSO-019
  c.srEvtRestore = () => {};
  vm.createContext(c);
  vm.runInContext(fn("srStop"), c);
  c.srStop("target reached");
  assert.equal(els.srStats.textContent, figures + " · target reached");
  c.sr.st = c.sr.etsSt = null;
  c.srStop("stopped");
  assert.equal(els.srStats.textContent, "stopped", "nothing stacked: the reason alone");
}

const c = {};
vm.createContext(c);
vm.runInContext(fn("srEvtParseByte"), c);
for (const [text, want] of [["48", 0x48], ["0x48", 0x48], ["H", 0x48], ["'H'", 0x48], ["a", 10], ["123", NaN], ["0x100", NaN], ["Hello", NaN], ["0xG", NaN], ["", NaN]]) {
  assert.equal(c.srEvtParseByte(text), want, JSON.stringify(text));
}
console.log("ALL PASS");
