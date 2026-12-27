// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// webRig is a controller of a HAL scope with four channels and its page.
type webRig struct {
	t *testing.T
	c *Controller
	p *TouchPage
	d uimodel.Drawers
}

// TRLC-LINKS: REQ-DSO-418
func newWebRig(t *testing.T) *webRig {
	t.Helper()
	b := halfake.New(halfake.Config{Channels: 4})
	st := instrument.State{TimeDivS: 1e-3, Running: true}
	for range 4 {
		st.Channels = append(st.Channels, hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6})
	}
	m := instrument.New(st, nil)
	hs := NewHALScope(m, b, "open-dso test scope").WithMask(engine.NewFrameMask())
	m.SetTimebases(hs.Tdivs())
	c := New(hs.Engine(), hs.Analog(), hs.Levels(), hs.Hardware(), hs.Tdivs(), st.TimeDivS, t.Logf)
	f := toneFrame("")
	f.Seq = 1
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
	c.DefaultSetup() // the settings of a scope just switched on
	w := &webRig{t: t, c: c, p: NewTouchPage(c, nil)}
	w.d = w.p.Drawers(0)
	return w
}

// find is the control of row in drawer id with label (""; any).
// TRLC-LINKS: REQ-DSO-418
func (w *webRig) find(id, row, label string) (call uimodel.DrawerCall, ct uimodel.DrawerControl) {
	w.t.Helper()
	for _, d := range w.d.Drawers {
		for n, pg := range d.Pages {
			for _, x := range pg.Controls {
				if d.ID == id && x.Row == row && (label == "" || x.Label == label) {
					return uimodel.DrawerCall{Drawer: id, Page: n + 1, Slot: x.Slot, Row: row}, x
				}
			}
		}
	}
	w.t.Fatalf("no control %s %q in %s", row, label, id)
	return call, ct
}

// use works a control and fails the test when the scope refuses it.
// TRLC-LINKS: REQ-DSO-418
func (w *webRig) use(id, row, label, op string, n int, text string) uimodel.DrawerResult {
	w.t.Helper()
	call, _ := w.find(id, row, label)
	call.Op, call.N, call.Text = op, n, text
	res := w.p.Use(call)
	if !res.OK {
		w.t.Fatalf("%s %s %s %d %q: %s", id, row, op, n, text, res.Error)
	}
	w.d = res.Drawers
	return res
}

// values are the scope's settings, exact.
// TRLC-LINKS: REQ-DSO-418
func (w *webRig) values() map[string]rowState {
	return settingsOf(w.c)
}

// TRLC-LINKS: REQ-DSO-418
func settingsOf(c *Controller) map[string]rowState {
	s, out := c.snap(), map[string]rowState{}
	eachRow(s, func(r *row) { out[r.id] = stateOf(s, r) })
	return out
}

// differ names the settings that a and b have otherwise.
// TRLC-LINKS: REQ-DSO-418
func differ(a, b map[string]rowState) (out []string) {
	for _, id := range slices.Sorted(maps.Keys(a)) {
		if !a[id].is(b[id]) {
			out = append(out, fmt.Sprintf("%s %+v / %+v", id, a[id], b[id]))
		}
	}
	return out
}

// The page has what the screen has (T3): in every workspace and state, every
// row of every page of every drawer is on the page with the same name, value,
// choices, chosen one and reason, and the page has no other.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageIsTheScreensDrawers(t *testing.T) {
	n := 0
	for _, x := range reachContexts() {
		r := &hdRig{viewRig: rigFor(t, x)}
		p := NewTouchPage(r.c, nil)
		for ws := touchui.Scope; ws <= touchui.Mask; ws++ {
			r.workspace(ws)
			for ref := range 2 {
				r.u.Reference = ref
				if ws == touchui.Bus && ref == 1 {
					continue
				}
				// a run in the background may go on between the two looks: what
				// is wrong is wrong at every look
				var f *faults
				for try := 0; try < 50 && (f == nil || len(f.said) > 0); try++ {
					f = &faults{T: t}
					k := comparePage(f, fmt.Sprintf("%s, workspace %d, R%d", x.name, ws, ref+1), r, p.Drawers(ref).Drawers)
					if len(f.said) == 0 {
						n += k
					}
				}
				for _, l := range f.said {
					t.Error(l)
				}
			}
		}
	}
	if n < 9500 {
		t.Errorf("only %d controls compared", n)
	}
}

// faults collects what a comparison finds instead of failing the test.
type faults struct {
	*testing.T
	said []string
}

// TRLC-LINKS: REQ-DSO-418
func (f *faults) Errorf(format string, a ...any) { f.said = append(f.said, fmt.Sprintf(format, a...)) }

