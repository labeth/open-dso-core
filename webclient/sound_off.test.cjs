// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The page's meters read no channel that is switched off, though its last samples
// are still held: a dash at once.
"use strict";
const fs = require("node:fs"), vm = require("node:vm"), assert = require("node:assert/strict");
const src = fs.readFileSync("app_sound.js", "utf8");
// TRLC-LINKS: REQ-DSO-266
const cut = (from) => src.slice(src.indexOf(from), src.indexOf("\n}\n", src.indexOf(from)) + 3);
const nodes = {};
// find is the element held in box by the name k, made when first asked for.
// TRLC-LINKS: REQ-DSO-266
const find = (box, k) => box[k] || (box[k] = node());
// TRLC-LINKS: REQ-DSO-266
function node() {
  const n = { style: {}, hidden: false, textContent: "", innerHTML: "", kids: {} };
  // TRLC-LINKS: REQ-DSO-266
  n.querySelector = (q) => find(n.kids, q);
  n.classList = { toggle: Function.prototype };
  return n;
}
const nothing = Function.prototype; // what the page does elsewhere
const c = { performance: {}, Math, Number, view: { c1: true, c2: true },
  snd: { shown: true, settings: { ch: 1, ref: "dbu" }, rate: 48000, reportAt: 1000, mode: "live", next: 9000, takeOn: false, levels: [null, null], clipAt: [900, 900],
    lanes: [0, 1], tuner: {}, audio: {}, hz: 440, clarity: 1, strip: [], pitchNew: null, lastT: 0, strobe: 0 },
  sndPoll: nothing, sndTakeTick: nothing, sndChans: nothing, sndRender: nothing, sndViewUpdate: nothing, sndPitchRange: nothing, asked: 0 };
// TRLC-LINKS: REQ-DSO-266
c.performance.now = () => 1000;
// TRLC-LINKS: REQ-DSO-266
c.$ = (id) => find(nodes, id);
// TRLC-LINKS: REQ-DSO-266
c.sndLevelSamples = () => new Float64Array(100).fill(1);
// TRLC-LINKS: REQ-DSO-266
c.sndMeasure = () => ({ rms: 1, peak: 1, vpp: 2, dc: 0, crestDB: 3 });
// TRLC-LINKS: REQ-DSO-267
c.sndTunerWindow = () => 10;
// TRLC-LINKS: REQ-DSO-267
c.sndLatest = () => new Float64Array(10);
// TRLC-LINKS: REQ-DSO-267
c.sndTunerAdd = () => 440;
// TRLC-LINKS: REQ-DSO-267
c.sndNote = () => ({ cents: 0 });
// TRLC-LINKS: REQ-DSO-266
c.sndPreset = () => ({ id: "dbu", vrms: 0.775 });
// TRLC-LINKS: REQ-DSO-266
c.sndDB = () => 2;
// TRLC-LINKS: REQ-DSO-266
c.eng = (v, u) => v + u;
// TRLC-LINKS: REQ-DSO-267
c.sndAnalyse = () => { c.asked++; c.snd.pitchNew = { hz: 440, ok: true, clarity: 1 }; };
// TRLC-LINKS: REQ-DSO-266, REQ-DSO-267
c.chanShown = (n) => !!c.view["c" + n];
vm.createContext(c);
// TRLC-LINKS: REQ-DSO-265
const line = (from) => src.includes(from) ? src.slice(src.indexOf(from), src.indexOf("\n", src.indexOf(from))) : "";
vm.runInContext(["function sndLanes(", "function sndLaneOf(", "function sndLaneOn("].map(line).join("\n") + "\n" + cut("function sndTick(") + cut("function sndRenderMeters("), c);
// TRLC-LINKS: REQ-DSO-266
const said = (k) => { const n = nodes["sndMeter" + k].kids[".snd-mv"]; return n.innerHTML || n.textContent; };
c.sndTick(); c.sndTick(); c.sndRenderMeters();
assert.ok(said(1).includes("rms") && said(2).includes("rms") && c.snd.hz === 440, "both on");
nodes.sndMeter2 = node();
c.view.c2 = false;
c.sndTick(); c.sndRenderMeters();
assert.ok(said(1).includes("rms"), "CH1 is on");
assert.equal(said(2), "\u2014", "CH2 is off");
assert.ok(nodes.sndMeter2.kids[".snd-clip"].hidden, "a channel that is off does not clip");
assert.equal(c.snd.hz, 0, "the tuned channel is off: no pitch");
c.snd.lanes = [1, 0]; c.view = { c1: true, c2: false }; nodes.sndMeter1 = node(); nodes.sndMeter2 = node(); // the lanes' own channels
c.sndTick(); c.sndRenderMeters();
assert.ok(said(1) === "\u2014" && said(2).includes("rms"), "the first lane carries CH2");
console.log("ALL PASS");
