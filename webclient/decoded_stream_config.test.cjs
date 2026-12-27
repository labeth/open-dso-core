// Stream + trigger takes what the decoder found on auto settings: its
// threshold, a UART's bit rate (snapped to a standard one) and an SPI clock;
// without a decode it still asks for a manual threshold.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync('app_decoded_capture.js', 'utf8');
const el = {value: '', textContent: '', disabled: false};
const auto = {proto: 1, chA: 0, chB: 0, baud: 0, spiClockHz: 0, bits: 8, parity: 'none', inverted: false, cpol: false, cpha: false,
  msb: true, threshold: 0, haveThr: false, addr: -1, rw: 2, bytes: [0xAA], pattern: []};
const c = {
  // TRLC-LINKS: REQ-DSO-206
  $: () => el,
  // TRLC-LINKS: REQ-DSO-206
  setInterval: () => 0,
  // TRLC-LINKS: REQ-DSO-206
  stParams: () => ({...auto}),
  // TRLC-LINKS: REQ-DSO-206
  stRefusal: (p) => (p.pattern.some(u => u.kind === 4) ? 'no errors here' : ''),
  dcfg: {result: null}, frame: null,
  // TRLC-LINKS: REQ-DSO-206
  frameDtS: () => 2e-9};
c.frameLen = require('./decode.js').frameLen; vm.createContext(c);
const serial = fs.readFileSync('app_serialtrig.js', 'utf8');
vm.runInContext(serial.slice(serial.indexOf('// stUnitMask'), serial.indexOf('// TRLC-LINKS: REQ-DSO-206\nfunction stParseAddr')) + source, c);

assert.throws(() => c.dsConfig(), /Set a manual decode threshold/, 'no decode: a threshold is still needed');

c.dcfg.result = {ok: true, meta: {threshold: 131.6, baud: 115382}};
const u = c.dsConfig();
assert.equal(u.trigger_level, 132, 'the decoder\'s threshold');
assert.equal(u.uart.bit_ticks, Math.round(125e6 / 115200), 'the measured rate, snapped to 115200');
assert.equal(u.uart.pattern, 0xAA);

// TRLC-LINKS: REQ-DSO-206
c.stParams = () => ({...auto, proto: 3, chA: 0, chB: 1, bytes: [0x55]});
c.dcfg.result = {ok: true, meta: {threshold: 120, colsPerClock: 50}};
c.frame = {c1: new Array(1000)};
el.value = '';
const s = c.dsConfig();
assert.equal(s.spi.gap_ticks, Math.round(1.5 * 125e6 / 10e6), 'the SPI clock the decode measured (10 MHz)');

// ARINC 429 at the decode's bit rate; CAN's from its samples per bit (1 us per sample here)
// TRLC-LINKS: REQ-DSO-206
c.stParams = () => ({...auto, proto: 8, bytes: []});
c.dcfg.result = {ok: true, meta: {threshold: 128, bitrate: 100039, samplesPerBit: 10}};
assert.equal(c.dsConfig().packet.ticks, Math.round(125e6 / 100039), 'ARINC at the decoded rate');
// TRLC-LINKS: REQ-DSO-206
c.stParams = () => ({...auto, proto: 6, bytes: [0x55]});
c.dcfg.result = {ok: true, meta: {threshold: 128, samplesPerBit: 2}};
// TRLC-LINKS: REQ-DSO-206
c.frameDtS = () => 1e-6;
assert.equal(c.dsConfig().packet.ticks, Math.round(125e6 * 256 / 500000), 'CAN at 500 kbit/s from 2 samples a bit of 1 us');
// TRLC-LINKS: REQ-DSO-206
c.frameDtS = () => 2e-9;

// an I2C START is followed by its address byte: SOF 12 asks for all three
// TRLC-LINKS: REQ-DSO-206
c.stParams = () => ({...auto, proto: 2, chB: 1, bytes: [], pattern: [{kind: 1, value: 0, mask: 0}, {kind: 2, value: 0x12, mask: 0xff}]});
c.dcfg.result = {ok: true, meta: {threshold: 128, colsPerClock: 50}};
const i2cSOF = c.dsConfig().sequence;
assert.deepEqual(JSON.parse(JSON.stringify([i2cSOF.length, i2cSOF.elements])), [3, [{kind: 1, value: 0, mask: 0}, {kind: 2, value: 0x100, mask: 0x100}, {kind: 2, value: 0x12, mask: 0x1ff}]], 'I2C SOF 12');

// TRLC-LINKS: REQ-DSO-206
c.stParams = () => ({...auto, proto: 2, chB: 1, bytes: [], pattern: [{kind: 4, value: 0, mask: 0}]});
assert.throws(() => c.dsConfig(), /no errors here/, 'what the receivers never send is refused in words');