// comparePage compares the page's drawers with the view's and gives how many
// controls it saw.
// TRLC-LINKS: REQ-DSO-418
func comparePage(t *faults, name string, r *hdRig, page []uimodel.Drawer) (n int) {
	t.Helper()
	seen := map[string]bool{}
	for _, d := range page {
		seen[d.ID] = true
		def := hdDrawerDefs[d.ID]
		if len(d.Pages) != len(def.pages) {
			t.Fatalf("%s: %s has %d pages of %d", name, d.ID, len(d.Pages), len(def.pages))
		}
		for i, pg := range d.Pages {
			if d.ID == hdDrawSetups { // the screen has the keys of the chosen one, the page those of each
				continue
			}
			want := *r.open(d.ID, i+1)
			want.Rows = slices.Clone(want.Rows) // the lists open drawers of their own
			for j := range want.Rows {
				ct := &want.Rows[j]
				ct.Options = slices.Clone(ct.Options)
				for k := range ct.Options {
					if !ct.Has(k) && ct.Unfit>>k&1 != 0 { // the page leaves out what the screen has greyed
						ct.Options[k] = ""
					}
				}
			}
			if !strings.HasPrefix(d.Title, want.Title) || d.Colour != want.Colour {
				t.Errorf("%s: drawer %q %s, the screen's %q %s", name, d.Title, d.Colour, want.Title, want.Colour)
			}
			k := 0
			for slot := range want.Rows {
				ct := &want.Rows[slot]
				if ct.Kind == touchui.More || ct.Kind == touchui.Heading || ct.Kind == touchui.Text && ct.Label == "" {
					continue
				}
				for d.ID == hdDrawCursors && k < len(pg.Controls) && pg.Controls[k].Row != ct.Row && pg.Controls[k].Off != "" {
					k++ // of cursors that are off the page has the rows, greyed; the screen leaves them
				}
				if k >= len(pg.Controls) {
					t.Fatalf("%s: %s page %d lacks %s", name, d.ID, i+1, ct.Row)
				}
				compareControl(t, fmt.Sprintf("%s: %s %s", name, d.ID, ct.Row), r, ct, slot+1, &pg.Controls[k])
				k++
				n++
			}
			for d.ID == hdDrawCursors && k < len(pg.Controls) && pg.Controls[k].Off != "" {
				k++
			}
			if k != len(pg.Controls) {
				t.Errorf("%s: %s page %d has %d controls, the screen %d", name, d.ID, i+1, len(pg.Controls), k)
			}
		}
	}
	for id := range hdDrawerDefs {
		r.u.Drawer, r.u.Page = id, 1
		if v := r.fill(); v.State.Drawer && !seen[id] && !slices.Contains(hdLists, id) {
			t.Errorf("%s: drawer %s is not on the page", name, id)
		}
	}
	return n
}

// compareControl compares one control with the view's.
// TRLC-LINKS: REQ-DSO-418
func compareControl(t *faults, name string, r *hdRig, ct *touchui.Control, slot int, x *uimodel.DrawerControl) {
	t.Helper()
	off := ct.Off
	if hdScreens(ct.Row) {
		off = hdOnlyScope
	}
	if x.Row != ct.Row || x.Slot != slot || x.Off != off {
		t.Errorf("%s: %+v, the screen %+v", name, x, ct)
	}
	h := &hdFill{s: r.c.snap(), v: &r.v}
	switch x.Kind {
	case uimodel.DrawerList:
		var all []string
		on := 0
		d := touchui.Drawer{}
		for page, pages := 1, 1; page <= pages; page++ {
			d = *r.open(ct.Row, page)
			pages = d.Pages
			if d.Rows[0].On > 0 {
				on = len(all) + d.Rows[0].On
			}
			all = append(all, d.Rows[0].Options...)
		}
		if ct.Off != "" { // in place of a list that cannot be used the screen says why
			if len(all) != 0 || d.Rows[0].Label != ct.Off {
				t.Errorf("%s: the list of a greyed row: %+v", name, d.Rows)
			}
		} else if !slices.Equal(all, x.Options) || on != x.On {
			t.Errorf("%s: list %d of %q, the screen's %d of %q", name, x.On, x.Options, on, all)
		}
	case uimodel.DrawerAction, uimodel.DrawerRemove:
		if len(ct.Options) == 0 && (x.Label != "" || !slices.Equal(x.Options, []string{ct.Label})) ||
			len(ct.Options) > 0 && (x.Label != ct.Label || !slices.Equal(x.Options, ct.Options)) {
			t.Errorf("%s: %+v, the screen %+v", name, x, ct)
		}
	case uimodel.DrawerStepper:
		if x.Label != ct.Label || x.Text != h.valueWord(ct) || !x.Typed && (x.On != ct.On || !slices.Equal(x.Options, ct.Options)) {
			t.Errorf("%s: %+v, the screen %+v", name, x, ct)
		}
	case uimodel.DrawerSwitch, uimodel.DrawerChoice:
		if x.Label != ct.Label || x.On != ct.On || !slices.Equal(x.Options, ct.Options) || ct.Value.ID != "" && x.Text != h.valueWord(ct) {
			t.Errorf("%s: %+v, the screen %+v", name, x, ct)
		}
	default:
		if x.Label != ct.Label {
			t.Errorf("%s: %+v, the screen %+v", name, x, ct)
		}
	}
	if x.Kind == "" || x.Label == "" && len(x.Options) == 0 {
		t.Errorf("%s: nothing to show: %+v", name, x)
	}
}

