// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES
// comp_parity_driver.cjs — evaluate the falloff-compensation reference
// implementation (../webclient/superres_comp.js) on the payload the Go test
// builds (response tables, frequency-grid curves, auto-sizing cases, full
// srCompensate cases) and print the results as JSON. Run by
// comp_jsparity_test.go.
"use strict";
const fs = require("fs");
const C = require(require("path").resolve(process.argv[3] || "../webclient", "superres_comp.js"));
const inp = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const tables = inp.tables || [];
const out = { curves: [], autos: [], comps: [] };

// mkOpts mirrors the JS call sites: a partial opts object completed from
// SRCOMP_DEFAULT (srCompGain itself is always handed a completed object).
// TRLC-LINKS: REQ-DSO-142
const mkOpts = (o) => Object.assign({}, C.SRCOMP_DEFAULT, o || {});

for (const c of inp.curves || []) {
  const tab = tables[c.table];
  const o = mkOpts(c.opts);
  const gain = [], cal = [], target = [];
  for (const f of inp.freqs) {
    gain.push(C.srCompGain(f, o, tab));
    cal.push(C.srCompCalH(f, tab));
    target.push(C.srCompTargetH(f, o.fbw, o.order));
  }
  const info = C.srCompInfo(c.opts || {}, tab);
  out.curves.push({ gain, cal, target, peakBoostDb: info.peakBoostDb, recoveredF3: info.recoveredF3, measF3: info.measF3 });
}

for (const a of inp.autos || []) {
  const tab = tables[a.table];
  const o = C.srCompAuto(a.bitsGained, a.rawNyqHz, a.spend, tab);
  const info = C.srCompInfo(o, tab);
  out.autos.push({
    fbw: o.fbw, eps: o.eps, gmax: o.gmax, budgetDb: o.budgetDb,
    peakBoostDb: info.peakBoostDb, recoveredF3: info.recoveredF3, measF3: info.measF3,
  });
}

for (const cc of inp.comps || []) {
  const tab = tables[cc.table];
  const mean = Float32Array.from(cc.mean);
  const opts = cc.auto ? C.srCompAuto(cc.auto.bitsGained, cc.auto.rawNyqHz, cc.auto.spend, tab) : (cc.opts || {});
  const r = C.srCompensate(mean, cc.dtFine, opts, tab);
  out.comps.push({ comp: Array.from(r.comp) });
}

process.stdout.write(JSON.stringify(out));
