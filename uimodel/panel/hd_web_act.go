// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// What a web page does with the drawers' controls. A control is named by its
// place and its row; the place must still hold that row. Everything runs on
// the panel's goroutine, as a remote's settings do.

// errMoved: the page's drawer is older than the scope's.
var errMoved = errors.New("the scope's settings have changed: look again")

// Use does what call asks and gives the drawers after it.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) Use(call uimodel.DrawerCall) uimodel.DrawerResult {
	var res uimodel.DrawerResult
	got := p.c.remoteCall(call.Row, func() SetResult {
		p.mu.Lock()
		defer p.mu.Unlock()
		defer p.c.afterInput()
		step, sweep, err := p.use(&call)
		out := SetResult{OK: err == nil, Row: call.Row}
		if err != nil {
			out.Error = err.Error()
		}
		if step != nil {
			out.Value = *step
		}
		if sweep {
			out.Autoset = 1
		}
		return out
	})
	res.OK, res.Error, res.Notice, res.Autoset = got.OK, got.Error, got.Notice, got.Autoset != 0
	if st, ok := got.Value.(uimodel.DrawerStep); ok {
		res.Step = &st
	}
	res.Drawers = p.Drawers(call.Reference)
	return res
}

// use is Use on the panel's goroutine under p.mu: the step it made, whether it
// began or ended Auto setup, or why it was not done.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) use(call *uimodel.DrawerCall) (step *uimodel.DrawerStep, sweep bool, err error) {
	c := p.c
	p.settle()
	if row := call.Row; !hdScreens(row) && call.Drawer != hdDrawScreen && row != "sys.autoset" && row != "sys.print" {
		if err := c.makeWay(); err != nil {
			return nil, false, err
		}
		p.settle()
	}
	switch call.Op {
	case uimodel.DrawerOpUndo, uimodel.DrawerOpRedo:
		return nil, false, p.travel(call.Op == uimodel.DrawerOpUndo, call.N)
	case uimodel.DrawerOpChoose, uimodel.DrawerOpStep, uimodel.DrawerOpText, uimodel.DrawerOpPress:
	default:
		return nil, false, fmt.Errorf("no operation %q", call.Op)
	}
	if scr, ok := p.sw.(hdScreenPage); ok && call.Drawer == hdDrawScreen {
		return nil, false, scr.useScreen(call)
	}
	var ct touchui.Control
	var name, from string
	do := func(h *hdFill) error {
		place := webPlace(h, call)
		if place == nil {
			return errMoved
		}
		if ct = h.control(place); ct.Kind == touchui.Text && ct.Label == "" {
			return errMoved
		}
		if ct.Off != "" {
			return errors.New(ct.Off)
		}
		name, from = webStepName(place, &ct, call), h.stepWord(&ct)
		return nil
	}
	p.act.Reference = clampInt(call.Reference, 0, 1)
	p.with(&p.act, func(h *hdFill) { err = do(h) })
	if err != nil {
		return nil, false, err
	}
	if hdScreens(ct.Row) { // the screen's: no setting, no step
		if p.sw == nil {
			return nil, false, errors.New(hdOnlyScope) //nolint:staticcheck // ST1005: a reason of the screen, shown as it is
		}
		if call.Op != uimodel.DrawerOpChoose {
			return nil, false, errMoved
		}
		p.sw.SetHDSwitch(ct.Row, call.N != 0)
		return nil, false, nil
	}
	r := rowByID[ct.Row]
	if r == nil {
		return nil, false, errMoved
	}
	if c.AutosetBusy() { // its key again ends it
		return nil, true, c.runApart(hdActs(c.snap(), r)[0].run)
	}
	before := p.keep(r)
	run := p.runOf(call, &ct, r)
	if run == nil {
		return nil, false, fmt.Errorf("%s has no such choice", name)
	}
	sweeps := c.sweeps()
	if err = c.runApart(run); err != nil {
		return nil, false, err
	}
	w := &pageSweep{number: c.sweeps(), before: before, main: r.id, name: name}
	if w.number == sweeps {
		w.number = 0
	}
	if w.number != 0 || c.searching() {
		p.steps.sweep = w
		c.keeper().Go("the wait for Auto setup", func() { p.waitSweep(w) })
		return nil, w.number != 0, nil
	}
	to, took := "", true
	p.with(&p.act, func(h *hdFill) {
		if place := webPlace(h, call); place != nil {
			after := h.control(place)
			to = h.stepWord(&after)
			took = call.Op != uimodel.DrawerOpChoose || h.stands(&after, r, call.N) || to != from
		}
	})
	stays := to
	if from == to {
		from, to = "", "" // a button: its name says it
	}
	if !webNoStep[r.id] {
		step = p.note(before, r.id, name, from, to, call.Op == uimodel.DrawerOpStep)
		if step == nil && !took { // this trigger or this board has no such setting
			return nil, false, fmt.Errorf("%s stays at %s: it has no other here", name, stays)
		}
	}
	c.remoteLine(r.id, strings.TrimSuffix("REMOTE  "+name+" "+to, " "))
	return step, false, nil
}

