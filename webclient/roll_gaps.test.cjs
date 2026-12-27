// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A roll view's held ranges (no capture behind them) are no samples to the
// page: the frame carries them as gaps, the trace lifts its pen over them, a
// decode and a spectrum read the longest captured stretch, and the decode's
// spans keep the record's indices.
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const { frameDisplay } = require('./binframe.js');

const words = Uint8Array.from([100, 101, 102, 102, 180, 181, 182, 183, 184, 184]);
const fmt = { storage: 'u8', bits: 8, frac: 0, min: 0, max: 255, mid: 128 }, scale = { zero: 128, codes_per_div: 25, per_code_v: 0.04 };
const f = frameDisplay({ cols: 10, held: [[2, 4], [9, 10]], traces: [{ ch: 0, codes: words, fmt, scale }] });
assert.deepEqual(Array.from(f.c1), [100, 101, -1, -1, 180, 181, 182, 183, 184, -1], 'the held samples are gaps');

const c = { frame: f };
vm.createContext(c);
// TRLC-LINKS: REQ-DSO-202
c.frameLen = (f) => ((f && (f.c1 || f.c2)) || []).length;
vm.runInContext(fs.readFileSync('caps.js', 'utf8'), c);
assert.deepEqual(Array.from(c.capturedRange(f, 10)), [4, 9]);
assert.deepEqual(Array.from(c.capturedRange({}, 10)), [0, 10], 'any other frame: the whole record');
assert.deepEqual(Array.from(c.capturedRange({ held: [[0, 10]] }, 10)), [0, 0], 'nothing captured');
assert.deepEqual(Array.from(c.capturedPart(f, 1)), [180, 181, 182, 183, 184]);
assert.equal(c.capturedPart(f, 1), c.capturedPart(f, 1), 'the same array each time');

// the trace: one stroke a captured stretch, no line between the two
const src = fs.readFileSync('app_draw.js', 'utf8'), at = src.indexOf('function drawTrace(');
const ops = [];
// TRLC-LINKS: REQ-DSO-071
const op = (k) => (x) => ops.push(k + x);
// TRLC-LINKS: REQ-DSO-071
const nop = () => {};
Object.assign(c, { CW: 1000, dpr: 1, view: { win: { a: 0, b: 1 } } });
// TRLC-LINKS: REQ-DSO-071
c.winRange = (n) => [0, n - 1];
// TRLC-LINKS: REQ-DSO-071
c.xForCol = (i) => i;
// TRLC-LINKS: REQ-DSO-071
c.yFor = (v) => v;
// TRLC-LINKS: REQ-DSO-071
c.plotH = () => 480;
vm.runInContext(src.slice(at, src.indexOf('\n}\n', at) + 3), c);
vm.runInContext(src.slice(src.indexOf('function plotLine('), src.indexOf('\n}\n', src.indexOf('function plotLine(')) + 3), c);
c.drawTrace({ beginPath: nop, stroke: nop, moveTo: op('M'), lineTo: op('L') }, f.c1, '#ff0', 1, false);
assert.deepEqual(ops, ['M0', 'L1', 'M4', 'L5', 'L6', 'L7', 'L8']);

// a UART character either side of a gap: only the longer stretch is read, at
// its own place in the record
const D = require('./decode.js');
const bits = [1, 1, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 1, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 1, 1, 1, 1];
const wave = Int16Array.from(bits.flatMap((b) => Array(20).fill(b ? 200 : 60))), n = 200 + wave.length;
const rec = new Int16Array(n).fill(200);
rec.set(wave, 200);
for (let i = 100; i < 200; i++) rec[i] = 60; // held low: a start bit that never was
const g = { c1: rec, dt_s: 1e-6, held: [[100, 200]] };
const code = fs.readFileSync('app_decode.js', 'utf8');
Object.assign(c, D, { frame: g, dcfg: { proto: 'uart', line: 1, baud: 50000, bits: 8, parity: 'none', auto: true, fmt: 'hex' }, updateDecodeResults: nop });
// TRLC-LINKS: REQ-DSO-207
c.$ = () => ({ value: 128 });
c.frameDisplay = frameDisplay;
// TRLC-LINKS: REQ-DSO-207
c.curScale = () => ({ vpc: 1, off: 0 });
// TRLC-LINKS: REQ-DSO-207
c.curVolts = (v) => v;
vm.runInContext(code.slice(code.indexOf('function decCodes('), code.indexOf('// watchReason returns')), c);
c.computeDecode();
const r = c.dcfg.result, alone = D.decodeUART(wave, 1e-6, { inverted: false, threshold: null, guard: 4, fmt: 'hex', baud: 50000, bits: 8, parity: 'none' });
assert.ok(r.ok && r.bytes.length >= 1, JSON.stringify(r));
assert.deepEqual(Array.from(r.bytes), Array.from(D.cutEdges(alone, wave.length).bytes));
assert.ok(r.spans.every((s) => s.i0 >= 200), 'the spans lie in the captured stretch');
console.log('ALL PASS');
