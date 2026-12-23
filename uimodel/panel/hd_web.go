// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"strings"
	"sync"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The touch layout's drawers on a web page. The page is given what HDView
// fills a drawer with, made by the same functions from the same rows, so that
// both have the same drawers, names, choices, units and reasons; a value is
// written out here once and the page only shows the text. What the page
// changes goes through the rows' own setters on the panel's goroutine.
//
// What differs from the screen: every page of every drawer is there at once,
// so a page row is not; a list drawer (Trigger type, Protocol, Layer) stands
// in the row that opens it; which reference is shown is the page's own; Focus
// and Lock touch belong to the screen and need HDSwitches.

// HDSwitches are the touch layout's switches that are no setting and live
// with the one who draws: Focus and Lock touch, by the ids of their rows.
type HDSwitches interface {
	HDSwitch(row string) bool
	SetHDSwitch(row string, on bool)
}

// TouchPage serves the drawers to web pages. All pages share one and with it
// one list of undo steps, which holds only what a page changed. It is safe
// for any goroutine.
// TRLC-LINKS: REQ-DSO-418
type TouchPage struct {
	c  *Controller
	sw HDSwitches // nil: the switches cannot be used from a page

	mu    sync.Mutex
	view  touchui.View
	read  HDState // of the drawers as a page reads them
	act   HDState // of a control that is used: it has no record
	hist  *history.List
	steps pageSteps
}

// NewTouchPage is the drawers of c for a web page; sw may be nil.
// TRLC-LINKS: REQ-DSO-418
func NewTouchPage(c *Controller, sw HDSwitches) *TouchPage {
	return &TouchPage{c: c, sw: sw, hist: history.New()}
}

// hdWebOrder is the page's order of drawers: the head's, the dock's, then the
// tools as the Tools drawer has them. A list drawer is not one of them; a
// test holds that every other is.
var hdWebOrder = slices.Concat(
	[]string{hdDrawTrigger, hdDrawTime}, hdChanDrawers[:],
	[]string{hdDrawAcquire, hdDrawTools, hdDrawCursors, hdDrawDisplay, hdDrawMath, hdDrawRef, hdDrawXY, hdDrawBus, hdDrawFFT, hdDrawBode, hdDrawSound, hdDrawMask},
	hdReadDrawers[:],
	[]string{hdDrawSetups, hdDrawSystem, hdDrawUndo},
)

// Drawers is every drawer now, with reference (0 or 1) the one shown.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) Drawers(reference int) uimodel.Drawers {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.drawers(reference)
}

// drawers is Drawers under p.mu.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) drawers(reference int) (out uimodel.Drawers) {
	p.settle()
	fill := func(f *sample.Frame) {
		p.read.Frame, p.read.Reference = f, clampInt(reference, 0, 1)
		p.with(&p.read, func(h *hdFill) { out.Drawers = p.pages(h) })
		p.read.Frame = nil
	}
	if p.c.frameFn != nil {
		p.c.frameFn(fill)
	} else {
		fill(nil)
	}
	done, undone := p.hist.Steps()
	out.Done, out.Undone = webSteps(done), webSteps(undone)
	if p.c.AutosetBusy() {
		out.Busy = "Auto setup is running"
	}
	return out
}

// with runs fn on a filling of the view that has what a drawer needs.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) with(u *HDState, fn func(h *hdFill)) {
	if p.sw != nil {
		u.Focus, u.Locked = p.sw.HDSwitch(hdFocus), p.sw.HDSwitch(hdLock)
	}
	p.view.Reset()
	s := p.c.snapLent()
	defer s.release()
	h := &u.fill
	*h = hdFill{c: p.c, s: s, u: u, v: &p.view, shape: s.shape()}
	defer func() { *h = hdFill{} }()
	h.optsKey = hdOptsKeyOf(s)
	h.record()
	h.state()
	h.run()
	h.trigger()
	h.time()
	fn(h)
}

