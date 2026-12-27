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

// a V/div turned while a decoded byte or a clock is stacked ends the stack
for (const kind of ["srEtsIngest", "srEvtIngest"]) {
  const sr = { lanes: [1, 2], alignCh: 0, evtByte: 0x48, st: {}, etsSt: { frames: 1 }, meta: { sample_s: 1e-9, vpc1: .04, vpc2: .04 }, stopVal: 0 }, why = [], fed = [];
  const c = { sr, why, fed, dcfg: { proto: "uart" }, st: {}, NO_SAMPLES: "", performance };
  vm.createContext(c);
  vm.runInContext(["srL", "srVpc"].map((n) => src.split("\n").find((l) => l.startsWith("function " + n + "("))).join("\n") +
    (src.includes("function srScaled") ? src.split("\n").find((l) => l.startsWith("function srScaled")) : "") + fn(kind) +
    `function srStop(w) { why.push(w); } function srEvtDecode() { return { spb: 8, occ: [{ i0: 50, i1: 130 }] }; } function srGateFeed() { fed.push(1); } function srEtsFeed() { fed.push(1); }
     function srUpdateStats() {} function srEtsUpdateStats() {}`, c);
  const f = { c1: [1, 2], c2: [1, 2], vpc1: .04, vpc2: .04, sample_s: 1e-9, trigd: true, trigger_kind: "hardware-uart", edge_x: 50, cols: 200 };
  sr.evtMargin = 8;
  c[kind](f);
  assert.deepEqual([why.length, fed.length], [0, 1], kind + ": the same V/div stacks");
  c[kind](Object.assign({}, f, { vpc1: .08 }));
  assert.deepEqual([why.length, fed.length], [1, 1], kind + ": another V/div does not");
  assert.match(why[0], /vertical scale changed/);
}

const c = {};
vm.createContext(c);
vm.runInContext(fn("srEvtParseByte"), c);
for (const [text, want] of [["48", 0x48], ["0x48", 0x48], ["H", 0x48], ["'H'", 0x48], ["a", 10], ["123", NaN], ["0x100", NaN], ["Hello", NaN], ["0xG", NaN], ["", NaN]]) {
  assert.equal(c.srEvtParseByte(text), want, JSON.stringify(text));
}
console.log("ALL PASS");
