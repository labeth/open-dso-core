// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// sound_client.js — the browser's end of the audio stream (ADR-SOUND), shared
// by the web page's SOUND tab and the phone remote: /api/sound.bin long-polled
// into a ring of volts (the newest 2^20 samples a channel), the FPGA's edge
// marks beside it, and Listen: the listen source through high-pass,
// low-pass and gain into the AudioWorklet player (sound_worklet.js:
// jitter buffer, rate following, limiter). No DOM: the pages draw.
"use strict";

const SND_RING = 1 << 20;
const SND_MASK = SND_RING - 1;

// sndClient makes a stream client; wantMarks says when a page shows the
// cycle (the scope then keeps marking the tuned channel's edges).
// TRLC-LINKS: REQ-DSO-265
function sndClient(wantMarks, who) {
  return {
    who: who || "", // "phone": the scope's notice names the phone
    paused: false, // the scope's own keys hold the acquisition: no samples until the page takes the scope
    rate: sndRate(SND_LOG2),
    c1: new Float32Array(SND_RING),
    c2: new Float32Array(SND_RING),
    next: 0, // ordinal after the newest sample held
    validFrom: 0, // the oldest ordinal that is one signal with the newest
    cursor: null, // the next ordinal to fetch
    hdr: null,
    marks: [],
    markV: 0,
    clipAt: [0, 0],
    lastVpc: [0.04, 0.04],
    err: "",
    blocks: 0,
    shown: false,
    gen: 0,
    wantMarks: wantMarks || (() => false),
    // the take shown (STOP, a NORMAL or SINGLE trigger's): its samples in
    // volts, the window the readouts and the drawing use, Listen's place in it
    mode: "live",
    take: null,
    takeOn: false,
    takeBusy: 0, // the take being fetched, takeWant the newest asked for meanwhile
    takeWant: 0,
    takeErr: "",
    run: 0, // counts the scope's restarts: a take asked for before one is not this run's
    tview: { from: 0, span: 0 },
    focus: -1,
    play: { pos: 0, loop: true, speed: 1, fed: 0, on: false },
    audio: {
      on: false, ctx: null, node: null, src: "c1", mute: false, vol: 0.7, auto: true, gainDB: 0, hp: 0, lp: 0,
      hz: 0, agc: 1, peak: 0, stat: {}, filt: null, delay: [], abMatch: 1, abDelay: 0, abIn: 0, quiet: 0,
      probe: { recv: [], bursts: [] },
    },
  };
}

// TRLC-LINKS: REQ-DSO-265
function sndParse(buf) {
  const u8 = new Uint8Array(buf);
  if (u8.length < 8 || u8[0] !== 83 || u8[1] !== 66) return null;
  const hl = new DataView(buf).getUint32(4, true);
  const hdr = JSON.parse(new TextDecoder().decode(u8.subarray(8, 8 + hl)));
  const off = 8 + hl, n = hdr.n | 0;
  const q1 = new Uint16Array(buf.slice(off, off + 2 * n));
  const q2 = new Uint16Array(buf.slice(off + 2 * n, off + 4 * n));
  return { hdr, q1, q2 };
}

// sndVoltsOf converts one channel's codes over the block's scales (volts at
// the probe tip, as the channel is shown).
// TRLC-LINKS: REQ-DSO-265
function sndVoltsOf(c, h, q, ch) {
  const out = new Float32Array(q.length), sc = h.scales || [];
  let k = -1, vpc = 1, off = 0;
  for (let i = 0; i < q.length; i++) {
    const ord = h.first + i;
    while (k + 1 < sc.length && (k < 0 || sc[k + 1].from <= ord)) { k++; vpc = sc[k].vpc[ch]; off = sc[k].off[ch]; }
    out[i] = (q[i] - 32768) * vpc / 256 - off;
  }
  if (sc.length) c.lastVpc[ch] = Math.abs(sc[sc.length - 1].vpc[ch]); // negative: the channel is inverted
  return out;
}

