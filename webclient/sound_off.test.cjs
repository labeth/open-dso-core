// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The page's meters read no channel that is switched off, though its last samples
// are still held: a dash at once.
"use strict";
const fs = require("node:fs"), vm = require("node:vm"), assert = require("node:assert/strict");
const src = fs.readFileSync("app_sound.js", "utf8"), cut = (from) => src.slice(src.indexOf(from), src.indexOf("\n}\n", src.indexOf(from)) + 3);
const nodes = {};
// TRLC-LINKS: REQ-DSO-266
const node = () => ({ style: {}, hidden: false, textContent: "", innerHTML: "", classList: { toggle() {} }, kids: {}, querySelector(q) { return this.kids[q] || (this.kids[q] = node()); } });
const c = { performance: { now: () => 1000 }, Math, Number, view: { c1: true, c2: true },
  snd: { shown: true, settings: { ch: 1, ref: "dbu" }, rate: 48000, reportAt: 1000, mode: "live", next: 9000, takeOn: false, levels: [null, null], clipAt: [900, 900],
    lanes: [0, 1], tuner: {}, audio: {}, hz: 440, clarity: 1, strip: [], pitchNew: null, lastT: 0, strobe: 0 },
  // TRLC-LINKS: REQ-DSO-266
  $: (id) => nodes[id] || (nodes[id] = node()), sndPoll() {}, sndTakeTick() {}, sndChans() {}, sndRender() {}, sndViewUpdate() {}, sndPitchRange() {},
  // TRLC-LINKS: REQ-DSO-266
  sndLevelSamples: () => new Float64Array(100).fill(1), sndMeasure: () => ({ rms: 1, peak: 1, vpp: 2, dc: 0, crestDB: 3 }), sndTunerWindow: () => 10, sndLatest: () => new Float64Array(10),
  // TRLC-LINKS: REQ-DSO-267
  asked: 0, sndTunerAdd: () => 440, sndNote: () => ({ cents: 0 }), sndPreset: () => ({ id: "dbu", vrms: 0.775 }), sndDB: () => 2, eng: (v, u) => v + u };
c.sndAnalyse = () => { c.asked++; c.snd.pitchNew = { hz: 440, ok: true, clarity: 1 }; };
c.chanShown = (n) => !!c.view["c" + n];
vm.createContext(c);
vm.runInContext(["function sndLanes(", "function sndLaneOf(", "function sndLaneOn("].map((f) => { const i = src.indexOf(f); return i < 0 ? "" : src.slice(i, src.indexOf("\n", i)); }).join("\n") + "\n" + cut("function sndTick(") + cut("function sndRenderMeters("), c);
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
