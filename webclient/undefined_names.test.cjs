// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// Every name a page's scripts read is declared where they read it, by another
// script of the page, or by the browser: one that is not ends the function in an
// error, and only when it runs. The scripts are parsed by the parser node has for
// itself, which it shows with --expose-internals.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs");
if (!process.execArgv.includes("--expose-internals")) {
  const r = require("node:child_process").spawnSync(process.execPath, ["--expose-internals", __filename], { stdio: "inherit" });
  process.exit(r.status === null ? 1 : r.status);
}
const acorn = require("internal/deps/acorn/acorn/dist/acorn");

// what a browser has beside the names node has too
const BROWSER = new Set(`arguments window document location history screen localStorage sessionStorage indexedDB
  addEventListener removeEventListener dispatchEvent requestAnimationFrame cancelAnimationFrame innerWidth innerHeight
  devicePixelRatio getComputedStyle matchMedia getSelection confirm alert prompt open close scrollTo self top parent name
  Image Option Audio AudioContext OfflineAudioContext AudioWorkletNode AudioWorkletProcessor registerProcessor sampleRate currentTime
  currentFrame Worker MutationObserver ResizeObserver IntersectionObserver Element HTMLElement HTMLInputElement
  HTMLSelectElement Node KeyboardEvent PointerEvent MouseEvent WheelEvent CSS FileReader OffscreenCanvas Path2D
  ImageData DOMParser caches clients importScripts postMessage onmessage isSecureContext visualViewport`.split(/\s+/));

// undefinedIn are the names of code that nothing declares: [name, line].
// known are the names declared elsewhere; tops takes those the code declares for all.
// TRLC-LINKS: REQ-DSO-180
function undefinedIn(code, known, tops) {
  const tree = acorn.parse(code, { ecmaVersion: "latest", sourceType: "script", locations: true }), out = [];
  // the names pattern p declares, added to scope s
  // TRLC-LINKS: REQ-DSO-180
  const bind = (p, s) => {
    if (!p) return;
    if (p.type === "Identifier") s.add(p.name);
    else if (p.type === "ObjectPattern") for (const q of p.properties) bind(q.value || q.argument, s);
    else if (p.type === "ArrayPattern") for (const q of p.elements) bind(q, s);
    else if (p.type === "AssignmentPattern") bind(p.left, s);
    else if (p.type === "RestElement") bind(p.argument, s);
  };
  // TRLC-LINKS: REQ-DSO-180
  const kids = (n) => Object.keys(n).filter((k) => k !== "loc").flatMap((k) => n[k]).filter((c) => c && typeof c.type === "string");
  // TRLC-LINKS: REQ-DSO-180
  const isFn = (n) => /Function/.test(n.type);
  // the var names of a function's body, however deep, but not of a function in it
  // TRLC-LINKS: REQ-DSO-180
  const vars = (n, s) => {
    if (n.type === "VariableDeclaration" && n.kind === "var") for (const d of n.declarations) bind(d.id, s);
    for (const c of kids(n)) if (!isFn(c)) vars(c, s);
  };
  // the names the statements of one block declare
  // TRLC-LINKS: REQ-DSO-180
  const block = (list, s) => {
    for (const n of list) {
      if (n.type === "VariableDeclaration") for (const d of n.declarations) bind(d.id, s);
      else if (/^(Function|Class)Declaration$/.test(n.type)) s.add(n.id.name);
    }
    return s;
  };
  // TRLC-LINKS: REQ-DSO-180
  const walk = (n, scopes) => {
    if (n.type === "Identifier") {
      if (!scopes.some((s) => s.has(n.name))) out.push([n.name, n.loc.start.line]);
      return;
    }
    if (n.type === "UnaryExpression" && n.operator === "typeof" && n.argument.type === "Identifier") return; // asks
    let own = null;
    if (isFn(n)) {
      own = new Set(n.type === "ArrowFunctionExpression" ? [] : ["arguments"]);
      if (n.id) own.add(n.id.name);
      for (const p of n.params) bind(p, own);
      vars(n.body, own);
    } else if (n.type === "BlockStatement" || n.type === "StaticBlock") own = block(n.body, new Set());
    else if (n.type === "SwitchStatement") own = block(n.cases.flatMap((c) => c.consequent), new Set());
    else if (/^For/.test(n.type)) own = block([n.init || n.left].filter(Boolean), new Set());
    else if (n.type === "CatchClause") { own = new Set(); bind(n.param, own); }
    else if (n.type === "ClassExpression" && n.id) own = new Set([n.id.name]);
    const inner = own ? [own, ...scopes] : scopes;
    for (const c of kids(n)) {
      if (n.type === "MemberExpression" && c === n.property && !n.computed) continue;
      if (/^(Property|MethodDefinition|PropertyDefinition)$/.test(n.type) && c === n.key && c !== n.value && !n.computed) continue;
      if (c === n.label || n.type === "MetaProperty") continue;
      walk(c, inner);
    }
  };
  const top = block(tree.body, tops || new Set());
  vars(tree, top);
  if (known) walk(tree, [top, known]);
  return out;
}