// The catalogue: every settings row of a scope of 2, 3 and 4 channels has its
// control in the page's drawers, and no control is of a row there is not.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageHasEveryRow(t *testing.T) {
	for _, nch := range []int{2, 3, 4} {
		c, _, _ := halRig(t, nch)
		p := NewTouchPage(c, nil)
		found := map[string]bool{}
		look := func() {
			for ref := range 2 {
				for _, d := range p.Drawers(ref).Drawers {
					for _, pg := range d.Pages {
						for _, x := range pg.Controls {
							found[x.Row] = true
							if x.Row != "" && !strings.HasPrefix(x.Row, hdOwn) && !rowShown(x.Row, c.shape()) {
								t.Errorf("%d channels: %s is no row of this scope", nch, x.Row)
							}
						}
					}
				}
			}
		}
		look()
		for _, set := range [][2]string{
			{"acq.mode", "Average"},
			{"acq.mode", "ERes"},
			{"acq.mode", "Normal"},
			{"trig.type", "Pulse"},
			{"trig.pulse_when", "In range"}, // uses both limits: one not used has no row
			{"trig.type", "Slope"},
			{"trig.slope_when", "In range"},
			{"trig.type", "Video"},
			{"trig.type", "Edge"},
			{"bus.protocol", "UART"},
			{"bus.protocol", "I2C"},
			{"bus.protocol", "SPI"},
			{"bus.protocol", "Manch"},
			{"bus.protocol", "CAN"},
			{"bus.protocol", "1-Wire"},
		} {
			if r := c.SheetSet(set[0], nil, set[1]); !r.OK {
				t.Fatalf("%v: %s", set, r.Error)
			}
			look()
		}
		for ti := range numTabs {
			if !tabShown(ti, nch) {
				continue
			}
			for _, r := range tabRows(ti, c.shape()) {
				if !found[r.id] {
					t.Errorf("%d channels: %s is not on the page", nch, r.id)
				}
			}
		}
	}
}

// goodText is what a value's text may look like.
var goodText = regexp.MustCompile(`^−?[0-9]+(\.[0-9]+)?( [GMkmµnp]?(V|s|Hz|bit/s|S/s|S|%|div|×|dB[A-Za-z]*))?$`)

