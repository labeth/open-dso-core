// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// TRLC-LINKS: REQ-DSO-206
// The web follows the scope: with a serial trigger this page armed (owns),
// a clock rate set on the scope (its Clock rate row, AUTO in BUS) is shown
// here and never sent back; a decode change followed from the scope sends
// nothing; a match changed on the scope ends the page's ownership; an edit
// made here reaches the scope once, over the scope's own settings.
// argv[2]: the page source to test (default app_serialtrig.js).
"use strict";
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync(process.argv[2] || 'app_serialtrig.js', 'utf8');

let scope = {proto: 3, chA: 1, chB: 0, baud: 115200, spiClockHz: 0, spiDelayNs: 7.5, fine: false, bits: 8, parity: 'none', inverted: false,
  cpol: false, cpha: false, msb: true, ieee: true, threshold: 0, haveThr: false, addr: -1, rw: 2, bytes: null,
  pattern: [{kind: 1, value: 0, mask: 0}, {kind: 2, value: 0, mask: 0}]};
const posts = [], sheets = [];
const els = {};
for (const id of ['stArm', 'stStats', 'stAddr', 'stRW', 'stBytes', 'dsClock', 'decThr']) {
  const classes = new Set();
  els[id] = {id, value: '', placeholder: '', textContent: '', classList: {
    // TRLC-LINKS: REQ-DSO-206
    contains: k => classes.has(k),
    // TRLC-LINKS: REQ-DSO-206
    add: k => classes.add(k),
    // TRLC-LINKS: REQ-DSO-206
    remove: k => classes.delete(k),
    // TRLC-LINKS: REQ-DSO-206
    toggle(k, on) { if (on) classes.add(k); else classes.delete(k); }}};
}
els.stRW.value = '2';
els.dsClock.value = '10400000'; // what the page's field held: Hz, a digit short of 104 MHz
let tick;
const c = {
  // TRLC-LINKS: REQ-DSO-206
  $: id => els[id],
  dcfg: {proto: 'spi', clk: 2, data: 1, bits: 8, msb: true, auto: true, baud: 115200},
  st: {serial_mode: 0}, superseded: false,
  // TRLC-LINKS: REQ-DSO-206
  get statusAsked() { return Date.now(); }, // each status is a new one
  document: {activeElement: null, hidden: false},
  // TRLC-LINKS: REQ-DSO-206
  send: async (control, value) => { if (control === 'serialmode') c.st.serial_mode = value; return {ok: true}; },
  // TRLC-LINKS: REQ-DSO-206
  sheetSet: async (row, value) => { sheets.push([row, value]); if (row === 'bus.spi_clock') scope.spiClockHz = value; return {ok: true}; },
  // TRLC-LINKS: REQ-DSO-206
  fetch: async (url, opt) => {
    if (opt && opt.method === 'POST') { const p = JSON.parse(opt.body); posts.push(p); scope = {...p}; }
    const body = opt && opt.method === 'POST' ? {ok: true} : {ok: true, params: JSON.parse(JSON.stringify(scope)), mode: c.st.serial_mode};
    return {ok: true,
      // TRLC-LINKS: REQ-DSO-206
      json: async () => body};
  },
  // TRLC-LINKS: REQ-DSO-206
  setInterval: f => { tick = f; }};
c.performance = performance;
// TRLC-LINKS: REQ-DSO-301
c.numTyped = (id) => +els[id].value;
vm.createContext(c);
vm.runInContext(/function held[^]*?\n}\n/.exec(fs.readFileSync('app_ui.js','utf8'))[0],c);
c.AbortSignal = AbortSignal; c.STATUS_WAIT_MS = 40; c.WRITE_WAIT_MS = 80;
vm.runInContext(/function within[^]*?\n}\n/.exec(fs.readFileSync('app_core.js', 'utf8'))[0], c);
vm.runInContext(source, c);
// TRLC-LINKS: REQ-DSO-206
const settle = () => new Promise(r => setTimeout(r, 5));
// TRLC-LINKS: REQ-DSO-206
async function seconds(n) { for (let i = 0; i < n; i++) { tick(); await settle(); } }