// sndLanesOf takes the channel each lane carries from a reply's newest
// scale, when the scope names them (a reply of no samples names them too).
// TRLC-LINKS: REQ-DSO-265
function sndLanesOf(c, h) {
  const sc = h.scales || [], lanes = sc.length ? sc[sc.length - 1].chans : null;
  if (Array.isArray(lanes) && lanes.length === 2) c.lanes = lanes.slice();
}

// sndClientReset forgets the stream held: the scope's app restarted, so its
// samples and its takes are counted from the start again. Listen plays on
// from the new one.
// TRLC-LINKS: REQ-DSO-265, REQ-DSO-275
function sndClientReset(c) {
  c.run++; c.takeErr = "";
  c.cursor = null; c.next = 0; c.validFrom = 0;
  c.marks = []; c.hdr = null;
  c.take = null; c.takeOn = false; c.tview = { from: 0, span: 0 }; c.focus = -1;
  c.play.on = false; c.play.pos = 0;
  if (c.audio.node) c.audio.node.port.postMessage({ reset: true, srcRate: c.rate });
}

// sndIngest puts a reply's samples into the ring, its marks into the list,
// and the listen source into the player.
// TRLC-LINKS: REQ-DSO-265
function sndIngest(c, buf) {
  const p = sndParse(buf);
  if (!p) return;
  const h = p.hdr, n = h.n | 0;
  if (h.next < c.next) sndClientReset(c); // fewer samples than were read: another run's stream
  c.hdr = h;
  c.markV = h.mark_v;
  c.paused = !!h.paused;
  if (c.paused) { c.cursor = null; return; } // the stream resumes from near now
  sndLanesOf(c, h);
  if (!n) { if (c.cursor === null || c.cursor > h.next) c.cursor = h.next; return; }
  const gap = c.cursor === null || h.first !== c.next || (h.gaps && h.gaps.length > 0);
  const v1 = sndVoltsOf(c, h, p.q1, 0), v2 = sndVoltsOf(c, h, p.q2, 1);
  for (let i = 0; i < n; i++) { const k = (h.first + i) & SND_MASK; c.c1[k] = v1[i]; c.c2[k] = v2[i]; }
  if (gap) c.validFrom = h.gaps && h.gaps.length ? h.gaps[h.gaps.length - 1] : h.first;
  c.next = h.first + n;
  c.cursor = c.next;
  c.blocks++;
  if (c.next - c.validFrom > SND_RING) c.validFrom = c.next - SND_RING;
  for (const m of h.marks || []) if (!c.marks.length || m.at > c.marks[c.marks.length - 1].at) c.marks.push(m);
  while (c.marks.length && c.marks[0].at < c.validFrom) c.marks.shift();
  if (c.marks.length > 2048) c.marks.splice(0, c.marks.length - 2048);
  for (const [ch, q] of [[0, p.q1], [1, p.q2]]) if (sndClipCodes(q)) c.clipAt[ch] = performance.now();
  if (c.audio.on && !c.takeOn) sndAudioFeed(c, v1, v2, gap);
}

// ---- takes ------------------------------------------------------------------------
// sndClientSync follows the scope's stream state (a report's info): its
// mode, and the take it shows, fetched once per take.
// TRLC-LINKS: REQ-DSO-275
function sndClientSync(c, info) {
  if (!info) return;
  c.mode = info.mode || "live";
  const want = c.mode !== "live" && info.take ? info.take : 0;
  if (want && (!c.take || c.take.id !== want) && c.takeBusy !== want) sndTakeFetch(c, want);
  if (!want) c.takeErr = "";
  const on = !!(want && c.take); // a newer take shows once it is here
  if (on !== c.takeOn) {
    c.takeOn = on;
    c.play.on = false;
    if (c.audio.node) c.audio.node.port.postMessage({ reset: true, srcRate: c.rate });
  }
}