// runApart runs an action for a page: the scope's own menus stay as they are.
// TRLC-LINKS: REQ-DSO-418
func (c *Controller) runApart(run func(*Controller) error) error {
	c.mu.Lock()
	c.apiDepth++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.apiDepth--
		c.mu.Unlock()
	}()
	return run(c)
}

// searching reports a search for the bus that runs.
// TRLC-LINKS: REQ-DSO-418
func (c *Controller) searching() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ui.busDetecting
}

// sweeps numbers the Auto setup begun last.
// TRLC-LINKS: REQ-DSO-418
func (c *Controller) sweeps() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.autosetRun
}

// stands reports whether choice n of ct, of row r, is the one that is on. A
// link shows only the one that is on, so the row is asked.
// TRLC-LINKS: REQ-DSO-418
func (h *hdFill) stands(ct *touchui.Control, r *row, n int) bool {
	if ct.Kind != touchui.Link {
		return ct.On == n
	}
	o := h.opts(r, false)
	return n >= 1 && n <= len(o.vals) && o.vals[n-1] == r.get(h.s)
}

// webPlace is the place call names, nil when there is none or it is not this
// scope's.
// TRLC-LINKS: REQ-DSO-418
func webPlace(h *hdFill, call *uimodel.DrawerCall) *hdPlace {
	pages := hdAt[call.Drawer]
	if call.Page < 1 || call.Page > len(pages) || call.Row == "" || !h.shown(call.Drawer) {
		return nil
	}
	for _, p := range pages[call.Page-1] {
		if p.slot == call.Slot && p.row == call.Row {
			return p
		}
	}
	return nil
}

// maxWebSteps is how far one call may turn a stepper.
const maxWebSteps = 100

// runOf is what the call does with row r, nil when the control has no such
// thing.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) runOf(call *uimodel.DrawerCall, ct *touchui.Control, r *row) func(*Controller) error {
	n := call.N
	switch call.Op {
	case uimodel.DrawerOpPress:
		if ct.Kind != touchui.Action && ct.Kind != touchui.Remove {
			return nil
		}
		s := p.c.snap()
		if acts := hdActs(s, r); n >= 1 && n <= len(acts) && !acts[n-1].dim {
			return acts[n-1].run
		}
	case uimodel.DrawerOpText:
		if ct.Kind == touchui.Stepper && r.kind == wsview.Number {
			return func(c *Controller) error { return c.typeNumber(r, ct.Label, call.Text) }
		}
		if r.kind == wsview.Bytes {
			return func(c *Controller) error { return c.applyRow(r, c.snap(), call.Text, "") }
		}
	case uimodel.DrawerOpStep:
		n = clampInt(n, -maxWebSteps, maxWebSteps)
		if ct.Kind != touchui.Stepper || n == 0 {
			return nil
		}
		if r.kind != wsview.Number {
			if r.id == hdRowZoom && call.Drawer == hdDrawFFT { // more span is less zoom
				return func(c *Controller) error {
					return c.setZoom(zoomFactors[clampInt(slices.Index(zoomFactors, c.snap().zoom)-n, 0, len(zoomFactors)-1)])
				}
			}
			at := ct.On + n
			if ct.On == 0 { // none of them is on: the nearest end
				at = choose(n > 0, 1, len(ct.Options))
			}
			return p.choice(r, clampInt(at, 1, len(ct.Options)))
		}
		if r.id == hdRowTrigPos {
			n = -n // the delay grows as the trigger goes left
		}
		return func(c *Controller) error { return r.stepN(c, n) }
	case uimodel.DrawerOpChoose:
		return p.chosen(call, ct, r)
	}
	return nil
}

// chosen is what choosing option n of a control does.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) chosen(call *uimodel.DrawerCall, ct *touchui.Control, r *row) func(*Controller) error {
	n := call.N
	set := func(v int) func(*Controller) error { return func(c *Controller) error { return r.set(c, v) } }
	switch {
	case ct.Kind == touchui.Switch && r.id == hdRowZoom && (n == 0 || n == 1): // the tile of the tools: on is the last factor
		return func(c *Controller) error { return c.setZoom(choose(n == 1, hdZoomFactor(c.snap()), 1)) }
	case ct.Kind == touchui.Switch && (n == 0 || n == 1):
		for ch, d := range hdReadDrawers {
			if call.Drawer == d { // the row has a bit a channel
				v := r.get(p.c.snap())
				return set(choose(n == 1, v|1<<ch, v&^(1<<ch)))
			}
		}
		return set(n)
	case ct.Kind != touchui.Choice && ct.Kind != touchui.Link && ct.Kind != touchui.Stepper || r.kind != wsview.Enum:
		return nil
	case r.id == "trig.edge": // a source and a slope in one
		if n < 1 || n > len(ct.Options) {
			return nil
		}
		ch, slope := edgeOf(r.get(p.c.snap()))
		if call.Slot == hdTrigSourceSlot {
			return set(edgeWith(n-1, slope))
		}
		return set(edgeWith(ch, n-1))
	}
	return p.choice(r, n)
}