// A value's text is the picture's: a real minus sign, a space and the unit, never a negative
// zero, never an exponent, never nothing.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageValueText(t *testing.T) {
	c, _, _ := halRig(t, 4)
	h := &hdFill{c: c, s: c.snap()}
	for _, x := range []struct {
		v    touchui.Value
		want string
	}{
		{touchui.Value{ID: "ch1.offset", V: 0, Unit: "V", Digits: 3}, "0.00 V"},
		{touchui.Value{ID: "ch1.offset", V: math.Copysign(0, -1), Unit: "V", Digits: 3}, "0.00 V"},
		{touchui.Value{ID: "ch1.offset", V: -1e-17, Unit: "V", Digits: 3}, "0.00 V"},
		{touchui.Value{ID: "ch1.offset", V: -.25, Unit: "V", Digits: 3}, "−250 mV"},
		{touchui.Value{ID: "time.trig_pos", V: 2e-20, Unit: "s", Digits: 3}, "0 s"},
		{touchui.Value{ID: "time.trig_pos", V: 0, Unit: "s", Digits: 3}, "0 s"},
		{touchui.Value{ID: "time.trig_pos", V: 235e-6, Unit: "s", Digits: 3}, "235 µs"},
		{touchui.Value{ID: "meas.1.mean", V: 3e-9, Unit: "V", Digits: 4}, "0.000 V"},
		{touchui.Value{ID: "meas.1.pkpk", V: 1.5, Unit: "V", Digits: 4}, "1.500 V"},
		{touchui.Value{ID: "meas.1.duty", V: 50, Unit: "%", Digits: 4}, "50.00 %"},
		{touchui.Value{ID: "meas.1.freq", V: 1000.04, Unit: "Hz", Digits: 5}, "1.0000 kHz"},
		{touchui.Value{ID: "trig.pulse_level", V: 50, Unit: "%", Digits: 3}, "50.0 %"},
		{touchui.Value{ID: "time.zoom_pos", V: -12.5, Unit: "%", Digits: 3}, "−12.5 %"},
		{touchui.Value{ID: "time.zoom_pos", V: -.0004, Unit: "%", Digits: 3}, "0 %"},
		{touchui.Value{ID: "trig.video_line", V: 625, Digits: 3}, "625"},
		{touchui.Value{ID: "acq.sr_target", V: 100000, Digits: 3}, "100000"},
		{touchui.Value{ID: "acq.sr_target", V: 4.5, Digits: 3}, "4.50"},
		{touchui.Value{ID: "bus.bit_rate", V: 12e6, Unit: "bit/s", Digits: 3}, "12.0 Mbit/s"},
		{touchui.Value{ID: "meas.1.rise", V: math.NaN(), Unit: "s", Digits: 4, Why: "not periodic"}, "not periodic"},
	} {
		if got := h.valueText(&x.v); got != x.want {
			t.Errorf("%s %g %s: %q, want %q", x.v.ID, x.v.V, x.v.Unit, got, x.want)
		}
	}
	rnd := rand.New(rand.NewPCG(1, 14))
	ids := []string{"ch2.offset", "ch3.vdiv", "trig.level", "meas.4.min", "curs.a", "time.trig_pos", "snd.a4", "range.1", "x"}
	for range 20000 {
		v := touchui.Value{ID: ids[rnd.IntN(len(ids))], V: rnd.NormFloat64() * math.Pow(10, float64(rnd.IntN(24)-14)), Digits: 1 + rnd.IntN(5)}
		v.Unit = []string{"", "V", "s", "Hz", "%", "div", "bit/s"}[rnd.IntN(7)]
		if v.Unit == "Hz" {
			v.V = math.Abs(v.V)
		}
		got := h.valueText(&v)
		if !goodText.MatchString(got) || strings.HasPrefix(got, "−") && !strings.ContainsAny(got, "123456789") {
			t.Fatalf("%+v reads %q", v, got)
		}
	}
}

// Every choice, switch, button and stepper of every drawer does what it says:
// the option chosen is the one that is on, more is never less, and each change
// is one named step whose undoing gives back every setting, whose redoing sets
// them again.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageEveryControlWorks(t *testing.T) {
	done := map[string]int{}
	// after the first, only the drawers that the setting changes
	contexts := [][3]string{
		{"", "", ""},
		{"trig.type", "Pulse", "trigger"},
		{"trig.type", "Slope", "trigger"},
		{"trig.type", "Video", "trigger"},
		{"bus.protocol", "UART", "bus"},
		{"bus.protocol", "SPI", "bus"},
		{"bus.protocol", "I2C", "bus"},
		{"time.zoom", "10x", "time"},
		{"curs.mode", "Volts", "cursors"},
	}
	for _, x := range contexts {
		w := newWebRig(t)
		if x[0] != "" {
			if r := w.c.SheetSet(x[0], nil, x[1]); !r.OK {
				t.Fatalf("%v: %s", x, r.Error)
			}
		}
		w.d = w.p.Drawers(0)
		for _, d := range slices.Clone(w.d.Drawers) {
			if x[2] != "" && d.ID != x[2] || strings.HasPrefix(d.ID, "ch") && d.ID != "ch1" && d.ID != "ch4" || strings.HasPrefix(d.ID, "readings.") && d.ID != "readings.2" {
				continue // the channels are alike
			}
			for n, pg := range d.Pages {
				for _, ct := range pg.Controls {
					if ct.Off != "" || ct.Row == "" || strings.HasPrefix(ct.Row, hdOwn) || rowByID[ct.Row] == nil || ct.Row == "sys.autoset" || ct.Row == "acq.superres" ||
						webNoStep[ct.Row] || strings.HasPrefix(ct.Row, "bus.stream") || ct.Row == "bus.auto_detect" { // work that goes on by itself
						continue
					}
					w.tryControl(uimodel.DrawerCall{Drawer: d.ID, Page: n + 1, Slot: ct.Slot, Row: ct.Row}, &ct, done)
				}
			}
		}
	}
	t.Logf("%d kinds of use: %v", len(done), done)
	for _, k := range []string{"choice", "switch", "stepper", "list", "action", "remove", "typed", "step", "undone"} {
		if done[k] == 0 {
			t.Errorf("no %s was tried", k)
		}
	}
}