// pages are the drawers this scope has, all pages of each.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) pages(h *hdFill) []uimodel.Drawer {
	out := make([]uimodel.Drawer, 0, len(hdWebOrder))
	for _, id := range hdWebOrder {
		if !h.shown(id) {
			continue
		}
		def := hdDrawerDefs[id]
		d := uimodel.Drawer{ID: id, Pages: make([]uimodel.DrawerPage, 0, len(def.pages))}
		for n := range def.pages {
			v := p.open(h, id, n+1)
			d.Title, d.Colour = webTitle(v), v.Colour
			pg := uimodel.DrawerPage{Controls: make([]uimodel.DrawerControl, 0, len(v.Rows))}
			if len(def.pages) > 1 {
				pg.Name = def.pages[n]
			}
			for i := range v.Rows {
				if ct := &v.Rows[i]; ct.Kind != touchui.More && (ct.Kind != touchui.Text || ct.Label != "") {
					pg.Controls = append(pg.Controls, p.control(h, ct, i+1))
				}
			}
			d.Pages = append(d.Pages, pg)
		}
		out = append(out, d)
	}
	return out
}

// open fills page n of drawer id, as HDView does for an open drawer. What it
// gives holds until the next call.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) open(h *hdFill, id string, n int) *touchui.Drawer {
	d := &p.view.Drawer
	*d = touchui.Drawer{Rows: d.Rows[:0]}
	h.def, h.u.Page, h.texts = hdDrawerDefs[id], n, 0
	h.drawer()
	return d
}

// webTitle is a drawer's title in a list of all: the badge is a channel's and
// tells one drawer from the next only for the readings.
// TRLC-LINKS: REQ-DSO-418
func webTitle(d *touchui.Drawer) string {
	if strings.HasPrefix(d.ID, hdDrawReadings+".") {
		return join(d.Title, " CH", d.Badge)
	}
	return d.Title
}

// webKinds are the controls' kinds on the page.
var webKinds = map[touchui.ControlKind]string{
	touchui.Stepper: uimodel.DrawerStepper, touchui.Choice: uimodel.DrawerChoice, touchui.Switch: uimodel.DrawerSwitch,
	touchui.Action: uimodel.DrawerAction, touchui.Remove: uimodel.DrawerRemove, touchui.Link: uimodel.DrawerLink,
	touchui.Gauge: uimodel.DrawerGauge, touchui.Text: uimodel.DrawerText,
}

// hdOnlyScope is why a switch of the screen cannot be used from the page.
const hdOnlyScope = "Only at the scope"

// control is ct as the page has it.
// TRLC-LINKS: REQ-DSO-418
func (p *TouchPage) control(h *hdFill, ct *touchui.Control, slot int) uimodel.DrawerControl {
	x := uimodel.DrawerControl{Slot: slot, Row: ct.Row, Kind: webKinds[ct.Kind], Label: ct.Label, On: ct.On, Off: ct.Off}
	r := rowByID[ct.Row]
	switch ct.Kind { //nolint:exhaustive // default: the options as they are
	case touchui.Stepper:
		x.Text, x.None = h.valueWord(ct), ct.Value.Why != "" && len(ct.Options) == 0
		if r != nil && r.kind == wsview.Number {
			x.Typed, x.On = true, 0 // its options are a word in place of the number
		} else {
			x.Options = slices.Clone(ct.Options)
		}
	case touchui.Switch, touchui.Gauge:
		if ct.Value.ID != "" {
			x.Text, x.None, x.Stale = h.valueWord(ct), ct.Value.Why != "", ct.Value.Stale
		}
		if ct.Kind == touchui.Gauge && !x.None {
			x.Part = clampF(ct.Value.V/100, 0, 1)
		}
		if p.sw == nil && (ct.Row == hdFocus || ct.Row == hdLock) {
			x.Off = hdOnlyScope
		}
	case touchui.Link:
		switch {
		case r == nil:
			x.To = strings.TrimPrefix(ct.Row, hdOpen)
		case r.kind == wsview.Bytes:
			x.Kind, x.Text, x.On, x.Typed = uimodel.DrawerBytes, ct.Options[0], 0, true
		default:
			o := h.opts(r, false)
			x.Kind, x.Options, x.On = uimodel.DrawerList, slices.Clone(o.labels), slices.Index(o.vals, h.choiceOf(r))+1
			if x.On == 0 && len(ct.Options) > 0 {
				x.Text = ct.Options[0]
			}
		}
	case touchui.Action, touchui.Remove:
		x.Options = slices.Clone(ct.Options)
		if len(x.Options) == 0 { // one button: its words are the label
			x.Options, x.Label = []string{ct.Label}, ""
		}
	default:
		x.Options = slices.Clone(ct.Options)
	}
	return x
}

