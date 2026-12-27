// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Stream + trigger's Download raw reads the whole record on the scope: while it
// does, another press reads nothing, whatever the status says meanwhile; and a new
// session counts its events from none.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const els = {}, asked = [];
let release;
const c = {
  // TRLC-LINKS: REQ-DSO-206
  $: (id) => els[id] || (els[id] = { textContent: '', disabled: false }),
  // TRLC-LINKS: REQ-DSO-206
  setInterval: () => 0,
    // TRLC-LINKS: REQ-DSO-206
    setTimeout: () => 0,
    // TRLC-LINKS: REQ-DSO-206
    within: () => ({}), STATUS_WAIT_MS: 1, ASK_FILE_MS: 1, ASK_WRITE_MS: 1, AbortController, URL: {
    // TRLC-LINKS: REQ-DSO-206
    createObjectURL: () => 'blob:',
    // TRLC-LINKS: REQ-DSO-206
    revokeObjectURL() {} },
  document: {
    // TRLC-LINKS: REQ-DSO-206
    createElement: () => ({
    // TRLC-LINKS: REQ-DSO-206
    click() {} }) },
  // TRLC-LINKS: REQ-DSO-206
  ask: async (url) => {
    asked.push(url.replace(/\?.*/, ''));
    if (url.includes('record.bin')) await new Promise((r) => { release = r; });
    if (url.includes('events.bin')) return new Promise(() => {});
    return { ok: true,
      // TRLC-LINKS: REQ-DSO-206
      blob: async () => ({}),
      // TRLC-LINKS: REQ-DSO-206
      json: async () => ({ epoch: 2, record: 1, frozen: true, ready: true, words: 100, samples_per_word: 4 }) };
  } };
vm.createContext(c);
vm.runInContext(fs.readFileSync('app_decoded_capture.js', 'utf8'), c);
// TRLC-LINKS: REQ-DSO-206
const run = (s) => vm.runInContext(s, c);

(async () => {
  run('ds.id = { epoch: 1, record: 1 }');
  await run('dsPoll()');
  assert.equal(els.dsRaw.disabled, false);
  const first = els.dsRaw.onclick();
  await run('dsPoll()');
  assert.equal(els.dsRaw.disabled, true, 'pressable again during its download');
  await els.dsRaw.onclick();
  assert.equal(asked.filter((u) => u.includes('record.bin')).length, 1);
  release();
  await first;
  assert.equal(els.dsRaw.disabled, false);
  c.$('dsCount').textContent = '812 events · 3 lost';
  run('dsConfig = () => ({})');
  await run('dsStart()');
  assert.match(els.dsCount.textContent, /^0 events/);
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
