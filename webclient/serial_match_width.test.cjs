// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A match is as wide as a unit of its bus: MDIO's words, a card's, S/PDIF's
// samples and SWD's words can be typed whole, and a match set on the scope with
// wildcards is the same one when the page sends it again.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_serialtrig.js', 'utf8');
// TRLC-LINKS: REQ-DSO-206
const c = { dcfg: { proto: 'mdio', clk: 1, data: 2, bits: 8 }, st: null, $: (id) => ({ value: c.fields[id] || '' }), fields: { stRW: '2' } };
vm.createContext(c);
vm.runInContext(src.slice(0, src.indexOf('let stLastSig')) + src.slice(src.indexOf('// stMatchText writes'), src.indexOf('let stScopeProto')), c);
// TRLC-LINKS: REQ-DSO-206
const plain = (x) => JSON.parse(JSON.stringify(x));
// sent is the match that the page sends for a text.
// TRLC-LINKS: REQ-DSO-206
const sent = (proto, text, bits) => { c.dcfg.proto = proto; c.dcfg.bits = bits || 8; c.fields.stBytes = text; const p = c.stParams(); return p && plain(p); };

for (const [proto, text, value] of [['mdio', '1234', 0x1234], ['wiegand', 'BEEF', 0xbeef], ['irmp', 'FF00', 0xff00], ['spdif', '123456', 0x123456],
  ['swd', '12345678', 0x12345678], ['cjtag', '7FFFFFFF', 0x7fffffff], ['mil1553', '1234', 0x1234], ['uart', '55', 0x55]])
  assert.deepEqual(sent(proto, text) && sent(proto, text).bytes, [value], proto + ' ' + text);
for (const [proto, text] of [['mdio', '12345'], ['spdif', '1234567'], ['uart', '100'], ['lin', '123'], ['quad', '2'], ['ook', '10']])
  assert.equal(sent(proto, text), null, proto + ' ' + text + ' is wider than a unit');

for (const [proto, text, mask, bits] of [['mil1553', '00??', 0xff00], ['mil1553', '0?A0', 0xf0ff], ['uart', '1A?', 0x1f0, 9], ['arinc429', '7000?', 0x7fff0],
  ['spdif', '1?345?', 0xf0fff0], ['swd', '7???????', 0x70000000], ['uart', 'A?', 0xf0], ['uart', '??', 0], ['mil1553', 'CMD 12?? SOF', 0x10000]]) {
  const p = sent(proto, text, bits);
  assert.equal(p.pattern[0].mask, mask, proto + ' ' + text);
  assert.equal(c.stMatchText(p), text, proto + ' ' + text + ' shown');
  assert.deepEqual(sent(proto, c.stMatchText(p), bits).pattern, p.pattern, proto + ' ' + text + ' sent again');
}
assert.equal(c.stMatchText({ proto: 26, pattern: [{ kind: 2, value: 0x123456, mask: 0xffffff }] }), '123456', 'a sample is no command word');
// Units that all fit a byte are not taken for the bytes of one unit.
for (const [proto, text, bytes] of [['mdio', '0012 0034', [0, 0x12, 0, 0x34]], ['mil1553', '0012 0034', [0, 0x12, 0, 0x34]], ['mdio', '12 34', [0x12, 0x34]],
  ['mdio', '1234 0056', [0x1234, 0x56]], ['spdif', '000012', [0, 0, 0x12]], ['uart', '12 34', [0x12, 0x34]]])
  assert.deepEqual(sent(proto, text).bytes, bytes, proto + ' ' + text);
console.log('ALL PASS');
