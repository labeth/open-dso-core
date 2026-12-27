// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The frequencies written on the Bode plot and under the waterfall are those of
// the axis: a whole number keeps its zeros. Run by TestNodeJS.
"use strict";
const assert = require("node:assert/strict");
const { bodeFmtHz } = require("./bode.js"), { sgBlit } = require("./spectrogram.js");
for (const [f, want] of [[5, "5"], [20, "20"], [100, "100"], [200, "200"], [1000, "1k"], [1500, "1.5k"], [20e3, "20k"], [1e5, "100k"], [2.5e6, "2.5M"], [1e8, "100M"], [2.5e8, "250M"]])
  assert.equal(bodeFmtHz(f), want);
for (const [nyq, want] of [[250e6, ["0", "62.5M", "125M", "188M", "250M"]], [400, ["0", "100", "200", "300", "400"]], [400e3, ["0", "100k", "200k", "300k", "400k"]]]) {
  const texts = [];
  sgBlit({
    // TRLC-LINKS: REQ-DSO-068
    blit() {},
    // TRLC-LINKS: REQ-DSO-068
    fillText: (t) => texts.push(t) }, 400, 200, { rows: 1, w: 1, h: 1, nyq });
  assert.deepEqual(texts, want);
}
console.log("frequency labels ok");