// webMayRefuse are the rows that need a signal, a view or a trigger type this
// scope has not now: they say so and change nothing.
var webMayRefuse = map[string]bool{"snd.voct": true, "snd.drift": true, "trig.edge": true}

// tryControl uses a control in every way it has.
// TRLC-LINKS: REQ-DSO-418
func (w *webRig) tryControl(call uimodel.DrawerCall, ct *uimodel.DrawerControl, done map[string]int) {
	w.t.Helper()
	first := w.values()
	run := func(op string, n int, text string) *uimodel.DrawerControl {
		w.t.Helper()
		defer func() { // whatever it was: the next begins at the same settings
			w.c.setAll(first)
			w.p.hist = history.New()
			w.d = w.p.Drawers(0)
		}()
		name := fmt.Sprintf("%s %s %q: %s %d %q", call.Drawer, call.Row, ct.Label, op, n, text)
		before, steps := w.values(), len(w.p.Drawers(0).Done)
		call.Op, call.N, call.Text = op, n, text
		res := w.p.Use(call)
		if !res.OK {
			if !webMayRefuse[call.Row] || len(differ(before, w.values())) > 0 {
				w.t.Errorf("%s: %s", name, res.Error)
			}
			return nil
		}
		w.d = res.Drawers
		_, now := w.find(call.Drawer, call.Row, "")
		for _, d := range res.Drawers.Drawers {
			if d.ID == call.Drawer {
				for _, x := range d.Pages[call.Page-1].Controls {
					if x.Slot == call.Slot {
						now = x
					}
				}
			}
		}
		after := w.values()
		if res.Step == nil {
			if l := differ(before, after); len(l) > 0 {
				w.t.Errorf("%s: no step for %v", name, l)
			}
			return &now
		}
		done["step"]++
		if len(res.Done) > steps+1 || res.Step.Name == "" || strings.Contains(res.Step.Name, "  ") {
			w.t.Errorf("%s: step %+v, %d steps after %d", name, res.Step, len(res.Done), steps)
		}
		if len(res.Done) == steps { // it joined the turn before it
			return &now
		}
		if u := w.p.Use(uimodel.DrawerCall{Op: uimodel.DrawerOpUndo}); !u.OK {
			w.t.Errorf("%s: undo: %s", name, u.Error)
		}
		if l := differ(before, w.values()); len(l) > 0 {
			w.t.Errorf("%s: undo gives %v", name, l)
		}
		if u := w.p.Use(uimodel.DrawerCall{Op: uimodel.DrawerOpRedo}); !u.OK {
			w.t.Errorf("%s: redo: %s", name, u.Error)
		}
		if l := differ(after, w.values()); len(l) > 0 {
			w.t.Errorf("%s: redo gives %v", name, l)
		}
		done["undone"]++
		return &now
	}
	done[ct.Kind]++
	switch ct.Kind {
	case uimodel.DrawerSwitch:
		for _, n := range []int{1 - ct.On, ct.On} {
			if now := run(uimodel.DrawerOpChoose, n, ""); now != nil && now.On != n {
				w.t.Errorf("%s %s: %d after choosing %d", call.Drawer, call.Row, now.On, n)
			}
		}
	case uimodel.DrawerChoice, uimodel.DrawerList:
		for n := range min(len(ct.Options), 6) {
			opt := ct.Options[n]
			if ct.Row == "trig.type" || opt == "Auto" && ct.Row == hdRowProto { // refused without hardware; a search
				continue
			}
			if now := run(uimodel.DrawerOpChoose, n+1, ""); now != nil && now.On != n+1 {
				w.t.Errorf("%s %s: %d is on after choosing %d %q", call.Drawer, call.Row, now.On, n+1, opt)
			}
		}
	case uimodel.DrawerAction, uimodel.DrawerRemove:
		for n, o := range ct.Options {
			if o != "" && !strings.HasPrefix(ct.Row, "file.") {
				run(uimodel.DrawerOpPress, n+1, "")
			}
		}
	case uimodel.DrawerStepper:
		r := rowByID[ct.Row]
		num := func() float64 {
			s := w.c.snap()
			switch {
			case r.id == hdRowTrigPos:
				return hdDelay(s)
			case r.val != nil:
				return r.val(s)
			}
			return float64(r.get(s))
		}
		a := num()
		for _, n := range []int{1, -1} {
			call.Op, call.N = uimodel.DrawerOpStep, n
			if res := w.p.Use(call); !res.OK {
				w.t.Errorf("%s %s: step %d: %s", call.Drawer, call.Row, n, res.Error)
			}
			if b := num(); (b-a)*float64(n) < 0 {
				w.t.Errorf("%s %s: step %d goes from %g to %g", call.Drawer, call.Row, n, a, b)
			} else {
				a = b
			}
		}
		if ct.Typed {
			done["typed"]++
			if now := run(uimodel.DrawerOpText, 0, ct.Text); now != nil && now.Text != ct.Text && ct.Row != hdRowLevel { // the level goes to the board's grid
				w.t.Errorf("%s %s: typing %q gives %q", call.Drawer, call.Row, ct.Text, now.Text)
			}
		}
	}
}