// The newest frame unread (the BUS entry's detect stepped the timebase): the last decode that read this
// bus gives the figures, with its own sample interval; another line's does not.
// TRLC-LINKS: REQ-DSO-206
c.stParams = () => ({...auto});
// TRLC-LINKS: REQ-DSO-206
c.decKey = () => 'uart,1';
c.dcfg.result = {ok: false, error: 'UART not resolved at this timebase - faster time/div, or SINGLE'};
c.dcfg.good = {key: 'uart,1', r: {ok: true, meta: {threshold: 140.2, samplesPerBit: 4340}}, dt: 2e-9};
// TRLC-LINKS: REQ-DSO-206
c.frameDtS = () => 1e-6; // the unread frame's interval: not the one the figures came from
const g = c.dsConfig();
assert.equal(g.trigger_level, 140, 'the last good decode\'s threshold');
assert.equal(g.uart.bit_ticks, Math.round(125e6 / 115200), 'its rate from its own interval (4340 x 2 ns: 115207 Bd)');
// TRLC-LINKS: REQ-DSO-206
c.decKey = () => 'uart,2';
assert.throws(() => c.dsConfig(), /Set a manual decode threshold/, 'another line\'s decode does not count');
c.dcfg.good = null;
// TRLC-LINKS: REQ-DSO-206
c.frameDtS = () => 2e-9;

// TRLC-LINKS: REQ-DSO-206
c.stParams = () => ({...auto, proto: 1, threshold: 90, haveThr: true, baud: 9600});
const m = c.dsConfig();
assert.equal(m.trigger_level, 90, 'a manual threshold wins');
assert.equal(m.uart.bit_ticks, Math.round(125e6 / 9600), 'a set baud wins');
// Past the general receiver (5 MBd with a transmitter's 2 %), or not 8N1: the
// fast image's receiver on the samples, a bit time in sixteenths of a ns.
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-229
c.stParams = () => ({...auto, proto: 1, threshold: 90, haveThr: true, baud: 62500000});
assert.deepEqual(JSON.parse(JSON.stringify(c.dsConfig().uart)), {enabled: true, channel: 0, inverted: false, bit_ticks: 0, period16: 256, bits: 8, parity: 0, resync: true, pattern: 0xAA, length: 1});
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-229
c.stParams = () => ({...auto, proto: 1, threshold: 90, haveThr: true, baud: 9600, bits: 7, parity: 'even', bytes: [0x41]});
assert.equal(c.dsConfig().uart.period16, Math.round(16e9 / 9600), '7E1 at 9600 Bd: the receiver on the samples');
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-229
c.stParams = () => ({...auto, proto: 1, threshold: 90, haveThr: true, baud: 5000000});
assert.equal(c.dsConfig().uart.bit_ticks, 25, '5 MBd 8N1 stays on the general receiver');
// High-speed I2C (the clock the decode measured: 147 samples of 2 ns) takes the receiver on the samples.
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-229
c.stParams = () => ({...auto, proto: 2, chA: 0, chB: 1, bytes: []});
c.dcfg.result = {ok: true, meta: {threshold: 128, colsPerClock: 147}};
const hs = c.dsConfig().i2c;
assert.equal(hs.samples, true); assert.equal(hs.delay, -23);
c.dcfg.result = {ok: true, meta: {threshold: 128, colsPerClock: 1250}};
assert.equal(c.dsConfig().i2c.samples, undefined, '400 kHz stays on the general receiver');

// What the trigger's settings say goes to the receiver: an inverted line,
// TRLC-LINKS: REQ-DSO-206
const plain = (x) => JSON.parse(JSON.stringify(x));
for (const proto of [6, 10]) {
  // TRLC-LINKS: REQ-DSO-206
  c.stParams = () => ({...auto, proto, threshold: 90, haveThr: true, baud: 500000, inverted: true});
  assert.equal(c.dsConfig().packet.inverted, true, 'an inverted CAN or FlexRay line');
}
// words of nine bits, whole, in a sequence,
// TRLC-LINKS: REQ-DSO-206, REQ-DSO-229
c.stParams = () => ({...auto, threshold: 90, haveThr: true, baud: 9600, bits: 9, bytes: [0x100, 0x55]});
const nine = c.dsConfig();
assert.deepEqual(plain([nine.uart.length, nine.sequence.elements]), [0, [{kind: 2, value: 0x100, mask: 0x1ff}, {kind: 2, value: 0x55, mask: 0x1ff}]], 'nine data bits');
// SENT's nibbles as the decoder found them, else a whole frame's,
// TRLC-LINKS: REQ-DSO-206
c.stParams = () => ({...auto, proto: 5, tickNs: 0, nibbles: 0, bytes: []});
c.dcfg.result = {ok: true, meta: {threshold: 128, tickSamples: 1500, nibbles: 6}};
assert.deepEqual(plain([c.dsConfig().sent.nibbles, c.dsConfig().sent.tick_ticks]), [6, 375], 'the nibbles found');
delete c.dcfg.result.meta.nibbles;
assert.equal(c.dsConfig().sent.nibbles, 8);
// and the data delay set for a slow device: on a fast bus, and where 8 ns
// around the edge is another bit.
for (const [hz, ns, chA, want] of [[31.25e6, 4, 0, 41], [10.4e6, 45, 1, 127], [10e6, 7, 0, undefined], [31.25e6, -7, 0, -128]]) {
  // TRLC-LINKS: REQ-DSO-206, REQ-DSO-229
  c.stParams = () => ({...auto, proto: 3, chB: 1 - chA, chA, threshold: 90, haveThr: true, spiClockHz: hz, spiDelayNs: ns, bytes: []});
  const spi = c.dsConfig().spi;
  assert.equal(spi.delay, want, `the data delay of ${ns} ns at ${hz} Hz`);
}
console.log('ALL PASS');
