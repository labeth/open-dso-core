// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync('app_core.js', 'utf8');
const code = 'const STATUS_WAIT_MS = 1, ASK_WRITE_MS = 1;' + /async function readStatus[^]*?\n}\n/.exec(source)[0] + source.slice(source.indexOf('async function send(control, value)'));
(async () => {
  let asked = false, busy = true, polls = 0, writes = [], now = 0;
  const sandbox = {
    autosetBusy: false, autosetDone: Promise.resolve(true), autosetAsked: Promise.resolve(), st: {}, stServed: null,
    // Existing valid measurements must not end autoset before the device ends it.
    frame: {m1: {vpp: 3.3, freq: 1e6}},
    // TRLC-LINKS: REQ-DSO-204
    $: () => ({classList: {
      // TRLC-LINKS: REQ-DSO-204
      add() {},
      // TRLC-LINKS: REQ-DSO-204
      remove() {}}}),
    // TRLC-LINKS: REQ-DSO-204
    goHome() {},
    // TRLC-LINKS: REQ-DSO-204
    scopeText: (s) => s,
    // TRLC-LINKS: REQ-DSO-204
    applyStatus() {},
    // TRLC-LINKS: REQ-DSO-204
    Date: {now: () => now},
    // TRLC-LINKS: REQ-DSO-204
    setTimeout: fn => setImmediate(() => { now += 100; fn(); }),
    // TRLC-LINKS: REQ-DSO-204
    // TRLC-LINKS: REQ-DSO-204
    scaleAsked() {},
    // TRLC-LINKS: REQ-DSO-204
    fetch: async (url, options) => {
      if (url === '/api/status') {
        polls++;
        busy = polls >= 20 && polls < 40;
        // TRLC-LINKS: REQ-DSO-204
        return {ok: true, json: async () => ({panel: {AutosetBusy: busy}})};
      }
      if (url === '/api/panel') asked = true;
      if (url === '/api/set') writes.push({asked, polls, command: JSON.parse(options.body)});
      // TRLC-LINKS: REQ-DSO-204
      return {ok: true, json: async () => ({ok: true})};
    }
  };
  vm.createContext(sandbox); vm.runInContext(code, sandbox);
  const setting = sandbox.autoset();
  const single = sandbox.send('single', 1);
  await Promise.all([setting, single]);
  assert.equal(writes.length, 1);
  assert.ok(writes[0].asked, 'SINGLE overtook the press of Auto it was made after');
  assert.ok(writes[0].polls < 20, 'SINGLE waited for the end of the Auto it ends');
  assert.ok(polls >= 40, 'queued panel event was mistaken for completed autoset');
  assert.equal(sandbox.autosetBusy, false);
  // A device that never finishes: the command is sent, and the scope answers it.
  polls = 0; writes = []; now = 0;
  // TRLC-LINKS: REQ-DSO-204
  sandbox.fetch = async url => {
    if (url === '/api/set') writes.push(url);
    // TRLC-LINKS: REQ-DSO-204
    return {ok: true, json: async () => url === '/api/status' ? {panel:{AutosetBusy:true}} : {ok:true}};
  };
  const stuck = sandbox.autoset();
  const sent = sandbox.send('single', 1);
  await Promise.all([stuck, sent]);
  assert.equal(writes.length, 1, 'a command sent during an Auto that never ends was dropped');
  // AUTO pressed while a sweep started on the scope runs cancels it: the sweep
  // can end before the first status read shows it busy. Its end (AutosetDone)
  // releases the page's controls, not the page's wait bound.
  polls = 0; writes = []; now = 0;
  let pressed = false;
  // TRLC-LINKS: REQ-DSO-204
  sandbox.fetch = async (url, options) => {
    if (url === '/api/status') {
      polls++;
      // TRLC-LINKS: REQ-DSO-204
      return {ok: true, json: async () => ({panel: {AutosetBusy: !pressed, AutosetDone: pressed ? 7 : 6}})};
    }
    if (url === '/api/panel') pressed = true;
    if (url === '/api/set') writes.push(JSON.parse(options.body));
    // TRLC-LINKS: REQ-DSO-204
    return {ok: true, json: async () => ({ok: true})};
  };
  const cancel = sandbox.autoset();
  const queued = sandbox.send('single', 1);
  await Promise.all([cancel, queued]);
  assert.equal(writes.length, 1, 'a cancelling AUTO dropped the control sent meanwhile');
  assert.ok(now < 2000, 'a cancelling AUTO waited ' + now + ' ms');
  // AUTO in BUS on a packet-image bus runs 11 to 14 s (two FPGA image loads):
  // the page waits for its end, as the phone does, and its notice follows.
  polls = 0; writes = []; now = 0;
  // TRLC-LINKS: REQ-DSO-204
  sandbox.fetch = async (url, options) => {
    if (url === '/api/status') {
      polls++;
      // TRLC-LINKS: REQ-DSO-204
      return {ok: true, json: async () => ({panel: {AutosetBusy: polls < 180, AutosetDone: polls < 180 ? 7 : 8}})};
    }
    // TRLC-LINKS: REQ-DSO-204
    return {ok: true, json: async () => ({ok: true})};
  };
  await sandbox.autoset();
  assert.ok(polls >= 180, 'the page took the 18 s AUTO for ended before its end');
  // A second press of the page's own Auto ends the sweep, as the key does; the one an
  // eye's fit asks for meanwhile does not.
  polls = 0; now = 0;
  let posts = [], ended = false, said = [];
  // TRLC-LINKS: REQ-DSO-204
  sandbox.toast = (text, kind, act) => said.push({text, act});
  // TRLC-LINKS: REQ-DSO-204
  sandbox.fetch = async (url, options) => {
    if (url === '/api/status') {
      polls++;
      const done = ended || polls >= 60;
      // TRLC-LINKS: REQ-DSO-204
      return {ok: true, json: async () => ({panel: {AutosetBusy: !done, AutosetDone: done ? 9 : 8, AutosetUndo: done && !ended, Notice: done ? (ended ? 'AUTO cancelled: x' : 'AUTO: 2 cycles · Help, Autoset, F2 to undo') : ''}})};
    }
    const body = JSON.parse(options.body);
    posts.push(body);
    if (body.end) ended = true;
    // TRLC-LINKS: REQ-DSO-204
    return {ok: true, json: async () => ({ok: true})};
  };
  const own = sandbox.autoset({type: 'click'});
  await sandbox.autoset('scope');
  await sandbox.autoset({type: 'click'});
  await own;
  assert.deepEqual(posts.map((p) => p.end ? 'end' : p.button), ['auto', 'end'], 'the second press did not end the sweep');
  assert.ok(now < 2000, 'cancelled, the page waited ' + now + ' ms');
  assert.equal(said.length, 1); assert.equal(said[0].text, 'AUTO cancelled: x'); assert.ok(!said[0].act);
  // What Auto did can be undone from its toast.
  polls = 0; now = 0; posts = []; said = []; ended = false;
  await sandbox.autoset({type: 'click'});
  assert.equal(said[0].text, 'AUTO: 2 cycles');
  assert.equal(said[0].act.label, 'Undo');
  await said[0].act.run();
  assert.deepEqual({...posts[1]}, {row: 'sys.autoset', action: 'undo'});
  assert.match(said[1].text, /undone/);
  console.log('ALL PASS');
})().catch(e => { console.error(e); process.exit(1); });