// A step's name says which setting of which channel, and what it was and is.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageStepNames(t *testing.T) {
	w := newWebRig(t)
	for _, x := range []struct {
		drawer, row, label, op string
		n                      int
		text                   string
		want                   uimodel.DrawerStep
	}{
		{"ch2", "ch2.offset", "Position", "text", 0, "−300 mV", uimodel.DrawerStep{Name: "CH2 position", From: "0.00 V", To: "−300 mV"}},
		{"trigger", "trig.edge", "Source", "choose", 3, "", uimodel.DrawerStep{Name: "Trigger source", From: "CH1", To: "CH3"}},
		{"trigger", "trig.edge", "Slope", "choose", 2, "", uimodel.DrawerStep{Name: "Trigger slope", From: "Rising", To: "Falling"}},
		{"trigger", "trig.mode", "", "choose", 2, "", uimodel.DrawerStep{Name: "Trigger mode", From: "Auto", To: "Normal"}},
		{"ch3", "ch3.coupling", "", "choose", 2, "", uimodel.DrawerStep{Name: "CH3 coupling", From: "DC", To: "AC"}},
		{"ch4", "ch4.on", "", "press", 1, "", uimodel.DrawerStep{Name: "CH4 channel off"}},
		{"time", "time.trig_pos", "Trigger at", "press", 2, "", uimodel.DrawerStep{Name: "Trigger at left"}},
		{"time", "time.trig_pos", "Delay", "text", 0, "0", uimodel.DrawerStep{Name: "Delay", From: "4.00 ms", To: "0 s"}},
		{"readings.2", "meas.freq", "", "choose", 1, "", uimodel.DrawerStep{Name: "CH2 frequency", From: "Off", To: "On"}},
		{"math", "cmp.math", "", "choose", 2, "", uimodel.DrawerStep{Name: "Math operation", From: "Off", To: "1 − 2"}},
		{"setups", "sys.default", "", "press", 1, "", uimodel.DrawerStep{Name: "Default setup"}},
	} {
		if res := w.use(x.drawer, x.row, x.label, x.op, x.n, x.text); res.Step == nil || *res.Step != x.want {
			t.Errorf("%s %s: step %+v, want %+v", x.drawer, x.row, res.Step, x.want)
		}
	}
	if n := len(w.d.Done); n != 11 {
		t.Errorf("%d steps", n)
	}
}

// What was typed and cannot be is refused in the row's own name and range, and
// changes nothing.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageRefusesBadText(t *testing.T) {
	w := newWebRig(t)
	was := w.values()
	for _, x := range [][4]string{
		{"ch1", "ch1.offset", "banana", "Position: "},
		{"ch1", "ch1.offset", "", "Position: "},
		{"ch1", "ch1.offset", "3 s", "Position: "},
		{"ch1", "ch1.offset", "1e9 V", "Position goes from −"},
		{"time", "time.trig_pos", "1 s", "Delay goes from −5.00 ms to 5.00 ms"},
		{"time", "time.trig_pos", "50.0 %", "Delay: "},
		{"trigger", "trig.holdoff", "11 s", "Holdoff goes from 0 s to 10.0 s"},
		{"time", "time.tdiv", "-1 ms", "Time/div goes from "},
	} {
		call, _ := w.find(x[0], x[1], "")
		call.Op, call.Text = uimodel.DrawerOpText, x[2]
		if res := w.p.Use(call); res.OK || !strings.HasPrefix(res.Error, x[3]) || res.Step != nil || strings.ContainsAny(res.Error, "\n") {
			t.Errorf("%s %q: %+v %q, want %q", x[1], x[2], res.OK, res.Error, x[3])
		}
	}
	if l := differ(was, w.values()); len(l) > 0 {
		t.Errorf("a refusal changed %v", l)
	}
}

