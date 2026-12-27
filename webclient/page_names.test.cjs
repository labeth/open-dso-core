// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// The scripts of a page share one scope: a name two of them declare with const,
// let or class stops the second script whole.
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs");
for (const page of ["ui.html", "remote.html"]) {
  const by = new Map();
  for (const [, file] of fs.readFileSync(page, "utf8").matchAll(/<script src="([^"]+)"/g)) {
    if (!fs.existsSync(file)) continue; // the server makes it
    for (const [, kind, list] of fs.readFileSync(file, "utf8").matchAll(/^(const|let|class|(?:async )?function\*?) +([^\n]*)/gm)) {
      const names = /^(const|let)$/.test(kind) && !/^[{[]/.test(list)
        ? [...list.matchAll(/(?:^|, )([A-Za-z_$][\w$]*)(?= *(?:=[^=>]|,|;))/g)].map((m) => m[1]) : [/^[\w$]*/.exec(list)[0]];
      for (const name of new Set(names.filter(Boolean))) {
        const was = by.get(name);
        assert.ok(!was || was.file === file || /function/.test(kind) && /function/.test(was.kind), `${page}: ${name} is declared in ${was && was.file} and in ${file}`);
        by.set(name, { file, kind });
      }
    }
  }
  assert.ok(by.size > 50, `${page}: ${by.size} names found`);
}
console.log("ALL PASS");