// ---- a value's text ----

// valueWord is a control's value in words: the option that stands for it, else
// the number with its unit, else why there is none.
// TRLC-LINKS: REQ-DSO-418
func (h *hdFill) valueWord(ct *touchui.Control) string {
	if ct.On > 0 && ct.On <= len(ct.Options) {
		return ct.Options[ct.On-1]
	}
	return h.valueText(&ct.Value)
}

// valueText writes v out: a real minus sign, a point, a space and the unit.
// What is smaller than its scale shows is 0 in the scale's unit, never a
// negative one.
// TRLC-LINKS: REQ-DSO-418
func (h *hdFill) valueText(v *touchui.Value) string {
	if v.Why != "" {
		return v.Why
	}
	isReading := strings.HasPrefix(v.ID, "meas.") || strings.HasPrefix(v.ID, "range.")
	x := v.V
	if scale, part := h.scaleOf(v.ID, v.Unit); scale > 0 && x < scale*part && x > -scale*part {
		_, unit, _ := strings.Cut(qty(scale, v.Unit, 3), " ")
		return "0 " + unit
	}
	if x == 0 && !isReading {
		return strings.TrimSuffix("0 "+v.Unit, " ") // no negative zero
	}
	switch v.Unit {
	case hdUnitV, hdUnitS, hdUnitHz, "b/s", "S/s", "S":
		return qty(x, v.Unit, v.Digits)
	}
	return strings.TrimSuffix(plain(x, v.Digits, isReading)+" "+v.Unit, " ")
}

// plain is x without a prefix: at the most digits significant ones after the
// point's left side, which is never rounded. A setting (zeros false) drops the
// zeros at the end.
// TRLC-LINKS: REQ-DSO-418
func plain(x float64, digits int, zeros bool) string {
	neg := x < 0
	if neg {
		x = -x
	}
	dec := digits - 1
	if x > 0 {
		dec = max(0, digits-1-floorLog10(x*(1+halfUnit(digits))))
	}
	t := fixed(x, min(dec, digits))
	if !zeros && strings.Contains(t, ".") {
		t = strings.TrimRight(strings.TrimRight(t, "0"), ".")
	}
	if neg && strings.Trim(t, "0.") != "" {
		return hdMinus + t
	}
	return t
}

// scaleOf is what the value named id is seen on, its channel's scale or the
// time/div, and the part of it below which it is nothing; 0: it stands alone.
// TRLC-LINKS: REQ-DSO-418
func (h *hdFill) scaleOf(id, unit string) (scale, part float64) {
	const noise, seen = 1e-6, 1e-3 // of a setting, of a reading
	s := h.s
	switch {
	case unit == hdUnitS && (id == hdRowTrigPos || strings.HasPrefix(id, "curs.")):
		return s.st.TdivSet(), noise
	case unit != hdUnitV:
		return 0, 0
	case id == hdRowLevel:
		return s.vdivTip(s.chOf(s.st.TrigSource)), noise
	case strings.HasPrefix(id, "curs."):
		return s.vdivTip(s.curVCh), noise
	}
	for ch := range s.nch {
		switch {
		case id == hdOffsetIDs[ch]:
			return s.vdivTip(ch), noise
		case strings.HasPrefix(id, "meas."+hdBadges[ch]+"."):
			return s.vdivTip(ch), seen
		}
	}
	return 0, 0
}

// webSteps are undo steps as the page has them.
// TRLC-LINKS: REQ-DSO-418
func webSteps(l []history.Step) []uimodel.DrawerStep {
	out := make([]uimodel.DrawerStep, len(l))
	for i := range l {
		out[i] = uimodel.DrawerStep{Name: l[i].Name, From: l[i].From, To: l[i].To}
	}
	return out
}