// Calls that no page makes do nothing and break nothing.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageWrongCalls(t *testing.T) {
	w := newWebRig(t)
	was := w.values()
	rnd := rand.New(rand.NewPCG(2, 14))
	drawers := append(slices.Sorted(maps.Keys(hdDrawerDefs)), "", "nonsense")
	rows := append(slices.Sorted(maps.Keys(rowByID)), "", hdFocus, hdLock, hdSnap, hdWhichRef, hdReadChan, "hd.open.trigger", "x")
	numbers := []int{0, -1, math.MinInt / 2, math.MaxInt/2 + 1, 99}
	for range 1200 {
		call := uimodel.DrawerCall{
			Op: []string{"", "choose", "step", "press", "text", "jump"}[rnd.IntN(6)], Drawer: drawers[rnd.IntN(len(drawers))],
			Row: rows[rnd.IntN(len(rows))], Page: numbers[rnd.IntN(len(numbers))], Slot: rnd.IntN(9) - 1, N: numbers[rnd.IntN(len(numbers))], Reference: numbers[rnd.IntN(len(numbers))],
		}
		if res := w.p.Use(call); res.OK || res.Error == "" {
			t.Fatalf("%+v was done: %+v", call, res.Step)
		}
	}
	// the right place, the wrong use of it
	for _, x := range [][3]string{{"ch1", "ch1.vdiv", "press"}, {"ch1", "ch1.coupling", "step"}, {"ch1", "ch1.coupling", "text"}, {"ch1", "ch1.on", "choose"}, {"trigger", "trig.type", "press"}} {
		call, _ := w.find(x[0], x[1], "")
		call.Op, call.N = x[2], 1
		if res := w.p.Use(call); res.OK {
			t.Errorf("%v was done", x)
		}
	}
	for _, n := range []int{-3, 0, 5, 99} {
		call, _ := w.find("ch1", "ch1.coupling", "")
		call.Op, call.N = uimodel.DrawerOpChoose, n
		if res := w.p.Use(call); res.OK {
			t.Errorf("choice %d of 3 was made", n)
		}
	}
	if l := differ(was, w.values()); len(l) > 0 {
		t.Errorf("wrong calls changed %v", l)
	}
}

// The page's Undo never takes back what was done at the scope.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageUndoLeavesTheScopesChanges(t *testing.T) {
	w := newWebRig(t)
	undo := func() uimodel.DrawerResult { return w.p.Use(uimodel.DrawerCall{Op: uimodel.DrawerOpUndo}) }
	if r := undo(); r.OK || r.Error != "Nothing to undo" {
		t.Errorf("an empty list: %+v %q", r.OK, r.Error)
	}
	w.use("ch1", "ch1.coupling", "", "choose", 2, "") // the page: DC to AC
	w.use("trigger", "trig.mode", "", "choose", 2, "")
	atScope := func(id string, v any) {
		t.Helper()
		if r := w.c.SheetSet(id, v, ""); !r.OK {
			t.Fatal(r.Error)
		}
	}
	atScope("ch2.coupling", 1) // the scope's own: in no list
	if d := w.p.Drawers(0); len(d.Done) != 2 {
		t.Fatalf("%d steps", len(d.Done))
	}
	atScope("ch1.coupling", 2) // over the page's older step
	if r := undo(); !r.OK {    // the newest: the trigger's mode
		t.Fatal(r.Error)
	}
	if r := undo(); r.OK || !strings.HasPrefix(r.Error, "CH1 coupling was changed since") || len(r.Done) != 0 || len(r.Undone) != 1 {
		t.Errorf("%v %q, %d and %d steps", r.OK, r.Error, len(r.Done), len(r.Undone))
	}
	if s := w.c.snap(); rowByID["ch1.coupling"].get(s) != 2 || rowByID["ch2.coupling"].get(s) != 1 || s.st.Norm {
		t.Errorf("coupling %d and %d, normal %v", rowByID["ch1.coupling"].get(s), rowByID["ch2.coupling"].get(s), s.st.Norm)
	}
	if r := w.p.Use(uimodel.DrawerCall{Op: uimodel.DrawerOpRedo}); !r.OK || !w.c.snap().st.Norm {
		t.Errorf("redo after the refusal: %q", r.Error)
	}
	// a video trigger has no slope
	if r := w.c.SheetSet("trig.type", nil, "Video"); !r.OK {
		t.Fatal(r.Error)
	}
	w.d = w.p.Drawers(0)
	call, _ := w.find("trigger", "trig.edge", "Slope")
	call.Op, call.N = uimodel.DrawerOpChoose, 2
	if r := w.p.Use(call); r.OK || r.Error != "Trigger slope stays at Rising: it has no other here" {
		t.Errorf("a slope for video: %v %q", r.OK, r.Error)
	}
	// turns join; a change at the scope between two of them parts them
	clk := withClock(w.c)
	turn := func() { w.use("ch3", "ch3.offset", "Position", "step", 1, "") }
	n := len(w.p.Drawers(0).Done)
	turn()
	clk.advance(100 * time.Millisecond)
	turn()
	if got := len(w.p.Drawers(0).Done); got != n+1 {
		t.Errorf("two turns are %d steps", got-n)
	}
	atScope("ch3.offset", 2.0)
	turn()
	if got := len(w.p.Drawers(0).Done); got != n+2 {
		t.Errorf("a turn after the scope's change is of step %d", got-n)
	}
	undo()
	if v := w.values()["ch3.offset"].f; math.Abs(v-2) > .01 {
		t.Errorf("undo gives %g V, the scope had set 2", v)
	}
	if r := undo(); r.OK {
		t.Error("undo went over the scope's change")
	}
}

