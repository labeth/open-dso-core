// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
// The page decodes with the scope's own decoder settings, as the status's
// panel Display has them: the protocol (Auto, a detection, is never one),
// lines, rate, SPI mode and bit order.
"use strict";
const fs = require('node:fs'), vm = require('node:vm'), assert = require('node:assert/strict');
const dsrc = fs.readFileSync('app_decode.js', 'utf8');
const code = dsrc.slice(dsrc.indexOf('// DEC_SCOPE_PROTOS names'), dsrc.indexOf('// End of decScopeSettings.'));
const c = { DEC_CLOCKED: ['ps2', 'swd', 'mdio', 'wiegand'] };
vm.createContext(c); vm.runInContext(code, c);
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 0 }) }, { proto: 'off' }, 'scope decode Off: the page decodes nothing');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 28, DecChA: 1, DecChB: 0, DecBaud: 12500 }) },
  { proto: 'ps2', clk: 2, data: 1, baud: 12500, layer: '' }, 'PS/2: clock and data roles');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 15, DecChA: 0, DecChB: 1, DecBaud: 19200, DecParity: 'none' }) },
  { proto: 'modbus', line: 1, baud: 19200, modbusParity: 'none', layer: '' }, 'Modbus with the framing the scope found');
assert.equal(c.decScopeSettings({ DecProto: 31 }).proto, 'wiegand', 'the last protocol number');
assert.equal(c.decScopeSettings({ DecProto: 1 }), null, 'Auto is no decoder');
assert.equal(c.decScopeSettings(null), null, 'no status yet');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 2, DecBaud: 115200, DecChA: 0, DecChB: 1 }) },
  { proto: 'uart', line: 1, baud: 115200, parity: 'none', inverted: false, layer: '' }, 'the owner\'s UART on C1 at 115200');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 2, DecBaud: 100000, DecChA: 1, DecParity: 'even', DecInverted: true, DecLayer: 'sbus' }) },
  { proto: 'uart', line: 2, baud: 100000, parity: 'even', inverted: true, layer: 'sbus' }, 'S.BUS: the scope\'s UART framing and layer');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 3, DecChA: 1, DecChB: 0 }) },
  { proto: 'i2c', scl: 2, sda: 1, layer: '', layerAddr: -1, layerDir: 0 }, 'I2C roles');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 3, DecChA: 0, DecChB: 1, DecLayer: 'i2cfilter', DecLayerAddr: 0x50, DecLayerDir: 1 }) },
  { proto: 'i2c', scl: 1, sda: 2, layer: 'i2cfilter', layerAddr: 0x50, layerDir: 1 }, 'I2C filter layer: the address and direction');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 4, DecChA: 0, DecChB: 1, DecCPOL: true, DecCPHA: true }) },
  { proto: 'spi', clk: 1, data: 2, cpol: 1, cpha: 1, msb: true, delayNs: 0, layer: '' }, 'SPI mode 3, MSB first');
assert.equal(c.decScopeSettings({ DecProto: 4, DecChA: 1, DecChB: 0, DecDelayNs: 7.1875 }).delayNs, 7.1875, 'SPI read at the scope\'s data delay');
assert.equal(c.decScopeSettings({ DecProto: 4, DecLSB: true }).msb, false, 'SPI LSB first');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 7, DecChA: 1, DecChB: 0, DecBaud: 500000 }) },
  { proto: 'can', line: 2, baud: 500000, dataBaud: 0, inverted: false, layer: '' }, 'CAN on C2 at the scope\'s bit rate');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 7, DecInverted: true, DecDataBaud: 2000000, DecChA: 1, DecChB: 0, DecBaud: 500000 }) },
  { proto: 'can', line: 2, baud: 500000, dataBaud: 2000000, inverted: true, layer: '' }, 'CAN on a line that rests low');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 6, DecChA: 0, DecBaud: 115200 }) },
  { proto: 'sent', line: 1, layer: '' }, 'SENT keeps its own tick');
assert.deepEqual({ ...c.decScopeSettings({ DecProto: 3, DecChA: 2, DecChB: 3 }) },
  { proto: 'i2c', scl: 3, sda: 4, layer: '', layerAddr: -1, layerDir: 0 }, 'a four-channel scope\'s I2C on C3 and C4');
