// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The page names a channel CH1 in what the scope says too; bytes and typed
// text in quotes stay.
"use strict";
const fs = require("node:fs"), path = require("node:path"), vm = require("node:vm"), assert = require("node:assert/strict");
const js = fs.readFileSync(path.join(__dirname, "caps.js"), "utf8"), c = {};
vm.createContext(c);
vm.runInContext(/function scopeText\([^]*?\n}\n/.exec(js)[0], c);
for (const [said, reads] of [
  ["AUTO: 2 cycles, C1 500mV/div", "AUTO: 2 cycles, CH1 500mV/div"],
  ["Set to 50 %: no signal on C2", "Set to 50 %: no signal on CH2"],
  ["I2C on C1/C2", "I2C on CH1/CH2"],
  ['not a number: "C1 5"', 'not a number: "C1 5"'],
  ["CH1 is off", "CH1 is off"], ["0xC1", "0xC1"], [undefined, ""],
]) assert.equal(c.scopeText(said), reads);
console.log("ALL PASS");