// T8 for the page: whatever it changes, undoing all gives the settings it
// began with, redoing all those it ended with, whole turns included.
// TRLC-LINKS: REQ-DSO-418
func TestTouchPageUndoesEverything(t *testing.T) {
	for seed := range uint64(4) {
		w := newWebRig(t)
		clk := withClock(w.c)
		rnd := rand.New(rand.NewPCG(seed, 418))
		first := w.values()
		made := 0
		for range 80 {
			clk.advance(time.Duration(rnd.IntN(1000)) * time.Millisecond)
			call, ok := w.anyCall(rnd)
			if !ok {
				continue
			}
			res := w.p.Use(call)
			w.d = res.Drawers
			if res.Step != nil {
				made++
			}
		}
		last, n := w.values(), len(w.d.Done)
		if n < 20 || n > 100 {
			t.Fatalf("seed %d: %d steps of %d changes", seed, n, made)
		}
		if res := w.p.Use(uimodel.DrawerCall{Op: uimodel.DrawerOpUndo, N: n}); !res.OK || len(res.Done) != 0 {
			t.Errorf("seed %d: undo %d: %q, %d left", seed, n, res.Error, len(res.Done))
		}
		if l := differ(first, w.values()); len(l) > 0 {
			t.Errorf("seed %d: undone, but %v", seed, l)
		}
		if res := w.p.Use(uimodel.DrawerCall{Op: uimodel.DrawerOpRedo, N: n}); !res.OK || len(res.Undone) != 0 {
			t.Errorf("seed %d: redo %d: %q, %d left", seed, n, res.Error, len(res.Undone))
		}
		if l := differ(last, w.values()); len(l) > 0 {
			t.Errorf("seed %d: done again, but %v", seed, l)
		}
	}
}

// anyCall is some use of some control that can be used and ends at once.
// TRLC-LINKS: REQ-DSO-418
func (w *webRig) anyCall(rnd *rand.Rand) (call uimodel.DrawerCall, ok bool) {
	d := &w.d.Drawers[rnd.IntN(len(w.d.Drawers))]
	n := rnd.IntN(len(d.Pages))
	l := d.Pages[n].Controls
	if len(l) == 0 {
		return call, false
	}
	x := &l[rnd.IntN(len(l))]
	if x.Off != "" || rowByID[x.Row] == nil || webNoStep[x.Row] || x.Row == "sys.autoset" || x.Row == "acq.superres" || strings.HasPrefix(x.Row, "bus.stream") ||
		x.Row == "bus.auto_detect" || strings.HasPrefix(x.Row, "snd.") && x.Kind == uimodel.DrawerAction {
		return call, false
	}
	call = uimodel.DrawerCall{Drawer: d.ID, Page: n + 1, Slot: x.Slot, Row: x.Row}
	switch x.Kind {
	case uimodel.DrawerSwitch:
		call.Op, call.N = uimodel.DrawerOpChoose, rnd.IntN(2)
	case uimodel.DrawerChoice, uimodel.DrawerList:
		call.Op, call.N = uimodel.DrawerOpChoose, 1+rnd.IntN(len(x.Options))
		if x.Options[call.N-1] == "Auto" && x.Row == hdRowProto {
			return call, false
		}
	case uimodel.DrawerStepper:
		call.Op, call.N = uimodel.DrawerOpStep, rnd.IntN(7)-3
	case uimodel.DrawerAction, uimodel.DrawerRemove:
		call.Op, call.N = uimodel.DrawerOpPress, 1+rnd.IntN(len(x.Options))
	default:
		return call, false
	}
	return call, true
}
