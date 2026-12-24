// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A list pressed on is not made again before the release: the release of an
// earlier press, whose timer a busy page runs only after the next press has
// begun, does not end that one, on another row or on the same.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_ui.js', 'utf8'), from = src.indexOf('let pressedOn'), to = src.indexOf('// setFromStatus writes', from);
assert.ok(from >= 0 && to > from, 'the press guard in app_ui.js');
const on = {}, timers = [];
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
const listen = (ev, f) => (on[ev] = on[ev] || []).push(f);
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
const fire = (ev, target, more) => { for (const f of on[ev] || []) f({ type: ev, target, button: 0, buttons: 0, ...more }); };
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
const tick = () => { for (const f of timers.splice(0)) f(); };
const c = { document: { addEventListener: listen }, addEventListener: listen,
  // TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
  setTimeout: (f) => timers.push(f) };
vm.createContext(c);
vm.runInContext(src.slice(from, to), c);
const row = {}, other = {}, list = {
  // TRLC-LINKS: REQ-DSO-214, REQ-DSO-316
  contains: (e) => e === row };
for (const [what, first] of [['a button', other], ['the same row', row]]) {
  fire('pointerdown', first, { buttons: 1 });
  fire('pointerup', first);
  fire('click', first);
  fire('pointerdown', row, { buttons: 1 });
  tick(); // the release of the press before, late
  assert.equal(c.pressedIn(list), true, `a row pressed after ${what} stays held when the timer of the release before runs late`);
  fire('pointerup', row);
  assert.equal(c.pressedIn(list), true, 'held until the click of this press is through');
  tick();
  assert.equal(c.pressedIn(list), false, 'and free after its own release');
}
console.log('press_guard: ok');
