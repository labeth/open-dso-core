// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// ask.js — how the page, the phone remote and their workers ask the scope: every
// request ends after a while, answered or not, and a control has one on its way at
// a time. A classic script without a page of its own: loaded first, and by
// importScripts.
"use strict";

// The time a request has: a read; a write, which the scope may answer once it has
// loaded an FPGA image; one the scope holds back until there is something to
// send, with a reply of up to some megabytes; and a download.
const ASK_READ_MS = 8000, ASK_WRITE_MS = 20000, ASK_LONG_MS = 20000, ASK_FILE_MS = 120000;

// ask is fetch with an end: after ms (a write's or a read's time when not said; 0:
// never, for a stream that its own signal ends) it fails as unanswered, the reply's
// body included. The caller's signal ends it as well.
// TRLC-LINKS: REQ-DSO-303
function ask(url, options, ms) {
  const o = options || {}, given = o.signal;
  const limit = ms === undefined ? (o.method && o.method !== "GET" ? ASK_WRITE_MS : ASK_READ_MS) : ms;
  if (!limit || typeof AbortController === "undefined") return fetch(url, o);
  const c = new AbortController();
  // TRLC-LINKS: REQ-DSO-303
  const end = () => c.abort(given.reason);
  if (given && given.aborted) end();
  else if (given) given.addEventListener("abort", end, { once: true });
  const t = setTimeout(() => c.abort(new Error("no answer from the scope")), limit);
  if (t && t.unref) t.unref(); // node's: a test does not wait for it
  return fetch(url, { ...o, signal: c.signal });
}

// askPost asks with a JSON body.
// TRLC-LINKS: REQ-DSO-303
function askPost(url, body, ms) {
  return ask(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }, ms);
}

// Each control's request on its way, and the one waiting for its answer.
const askBusy = new Map();

// TRLC-LINKS: REQ-DSO-303
function askRun(key, go) {
  const w = { now: null, next: null, go: null };
  askBusy.set(key, w);
  w.now = (async () => { try { return await go(); } finally { if (!w.next) askBusy.delete(key); } })();
  return w.now;
}

// askLatest runs go, a request of control key, once none of the control's is on its
// way. Of those waiting only the newest is sent, and the others have its answer: go
// must say all that the ones before it said.
// TRLC-LINKS: REQ-DSO-303
function askLatest(key, go) {
  const w = askBusy.get(key);
  if (!w) return askRun(key, go);
  w.go = go;
  // TRLC-LINKS: REQ-DSO-303
  const then = () => askRun(key, w.go);
  if (!w.next) w.next = w.now.then(then, then);
  return w.next;
}

// askOnce runs go unless a request of key is on its way: then that one's answer is
// this one's too. For a poll, and for a key whose second press would undo the first.
// TRLC-LINKS: REQ-DSO-303
function askOnce(key, go) {
  const w = askBusy.get(key);
  return w ? w.next || w.now : askRun(key, go);
}