// sndTakeFetch reads the take (/api/sound/take.bin) into volts: shown whole,
// Listen from its start. One is on its way at a time: a newer take asked for
// meanwhile is read after it.
// TRLC-LINKS: REQ-DSO-275
async function sndTakeFetch(c, id) {
  c.takeWant = id;
  if (c.takeBusy) return;
  c.takeBusy = id;
  const run = c.run;
  try {
    const r = await ask("/api/sound/take.bin", { cache: "no-store" }, ASK_FILE_MS);
    if (!r.ok) throw new Error("HTTP " + r.status);
    const p = sndParse(await r.arrayBuffer());
    if (run !== c.run) throw new Error("the scope restarted");
    if (!p) throw new Error("not a take");
    const h = p.hdr;
    sndLanesOf(c, h);
    c.take = { id: h.id, why: h.why, first: h.first, n: h.n | 0, rate: h.rate || c.rate, c1: sndVoltsOf(c, h, p.q1, 0), c2: sndVoltsOf(c, h, p.q2, 1),
      hasTrig: !!h.has_trig, trig: h.trig, trigCh: h.trig_ch | 0, trigRising: !!h.trig_rising, trigV: h.trig_v, marks: h.marks || [], gaps: h.gaps || [] };
    // A NORMAL refresh of the same length keeps the window, the cursor and
    // Listen's place; another take is shown whole.
    if (!c.tview.span || c.tview.from + c.tview.span > c.take.n || c.take.why === "stop") {
      c.tview = { from: 0, span: c.take.n };
      c.focus = -1;
      c.play.pos = 0;
    }
    c.takeErr = "";
  } catch (e) {
    if (run === c.run) c.takeErr = "take: " + (e.message || e); // asked again with the next report
  }
  c.takeBusy = 0;
  if (c.takeWant !== id && run === c.run && !(c.take && c.take.id === c.takeWant)) await sndTakeFetch(c, c.takeWant);
}

// sndTakeAround is n samples of channel ch around the focus (the cursor, or
// the window's centre), clipped to the take.
// TRLC-LINKS: REQ-DSO-275
function sndTakeAround(c, ch, n) {
  const t = c.take, src = ch === 1 ? t.c2 : t.c1;
  n = Math.max(0, Math.min(n, t.n));
  const mid = c.focus >= 0 ? c.focus : c.tview.from + c.tview.span / 2;
  const a = Math.max(0, Math.min(t.n - n, Math.round(mid - n / 2)));
  return Float64Array.from(src.subarray(a, a + n));
}

// sndTakeWindow is the window's samples of channel ch.
// TRLC-LINKS: REQ-DSO-275
function sndTakeWindow(c, ch) {
  const t = c.take, src = ch === 1 ? t.c2 : t.c1, a = Math.max(0, Math.floor(c.tview.from)), b = Math.min(t.n, Math.ceil(c.tview.from + c.tview.span));
  return src.subarray(a, b);
}

// sndLevelSamples is what the meters of channel ch read: the newest fifth of a
// second, or a take's window, at most four seconds of its middle.
// TRLC-LINKS: REQ-DSO-266, REQ-DSO-275
function sndLevelSamples(c, ch) {
  if (!c.takeOn) return sndClientLatest(c, ch, Math.round(0.2 * c.rate));
  const w = sndTakeWindow(c, ch), cut = Math.max(0, w.length - Math.round(4 * c.rate)) >> 1;
  return w.subarray(cut, w.length - cut);
}

// sndTakeZoom scales the window by k about sample at (k < 1 narrows), from
// 64 samples to the whole take.
// TRLC-LINKS: REQ-DSO-275
function sndTakeZoom(c, k, at) {
  const t = c.take, v = c.tview;
  if (!t) return;
  const span = Math.max(Math.min(64, t.n), Math.min(t.n, v.span * k));
  const f = v.span > 0 ? (at - v.from) / v.span : 0.5;
  v.from = Math.max(0, Math.min(t.n - span, at - f * span));
  v.span = span;
}

// sndTakeScroll moves the window by d samples.
// TRLC-LINKS: REQ-DSO-275
function sndTakeScroll(c, d) {
  const t = c.take, v = c.tview;
  if (t) v.from = Math.max(0, Math.min(t.n - v.span, v.from + d));
}

