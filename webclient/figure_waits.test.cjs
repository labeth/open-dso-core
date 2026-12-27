// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A live picture's extremes give no math trace and no X-Y figure: a running scope is
// asked for samples, a stopped one takes none, and the page says what brings them.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const text = fs.readFileSync('app_draw.js', 'utf8'), label = {}, drawn = [];
const c = { st: { running: true }, mathFn: 'c1-c2', view: { mode: 'YT' }, MATHCOL: '', DIMCOL: '', dpr: 1, frame: { c1: [1, 255], c2: [255, 1], peak_detect: true, m1: {}, m2: {} },
  // TRLC-LINKS: REQ-DSO-203
  computeMath: () => null,
  // TRLC-LINKS: REQ-DSO-203
  $: () => label,
  // TRLC-LINKS: REQ-DSO-203
  drawGrid() {},
  // TRLC-LINKS: REQ-DSO-203
  chanArr: (f, n) => f['c' + n],
  // TRLC-LINKS: REQ-DSO-203
  shellText: (el, t) => { el.text = t; },
  // TRLC-LINKS: REQ-DSO-071
  ctx: { fillText: (t) => drawn.push(t) } };
vm.createContext(c);
vm.runInContext('const xyPair = [1, 2];' + text.slice(text.indexOf('function mathParse('), text.indexOf('// figureShown:'))
  + ['drawMath', 'drawXY'].map((f) => new RegExp('^function ' + f + '\\([^]*?\\n}\\n', 'm').exec(text)[0]).join(''), c);
for (const [running, says] of [[true, /waiting for samples$/], [false, /press Run for samples$/]]) {
  c.st.running = running;
  c.drawMath(null); c.drawXY();
  assert.match(label.text, says, 'math');
  assert.match(drawn.pop(), says, 'X-Y');
}
console.log('ALL PASS');
