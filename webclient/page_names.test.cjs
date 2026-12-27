// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The scripts of a page share one scope: a name two of them declare with const,
// let or class stops the second script whole, and of two functions of one name the
// later silently takes the place of the other, as after a merge.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs");
// declared is the number of names the scripts, [name, text] each, declare; it throws
// at one that two of them do, or one a function twice.
// TRLC-LINKS: REQ-DSO-161
function declared(page, scripts) {
  const by = new Map();
  for (const [file, text] of scripts) {
    for (const [, kind, list] of text.matchAll(/^(const|let|class|(?:async )?function\*?) +([^\n]*)/gm)) {
      const names = /^(const|let)$/.test(kind) && !/^[{[]/.test(list)
        ? [...list.matchAll(/(?:^|, )([A-Za-z_$][\w$]*)(?= *(?:=[^=>]|,|;))/g)].map((m) => m[1]) : [/^[\w$]*/.exec(list)[0]];
      for (const name of new Set(names.filter(Boolean))) {
        const was = by.get(name);
        assert.ok(!was || was.file === file && !(/function/.test(kind) && /function/.test(was.kind)), `${page}: ${name} is declared in ${was && was.file} and in ${file}`);
        by.set(name, { file, kind });
      }
    }
  }
  return by.size;
}
for (const page of ["ui.html", "remote.html"]) {
  const files = [...fs.readFileSync(page, "utf8").matchAll(/<script src="([^"]+)"/g)].map((m) => m[1]).filter((f) => fs.existsSync(f)); // the server makes the others
  const n = declared(page, files.map((f) => [f, fs.readFileSync(f, "utf8")]));
  assert.ok(n > 50, `${page}: ${n} names found`);
}
// what it refuses, and what it lets pass: a function wrapped by an assignment
const one = "function draw() {}\n";
for (const two of [one, "async function draw() {}\n", "const draw = 1;\n"]) assert.throws(() => declared("p", [["a.js", one], ["b.js", two]]), /draw is declared in a\.js and in b\.js/);
assert.throws(() => declared("p", [["a.js", one + one]]), /draw is declared/);
assert.equal(declared("p", [["a.js", one], ["b.js", "draw = wrap(draw);\n"]]), 1);
console.log("ALL PASS");
