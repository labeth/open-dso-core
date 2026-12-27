// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The page reads a packet cut by the record's edge as the scope does: an SPI
// byte is aligned from the packet's end, and a frame that opens unmarked and
// is cut claims no bytes (REQ-DSO-018, REQ-DSO-207).
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_decode.js', 'utf8'), els = {};
// SPI mode 0, 10 samples a bit: A5 3C, then idle; the first three bits are cut off.
const clk = [], data = [];
for (const b of "1010010100111100") for (let i = 0; i < 10; i++) { clk.push(i < 5 ? 20 : 230); data.push(b === "1" ? 230 : 20); }
for (let i = 0; i < 100; i++) { clk.push(20); data.push(20); }
const c = { DEC_CLOCKED: [], frame: { c1: clk.slice(30), c2: data.slice(30) }, dcfg: { proto: "spi", clk: 1, data: 2, cpol: 0, cpha: 0, msb: true, fmt: "hex", auto: true, line: 1 }, asked: null,
  // TRLC-LINKS: REQ-DSO-207
  frameDtS: () => 1e-7,
  // TRLC-LINKS: REQ-DSO-207
  $: (id) => els[id] || (els[id] = { value: "128" }),
  // TRLC-LINKS: REQ-DSO-207
  decCodes: (n) => c.frame["c" + n],
  // TRLC-LINKS: REQ-DSO-207
  updateDecodeResults() {},
  // TRLC-LINKS: REQ-DSO-207
  decodeMore: () => ({ ok: true, proto: "midi", text: "40 90", bytes: [0x40, 0x90], meta: {},
    spans: [{ i0: 0, i1: 50, text: "40", kind: "data", val: 0x40 }, { i0: 200, i1: 250, text: "90", kind: "start" }, { i0: 200, i1: 250, text: "90", kind: "data", val: 0x90 }] }) };
// TRLC-LINKS: REQ-DSO-207
c.curScale = () => ({ vpc: 1, off: 0 });
// TRLC-LINKS: REQ-DSO-207
c.curVolts = (v) => v;
vm.createContext(c);
// TRLC-LINKS: REQ-DSO-202
c.frameLen = (f) => ((f && (f.c1 || f.c2)) || []).length;
vm.runInContext(fs.readFileSync('caps.js', 'utf8'), c);
vm.runInContext(fs.readFileSync('decode.js', 'utf8').replace(/^function frameDtS/m, "function frameDtS0"), c);
vm.runInContext(src.slice(src.indexOf('// TRLC-LINKS: REQ-DSO-207\nfunction decKey'), src.indexOf('// watchReason returns')), c);
c.computeDecode();
assert.deepEqual([...c.dcfg.result.bytes], [0x3C], "SPI: the cut byte is not guessed, the whole one is right");
c.dcfg.proto = "midi";
c.computeDecode();
assert.deepEqual([...c.dcfg.result.bytes], [0x90], "MIDI: the message the record cut claims no bytes");
// a record that ends (or opens) before the screen does is cut where it ends:
// the empty columns beside it are no idle line
const { frameDisplay } = require('./binframe.js');
const trace = { ch: 0, codes: new Uint8Array(300).fill(200), fmt: { min: 0, max: 255, frac: 0 }, scale: { per_code_v: 1, codes_per_div: 25, zero: 128 } };
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-207
const read = (margins, proto, at) => {
  c.frame = frameDisplay({ cols: 0, traces: [{ ...trace, ...margins }] });
  c.dcfg.proto = proto;
  const spans = [{ i0: at, i1: at + 50, text: "55", kind: "start" }, { i0: at, i1: at + 50, text: "55", kind: "data", val: 0x55 }];
  // TRLC-LINKS: REQ-DSO-207
  c.decodeMore = () => ({ ok: true, proto, text: "55", bytes: [0x55], meta: {}, spans });
  c.computeDecode();
  return [...c.dcfg.result.bytes];
};
assert.deepEqual(read({}, "lin", 190), [0x55], "LIN: whole, the line idle after it");
assert.deepEqual(read({ tail: 400 }, "lin", 240), [], "LIN: cut by the record's end, the screen going on");
assert.deepEqual(read({ tail: 400 }, "lin", 190), [0x55]);
assert.deepEqual(read({ head: 400 }, "midi", 410), [], "MIDI: cut by the record's start, the screen beginning earlier");
assert.deepEqual(read({ head: 400 }, "midi", 460), [0x55]);
console.log('ALL PASS');
