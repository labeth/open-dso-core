// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// A streamed reply's frames (app_core.js readFrames, keepMeas): each whole,
// wherever the network cut it, a plain reply as one frame; the page leaves a
// stream it can no longer use, and measurements left out as the same are kept.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const src = fs.readFileSync('app_core.js', 'utf8');
const code = src.slice(src.indexOf('// readFrames hands'), src.indexOf('// TRLC-LINKS: REQ-DSO-023\nasync function pollFrameBin'));
const c = { frozen: false, document: { hidden: false }, zoomed: false };
// TRLC-LINKS: REQ-DSO-023
c.viewZoomed = () => c.zoomed;
vm.createContext(c);
vm.runInContext(code + '\nthis.readFrames = readFrames; this.keepMeas = keepMeas;', c);
const frames = [[1, 2, 3], [], Array.from({ length: 300 }, (_, i) => i & 255), [9]];
const bytes = Uint8Array.from(frames.flatMap((f) => [f.length & 255, f.length >> 8, 0, 0, 0, 0, 0, 0, ...f]));
// reply is a streamed reply of b in pieces of n bytes.
// TRLC-LINKS: REQ-DSO-023
const reply = (b, n) => new Response(new ReadableStream({
  // TRLC-LINKS: REQ-DSO-023
  start(q) { for (let i = 0; i < b.length; i += n) q.enqueue(b.slice(i, i + n)); q.close(); },
}), { headers: { "Content-Type": "application/x-dso-frames" } });
// TRLC-LINKS: REQ-DSO-023
const read = async (r, each) => {
  const got = [];
  // TRLC-LINKS: REQ-DSO-023
  await c.readFrames(r, (b) => { got.push([...new Uint8Array(b)]); if (each) each(); });
  return got;
};
(async () => {
  for (const n of [1, 5, 8, 11, 311, 5000]) assert.deepEqual(await read(reply(bytes, n)), frames, `pieces of ${n}`);
  await assert.rejects(read(reply(bytes.slice(0, -1), 64)), /cut short/);
  assert.deepEqual(await read(new Response(bytes, { headers: { "Content-Type": "application/octet-stream" } })), [[...bytes]], 'a plain reply');
  assert.equal((await read(reply(bytes, 7), () => { c.zoomed = true; })).length, 1, 'zoomed in: the stream is left');
  const m = { vpp: 1 }, was = { meas_seq: 5, edge_read: 2, m1: m, traces: [{ ch: 0, meas: m }] };
  // TRLC-LINKS: REQ-DSO-023
  const next = (o) => c.keepMeas({ meas_seq: 5, edge_read: 2, traces: [{ ch: 0 }], ...o }, was);
  assert.equal(next({}).m1, m, 'the same measurements are kept');
  assert.equal(next({ meas_seq: 6 }).m1, undefined, 'a new set without a channel\'s has none');
  assert.equal(next({ edge_read: 3 }).m1, undefined);
  assert.equal(c.keepMeas({ meas_seq: 5, traces: [] }, null).m1, undefined);
})().catch((e) => { console.error(e); process.exit(1); });