const js = new Set([...Object.getOwnPropertyNames(globalThis), "undefined"].filter((n) => !/^(process|global|Buffer|setImmediate|clearImmediate)$/.test(n)));
// TRLC-LINKS: REQ-DSO-180
const known = (...sets) => ({
  // TRLC-LINKS: REQ-DSO-180
  has: (n) => js.has(n) || BROWSER.has(n) || sets.some((s) => s.has(n)) });

// it finds what it is for
// TRLC-LINKS: REQ-DSO-180
const seen = (code) => undefinedIn(code, known()).map(([n]) => n).join();
assert.equal(seen("function f(a) { const p = 1; return a * p; } function g(x) { return p(x); }"), "p", "a name of another function");
assert.equal(seen("const {a: [b], ...c} = {}; for (const d of b) { var e = c.x[d] } e; try {} catch (h) { h } typeof i"), "", "every way to declare one");
assert.equal(seen("j = 1; ({k, l: 2}); class M { n() { return M } }"), "j,k", "a write, and the short form of a property");

// the scripts that run in one scope: a page's, and a worker's with those it loads
// TRLC-LINKS: REQ-DSO-180
const listed = (text) => [...text.matchAll(/"([^"]+\.js)"/g)].map((m) => m[1]);
const scopes = { "ui.html": [], "remote.html": [], "webdec_worker.js": [], "sound_analysis.js": [] };
for (const root of Object.keys(scopes)) {
  const text = fs.readFileSync(root, "utf8");
  scopes[root] = (/html$/.test(root) ? [...text.matchAll(/<script src="([^"]+)"/g)].map((m) => m[1])
    : [...[...text.matchAll(/^importScripts\(([^;]*)\);/gm)].flatMap((m) => listed(m[1])), root]).filter((f) => fs.existsSync(f)); // the server makes the others
  assert.ok(scopes[root].length > 1, `${root}: ${scopes[root]}`);
}
const bad = [];
for (const [root, files] of Object.entries(scopes)) {
  const all = new Set();
  for (const f of files) {
    const code = fs.readFileSync(f, "utf8");
    undefinedIn(code, null, all);
    for (const [, name] of code.matchAll(/\b(?:window|globalThis)\.(\w+) *=(?!=)/g)) all.add(name);
  }
  for (const f of files) {
    const code = fs.readFileSync(f, "utf8"), node = new Set(["module", "require"].filter(() => /typeof module\b/.test(code))); // it asks whether a test loads it
    for (const [name, line] of undefinedIn(code, known(all, node))) bad.push(`${root}: ${f}:${line}: ${name}`);
  }
}
assert.deepEqual(bad, [], "names nothing declares");
console.log("ALL PASS");
