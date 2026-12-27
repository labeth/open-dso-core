// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The BUS line names the rate of every decode that has one, under whichever
// name the decoder gives it, CAN's too.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_bus.js', 'utf8'), at = src.indexOf('function busStatusLine');

// canCodes is a CAN frame (id 0x123, one byte 0x55) of spb samples a bit, idle around it.
// TRLC-LINKS: REQ-DSO-181
function canCodes(spb) {
  const bits = [0, ...(0x123).toString(2).padStart(11, '0'), 0, 0, 0, 0, 0, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1].map(Number);
  let crc = 0;
  for (const b of bits) { const x = b ^ (crc >> 14 & 1); crc = crc << 1 & 0x7fff; if (x) crc ^= 0x4599; }
  bits.push(...crc.toString(2).padStart(15, '0').split('').map(Number));
  const wire = [];
  let run = 0, last = -1;
  for (const b of bits) { wire.push(b); run = b === last ? run + 1 : 1; last = b; if (run === 5) { wire.push(1 - b); last = 1 - b; run = 1; } }
  wire.push(1, 0, 1, ...Array(7).fill(1)); // the delimiters, the acknowledge, the end
  const idle = Array(20).fill(1);
  return [...idle, ...wire, ...idle].flatMap((b) => Array(spb).fill(b ? 200 : 50));
}

const dt = 1e-7, can = require('./decode_canfd.js').decodeCANFD(canCodes(20), dt, { inverted: true }); // 500 kbit/s
const other = can.ok ? can : require('./decode_canfd.js').decodeCANFD(canCodes(20), dt, {});
assert.ok(other.ok, 'the CAN frame: ' + other.error);
for (const [proto, r, want] of [['canfd', other, 500000], ['mil1553', { ok: true, meta: { bitrate: 1e6 } }, 1e6], ['lin', { ok: true, meta: { baud: 19200 } }, 19200], ['ps2', { ok: true, meta: {} }, 0]]) {
  let line = '';
  const c = { dcfg: { proto, result: r },
    // TRLC-LINKS: REQ-DSO-214
    $: () => ({ selectedOptions: [{ textContent: proto }] }),
    // TRLC-LINKS: REQ-DSO-214
    shellText: (el, t) => { line = t; } };
  vm.createContext(c);
  vm.runInContext(src.slice(at, src.indexOf('\n}\n', at) + 3), c);
  c.busStatusLine();
  assert.equal(line, proto + (want ? ' · ' + want + ' baud' : ''));
}
console.log('ALL PASS');
