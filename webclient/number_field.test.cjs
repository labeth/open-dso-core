// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A number field that is emptied, mistyped or outside its limits is refused with
// words and shows its value of before; nothing of it becomes a 0 to send.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const js = fs.readFileSync('app_shell.js', 'utf8');
const at = js.indexOf('function numTyped('), put = js.indexOf('function numPut(');
assert.ok(at > 0 && put > at);
const said = [], told = [];
const el = { value: "", min: "0", max: "10", defaultValue: "0" };
const c = { Number,
  // TRLC-LINKS: REQ-DSO-301
  $: () => el,
  // TRLC-LINKS: REQ-DSO-301
  shellRefuse: (e, why) => said.push(why),
  // TRLC-LINKS: REQ-DSO-301
  toast: (t) => told.push(t) };
vm.createContext(c);
vm.runInContext(js.slice(at, js.indexOf('\n', put)), c);
// TRLC-LINKS: REQ-DSO-301
const type = (text, was, o, bad) => { said.length = told.length = 0; el.value = text; el._bad = !!bad; return c.numTyped("f", "Holdoff", was, o); };

for (const [text, bad, why] of [["", false, /a number is needed/], ["   ", false, /a number is needed/], ["", true, /not a number/], ["abc", false, /not a number/],
  ["-1", false, /0 to 10/], ["11", false, /0 to 10/], ["1e999", false, /not a number/]]) {
  assert.equal(type(text, 0.5, {}, bad), null, JSON.stringify(text));
  assert.equal(said.length, 1);
  assert.match(said[0], /^Holdoff not changed: /);
  assert.match(said[0], why);
  assert.equal(el.value, 0.5, "the value of before is back");
}
assert.equal(type("0.25", 0.5), 0.25);
assert.equal(type("0,25", 0.5), 0.25, "a decimal comma");
assert.equal(type("\u22120.5", 0, { min: -1 }), -0.5, "a minus sign");
assert.equal(type("0", 0.5), 0, "0 typed is 0");
assert.equal(said.length, 0);
assert.equal(type("x"), null);
assert.equal(el.value, 0, "without a value of before, the last one taken");
assert.equal(type("2.5", 2, { int: true }), null);
assert.match(said[0], /whole number/);
assert.equal(type("", 4, { blank: 0 }), 0, "an empty field that means Auto");
assert.equal(type("", 4, { blank: 0 }, true), null, "a text that is no number does not");
assert.equal(type("99", 5, { clamp: true }), 10);
assert.equal(el.value, 10);
assert.match(told[0], /0 to 10.*set to 10/);
console.log("ALL PASS");
