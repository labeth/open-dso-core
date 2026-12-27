// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT
// app_trigger.js — every trigger type a scope's instrument state holds, from
// its caps (classic script; loaded after caps.js and app_core.js): a type list
// in which the types its trigger cannot run are disabled with the reason, and
// each setting of the running type as a row, read back from the status. A
// scope whose caps carry no trigger settings (one whose engine keeps its own
// trigger) keeps the page's four-type row and qualifier panels.
"use strict";

let trigBuiltFor = ""; // the caps generation and type the rows were built for
let trigRefusedSeen = 0; // the status's refusal count last shown

// trigSend applies one control and says a refusal.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-162
// TRLC-LINKS: REQ-DSO-301
async function trigSend(body) {
  // sendBody (app_controls.js, wrapped by app_shell.js) shows the pending
  // state and a refusal's reason beside the control
  return sendBody(body);
}

// trigEl makes an element with a class and text.
// TRLC-LINKS: REQ-DSO-011
function trigEl(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

// TRIG_LABELS name the settings as the rows show them; a setting without one
// shows its id.
const TRIG_LABELS = {
  source: "Source", slope: "Slope", level: "Level", level_low: "Low level", limit: "Time", lower: "Lower", upper: "Upper",
  coupling: "Coupling", noise_reject: "Noise reject", holdoff: "Holdoff", timeout: "Timeout", form: "Form", count: "Edge #",
  idle: "Idle", standard: "Standard", line: "Line", field: "Field", any_line: "Any line", positive: "Positive sync",
  lines: "Lines", frame_hz: "Frame rate", interlace: "Interlace", fields: "Fields", states: "Pattern", pattern_level: "Level",
  logic: "Logic", gate_source: "Qualifier", gate_level: "Qual. level", gate_form: "Qualified by", gate_high: "Qual. high",
  slope_a: "Pattern edge", data_source: "Data", data_level: "Data level", data_high: "Data high",
};

// trigTypeLabel is a type's name as the list shows it.
// TRLC-LINKS: REQ-DSO-011
function trigTypeLabel(id) {
  if (["i2c", "spi", "uart", "can", "lin"].includes(id)) return id.toUpperCase();
  const s = id.replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

// TRIG_ELSEWHERE are the settings the panel's own rows and the strip show
// (Source, Slope, Level, Holdoff): the caps' rows leave them out.
const TRIG_ELSEWHERE = new Set(["source", "slope", "level", "holdoff"]);

// trigInput is one setting's control.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-162
function trigInput(p, ch) {
  // TRLC-LINKS: REQ-DSO-011
  const send = (v) => {
    const body = { control: "trig." + p.id };
    if (typeof v === "string") body.text = v; else body.value = v;
    if (p.per_channel) body.ch = ch;
    trigSend(body);
  };
  const name = (TRIG_LABELS[p.id] || p.id.replace(/_/g, " ")) + (p.per_channel ? " " + chanName(ch + 1) : "");
  let e;
  switch (p.kind) {
    case "choice":
    case "source": {
      e = trigEl("select", p.per_channel ? "" : "grow");
      const opts = p.kind === "choice" ? p.choices : (caps.trigger.sources || []);
      for (const o of opts) { const op = trigEl("option", "", trigChoiceLabel(o)); op.value = o; e.appendChild(op); }
      // TRLC-LINKS: REQ-DSO-011
      e.onchange = () => send(e.value);
      break;
    }
    case "bool": {
      // Off / On as a segmented choice, as every two-way setting is shown
      e = trigEl("span", "seg");
      e.setAttribute("role", "radiogroup");
      e.dataset.kind = "bool";
      for (const [v, t] of [[0, "Off"], [1, "On"]]) {
        const b = trigEl("button", "", t);
        b.type = "button"; b.dataset.value = String(v);
        b.setAttribute("role", "radio"); b.setAttribute("aria-checked", "false");
        // TRLC-LINKS: REQ-DSO-011
        b.onclick = () => { trigBoolShow(e, v); send(v); };
        e.appendChild(b);
      }
      break;
    }
    case "states":
      e = trigEl("input", "w-md"); e.type = "text"; e.title = "H, L or X per input, comma separated";
      // TRLC-LINKS: REQ-DSO-011
      e.onchange = () => send(e.value);
      break;
    default:
      e = trigEl("input", "w-md");
      if (trigSI(p)) { e.type = "text"; e.inputMode = "text"; e.title = "A value with its prefix: 150n, 1.5 µs"; } else { e.type = "number"; e.step = p.kind === "int" ? "1" : "any"; }
      // TRLC-LINKS: REQ-DSO-011
      e.onchange = () => {
        if (!trigSI(p)) { const v = numTyped(e, name, e.dataset.was, { int: p.kind === "int" }); if (v !== null) send(v); return; }
        const v = parseSI(e.value, p.unit);
        if (Number.isFinite(v)) { e.dataset.was = e.value; send(v); return; }
        const why = name + " not changed: " + (e.value.trim() ? "that is not a value with its unit, as 150n." : "a value is needed.");
        e.value = e.dataset.was || "";
        shellRefuse(e, why);
      };
  }
  e.dataset.trig = p.id;
  if (trigSI(p)) e.dataset.si = p.unit;
  if (p.per_channel) e.dataset.ch = String(ch);
  e.setAttribute("aria-label", "trigger " + (TRIG_LABELS[p.id] || p.id) + (p.per_channel ? " " + chanName(ch + 1) : ""));
  return e;
}

// trigChoiceLabel writes a choice of the caps for people: dc reads DC,
// hf_reject HF reject, rising Rising.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-308
function trigChoiceLabel(o) {
  const t = String(o).replace(/_/g, " ").replace(/\b(ac|dc|hf|lf)\b/gi, (m) => m.toUpperCase()).replace(/^c(\d)$/i, "CH$1");
  return t.charAt(0).toUpperCase() + t.slice(1);
}

// trigSI reports a setting shown and typed with an SI prefix (150 ns, not
// 1.5e-7).
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-308
function trigSI(p) { return p.kind === "number" && (p.unit === "s" || p.unit === "V"); }

// trigBoolShow marks an Off/On choice's value.
// TRLC-LINKS: REQ-DSO-011
function trigBoolShow(e, v) {
  for (const b of e.children) { const on = +b.dataset.value === (v ? 1 : 0); b.classList.toggle("on", on); b.setAttribute("aria-checked", String(on)); }
}

// trigBuild lays the type list (in the Type row above Level) and the running
// type's other rows out in box.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-164
function trigBuild(box, tc, type) {
  const hold = document.getElementById("holdRow"); // kept, below the coupling
  if (hold && box.contains(hold)) box.before(hold);
  box.replaceChildren();
  // one select for good: All settings shows a copy of it
  const row = trigEl("div", "r"), sel = document.getElementById("trigType") || trigEl("select");
  sel.replaceChildren();
  sel.id = "trigType"; sel.setAttribute("aria-label", "trigger type");
  for (const a of tc.type_avail) {
    const op = trigEl("option", "", trigTypeLabel(a.id) + (a.ok ? "" : " (not here)"));
    op.value = a.id; op.disabled = !a.ok; if (a.why) op.title = a.why;
    sel.appendChild(op);
  }
  if (!tc.type_avail.some((a) => a.id === type)) { // the serial trigger, armed in BUS: named, not picked here
    const op = trigEl("option", "", trigTypeLabel(type));
    op.value = type; op.disabled = true; op.title = "Armed in BUS, Trigger on bytes";
    sel.appendChild(op);
  }
  sel.value = type;
  // TRLC-LINKS: REQ-DSO-011
  sel.onchange = () => trigSend({ control: "trigtype", text: sel.value });
  sel.className = "grow";
  row.append(trigEl("span", "l", "Type"), sel);
  const tb = document.getElementById("trigTypeBox");
  if (tb) tb.replaceChildren(row); else box.appendChild(row);
  for (const p of (tc.params[type] || [])) {
    if (TRIG_ELSEWHERE.has(p.id) && !p.per_channel) continue;
    const r = trigEl("div", "r");
    r.appendChild(trigEl("span", "l", TRIG_LABELS[p.id] || p.id.replace(/_/g, " ")));
    if (p.per_channel) {
      for (let ch = 0; ch < caps.channels.length; ch++) { r.appendChild(trigEl("span", "hint", chanName(ch + 1))); r.appendChild(trigInput(p, ch)); }
    } else r.appendChild(trigInput(p, 0));
    if (p.unit && !trigSI(p)) r.appendChild(trigEl("span", "hint", p.unit));
    box.appendChild(r);
  }
  if (hold) {
    const c = box.querySelector('[data-trig="coupling"]');
    if (c) c.closest(".r").after(hold); else box.prepend(hold);
  }
  const why = trigEl("div", "sub warn"); why.id = "trigRefused"; why.hidden = true; why.setAttribute("aria-live", "polite");
  box.appendChild(why);
}

// trigFill shows the status's settings, except in the control being edited.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-164
function trigFill(box, tr) {
  const vals = tr.params || {};
  for (const e of box.querySelectorAll("[data-trig]")) {
    if (held(e)) continue;
    let v = vals[e.dataset.trig];
    if (Array.isArray(v)) v = v[+e.dataset.ch];
    if (v === undefined) continue;
    if (e.dataset.kind === "bool") trigBoolShow(e, v); else if (e.type === "checkbox") e.checked = !!v; else if (e.dataset.si) { e.value = fmtField(v, e.dataset.si); e.removeAttribute("aria-invalid"); } else e.value = String(v);
    e.dataset.was = e.value; // what a refused text gives back
  }
  const type = document.getElementById("trigType"); // a pick the scope refused goes back
  if (type && !held(type) && type.value !== tr.type) type.value = tr.type;
  const why = box.querySelector("#trigRefused");
  if (why && tr.refused && (tr.refused_seq || 0) !== trigRefusedSeen) {
    trigRefusedSeen = tr.refused_seq || 0;
    why.textContent = "Not taken: " + tr.refused; why.hidden = false;
  }
}

// trigFollow builds and fills the trigger's rows from the caps and the
// status; on a scope whose caps carry no settings it leaves the page as is.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-164
function trigFollow() {
  const box = document.getElementById("trigAll"), tc = caps && caps.trigger;
  if (!box) return;
  if (!tc || !tc.params || !tc.type_avail) { box.hidden = true; return; }
  box.hidden = false;
  const tt = document.getElementById("ttype"), q = document.getElementById("qualrow");
  if (tt && tt.closest(".r")) tt.closest(".r").hidden = true;
  if (q) q.hidden = true;
  const tr = (typeof st !== "undefined" && st && st.trig) || {};
  if (!tr.type) return;
  const key = (caps.caps_gen || 0) + "/" + tr.type;
  if (key !== trigBuiltFor) { trigBuild(box, tc, tr.type); trigBuiltFor = key; }
  trigFill(box, tr);
}

if (typeof module !== "undefined") module.exports = { trigTypeLabel };