// SND_AHEAD_MS is how much of a take is sent above the player's target: more
// than a tick of the slowest page (the phone's 120 ms).
const SND_AHEAD_MS = 150;

// sndTakeFeed keeps Listen playing the take: the window looped (or once),
// at the speed chosen (the player told the slower rate), the buffer
// SND_AHEAD_MS above the player's own target.
// TRLC-LINKS: REQ-DSO-275, REQ-DSO-265
function sndTakeFeed(c) {
  const a = c.audio, t = c.take, p = c.play;
  if (!a.on) p.on = false; // the next Listen starts at the window again
  if (!a.on || !a.node || !c.takeOn || !t) return;
  // a stream begun anew: the player holds nothing
  // TRLC-LINKS: REQ-DSO-265
  const anew = () => {
    a.node.port.postMessage({ reset: true, srcRate: c.rate * p.speed });
    a.stat = Object.assign({}, a.stat, { fillMs: 0, primed: false }); a.statAt = 0; a.sentMs = 0;
  };
  if (!p.on) {
    p.on = true;
    p.fed = p.speed;
    if (p.pos < c.tview.from || p.pos >= c.tview.from + c.tview.span) p.pos = Math.floor(c.tview.from);
    anew();
    a.filt = null;
  }
  if (p.fed !== p.speed) { p.fed = p.speed; anew(); }
  // What the player holds now: its last report, what was sent since, less what
  // it played since. (Its report comes four times a second, this call ten.)
  const st = a.stat || {}, played = st.primed && a.statAt ? performance.now() - a.statAt : 0;
  const ms = (st.targetMs || 200) + SND_AHEAD_MS - Math.max(0, (st.fillMs || 0) + (a.sentMs || 0) - played);
  if (ms < 20) return;
  const lo = Math.floor(c.tview.from), hi = Math.min(t.n, Math.ceil(c.tview.from + c.tview.span));
  if (hi - lo < 16) return;
  const perMs = c.rate * p.speed / 1000;
  let n = Math.round(ms * perMs);
  const v1 = new Float32Array(n), v2 = new Float32Array(n);
  for (let i = 0; i < n; i++) {
    if (p.pos >= hi || p.pos < lo) {
      if (!p.loop && p.pos >= hi) { n = i; break; }
      p.pos = lo;
    }
    v1[i] = t.c1[p.pos]; v2[i] = t.c2[p.pos];
    p.pos++;
  }
  a.sentMs = (a.sentMs || 0) + n / perMs;
  if (n > 0) sndAudioFeed(c, v1.subarray(0, n), v2.subarray(0, n), false);
}

// sndPump long-polls the stream while the client is started.
// TRLC-LINKS: REQ-DSO-265
async function sndPump(c, gen) {
  while (c.shown && gen === c.gen) {
    let url = "/api/sound.bin?max=16384&min=1024&wait=600";
    if (c.cursor !== null) url += "&from=" + c.cursor;
    if (c.wantMarks()) url += "&marks=1";
    if (c.who) url += "&who=" + c.who;
    try {
      const r = await ask(url, { method: "POST", cache: "no-store" }, ASK_LONG_MS);
      if (!r.ok) throw new Error("HTTP " + r.status);
      const buf = await r.arrayBuffer();
      if (gen !== c.gen) return; // an answer for the stream that was left
      sndIngest(c, buf);
      c.err = "";
    } catch (e) {
      if (gen !== c.gen) return;
      c.err = String(e.message || e);
      await new Promise((res) => setTimeout(res, 600));
    }
  }
}

// sndTakeScope takes the scope back from its own keys: the page's stream
// runs again (the scope's captures wait until a key there takes it back).
// TRLC-LINKS: REQ-DSO-277
async function sndTakeScope(c) {
  const r = await askPost("/api/sound" + (c.who ? "?who=" + c.who : ""), { action: "take_scope" });
  const j = await r.json();
  if (j.report) c.paused = !!j.report.paused;
  return j;
}