// an inverted UART's polarity, or a word length set for it, is none of the next
// bus's: the scope reads the others as they stand
{
  const dcfg = { ...c.decScopeSettings({ DecProto: 2, DecBaud: 100000, DecInverted: true }), bits: 9 };
  // TRLC-LINKS: REQ-DSO-214, REQ-DSO-222
  const follow = (d) => { const s = c.decScopeSettings(d); c.decNewBus(dcfg, s.proto); Object.assign(dcfg, s); return [dcfg.proto, dcfg.inverted, dcfg.bits].join(' '); };
  assert.equal(follow({ DecProto: 2, DecBaud: 9600, DecInverted: true }), 'uart true 9', 'the same bus keeps what the page set');
  assert.equal(follow({ DecProto: 3, DecChA: 0, DecChB: 1, DecInverted: true }), 'i2c false 8', 'I2C after an inverted UART: not inverted');
  dcfg.auto = false; // a threshold set by hand for this bus
  follow({ DecProto: 3, DecChA: 1, DecChB: 0 });
  assert.equal(dcfg.auto, false, 'the threshold set for the bus stands as its lines change');
  follow({ DecProto: 5, DecChA: 0 });
  assert.equal(dcfg.auto, true, 'another bus: the threshold is found anew');
  follow({ DecProto: 3, DecChA: 0, DecChB: 1 });
  // the threshold reads in the volts of the traces, each line's where they differ
  Object.assign(c, { dcfg,
    // TRLC-LINKS: REQ-DSO-214
    curScale: (ch) => (ch === 2 ? { vpc: 0.1, off: 1 } : { vpc: 0.02, off: 0 }),
    // TRLC-LINKS: REQ-DSO-214
    curVolts: (v, ch) => (ch === 3 ? -v : v) });
  vm.runInContext(dsrc.slice(dsrc.indexOf('function decThrText('), dsrc.indexOf('\n}\n', dsrc.indexOf('function decThrText(')) + 2), c);
  assert.equal(c.decThrText(178), '1 / 4 V', 'I2C on two channels of different scales');
  dcfg.proto = 'uart'; dcfg.line = 3;
  assert.equal(c.decThrText(178), '-1 V', 'an inverted trace');
  Object.assign(dcfg, { proto: 'i2c', auto: false });
  dcfg.inverted = true; // set on the page for this bus
  assert.equal(follow({ DecProto: 3, DecChA: 1, DecChB: 0 }), 'i2c true 8', 'a page setting of the bus stands as its lines change');
  assert.equal(follow({ DecProto: 5, DecChA: 0 }), 'manchester false 8', 'Manchester in bytes, as on the scope');
}
const src = fs.readFileSync('app_bus.js', 'utf8');

// The line under the trigger names the I2C transactions it takes.
{
  const els = { stSum: {}, stBytes: { value: '' }, stAddr: { value: '50' }, stRW: { value: '2' }, decProto: { selectedOptions: [{ textContent: 'I2C' }] } };
  const c4 = {
    // TRLC-LINKS: REQ-DSO-206
    $: (id) => els[id] || {},
    // TRLC-LINKS: REQ-DSO-206
    stArmed: () => true,
    // TRLC-LINKS: REQ-DSO-206
    stBandInactive: () => false, stOwn: true, stScopeProto: 2, dcfg: { proto: 'i2c' }, st: null };
  vm.createContext(c4);
  vm.runInContext(src.slice(src.indexOf('function busSummary()'), src.indexOf('\n}\n', src.indexOf('function busSummary()')) + 2), c4);
  // TRLC-LINKS: REQ-DSO-206
  const said = (addr, rw, bytes) => { Object.assign(els.stAddr, { value: addr }); els.stRW.value = rw; els.stBytes.value = bytes; c4.busSummary(); return els.stSum.textContent; };
  assert.equal(said('50', '2', ''), 'Armed: triggering on any unit in a transfer to 0x50 in the I2C decode.');
  assert.equal(said('0x5a', '1', '12 34'), 'Armed: triggering on 12 34 in a read from 0x5A in the I2C decode.');
  assert.equal(said('', '0', '12'), 'Armed: triggering on 12 in a write in the I2C decode.');
  assert.equal(said('', '2', '12'), 'Armed: triggering on 12 in the I2C decode.');
  c4.dcfg.proto = 'uart'; els.decProto.selectedOptions[0].textContent = 'UART';
  assert.equal(said('50', '0', '12'), 'Armed: triggering on 12 in the UART decode.', 'an address kept for I2C is none of a UART trigger\'s');
  Object.assign(c4, { stOwn: false }); c4.dcfg.proto = 'off';
  assert.equal(said('50', '0', '12'), 'Armed on the scope: triggering on 12 in a write to 0x50 in its I²C decode (decode here to list the packets).');
}

// The table lists the complete packets kept, or else the capture's cut ones.
{
  const code2 = src.slice(src.indexOf('// busShownRows is'), src.indexOf('// End of busShownRows.'));
  const c2 = {};
  vm.createContext(c2); vm.runInContext(code2, c2);
  const whole = [{ bytes: [0x55], complete: true }], cut = [{ bytes: [0x69, 0x20, 0x55, 0xAA, 0x0F], complete: false }, { bytes: [], complete: false }];
  assert.equal(c2.busShownRows(whole, cut).partial, false, 'complete packets kept: they are listed');
  const s = c2.busShownRows([], cut);
  assert.ok(s.partial && s.rows.length === 1 && s.rows[0].bytes.length === 5, 'nothing complete: the cut packet with bytes is listed, as on the scope');
  console.log('ALL PASS (rows)');
}
