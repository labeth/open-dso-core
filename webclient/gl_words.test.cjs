// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Every sign the page writes on its canvases has its glyph, and the colours
// kept are bounded: an LED strip shows any of 16 million.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-071
const c = { document: { addEventListener() {} } };
vm.createContext(c);
vm.runInContext(fs.readFileSync('app_gl.js', 'utf8') + ';globalThis.kept = _glColCache;', c);
const atlas = { first: 32, nAscii: 95 }, lost = c.glSlot(atlas, 0x2603); // a snowman: the "?"
for (const s of "µ–—−Δ°±×÷≈²·≤≥▼…√") assert.notEqual(c.glSlot(atlas, s.charCodeAt(0)), lost, 'no glyph for ' + s);
for (let i = 0; i < 20000; i++) c.glCol('rgb(' + (i >> 8) + ',' + (i & 255) + ',7)', 1);
for (let i = 0; i < 20000; i++) c.glCol('#123456', i / 20000);
assert.ok(c.kept.size < 5000 && c.kept.get('#123456').size < 5000, `${c.kept.size} colours kept`);
assert.deepEqual([...c.glCol('rgb(255,0,51)', 1)], [1, 0, .2, 1]);
console.log('ALL PASS');