// sndClientStart starts streaming (a fresh signal from now).
// TRLC-LINKS: REQ-DSO-265
function sndClientStart(c) {
  c.shown = true;
  c.gen++;
  c.cursor = null;
  c.validFrom = c.next;
  sndPump(c, c.gen);
}

// sndClientStop stops streaming and Listen.
// TRLC-LINKS: REQ-DSO-265
function sndClientStop(c) {
  c.shown = false;
  c.gen++;
  sndClientListen(c, false); // also one that is still starting
}

// sndClientLatest is the newest n samples of channel ch that are one signal
// (a take shown: n of its samples around the cursor or the window's centre).
// TRLC-LINKS: REQ-DSO-265, REQ-DSO-275
function sndClientLatest(c, ch, n) {
  if (c.takeOn) return sndTakeAround(c, ch, n);
  const have = Math.max(0, c.next - c.validFrom);
  n = Math.max(0, Math.min(n, have, SND_RING));
  const out = new Float64Array(n), src = ch === 1 ? c.c2 : c.c1, from = c.next - n;
  for (let i = 0; i < n; i++) out[i] = src[(from + i) & SND_MASK];
  return out;
}

// sndClientRange is samples [from, from+n) of channel ch (clipped to what is
// held).
// TRLC-LINKS: REQ-DSO-272
function sndClientRange(c, ch, from, n) {
  if (c.takeOn) {
    const t = c.take, a = Math.max(from, t.first), b = Math.min(from + n, t.first + t.n), src = ch === 1 ? t.c2 : t.c1;
    return { from: a, x: Float64Array.from(src.subarray(Math.max(0, a - t.first), Math.max(0, b - t.first))) };
  }
  const a = Math.max(from, c.validFrom), b = Math.min(from + n, c.next);
  const out = new Float64Array(Math.max(0, b - a)), src = ch === 1 ? c.c2 : c.c1;
  for (let i = 0; i < out.length; i++) out[i] = src[(a + i) & SND_MASK];
  return { from: a, x: out };
}

// ---- Listen -----------------------------------------------------------------------
// sndBq is a streaming biquad (RBJ coefficients, direct form I).
// TRLC-LINKS: REQ-DSO-265
function sndBq(b) { return { b, x1: 0, x2: 0, y1: 0, y2: 0 }; }

// TRLC-LINKS: REQ-DSO-265
function sndBqRun(f, x) {
  // Coefficients and state in locals for the block, the state written back after.
  const b = f.b, b0 = b[0], b1 = b[1], b2 = b[2], b3 = b[3], b4 = b[4];
  let x1 = f.x1, x2 = f.x2, y1 = f.y1, y2 = f.y2;
  for (let i = 0; i < x.length; i++) {
    const v = x[i], y = b0 * v + b1 * x1 + b2 * x2 - b3 * y1 - b4 * y2;
    x2 = x1; x1 = v; y2 = y1; y1 = y;
    x[i] = y;
  }
  f.x1 = x1; f.x2 = x2; f.y1 = y1; f.y2 = y2;
}

// sndButter4 is a 4th-order Butterworth high- or low-pass at f as two
// biquads' coefficients (Q 0.5412 and 1.3066): 24 dB an octave, a filter
// that shapes what is heard.
// TRLC-LINKS: REQ-DSO-265
function sndButter4(kind, f, fs) { return [0.5412, 1.3066].map((q) => sndRbj(kind, Math.min(f, 0.45 * fs), q, fs)); }

// sndFilters builds the listen chain's filters for both outputs: an
// always-on 5 Hz DC blocker (the inputs are DC-coupled), the high-pass and
// low-pass at their cutoffs. A change later
// swaps a filter's coefficients and keeps its state (sndFilterTune): a
// filter rebuilt from rest clicks.
// TRLC-LINKS: REQ-DSO-265
function sndFilters(c) {
  c.audio.filt = [0, 1].map(() => ({ dc: { x1: 0, y1: 0, primed: false }, hp: null, lp: null, hpHz: 0, lpHz: 0 }));
  sndFilterTune(c, 0);
}

