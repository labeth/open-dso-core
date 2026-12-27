// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A channel the record holds nothing of (off when it was taken) comes with its
// scale alone: the page has no trace and no reading of it, never a line at 0 V,
// and works on the other channel, C2 as well as C1. Run by TestNodeJS.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs"), vm = require("node:vm");
const { frameDisplay } = require("./binframe.js"), { frameLen, decodeUART, decodeI2C, decodeSPI } = require("./decode.js"),
  { decodeFlexRay } = require("./decode_flexray.js");

// TRLC-LINKS: REQ-DSO-023
const trace = (ch, codes) => Object.assign({ ch, fmt: { bits: 8, storage: "u8", mid: 128, min: 0, max: 255 },
  scale: { zero: 128, per_code_v: 0.04 * (ch + 1), off_v: 0, codes_per_div: 25 } }, codes ? { codes, meas: { vpp: 1 } } : {});

for (const off of [0, 1]) {
  const codes = new Uint8Array(500).map((_, i) => (i % 100 < 50 ? 60 : 200));
  const f = frameDisplay({ seq: 1, cols: 500, sample_s: 1e-6, edge_frac: 0.5, win_frac: 1,
    traces: [0, 1].map((ch) => trace(ch, ch === off ? null : codes)) });
  const gone = off + 1, there = 2 - off;
  assert.equal(f["c" + gone], undefined, "no samples");
  assert.equal(f["m" + gone], undefined, "no reading");
  assert.ok(Math.abs(f["vpc" + gone] - 0.04 * gone) < 1e-12, "its scale, for the trigger level");
  assert.equal(frameLen(f), 500, "the record's length");
  assert.equal(f["c" + there].length, 500);
  assert.match(decodeUART(f["c" + gone], 1e-6, {}).error, /channel off/);

  // the readings' cells say that there is none
  const core = fs.readFileSync("app_core.js", "utf8"), i = core.indexOf("function measWhy(");
  const c = {
    frame: f, view: { c1: true, c2: true },
    // TRLC-LINKS: REQ-DSO-023
    chanName: (n) => "C" + n,
    // TRLC-LINKS: REQ-DSO-023
    readsNow: () => true,
    // TRLC-LINKS: REQ-DSO-023
    measBound: () => null,
  };
  vm.createContext(c);
  vm.runInContext(core.slice(i, core.indexOf("\n}\n", i) + 3), c);
  assert.equal(c.measWhy("Vpp", f["m" + gone], gone), "No reading for C" + gone + " in this capture");
}
// inverted inputs turn the codes over: none are there to turn
for (const cfg of [{ inverted: false }, { inverted: true }, { inverted: true, threshold: 100, haveThr: true }]) {
  const line = new Uint8Array(500).map((_, i) => (i % 100 < 50 ? 60 : 200));
  const mil = { module: { exports: {} } };
  vm.createContext(mil);
  vm.runInContext(["decode.js", "decode_manchester.js", "decode_mil1553.js"].map((f) => fs.readFileSync(f, "utf8")).join("\n") + "\nthis.mil = decodeMIL1553;", mil);
  for (const [what, r] of [["uart", decodeUART(undefined, 1e-6, cfg)], ["i2c", decodeI2C(undefined, line, 1e-6, cfg)], ["i2c data", decodeI2C(line, undefined, 1e-6, cfg)],
    ["spi", decodeSPI(undefined, line, 1e-6, cfg)], ["spi data", decodeSPI(line, undefined, 1e-6, cfg)], ["flexray", decodeFlexRay(undefined, 1e-6, cfg)], ["mil1553", mil.mil(undefined, 1e-6, cfg)]])
    assert.ok(r.ok === false && /channel off/.test(r.error), what + " " + JSON.stringify(cfg) + ": " + r.error);
}
assert.equal(frameLen(null), 0);
assert.equal(frameLen({}), 0);
console.log("absent channel ok");
