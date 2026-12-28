// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// capsReload() must wait for an in-flight capsFollow() fetch and complete a
// fresh /api/caps read without letting the stale capsFollow() reply overwrite
// caps; capsFollow() records the returned document's caps_gen rather than the
// status's older generation. Run by TestNodeJS (node_test.go).
"use strict";
const assert = require("node:assert/strict"), fs = require("node:fs"), path = require("node:path"), vm = require("node:vm");

const capsSrc = fs.readFileSync(path.join(__dirname, "caps.js"), "utf8");
const topCaps = capsSrc.slice(0, capsSrc.indexOf("// CAPS_HOOKS are"));

// TRLC-LINKS: REQ-DSO-204
function makeCtx(fetchImpl) {
  const applied = [];
  const c = {
    st: { caps_gen: 1 },
    STATUS_WAIT_MS: 5000,
    // TRLC-LINKS: REQ-DSO-204
    within: () => ({}),
    // TRLC-LINKS: REQ-DSO-204
    fetch: (...a) => fetchImpl(...a),
    // TRLC-LINKS: REQ-DSO-204
    capsApply() { applied.push({ gen: c.getCaps().caps_gen, chain: (c.getCaps().vertical && c.getCaps().vertical.chain) || [] }); },
    Promise, Object, Array,
  };
  vm.createContext(c);
  vm.runInContext(topCaps + "\nfunction getCaps() { return caps; } function getGenSeen() { return capsGenSeen; }", c);
  return { c, applied };
}

(async () => {
  // 1. capsReload() while capsFollow() has a pre-calibration GET /api/caps in flight
  {
    let releaseFirst, fetchCount = 0;
    const ch1 = { ch: 1, probe: 10, df_hz: 4e6, h: [1, 0.8, 0.6], f3_hz: 8e6 };
    const { c, applied } = makeCtx(async () => {
      const n = ++fetchCount;
      if (n === 1) {
        return new Promise((res) => {
          // TRLC-LINKS: REQ-DSO-204
          releaseFirst = () => res({
            ok: true, status: 200,
            // TRLC-LINKS: REQ-DSO-204
            json: async () => ({ caps_gen: 1, vertical: {} }),
          });
        });
      }
      return {
        ok: true, status: 200,
        // TRLC-LINKS: REQ-DSO-204
        json: async () => ({ caps_gen: 2, vertical: { chain: [ch1] } }),
      };
    });

    const followP = c.capsFollow();
    assert.equal(fetchCount, 1, "capsFollow started first fetch");
    const reloadP = c.capsReload();
    releaseFirst();
    const ok = await reloadP;
    await followP;

    assert.equal(ok, true, "capsReload waited and completed a fresh fetch");
    assert.equal(fetchCount, 2, "second fresh /api/caps fetch ran after capsFollow");
    assert.equal(c.getCaps().caps_gen, 2, "post-calibration caps installed");
    assert.equal(c.getCaps().vertical.chain.length, 1, "measured chain present");
    assert.equal(c.getGenSeen(), 2, "capsGenSeen matches fresh caps_gen");
    assert.ok(applied.every((a) => a.gen === 2), "stale pre-calibration caps were never applied");
  }

  // 2. capsFollow() records got.caps_gen when present (not st.caps_gen)
  {
    let n = 0;
    const { c } = makeCtx(async () => {
      n++;
      return {
        ok: true, status: 200,
        // TRLC-LINKS: REQ-DSO-204
        json: async () => ({ caps_gen: n === 1 ? 1 : 2, vertical: {} }),
      };
    });
    c.st = { caps_gen: 2 };
    await c.capsFollow();
    assert.equal(c.getGenSeen(), 1, "capsFollow records got.caps_gen (1) instead of st.caps_gen (2)");
    await c.capsFollow();
    assert.equal(n, 2, "next capsFollow retries because capsGenSeen (1) !== st.caps_gen (2)");
    assert.equal(c.getGenSeen(), 2);
  }

  console.log("ALL PASS");
})().catch((e) => { console.error(e); process.exit(1); });