// sndFilterTune follows the settings without a reset, once a sub-block of n
// samples: a cutoff glides toward the one set (12 % a call, 128 samples: three
// octaves in about 40 ms), swapping the biquads' coefficients and keeping
// their state, so a slider moved does not click.
// TRLC-LINKS: REQ-DSO-265
function sndFilterTune(c, n) {
  const a = c.audio, fs = c.rate;
  for (const f of a.filt) {
    for (const k of ["hp", "lp"]) {
      const want = +a[k] || 0, cur = f[k + "Hz"];
      if (want === cur) continue;
      if (!(want > 0)) { f[k] = null; f[k + "Hz"] = 0; continue; }
      const hz = cur > 0 ? cur * Math.max(1 / 1.12, Math.min(1.12, want / cur)) : want;
      f[k + "Hz"] = Math.abs(sndCents(hz, want)) < 1 ? want : hz;
      const bs = sndButter4(k, f[k + "Hz"], fs);
      if (f[k]) f[k].forEach((q, i) => { q.b = bs[i]; });
      else f[k] = bs.map(sndBq);
    }
  }
}

// sndDC is the DC blocker, primed on the first sample (no step from 0 V).
// TRLC-LINKS: REQ-DSO-265
function sndDC(d, x, fs) {
  const r = 1 - 2 * Math.PI * 5 / fs;
  for (let i = 0; i < x.length; i++) {
    const v = x[i];
    if (!d.primed) { d.x1 = v; d.primed = true; }
    const y = v - d.x1 + r * d.y1;
    d.x1 = v; d.y1 = y;
    x[i] = y;
  }
}

// sndMatchAB takes the comparison r of the circuit's input on lane abIn with its
// output on the other into the listening to their difference: match, output over
// input, is what the input is taken times, and the output's delay in samples.
// TRLC-LINKS: REQ-DSO-265, REQ-DSO-271
function sndMatchAB(c, r, abIn) {
  const a = c.audio;
  if (a.abIn !== abIn) { a.abIn = abIn; a.delay = []; }
  if (!r.ok) return;
  a.abMatch = r.match > 0 ? r.match : 1;
  a.abDelay = r.delayOK ? Math.max(0, Math.round(r.delayS * c.rate)) : 0;
}

// sndAudioFeed turns a block into the player's two outputs: the source, the
// DC blocker, high-pass and low-pass, the gain (auto: the measured peak to a
// quarter of full scale, held through quiet so noise is not raised), volume
// and mute.
// TRLC-LINKS: REQ-DSO-265
function sndAudioFeed(c, v1, v2, gap) {
  const a = c.audio, n = v1.length;
  if (!a.node) return;
  if (!a.filt) sndFilters(c);
  const L = new Float32Array(n), R = new Float32Array(n);
  if (a.src === "c2") { L.set(v2); R.set(v2); }
  else if (a.src === "st") { L.set(v1); R.set(v2); }
  else if (a.src === "ab") {
    // The output less the input, matched in gain and delay (A/B's figures).
    const d = Math.max(0, Math.min(4096, a.abDelay | 0)), line = a.delay, vi = a.abIn ? v2 : v1, vo = a.abIn ? v1 : v2;
    for (let i = 0; i < n; i++) {
      line.push(vi[i]);
      const x = line.length > d ? line[line.length - 1 - d] : 0;
      L[i] = vo[i] - a.abMatch * x;
    }
    if (line.length > 8192) line.splice(0, line.length - 8192);
    R.set(L);
  } else { L.set(v1); R.set(v1); }
  for (let o = 0; o < n; o += 128) {
    const m = Math.min(128, n - o);
    sndFilterTune(c, m);
    for (let k = 0; k < 2; k++) {
      const x = (k ? R : L).subarray(o, o + m), f = a.filt[k];
      sndDC(f.dc, x, c.rate);
      if (f.hp) for (const q of f.hp) sndBqRun(q, x);
      if (f.lp) for (const q of f.lp) sndBqRun(q, x);
    }
  }
  // the latency probe: a burst after a fifth of a second of quiet, received
  let pk = 0;
  for (let i = 0; i < n; i++) pk = Math.max(pk, Math.abs(L[i]), Math.abs(R[i]));
  const thr = 0.05;
  if (pk > thr && a.quiet > 0.2 * c.rate) a.probe.recv.push(performance.now());
  a.quiet = pk > thr ? 0 : a.quiet + n;
  if (a.probe.recv.length > 50) a.probe.recv.shift();
  let g;
  if (a.auto) {
    a.peak = Math.max(pk, a.peak * Math.exp(-n / (2 * c.rate))); // 2 s release
    if (a.peak > 0.005) a.agc = 0.25 / a.peak;
    g = Math.max(0.01, Math.min(1000, a.agc));
  } else g = Math.pow(10, a.gainDB / 20);
  g *= a.mute ? 0 : a.vol;
  for (let i = 0; i < n; i++) { L[i] *= g; R[i] *= g; }
  a.node.port.postMessage({ l: L, r: R, gap }, [L.buffer, R.buffer]);
}