(async () => {
  await settle();
  await els.stArm.onclick(); // armed here: the page owns the trigger
  await settle();
  assert.ok(vm.runInContext('stOwn', c), 'arming here owns the trigger');
  assert.equal(posts.length, 1, 'arming sends the trigger once');
  assert.equal(posts[0].spiClockHz, 0, 'arming keeps the scope\'s Clock rate (Auto), not the page field\'s: ' + posts[0].spiClockHz);
  assert.equal(posts[0].spiDelayNs, 7.5, 'arming keeps the scope\'s data delay');

  // the scope's Clock rate row set to 104 MHz, then AUTO back to Auto; the
  // data delay Auto moves, which the page follows (decFollowScope)
  for (const hz of [104e6, 0]) {
    scope.spiClockHz = hz; scope.spiDelayNs += 0.0625;
    c.stOnDecodeChange();
    await seconds(6);
    assert.equal(posts.length, 1, 'a clock rate set on the scope is not sent back: ' + JSON.stringify(posts.slice(1)));
    assert.equal(scope.spiClockHz, hz, 'the scope keeps its clock rate');
    assert.equal(els.dsClock.value, hz ? '104' : '', 'the page shows the scope\'s clock rate (MHz; empty: Auto)');
  }

  // an answer that never comes (a link that dropped) ends after its wait: the
  // page goes on following the scope, and an edit made after it is sent
  const answered = c.fetch;
  // TRLC-LINKS: REQ-DSO-206, REQ-DSO-303
  const lost = (url, opt) => new Promise((ok, no) => { if (opt && opt.signal) opt.signal.addEventListener('abort', () => no(opt.signal.reason)); });
  // TRLC-LINKS: REQ-DSO-206, REQ-DSO-303
  const wait = () => new Promise((r) => setTimeout(r, 120));
  c.fetch = lost; tick(); await settle(); c.fetch = answered;
  scope.spiClockHz = 25e6; await wait(); await seconds(2);
  assert.equal(els.dsClock.value, '25', 'a read that got no answer does not end the following');
  scope.spiClockHz = 0; await seconds(2);
  c.fetch = lost; els.stBytes.value = '11'; els.stBytes.onchange(); await settle(); c.fetch = answered;
  await wait(); posts.length = 0;
  els.stBytes.value = ''; els.stBytes.onchange(); await wait(); await seconds(2);
  assert.equal(posts.length, 1, 'an edit after one that got no answer is sent');
  posts.length = 1;
  // an edit made here reaches the scope once: the clock rate through its row
  els.dsClock.value = '50'; await els.dsClock.onchange(); await seconds(3);
  assert.deepEqual(sheets, [['bus.spi_clock', 50e6]], 'the clock rate typed here goes to the Clock rate row, once');
  assert.equal(posts.length, 1, '…and not as a trigger push');
  // the match typed here: one push, over the scope's settings
  els.stBytes.value = '9F'; els.stBytes.onchange(); await seconds(4);
  assert.equal(posts.length, 2, 'a match typed here is sent once: ' + posts.length);
  assert.deepEqual(posts[1].bytes, [0x9f]);
  assert.equal(posts[1].spiClockHz, 50e6, 'with the scope\'s clock rate');
  assert.equal(posts[1].spiDelayNs, scope.spiDelayNs, 'and its data delay');

  // AUTO in BUS on the scope: a new match ends this page's ownership
  scope = {...scope, bytes: null, pattern: [{kind: 1, value: 0, mask: 0}], spiClockHz: 0};
  await seconds(3);
  assert.ok(!vm.runInContext('stOwn', c), 'a match changed on the scope ends the page\'s ownership');
  assert.equal(els.stBytes.value, 'SOF', 'the page shows the scope\'s match');
  c.stOnDecodeChange(); await seconds(3);
  assert.equal(posts.length, 2, 'and sends nothing after');

  // a trigger armed here waits for the marks as the scope's decoder reads them,
  // of every bus whose decoder finds them by itself; a page setting is the
  // first ten's alone
  els.stBytes.value = '12';
  vm.runInContext('decKey = () => "k"', c);
  for (const [proto, n] of [['irnec', 20], ['irsirc', 21], ['irrc5', 22], ['irrc6', 23], ['dali', 24], ['rcencode', 34], ['miller', 36], ['morse', 37], ['dcf77', 38], ['em4305', 40], ['t55xx', 41], ['dsi', 45], ['irmp', 52]]) {
    for (const high of [true, false]) {
      c.dcfg = {proto, line: 1, inverted: !high};
      c.st.panel = {Display: {DecProto: n + 1, DecInverted: high}};
      let p = vm.runInContext('stParams({inverted: ' + !high + '})', c);
      assert.deepEqual([p.proto, p.inverted], [n, high], proto + ': the marks of the scope\'s decode');
      c.st.panel = {Display: {DecProto: 0}};
      c.dcfg.good = {key: 'k', r: {proto, meta: {inverted: high}}};
      assert.equal(vm.runInContext('stParams({inverted: ' + !high + '})', c).inverted, high, proto + ': the marks of this page\'s decode');
      c.dcfg.good = null;
      assert.equal(vm.runInContext('stParams({inverted: ' + high + '})', c).inverted, high, proto + ': no frame read yet: the scope\'s trigger as it stands');
    }
  }
  c.dcfg = {proto: 'uart', line: 1, inverted: true};
  assert.equal(vm.runInContext('stParams({inverted: false})', c).inverted, true, 'a UART\'s polarity is set on the page');
  // a match asking for what the receivers never send: refused in the scope's words
  vm.runInContext('stProtocols = [{id: 2, name: "I2C", noError: "no errors on I2C"}, {id: 1, name: "UART", noStart: "no SOF on a UART"}]', c);
  // TRLC-LINKS: REQ-DSO-206
  const refusal = (proto, kind) => vm.runInContext(`stRefusal({proto: ${proto}, pattern: [{kind: 2}, {kind: ${kind}}]})`, c);
  assert.deepEqual([refusal(2, 4), refusal(2, 1), refusal(1, 1), refusal(1, 4), refusal(3, 4)], ['no errors on I2C', '', 'no SOF on a UART', '', '']);
  c.dcfg = {proto: 'i2c', scl: 1, sda: 2};
  // TRLC-LINKS: REQ-DSO-206
  c.fetch = async (url, opt) => ({ok: true,
    // TRLC-LINKS: REQ-DSO-206
    json: async () => (opt && opt.method === 'POST' ? {ok: false, err: 'no errors on I2C'} : {ok: true, params: scope, mode: 0})});
  await vm.runInContext('stPush()', c).catch(() => {});
  assert.equal(vm.runInContext('stConfigError', c), 'Not applied: no errors on I2C.');
  console.log('serial follow PASS');
})().catch(e => { console.error(e); process.exit(1); });