// hdTrigSourceSlot is where the trigger's source stands; the slope is below.
const hdTrigSourceSlot = 2

// choice sets row r to its choice n, from 1; nil when there is none.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) choice(r *row, n int) (run func(*Controller) error) {
	p.with(&p.act, func(h *hdFill) {
		if o := h.opts(r, false); n >= 1 && n <= len(o.vals) {
			v := o.vals[n-1]
			run = func(c *Controller) error { return r.set(c, v) }
		}
	})
	return run
}

// typeNumber sets number row r to typed text: one of its words ("Auto", "Any",
// "Off"), or a number in its unit with a prefix or without.
// TRLC-LINKS: REQ-DSO-418
func (c *Controller) typeNumber(r *row, label, text string) error {
	s := c.snap()
	text = strings.TrimSpace(strings.NewReplacer(hdMinus, "-", "\u00a0", " ").Replace(text))
	if r.presets != nil {
		for _, x := range r.presets(s) {
			if strings.EqualFold(x.t, text) {
				if x.run != nil {
					return x.run(c)
				}
				return r.setNumber(c, s, x.v)
			}
		}
	}
	if r.id == hdRowHoldoff && strings.EqualFold(text, onOff[0].t) {
		return r.setNumber(c, s, 0)
	}
	unit, lo, hi, toRow := r.typedIn(s, recordSeconds(c.hd.Load(), s))
	if !(hi > lo) && (r.id == hdRowTrigPos || r.id == hdRowZoomPos) {
		return errors.New("there is no time/div yet")
	}
	v, err := parseNumber(text, unit)
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	if room := 1e-9 * math.Max(math.Abs(lo), math.Abs(hi)); v < lo-room*b2f(lo != 0) || v > hi+room {
		return fmt.Errorf("%s goes from %s to %s", label, rangeWord(r, lo, unit), rangeWord(r, hi, unit))
	}
	return r.setN(c, toRow(v))
}

// b2f is 1 for true.
// TRLC-LINKS: REQ-DSO-418
func b2f(b bool) float64 { return float64(b2ic(b)) }

// rangeWord is an end of row r's range.
// TRLC-LINKS: REQ-DSO-418
func rangeWord(r *row, v float64, unit string) string {
	switch {
	case v < 0 && (r.id == rowI2CAddr || r.id == rowLayerAddr):
		return "Any"
	case r.fmtN != nil && unit == "" && strings.HasPrefix(r.fmtN(v), "0x"):
		return r.fmtN(v)
	}
	return new(hdFill{s: &sv{}}).valueText(&touchui.Value{V: v, Unit: unit, Digits: hdDigitsSet})
}

// ---- a step's words ----

// webOwnNames are the drawers whose rows say by themselves what they are; in
// the others a name begins with the drawer's.
var webOwnNames = map[string]bool{
	hdDrawTime: true, hdDrawTools: true, hdDrawCursors: true, hdDrawDisplay: true, hdDrawSetups: true, hdDrawSystem: true,
}

// webStepName names the one setting a call changes: "CH2 position".
// TRLC-LINKS: REQ-DSO-418
func webStepName(p *hdPlace, ct *touchui.Control, call *uimodel.DrawerCall) string {
	word := ct.Label
	if n := call.N; call.Op == uimodel.DrawerOpPress && n >= 1 && n <= len(ct.Options) {
		if ct.Options[n-1] != "" {
			word = strings.TrimSpace(word + " " + webLower(ct.Options[n-1]))
		}
	}
	d := hdDrawerDefs[p.drawer]
	switch {
	case webOwnNames[p.drawer]:
		return word
	case d.badge != "":
		return "CH" + d.badge + " " + webLower(word)
	case strings.Contains(strings.ToLower(word), strings.ToLower(d.title)):
		return word
	}
	return d.title + choose(call.Op == uimodel.DrawerOpPress && len(ct.Options) == 0, ": ", " ") + webLower(word) // a button alone: "Mask: build new"
}

// webLower is t with a small first letter, unless it is a name ("SCL", "A4",
// "R1").
// TRLC-LINKS: REQ-DSO-418
func webLower(t string) string {
	first, n := utf8.DecodeRuneInString(t)
	next, _ := utf8.DecodeRuneInString(t[n:])
	if !unicode.IsLower(next) {
		return t
	}
	return string(unicode.ToLower(first)) + t[n:]
}

// stepWord is a control's value for the list of steps, "" for a button.
// TRLC-LINKS: REQ-DSO-418
func (h *hdFill) stepWord(ct *touchui.Control) string {
	switch ct.Kind { //nolint:exhaustive // default: a button
	case touchui.Switch:
		return onOff[b2ic(ct.On != 0)].t
	case touchui.Choice, touchui.Link, touchui.Stepper:
		w := h.valueWord(ct)
		switch {
		case ct.Kind != touchui.Stepper && ct.On == 0:
			return onOff[0].t
		case ct.Row == "trig.edge" && len(w) == 1:
			return "CH" + w
		}
		return w
	}
	return ""
}