// sndWorkletMsg takes the player's reports and its bursts (latency probe:
// when a burst after quiet leaves the player, on the performance clock, plus
// the output's own latency).
// TRLC-LINKS: REQ-DSO-265
function sndWorkletMsg(c, e) {
  const m = e.data, a = c.audio;
  if (m.burst !== undefined && a.ctx) {
    const ts = a.ctx.getOutputTimestamp ? a.ctx.getOutputTimestamp() : null;
    let perf = performance.now();
    if (ts && ts.performanceTime) perf = ts.performanceTime + (m.burst - ts.contextTime) * 1000;
    a.probe.bursts.push(perf + 1000 * ((a.ctx.outputLatency || 0) + (a.ctx.baseLatency || 0)));
    if (a.probe.bursts.length > 50) a.probe.bursts.shift();
    return;
  }
  a.stat = m; a.statAt = performance.now(); a.sentMs = 0;
}

// sndClientListen starts or stops playing the stream (a user's tap or click
// must start audio). It resolves to whether it plays; it throws why not, and
// the next start begins anew. A stop, or a leave, during the start holds.
// TRLC-LINKS: REQ-DSO-265
async function sndClientListen(c, on) {
  const a = c.audio, run = a.run = (a.run || 0) + 1;
  if (!on) {
    a.on = false;
    if (a.ctx) a.ctx.suspend();
    return false;
  }
  if (!a.node) {
    if (!a.opening) a.opening = sndOpenPlayer(c).finally(() => { a.opening = null; });
    await a.opening;
    if (run !== a.run) return a.on;
  }
  await a.ctx.resume();
  if (run !== a.run) { if (!a.on) a.ctx.suspend(); return a.on; }
  a.node.port.postMessage({ reset: true });
  a.filt = null;
  a.on = true;
  return true;
}

// sndOpenPlayer makes the audio context and the player on it, kept only when
// both are there.
// TRLC-LINKS: REQ-DSO-265
async function sndOpenPlayer(c) {
  const a = c.audio, AC = window.AudioContext || window.webkitAudioContext;
  const ctx = new AC({ latencyHint: "interactive" });
  const opts = { srcRate: c.rate, targetMs: 160 };
  try {
    let node;
    if (ctx.audioWorklet) {
      await ctx.audioWorklet.addModule("sound_worklet.js");
      node = new AudioWorkletNode(ctx, "sound-player", { numberOfInputs: 0, outputChannelCount: [2],
        processorOptions: opts });
      // TRLC-LINKS: REQ-DSO-265
      node.port.onmessage = (e) => sndWorkletMsg(c, e);
    } else {
      // Plain http (the scope's pages): no AudioWorklet outside a secure
      // context, so the same player runs on this thread.
      node = sndMainPlayer(c, ctx, opts);
    }
    node.connect(ctx.destination);
    a.ctx = ctx; a.node = node;
  } catch (e) {
    ctx.close();
    throw e;
  }
}

