// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The scope's words name its channels as the page does also where a screen reader
// says them, and in the reason Auto was not undone.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
// TRLC-LINKS: REQ-DSO-308
const fn = (file, name) => new RegExp('^(async )?function ' + name + '\\([^]*?\\n?}\\n', 'm').exec(fs.readFileSync(file, 'utf8'))[0];
const els = { refuseTip: { style: {} }, announce: {} }, told = [];
const c = { WRITE_WAIT_MS: 1, refuseT: 0, setTimeout: String, clearTimeout: String, kickStatus: String, within: Object,
  // TRLC-LINKS: REQ-DSO-308
  $: (id) => els[id],
  // TRLC-LINKS: REQ-DSO-308
  toast: (t) => told.push(t),
  // TRLC-LINKS: REQ-DSO-308
  fetch: async () => new Response('{"ok":false,"error":"C1 is off"}') };
vm.createContext(c);
vm.runInContext(fn('caps.js', 'scopeText') + /^function announce.*$/m.exec(fs.readFileSync('app_shell.js', 'utf8'))[0] + '\n'
  + fs.readFileSync('app_shell.js', 'utf8').match(/^function shellRefuse[^]*?\n}\n/m)[0] + fs.readFileSync('app_core.js', 'utf8').match(/^async function autosetUndo[^]*?\n}\n/m)[0], c);
(async () => {
  c.shellRefuse(null, 'C2 is off');
  assert.equal(els.refuseTip.textContent, 'CH2 is off');
  assert.equal(els.announce.textContent, 'CH2 is off');
  await c.autosetUndo();
  assert.deepEqual(told, ['Autoset not undone: CH1 is off']);
  console.log('ALL PASS');
})().catch((e) => { console.error(e); process.exit(1); });
