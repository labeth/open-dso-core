// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// BUS's Visual pictures wear the scope's skin (REQ-DSO-323): no colour of
// their own but the piano's keys and an LED's own light, and in every skin,
// mode and colour-blind variant what they write and draw is told from the
// card. In the Night colours they had, Day showed near-white on white.
"use strict";
const assert = require('node:assert/strict'), fs = require('node:fs'), vm = require('node:vm');
const files = ['app_visual.js', 'app_visual_draw.js', 'app_visual_audio.js'];
const css = fs.readFileSync('../design/tokens.css', 'utf8');

// skins are every skin's tokens: the root's, then each rule that names it.
const skins = { night: {} };
for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) for (const n of m[1].matchAll(/data-skin="([^"]+)"/g)) skins[n[1]] = {};
for (const name in skins) for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
  const names = [...m[1].matchAll(/data-skin="([^"]+)"/g)].map((x) => x[1]);
  if (names.length ? names.includes(name) : /:root/.test(m[1])) for (const t of m[2].matchAll(/--([\w-]+):\s*(#[0-9a-f]{6})/g)) skins[name][t[1]] = t[2];
}
assert.ok(Object.keys(skins).length >= 40, "every skin read: " + Object.keys(skins).length);
// lum is a colour's relative luminance, contrast two colours' (WCAG).
// TRLC-LINKS: REQ-DSO-323
const lum = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16) / 255).map((v) => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
  .reduce((s, v, i) => s + v * [0.2126, 0.7152, 0.0722][i], 0);
// TRLC-LINKS: REQ-DSO-323
const contrast = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };

const bad = [];
for (const f of files) {
  let fn = "";
  fs.readFileSync(f, 'utf8').split("\n").forEach((l, i) => {
    const d = /^(?:async )?function (\w+)/.exec(l);
    if (d) fn = d[1];
    if (["visDrawPianoKeys", "visMix"].includes(fn) || /lit edge|shaded side/.test(l)) return;
    if (/"#[0-9a-fA-F]{3,8}"|"hsl/.test(l)) bad.push(f + ":" + (i + 1) + " " + (l.match(/"(?:#[0-9a-fA-F]{3,8}|hsl)/g) || []).join(" "));
  });
}
const draw = fs.readFileSync('app_visual_draw.js', 'utf8'), from = draw.indexOf('// VIS_CH_TOKENS colour');
const used = new Set(files.flatMap((f) => [...fs.readFileSync(f, 'utf8').matchAll(/ink\(([^()]*)\)/g)].flatMap((m) => [...m[1].matchAll(/"([\w-]+)"/g)].map((x) => x[1]))));
if (from >= 0) {
  const c = {};
  vm.createContext(c);
  vm.runInContext(draw.slice(from, draw.indexOf('// visDcfHint says')), c);
  for (const [name, t] of Object.entries(skins)) {
    c.skinNow = name;
    // TRLC-LINKS: REQ-DSO-323
    c.ink = (k) => t[k];
    for (const k of used) assert.ok(t[k], name + " has no colour " + k);
    // TRLC-LINKS: REQ-DSO-323
    const reads = (what, fg, ground, floor) => { const r = contrast(fg, ground); if (r < floor) bad.push(`${name}: ${what} has contrast ${r.toFixed(2)}, at least ${floor}`); };
    const dark = /dark/.test(name) ? 0.6 : 1; // the Dark room is dim on purpose
    for (const g of ["card", "ctrl"]) for (const k of ["text", "dim"]) reads(k + " on " + g, t[k], t[g], 4.5 * dark);
    reads("a lit key's label", t["accent-ink"], t.accent, 4.5 * dark);
    for (const k of ["accent", "warn", "dec-good", "trigger", "c1", "c2"]) reads(k, t[k], t.card, 3 * dark);
    for (let ch = 0; ch < 16; ch++) reads("MIDI channel " + (ch + 1), c.visChColour(ch), t.card, 3 * dark);
    assert.equal(new Set(Array.from({ length: 8 }, (_, ch) => c.visChColour(ch))).size, 8, name + ": the first eight channels differ");
  }
}
assert.deepEqual(bad, []);
console.log('ALL PASS');