// sndStreamText is a running stream's rate and what was lost of it: gap-free
// is said of a stream that lost nothing.
// TRLC-LINKS: REQ-DSO-265
function sndStreamText(h) {
  const n = h.losses || 0;
  return (n ? "" : "gap-free ") + (h.rate / 1000).toFixed(1) + " kSa/s" + (n ? ` · ${n} ${n === 1 ? "loss" : "losses"}` : "");
}

// sndMainPlayer is the player (sound_worklet.js's SoundPlayerCore) behind a
// ScriptProcessorNode, with a port that hands messages to it directly: the
// scope's pages are plain http, no AudioWorklet there, so the audio callback
// runs on the page's thread and a page busy longer than one block plays
// silence. The block starts at 4096 frames (85 ms at 48 kHz); a callback that
// comes late (its playback time a block or more after the last) counts in
// a.late and the node is rebuilt on the same player with twice the block, up
// to 8192 (a longer block makes the player's own buffer, and the latency,
// grow past a second); the first 3 s, the page and the audio starting, do
// not count.
// TRLC-LINKS: REQ-DSO-265
function sndMainPlayer(c, ctx, opts, frames, core) {
  const a = c.audio;
  frames = frames || 4096;
  core = core || new SoundPlayerCore(opts, ctx.sampleRate, (m) => sndWorkletMsg(c, { data: m }));
  const node = ctx.createScriptProcessor(frames, 0, 2), blockS = frames / ctx.sampleRate, t0 = ctx.currentTime;
  a.mainFrames = frames;
  // the buffer's target above one block: a block's pull below it would
  // empty the buffer each callback and the rate follow would chase it
  core.onMsg({ targetMs: Math.max(opts.targetMs || 160, 1000 * blockS + 80) });
  let last = 0;
  // TRLC-LINKS: REQ-DSO-265
  node.onaudioprocess = (e) => {
    const out = e.outputBuffer, t = e.playbackTime || ctx.currentTime;
    if (last && t - last > 1.5 * blockS && t - t0 > 3) {
      a.late = (a.late || 0) + 1;
      if (frames < 8192 && !a.regrow) a.regrow = setTimeout(() => sndRegrowPlayer(c, ctx, opts, frames * 2, core), 0);
    }
    last = t;
    core.render(out.getChannelData(0), out.getChannelData(1), t);
  };
  // TRLC-LINKS: REQ-DSO-265
  node.port = { postMessage: (m) => core.onMsg(m) };
  return node;
}

// sndRegrowPlayer swaps the page-thread player's node for one with a longer
// block, the same player (its buffer) behind it.
// TRLC-LINKS: REQ-DSO-265
function sndRegrowPlayer(c, ctx, opts, frames, core) {
  const a = c.audio;
  a.regrow = 0;
  if (!a.node || !a.ctx || a.ctx !== ctx) return;
  const old = a.node;
  a.node = sndMainPlayer(c, ctx, opts, frames, core);
  a.node.connect(ctx.destination);
  old.onaudioprocess = null;
  old.disconnect();
}

// sndLatencyText is the latency the listener hears now, part by part.
// TRLC-LINKS: REQ-DSO-265
function sndLatencyText(c) {
  const a = c.audio;
  if (!a.on || !a.ctx) return "";
  const buf = a.stat.fillMs || 0, out = 1000 * ((a.ctx.outputLatency || 0) + (a.ctx.baseLatency || 0) + (a.mainFrames || 0) / a.ctx.sampleRate);
  // The scope seals a stream bank about every 17 ms and the reply follows
  // it at once; that and the network are about 25 ms on a LAN.
  const dev = 25;
  return `latency ≈ ${Math.round(dev + buf + out)} ms (stream ~${dev} + buffer ${buf.toFixed(0)} + output ${out.toFixed(0)})`;
}
