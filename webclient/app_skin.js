// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_skin.js — the page wears the scope's colour skin (classic script; shares
// app.js globals): the skin's name goes on <html data-skin>, where tokens.css
// holds each skin's colours, and the canvases' colours are read from there.
"use strict";

// skinNow is the skin worn; Night, the default, is the page without data-skin.
let skinNow = "night";
const inkCache = {};

// ink is a design token's colour for a canvas. night is what Night draws
// where its own colour is no token.
// TRLC-LINKS: REQ-DSO-323
function ink(token, night) {
  if (night && skinNow === "night") return night;
  return inkCache[token] || (inkCache[token] = css.getPropertyValue("--" + token).trim());
}

// skinInks reads the colours the canvases keep by name (app.js).
// TRLC-LINKS: REQ-DSO-323
function skinInks() {
  for (const k in inkCache) delete inkCache[k];
  for (const k in chanColorCache) delete chanColorCache[k];
  C1COL = ink("c1"); C2COL = ink("c2"); CURCOL = ink("cursor"); MATHCOL = ink("math"); TRIGCOL = ink("trigger");
  SRCOL = ink("sr"); // super-res overlay (shared with the LCD)
  FFTCUR = ink("fft-cursor"); FFTMARK = ink("fft-mark-bg"); GRIDMINOR = ink("grid-minor");
  TRIGLEVEL = ink("trig-level"); TRIGZERO = ink("trig-zero"); GRIDCOL = ink("grid"); AXISCOL = ink("axis"); DIMCOL = ink("dim");
  REFCOL.A = ink("ref"); REFCOL.B = ink("ref-b");
  const good = ink("dec-good"), bad = ink("dec-bad"), id = ink("dec-id"), rw = ink("dec-rw"), warn = ink("dec-warn"), gap = ink("dec-gap");
  Object.assign(DECCOL, {
    start: good, stop: bad, addr: id, rw, ack: good, nak: bad, data: ink("dec-data"),
    "frame-error": bad, "crc-error": bad, "parity-error": warn, gap, idle: ink("dec-idle"),
    // SENT (sync/crc/pause), CAN (sof/id/rtr/ide/dlc/crc)
    sync: good, crc: id, pause: gap, sof: good, id, rtr: rw, ide: rw, dlc: warn,
  });
  // the picked components: C1's warm, C2's cool
  COMPCOLS[1].splice(0, 5, ink("warn", "#ff9f1c"), ink("c1", "#ffe14f"), ink("dec-data"), ink("stop-text", "#ffb86b"), ink("trigger", "#ffd24f"));
  COMPCOLS[2].splice(0, 5, ink("c2", "#ff7ac8"), ink("dec-good", "#8cff5a"), ink("math"), ink("ref", "#ff9ed8"), ink("accent", "#6bffb8"));
}

// skinFollow puts on the skin the scope shows (its status; none named: Night),
// whoever chose it.
// TRLC-LINKS: REQ-DSO-323
function skinFollow() {
  const d = st && st.panel && st.panel.Display;
  const name = (d && d.Skin) || "night";
  if (!d || name === skinNow) return;
  skinNow = name;
  if (name === "night") delete document.documentElement.dataset.skin; else document.documentElement.dataset.skin = name;
  skinInks();
  chanStyles();
  RU.was[0] = NaN; // the rulers paint only what changed: again, in the new colours
  if (GLR && !GLR.lost()) GLR.persistClear(); // the afterglow holds the old colours
  if (typeof ejRender === "function") ejRender(true); // a held eye too
  if (typeof visDraw === "function") visDraw(true); // and the Visual view
  scheduleRender();
}

// SKINROWS are the page's controls of the look and the scope's rows they are.
const SKINROWS = [["skinSel", "sys.skin"], ["skinMode", "sys.mode"], ["skinCvd", "sys.cvd"], ["skinFace", "sys.typeface"]];

// LOOK_GONE are the page's look controls that the scope cannot change now: a
// touch layout has one typeface. The page does not offer them.
const LOOK_GONE = new Set();

// skinRow shows one of the scope's rows in the page's own control, and takes
// the control away while the scope says the row cannot be changed.
// TRLC-LINKS: REQ-DSO-323, REQ-DSO-324, REQ-DSO-418
function skinRow(el, row) {
  if (!row || row.Value === undefined || !row.Options) return;
  if (el.options.length !== row.Options.length) el.replaceChildren(...row.Options.map((o) => new Option(o.Text, o.Value)));
  setFromStatus(el, row.Value);
  const gone = row.Available === false;
  if (gone === LOOK_GONE.has(el.id)) return;
  if (gone) LOOK_GONE.add(el.id); else LOOK_GONE.delete(el.id);
  el.disabled = gone;
  const line = el.closest(".r");
  if (line) line.hidden = gone;
  if (allBuilt) allFilterApply();
}

skinInks();
for (const [id, row] of SKINROWS) {
  // TRLC-LINKS: REQ-DSO-323, REQ-DSO-324
  $(id).onchange = () => sheetSet(row, +$(id).value);
}
