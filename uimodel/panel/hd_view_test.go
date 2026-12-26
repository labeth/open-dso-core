// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdRig is a controller with the touch layout's view of it.
type hdRig struct {
	*viewRig
	u HDState
	v touchui.View
}

// TRLC-LINKS: REQ-DSO-401
func newHDRig(t *testing.T) *hdRig {
	t.Helper()
	r := &hdRig{viewRig: newViewRig(t)}
	r.touch()
	r.eng.set(func(st *instrument.Stats) {
		st.TrigQual = engine.TrigQual{PulseLvl: .5, PulseMinNs: 100, PulseMaxNs: 1000, SlopeLo: .2, SlopeHi: .8, SlopeMinNs: 100, SlopeMaxNs: 1000}
	})
	return r
}

// touch gives the scope the rows of the touch layout.
// TRLC-LINKS: REQ-DSO-401
func (r *hdRig) touch() {
	r.c.mu.Lock()
	r.c.ui.touch = true
	r.c.mu.Unlock()
}

// put shows f and fills the view.
// TRLC-LINKS: REQ-DSO-401
func (r *hdRig) put(f *sample.Frame) *touchui.View {
	r.show(f)
	return r.fill()
}

// fill fills the view of the frame that is shown.
// TRLC-LINKS: REQ-DSO-401
func (r *hdRig) fill() *touchui.View {
	r.u.Frame = r.f
	r.c.HDView(&r.v, &r.u)
	return &r.v
}

// open fills the view with a drawer open.
// TRLC-LINKS: REQ-DSO-412
func (r *hdRig) open(id string, page int) *touchui.Drawer {
	r.u.Drawer, r.u.Page = id, page
	return &r.fill().Drawer
}

// workspace goes to workspace w.
// TRLC-LINKS: REQ-DSO-401
func (r *hdRig) workspace(w touchui.Workspace) {
	press(r.t, r.c, []string{"f1", "f2", "f3", "f4", "f5"}[w])
	r.clk.advance(3 * time.Second)
}

// values walks v and gives every touchui.Value in it, with where it is.
// TRLC-LINKS: REQ-DSO-403
func values(v *touchui.View) map[string][]touchui.Value {
	out := map[string][]touchui.Value{}
	var walk func(x reflect.Value)
	walk = func(x reflect.Value) {
		if x.Type() == reflect.TypeFor[touchui.Value]() {
			if val, ok := reflect.TypeAssert[touchui.Value](x); ok && val.ID != "" {
				out[val.ID] = append(out[val.ID], val)
			}
			return
		}
		switch x.Kind() { //nolint:exhaustive // the others hold no value
		case reflect.Struct:
			for i := range x.NumField() {
				if x.Type().Field(i).IsExported() {
					walk(x.Field(i))
				}
			}
		case reflect.Slice, reflect.Array:
			if k := x.Type().Elem().Kind(); k == reflect.Struct || k == reflect.Array {
				for i := range x.Len() {
					walk(x.Index(i))
				}
			}
		}
	}
	walk(reflect.ValueOf(v).Elem())
	return out
}

// same reports whether two values say the same, NaN being NaN.
// TRLC-LINKS: REQ-DSO-403
func same(a, b touchui.Value) bool {
	if math.IsNaN(a.V) && math.IsNaN(b.V) {
		a.V, b.V = 0, 0
	}
	return a == b
}

// analysedID reports a figure of OnFrame's analysis.
// TRLC-LINKS: REQ-DSO-403
func analysedID(id string) bool {
	for _, p := range hdStatIDs {
		if strings.HasSuffix(id, p) {
			return true
		}
	}
	return strings.HasPrefix(id, "fft.") || strings.HasPrefix(id, "bus.")
}

// checkView holds the rules that every view keeps: T3, T4, T7, T10, unique
// marks and results.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408
func checkView(t *testing.T, name string, v *touchui.View) {
	t.Helper()
	for id, l := range values(v) {
		for _, x := range l {
			if !same(x, l[0]) {
				t.Errorf("%s: %s is %+v and %+v (T3)", name, id, l[0], x)
			}
			if x.Why == "" && (math.IsNaN(x.V) || math.IsInf(x.V, 0)) {
				t.Errorf("%s: %s has no number and no reason (T10)", name, id)
			}
			if x.Why != "" && !math.IsNaN(x.V) {
				t.Errorf("%s: %s has the number %g beside its reason %q (T10)", name, id, x.V, x.Why)
			}
			if x.Seq != v.Seq && !x.Stale && !analysedID(id) { // those have hdOldAfter: TestHDSpectrumIsLate and others
				t.Errorf("%s: %s is of record %d, drawn is %d, and is not marked (T4)", name, id, x.Seq, v.Seq)
			}
			if x.Digits <= 0 {
				t.Errorf("%s: %s has no digits", name, id)
			}
		}
	}
	for _, m := range v.Knobs.All() {
		if m.ID == hdRowZoomPos || m.ID == hdRowTol { // no figure of them stands on the screen but in their drawer
			continue
		}
		if _, ok := values(v)[m.ID]; !ok && m.Knob != touchui.NoKnob {
			t.Errorf("%s: a knob's mark stands on %s, which is not shown", name, m.ID)
		}
	}
	for _, l := range v.Lines {
		if v.Extra.ID == "" {
			t.Errorf("%s: %s is On and there is no result cell (T7)", name, l.ID)
		}
		if l.Window == ([2]float64{}) {
			t.Errorf("%s: %s has no window", name, l.ID)
		}
	}
	if v.State.Extra != (v.Extra.ID != "") {
		t.Errorf("%s: State.Extra %v, cell %q", name, v.State.Extra, v.Extra.ID)
	}
	if v.State.Drawer != (v.Drawer.ID != "") {
		t.Errorf("%s: State.Drawer %v, drawer %q", name, v.State.Drawer, v.Drawer.ID)
	}
	if n := hdPlaced(v.Drawer.Rows); n != len(v.Drawer.Rows) {
		t.Errorf("%s: drawer %s page %d has room for %d of %d controls", name, v.Drawer.ID, v.Drawer.Page, n, len(v.Drawer.Rows))
	}
}

// hdPlaced is how many of a drawer's controls have a place in it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func hdPlaced(rows []touchui.Control) int {
	return len(touchui.ControlRects(touchui.LayoutOf(touchui.State{Drawer: true}).Drawer, rows, nil))
}

// Every settings row of the sheets has one place in a drawer, on a scope of
// two, three and four channels, with a boot choice and without; no place is
// for a row there is not, and each drawer has the room.
// TRLC-LINKS: REQ-DSO-412
func TestHDEveryRowHasOnePlace(t *testing.T) {
	count := map[string]int{}
	for i := range hdPlaces {
		p := &hdPlaces[i]
		if p.slot < 1 || p.slot > touchui.MostControls || hdDrawerDefs[p.drawer] == nil {
			t.Errorf("%s: slot %d of %s", p.row, p.slot, p.drawer)
		}
		if !p.own {
			count[p.row]++
		}
		if p.row != "" && !strings.HasPrefix(p.row, hdOwn) && rowByID[p.row] == nil {
			t.Errorf("%s has a place and is no row", p.row)
		}
	}
	walked := 0
	for _, nch := range []int{2, 3, 4} {
		for _, boot := range []bool{false, true} {
			for ti := range numTabs {
				if !tabShown(ti, nch) {
					continue
				}
				for _, r := range tabRows(ti, rowShape{nch: nch, boot: boot, touch: true}) {
					walked++
					if count[r.id] != 1 {
						t.Errorf("%d channels: row %s (%s) has %d places", nch, r.id, r.label, count[r.id])
					}
				}
			}
		}
	}
	if walked < 6*100 {
		t.Fatalf("only %d rows walked", walked)
	}
	for id := range count {
		if rowByID[id] == nil {
			t.Errorf("%s is placed and is no row", id)
		}
	}
}

// In every context a drawer page fits, keeps its slots, has the page row last
// and says why a control cannot be used; every row in use is to be had, and
// no control is both named by a missing row and shown.
// TRLC-LINKS: REQ-DSO-412, REQ-DSO-403
func TestHDDrawersInEveryContext(t *testing.T) {
	pages := 0
	for _, x := range reachContexts() {
		t.Run(x.name, func(t *testing.T) {
			r := &hdRig{viewRig: rigFor(t, x)}
			r.touch()
			found := map[string]bool{}
			for id, def := range hdDrawerDefs {
				for page := 1; page <= max(len(def.pages), 1); page++ {
					for ref := range 2 {
						r.u.Reference = ref
						d := r.open(id, page)
						if d.ID == "" {
							if !strings.HasPrefix(id, "ch") && !strings.HasPrefix(id, hdDrawReadings) {
								t.Errorf("%s does not open", id)
							}
							continue
						}
						pages++
						checkView(t, fmt.Sprintf("%s %s/%d", x.name, id, page), &r.v)
						checkDrawer(t, d, found)
					}
				}
			}
			for n := range setupSlots { // the keys of each, chosen
				r.u.Slot = n + 1
				checkDrawer(t, r.open(hdDrawSetups, n/hdSetupsPage+1), found)
			}
			s := r.c.snap()
			for ti := range numTabs {
				if !tabShown(ti, s.nch) {
					continue
				}
				for _, w := range tabRows(ti, rowShape{nch: s.nch, boot: s.boot, touch: true}) {
					if w.relevant(s) && !found[w.id] {
						t.Errorf("%s is in use and in no drawer", w.id)
					}
				}
			}
		})
	}
	if pages < 1000 {
		t.Fatalf("only %d pages", pages)
	}
}

// checkDrawer holds the rules of one drawer page.
// TRLC-LINKS: REQ-DSO-412
func checkDrawer(t *testing.T, d *touchui.Drawer, found map[string]bool) {
	t.Helper()
	if d.Title == "" || d.Colour == "" || d.Page < 1 || d.Page > d.Pages {
		t.Errorf("head %+v", d)
	}
	for i, ct := range d.Rows {
		at := fmt.Sprintf("%s page %d row %d %s %q", d.ID, d.Page, i, ct.Row, ct.Label)
		found[ct.Row] = true
		if ct.Kind == touchui.More {
			want := fmt.Sprintf("Page %d of %d", d.Page, d.Pages)
			if i != len(d.Rows)-1 || ct.On != (d.Page+1)%(d.Pages+1) {
				t.Errorf("%s: goes to %d", at, ct.On)
			}
			if ct.Label != want {
				t.Errorf("%s: it says %q, want %q", at, ct.Label, want)
			}
			continue
		}
		if ct.Kind == touchui.Text || ct.Kind == touchui.Heading {
			if ct.Row != "" {
				t.Errorf("%s: a text with a row", at)
			}
			continue
		}
		if ct.Kind > touchui.More {
			t.Errorf("%s: kind %d", at, ct.Kind)
		}
		if ct.On < 0 || ct.On > max(len(ct.Options), 1) {
			t.Errorf("%s: choice %d of %d", at, ct.On, len(ct.Options))
		}
		if ct.Label == "" && len(hdLists) > 0 && !slices.Contains(hdLists, d.ID) && ct.Row != hdWhichSetup {
			t.Errorf("%s: no label", at)
		}
		if ct.Kind == touchui.Choice && ct.Off == "" && len(ct.Options) < 1 {
			t.Errorf("%s: nothing to choose", at)
		}
		if ct.Off == "Not now" { // each row's own reason is in the table
			t.Errorf("%s: no reason", at)
		}
		for _, o := range append([]string{ct.Label}, ct.Options...) {
			if hdNamesChannel(o) || len(o) > 1 && o[0] == '-' || slices.Contains([]string{"MODULATION", "ENVELOPE", "HARMONICS", "V/OCT", "TRIG"}, o) {
				t.Errorf("%s: the words %q", at, o)
			}
		}
		if strings.ContainsRune(ct.Off, '—') || len(ct.Off) > 60 {
			t.Errorf("%s: off %q", at, ct.Off)
		}
		if ct.Off == "Needs " || strings.Count(ct.Off, "Needs") > 1 {
			t.Errorf("%s: off %q", at, ct.Off)
		}
	}
	if d.Pages > 1 && d.Rows[len(d.Rows)-1].Kind != touchui.More {
		t.Errorf("%s page %d has no page row", d.ID, d.Page)
	}
}

// hdPageWord is what the row of a drawer with more than two pages says.
var hdPageWord = regexp.MustCompile(`^Page \d of \d$`)

// The words of section 10 that are not to be used are in no drawer, in no
// context.
// TRLC-LINKS: REQ-DSO-412
func TestHDWords(t *testing.T) {
	not := []string{
		"Pk-pk", "P-P", "Rise", "Least", "Most", "Width", "Level", "Reset 24", "Zero counts", "Test on",
		"Averages: Average only", "NACK", "Autoset", "Reset", "Default", "Zero",
	}
	bad := func(s string) bool {
		return slices.Contains(not, s) || strings.Contains(s, "Page ") && !hdPageWord.MatchString(s) || strings.Contains(s, "-0")
	}
	for _, x := range reachContexts() {
		r := &hdRig{viewRig: rigFor(t, x)}
		for id, def := range hdDrawerDefs {
			for page := range max(len(def.pages), 1) {
				d := r.open(id, page+1)
				for _, ct := range d.Rows {
					if bad(ct.Label) {
						t.Errorf("%s, %s: label %q", x.name, id, ct.Label)
					}
					for _, o := range ct.Options {
						if bad(o) {
							t.Errorf("%s, %s: %s has %q", x.name, id, ct.Label, o)
						}
					}
				}
			}
		}
	}
}

// The buttons do what they say: a channel's last button switches it off and
// on, the position goes to zero, the delay to the centre and the left, maths,
// cursors and the zoom go off.
// TRLC-LINKS: REQ-DSO-412
func TestHDButtons(t *testing.T) {
	r := newHDRig(t)
	r.put(toneFrame(""))
	push := func(id string, n int) {
		t.Helper()
		a := hdActs(r.c.snap(), rowByID[id])
		if len(a) < n || a[n-1].dim {
			t.Fatalf("%s has no button %d: %d", id, n, len(a))
		}
		if err := a[n-1].run(r.c); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	last := func() touchui.Control { return r.open("ch2", 1).Rows[5] }
	if ct := last(); ct.Kind != touchui.Remove || ct.Label != "Channel off" || ct.Off != "" {
		t.Errorf("a channel that is on: %+v", ct)
	}
	push("ch2.on", 1)
	if ct := last(); ct.Kind != touchui.Action || ct.Label != "Channel on" || ct.Off != "" || r.v.State.On[1] {
		t.Errorf("a channel that is off: %+v", ct)
	}
	push("ch2.on", 1)
	if last(); !r.v.State.On[1] {
		t.Error("CH2 stays off")
	}
	set(t, r.c, "ch1.offset", "1")
	push("ch1.offset", 1)
	if x := r.fill().Channels[0].Position.V; x != 0 {
		t.Errorf("position %g", x)
	}
	push("time.trig_pos", 2)
	if x := r.fill().Time.Delay.V; math.Abs(x-.4*10*500e-6) > 1e-12 {
		t.Errorf("trigger at the left: delay %g", x)
	}
	push("time.trig_pos", 1)
	if x := r.fill().Time.Delay.V; x != 0 {
		t.Errorf("trigger at the centre: delay %g", x)
	}
	push("time.zoom", 1)
	if r.fill(); !r.v.State.Zoom {
		t.Error("no zoom")
	}
	push("time.zoom", 1)
	if r.fill(); r.v.State.Zoom {
		t.Error("the zoom stays")
	}
	set(t, r.c, "cmp.math", rowByID["cmp.math"].options(r.c.snap())[1].t)
	push("cmp.math", 1)
	set(t, r.c, "curs.mode", "Time")
	push("curs.mode", 1)
	if s := r.c.snap(); s.mathMode != 0 || s.curOn {
		t.Errorf("math %d, cursors %v", s.mathMode, s.curOn)
	}
	push("view.view", 1)
	if r.c.viewMode != viewXY {
		t.Error("no X-Y")
	}
	push("view.view", 1)
	if r.c.viewMode != viewYT {
		t.Error("X-Y stays")
	}
}

// rowsOf are a drawer page's rows and labels, in order, without empty places.
// TRLC-LINKS: REQ-DSO-412
func rowsOf(d *touchui.Drawer) (out []string) {
	for _, ct := range d.Rows {
		if ct.Kind != touchui.More && (ct.Row != "" || ct.Label != "") {
			out = append(out, ct.Row)
		}
	}
	return out
}

// The trigger drawer's rows for each type.
// TRLC-LINKS: REQ-DSO-412, REQ-DSO-403
func TestHDTriggerDrawerRows(t *testing.T) {
	first := []string{"trig.type", "trig.edge", "trig.edge", "trig.level", "trig.mode", "trig.force"}
	second := map[string][]string{
		"Edge": {"", "trig.holdoff"}, "Serial": {"", "trig.holdoff"},
		"Pulse": {"trig.pulse_when", "trig.pulse_min", "trig.pulse_max", "trig.pulse_level", "trig.holdoff"},
		"Slope": {"trig.slope_when", "trig.slope_min", "trig.slope_max", "trig.slope_low", "trig.slope_high", "trig.holdoff"},
		"Video": {"trig.video_std", "trig.video_line", "trig.video_sync", "trig.holdoff"},
	}
	r := newHDRig(t)
	r.put(toneFrame(""))
	set(t, r.c, "bus.protocol", "UART")
	for typ, want := range second {
		set(t, r.c, "trig.type", typ)
		if when := map[string]string{"Pulse": "trig.pulse_when", "Slope": "trig.slope_when"}[typ]; when != "" {
			set(t, r.c, when, "< min") // a limit the condition does not use has no row
			if got := rowsOf(r.open(hdDrawTrigger, 2)); slices.Contains(got, want[2]) || !slices.Contains(got, want[1]) {
				t.Errorf("%s below the least: page 2 %v", typ, got)
			}
			set(t, r.c, when, "In range")
		}
		if got := rowsOf(r.open(hdDrawTrigger, 1)); !slices.Equal(got, first) {
			t.Errorf("%s: page 1 %v", typ, got)
		}
		d := r.open(hdDrawTrigger, 2)
		if got := rowsOf(d); !slices.Equal(got, want) {
			t.Errorf("%s: page 2 %v, want %v", typ, got, want)
		}
		if d.Rows[5].Row != "trig.holdoff" {
			t.Errorf("%s: holdoff moved", typ)
		}
	}
	set(t, r.c, "trig.type", "Pulse")
	d := r.open(hdDrawTrigger, 1)
	if ct := d.Rows[2]; ct.Label != "Pulse" || !slices.Equal(ct.Options, []string{"High", "Low"}) {
		t.Errorf("a pulse's polarity: %+v", ct)
	}
	when := r.open(hdDrawTrigger, 2).Rows[0]
	if when.Label != "When the width is" || !slices.Contains(when.Options, "Longer") {
		t.Errorf("the width's condition: %+v", when)
	}
}

// Every protocol has its lines and its speed in the same places; the list
// drawers hold each choice once, and a choice there is the row's value.
// TRLC-LINKS: REQ-DSO-412
func TestHDBusDrawerRows(t *testing.T) {
	r := newHDRig(t)
	r.put(toneFrame(""))
	want := map[string][]string{
		"UART": {"bus.protocol", "bus.auto_detect", "bus.source", "bus.baud", "bus.strip_format"},
		"I2C":  {"bus.protocol", "bus.auto_detect", "bus.scl", "bus.sda", "bus.strip_format"},
		"SPI":  {"bus.protocol", "bus.auto_detect", "bus.clk", "bus.data", "bus.spi_clock", "bus.strip_format"},
	}
	protos := rowByID["bus.protocol"].options(r.c.snap())
	for _, o := range protos {
		if o.t == labelAuto { // it looks for the bus: Auto-detect's own test
			continue
		}
		set(t, r.c, "bus.protocol", o.t)
		d := r.open(hdDrawBus, 1)
		if w := want[o.t]; w != nil && !slices.Equal(rowsOf(d), w) {
			t.Errorf("%s: %v", o.t, rowsOf(d))
		}
		s := r.c.snap()
		for _, id := range []string{"bus.source", "bus.scl", "bus.clk", "bus.sda", "bus.data", "bus.baud", "bus.bit_rate", "bus.spi_clock"} {
			if rowByID[id].relevant(s) != slices.Contains(rowsOf(d), id) {
				t.Errorf("%s: %s relevant %v, rows %v", o.t, id, rowByID[id].relevant(s), rowsOf(d))
			}
		}
		for page := 2; page <= 4; page++ {
			r.open(hdDrawBus, page)
			checkView(t, o.t, &r.v)
		}
		p := r.open("bus.protocol", 1)
		n, on := 0, 0
		held := map[int]bool{}
		for page := 1; page <= p.Pages; page++ {
			ct := r.open("bus.protocol", page).Rows[0]
			for i := range ct.Options {
				v, ok := (&hdFill{s: s, u: &r.u, optsKey: hdOptsKeyOf(s)}).option(rowByID["bus.protocol"], page, i+1)
				if !ok || held[v] {
					t.Fatalf("page %d choice %d is %d, which is there already", page, i+1, v)
				}
				if held[v] = true; n < len(hdCommon) && v != hdCommon[n] {
					t.Errorf("place %d has %s, want protocol %d", n+1, ct.Options[i], hdCommon[n])
				}
				if ct.On == i+1 {
					on++
					if v != o.v {
						t.Errorf("%s: the list marks %s", o.t, ct.Options[i])
					}
				}
				n++
			}
		}
		if n != len(protos) || on != 1 {
			t.Errorf("%s: %d of %d protocols listed, %d marked", o.t, n, len(protos), on)
		}
	}
}

// T5: the head, the trigger drawer and the type list state the trigger that
// is set, for every type, slope, mode and source of a scope that has them
// all.
// TRLC-LINKS: REQ-DSO-403
func TestHDHeadStatesTheTriggerSet(t *testing.T) {
	c, m, _ := halRig(t, 4)
	nodes := map[hal.TrigNode]hal.NodeCaps{}
	for n := range hal.TrigNode(128) {
		nodes[n] = hal.NodeCaps{}
	}
	m.SetTrigCaps(func() hal.TrigCaps {
		return hal.TrigCaps{Nodes: nodes, MaxStages: 4, Protocols: []string{"i2c", "spi", "uart", "can", "lin"}}
	})
	u, v := &HDState{Drawer: hdDrawTrigger}, &touchui.View{}
	types := 0
	icons := map[string]string{}
	for _, o := range rowByID["trig.type"].options(c.snap()) {
		if !c.SheetSet("trig.type", nil, o.t).OK {
			t.Logf("%s cannot be set here", o.t)
			continue
		}
		types++
		for src := range 4 {
			for fall := range 2 {
				if err := rowByID["trig.edge"].set(c, 2*src+fall); err != nil {
					t.Fatal(err)
				}
				for _, mode := range []string{"Auto", "Normal"} {
					set(t, c, "trig.mode", mode)
					st := c.eng.Snapshot()
					c.HDView(v, u)
					want := hdTypeWords[st.TrigType]
					if v.Trigger.Type != want.word || v.Trigger.Mode != mode || v.Trigger.Source != st.TrigSource {
						t.Fatalf("%s CH%d %s: head %+v, engine %d on %d", o.t, src+1, mode, v.Trigger, st.TrigType, st.TrigSource)
					}
					if hdSloped[st.TrigType] && !strings.HasSuffix(v.Trigger.Icon, []string{".rise", ".fall"}[b2ic(!st.TrigRising)]) {
						t.Errorf("%s: icon %s", o.t, v.Trigger.Icon)
					}
					if other, ok := icons[v.Trigger.Type]; ok && src > 0 && !hdSloped[st.TrigType] && other != v.Trigger.Icon {
						t.Errorf("%s: icon %s and %s", o.t, other, v.Trigger.Icon)
					}
					icons[v.Trigger.Type] = v.Trigger.Icon
					d := v.Drawer
					if d.Rows[0].Options[0] != v.Trigger.Type || d.Rows[1].On != st.TrigSource+1 || d.Rows[4].Options[d.Rows[4].On-1] != mode ||
						d.Rows[2].On != 1+b2ic(!st.TrigRising) || d.Badge != itoa(st.TrigSource+1) || !same(d.Rows[3].Value, v.Trigger.Level) {
						t.Fatalf("%s: drawer %+v, head %+v", o.t, d.Rows, v.Trigger)
					}
				}
			}
		}
	}
	if types < 6 {
		t.Fatalf("only %d types", types)
	}
}

// An armed bus trigger is the trigger in the head; the edge's level and
// source are not.
// TRLC-LINKS: REQ-DSO-403
func TestHDBusTriggerInTheHead(t *testing.T) {
	r := newHDRig(t)
	r.put(toneFrame(""))
	set(t, r.c, "bus.protocol", "I2C")
	set(t, r.c, "trig.type", "Serial")
	v := r.fill()
	if v.Trigger.Type != "I²C bytes" || v.Trigger.Icon != "bus" || v.Trigger.Level.Why == "" || v.Trigger.Source != r.c.snap().decChA {
		t.Fatalf("head %+v", v.Trigger)
	}
	if d := r.open(hdDrawTrigger, 1); d.Rows[1].Off == "" || d.Rows[3].Off == "" || d.Rows[0].Options[0] != v.Trigger.Type {
		t.Errorf("drawer %+v", d.Rows)
	}
}

// The knob table of section 8, for every workspace and state in it.
// TRLC-LINKS: REQ-DSO-408
func TestHDKnobTable(t *testing.T) {
	const vert, horz, adj = touchui.Vertical, touchui.Horizontal, touchui.Adjust
	base := func(id ...string) map[string]touchui.Knob {
		m := map[string]touchui.Knob{"ch1.vdiv": vert, "ch1.offset": vert, "trig.level": vert}
		for _, x := range id {
			m[x] = horz
		}
		return m
	}
	with := func(m map[string]touchui.Knob, id string) map[string]touchui.Knob {
		m[id] = adj
		return m
	}
	td := []string{"time.tdiv", "time.trig_pos"}
	for _, x := range []struct {
		name string
		ws   touchui.Workspace
		prep func(r *hdRig)
		want map[string]touchui.Knob
	}{
		{"scope", touchui.Scope, nil, base(td...)},
		{"focus", touchui.Scope, func(r *hdRig) { r.u.Focus = true }, base(td...)},
		{"focus hides the drawer", touchui.Scope, func(r *hdRig) { r.u.Focus, r.u.Drawer = true, hdDrawAcquire }, base(td...)},
		{"scope, trigger drawer", touchui.Scope, func(r *hdRig) { r.u.Drawer = hdDrawTrigger }, base(td...)},
		{"no other stepper", touchui.Scope, func(r *hdRig) { r.u.Drawer = "ch1" }, base(td...)},
		{"holdoff marked", touchui.Scope, func(r *hdRig) { r.u.Drawer, r.u.Page = hdDrawTrigger, 2 }, with(base(td...), "trig.holdoff")},
		{"cursors", touchui.Scope, func(r *hdRig) { set(r.t, r.c, "curs.mode", "Time") }, with(base(td...), "curs.a")},
		{"cursor B", touchui.Scope, func(r *hdRig) {
			set(r.t, r.c, "curs.mode", "Time")
			set(r.t, r.c, "curs.active", "Cursor B")
			r.u.Drawer = hdDrawCursors
		}, with(base(td...), "curs.b")},
		{"zoom", touchui.Scope, func(r *hdRig) { set(r.t, r.c, "time.zoom", "10x") }, base("time.zoom", "time.zoom_pos")},
		{"zoom with cursors", touchui.Scope, func(r *hdRig) {
			set(r.t, r.c, "time.zoom", "10x")
			set(r.t, r.c, "curs.mode", "Time")
		}, base("time.zoom", "time.zoom_pos")},
		{"measure", touchui.Measure, func(r *hdRig) { set(r.t, r.c, "meas.freq", "3") }, with(base(td...), "meas.1.pkpk")},
		{"measure, second row", touchui.Measure, func(r *hdRig) {
			set(r.t, r.c, "meas.freq", "3")
			r.u.Measure = "meas.2.freq"
		}, with(base(td...), "meas.2.freq")},
		{"fft", touchui.FFT, nil, with(base("fft.span", "fft.centre"), "fft.marker")},
		{"mask", touchui.Mask, nil, with(base(td...), "cmp.mask_tol")},
		{"bus without a bus", touchui.Bus, nil, base(td...)},
	} {
		t.Run(x.name, func(t *testing.T) {
			r := newHDRig(t)
			r.workspace(x.ws)
			r.show(toneFrame(""))
			if x.prep != nil {
				x.prep(r)
			}
			r.show(toneFrame(""))
			v := r.fill()
			got := map[string]touchui.Knob{}
			for _, m := range v.Knobs.All() {
				got[m.ID] = m.Knob
			}
			if v.State.Workspace != x.ws {
				t.Fatalf("workspace %v", v.State.Workspace)
			}
			if !reflect.DeepEqual(got, x.want) {
				t.Errorf("marks %v, want %v", got, x.want)
			}
		})
	}
}

// Bus: the chosen packet carries Adjust's mark, with setup open the speed.
// The vertical knobs' marks are the selected channel's, in Mask the tested
// one's. A value given to Adjust that has a knob keeps it in the head.
// TRLC-LINKS: REQ-DSO-408
func TestHDKnobMarksMove(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Bus)
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	v := r.put(uartFrame([]string{"hello", "abc"}, 115200, 1e-3, 1e-6, 20000))
	if v.Bus.Chosen == 0 || v.Knobs.Of(v.Bus.Rows[v.Bus.Chosen-1].At.ID) != touchui.Adjust {
		t.Fatalf("no packet has the mark: %d of %d %q", v.Bus.Chosen, v.Bus.Total, v.Bus.Empty)
	}
	r.open(hdDrawBus, 1)
	if v.Knobs.Of("bus.baud") != touchui.Adjust {
		t.Errorf("setup open: %v", v.Knobs.All())
	}
	r.u.Drawer, r.u.Selected = "", 1
	if r.fill(); v.Knobs.Of("ch2.vdiv") != touchui.Vertical || v.Knobs.Of("ch1.vdiv") != touchui.NoKnob {
		t.Errorf("CH2 selected: %v", v.Knobs.All())
	}
	r.workspace(touchui.Mask)
	if r.fill(); v.Selected != 0 || v.Knobs.Of("ch1.vdiv") != touchui.Vertical {
		t.Errorf("the mask's channel: %d %v", v.Selected, v.Knobs.All())
	}
	r.workspace(touchui.Scope)
	r.u.Selected, r.u.Adjust = 0, "ch1.vdiv"
	d := r.open("ch1", 1)
	if v.Knobs.Of("ch1.vdiv") != touchui.Vertical || d.Rows[0].Knob != touchui.Adjust || d.Rows[1].Knob != touchui.Vertical {
		t.Errorf("Scale given to Adjust: %v, row %v", v.Knobs.All(), d.Rows[0].Knob)
	}
	n := 0
	for _, ct := range d.Rows {
		n += b2ic(ct.Knob == touchui.Adjust)
	}
	if n != 1 {
		t.Errorf("Adjust's mark is on %d values", n)
	}
}

// T2: choosing another packet, a cursor or a zoom window moves neither the
// trigger's place nor any time of the list.
// TRLC-LINKS: REQ-DSO-403
func TestHDListTimesStandStill(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Bus)
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	f := uartFrame([]string{"hello", "abc"}, 115200, 1e-3, 1e-6, 20000)
	v := r.put(f)
	at := v.Trigger.At
	times := func() map[int]float64 {
		m := map[int]float64{}
		for _, x := range v.Bus.Rows {
			m[x.Num] = x.At.V
			if x.At.Why == "" {
				if p := at + x.At.V/(f.SampleS*float64(f.WinPoints)); math.Abs(p-x.Part[0]) > 1e-9 {
					t.Errorf("packet %d is at %g of the record, its time says %g", x.Num, x.Part[0], p)
				}
			}
		}
		return m
	}
	want := times()
	if len(want) < 5 || at != .5 {
		t.Fatalf("%d packets, trigger at %g", len(want), at)
	}
	before, after := 0, 0
	for _, x := range want {
		before += b2ic(x < 0)
		after += b2ic(x > 0)
	}
	if before == 0 || after == 0 {
		t.Errorf("times %v do not stand on the trigger", want)
	}
	for step, do := range []func(){
		func() { r.c.Input(knob(KnobAdjust, 2)) },
		func() { r.c.Input(knob(KnobAdjust, -1)) },
		func() { set(t, r.c, "time.zoom", "5x") },
		func() { set(t, r.c, "curs.mode", "Time") },
	} {
		was := v.Bus.Chosen
		do()
		if r.fill(); step < 2 && v.Bus.Chosen == was {
			t.Errorf("step %d: packet %d is still chosen", step, was)
		}
		if got := times(); !reflect.DeepEqual(got, want) || v.Trigger.At != at {
			t.Errorf("step %d: trigger at %g, times %v", step, v.Trigger.At, got)
		}
	}
	if v.Bus.Total != len(want) || v.Extra.ID != "bus" || int(v.Extra.Values[0].Value.V) != v.Bus.Total || int(v.Extra.Values[1].Value.V) != v.Bus.Errors {
		t.Errorf("T9: cell %+v, list %d with %d errors", v.Extra, v.Bus.Total, v.Bus.Errors)
	}
}

// A list that stands on packets of an older record gives them no time on the
// drawn one after a second, and marks what it has as old. For the moment until
// the analysis of the drawn one it does neither: that would flicker.
// TRLC-LINKS: REQ-DSO-403
func TestHDOldAnalysisIsMarked(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Bus)
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	r.put(uartFrame([]string{"hello"}, 115200, 1e-3, 1e-6, 20000))
	next := toneFrame("")
	next.Seq, next.ContentID = 99, rigContent.Add(1) // drawn, not yet analysed
	r.u.Frame = next
	r.c.HDView(&r.v, &r.u)
	checkView(t, "behind", &r.v)
	if x := r.v.Bus.Rows[0]; x.At.Stale || x.At.Why != "" {
		t.Errorf("a moment behind: %+v", x)
	}
	r.clk.advance(hdOldAfter)
	r.c.HDView(&r.v, &r.u)
	checkView(t, "old", &r.v)
	if len(r.v.Bus.Rows) == 0 {
		t.Fatal("no packets")
	}
	for _, x := range r.v.Bus.Rows {
		if !x.At.Stale || x.At.Why == "" || x.Part != ([2]float64{}) {
			t.Fatalf("packet %+v", x)
		}
	}
}

// T3 and T9 for the Measure table: its values are the dock's and the
// drawer's, each number once a record.
// TRLC-LINKS: REQ-DSO-403
func TestHDOneSourcePerReading(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Measure)
	for _, p := range measParams {
		if len(r.c.snap().meas) < 12 {
			set(t, r.c, "meas."+p.id, "1")
		}
	}
	r.put(toneFrame(""))
	r.u.Drawer = hdReadDrawers[0]
	v := r.put(toneFrame(""))
	checkView(t, "measure", v)
	all := values(v)
	if n := len(all["meas.1.freq"]); n != 4 { // dock, table, drawer, the mark on the trace
		t.Errorf("CH1's frequency stands in %d places", n)
	}
	if x := all["meas.1.freq"][0]; math.Abs(x.V-1000) > 2 || x.Digits != 5 {
		t.Errorf("frequency %+v", x)
	}
	if v.Measure.Captures != uint64(r.c.ana.statN) || len(v.Measure.Rows) != len(r.c.snap().meas) {
		t.Errorf("%d captures of %d, %d rows of %d", v.Measure.Captures, r.c.ana.statN, len(v.Measure.Rows), len(r.c.snap().meas))
	}
	for _, x := range v.Measure.Rows {
		b := x.Bars
		if x.Now.Why == "" && (b[len(b)-1] == 0 || b[len(b)-2] == 0 || b[0] != 0) {
			t.Errorf("%s: bars %v after two records", x.ID, b)
		}
	}
	r.fill() // the same record adds none
	if b := v.Measure.Rows[0].Bars; b[len(b)-3] != 0 {
		t.Errorf("a second view of one record adds a bar: %v", b)
	}
	if v.Channels[0].Readings[0].ID != "meas.1.freq" || v.Channels[1].Readings[1].ID != "meas.2.pkpk" {
		t.Errorf("the dock begins with %s, CH2 ends with %s", v.Channels[0].Readings[0].ID, v.Channels[1].Readings[1].ID)
	}
	r.u.Places[1] = [2]int{measIndex("rms") + 1, measIndex("rms") + 1}
	if r.fill(); v.Channels[1].Readings[0].ID != "meas.2.rms" || v.Channels[1].Readings[1].ID == "meas.2.rms" {
		t.Errorf("by hand: %+v", v.Channels[1].Readings)
	}
}

// T10: what cannot be measured says why and gives no number: no record, a
// channel that is off, no signal, a clipped one, an overview.
// TRLC-LINKS: REQ-DSO-403
func TestHDNoAnswerSaysWhy(t *testing.T) {
	r := newHDRig(t)
	reads := func() [2]touchui.Value { return r.fill().Channels[0].Readings }
	if x := reads(); x[0].Why != hdNoRecord || x[1].Why != hdNoRecord || r.v.Memory.Rate.Why != hdNoRecord || r.v.Seq != 0 {
		t.Errorf("no record: %+v", x)
	}
	checkView(t, "no record", &r.v)
	flat := toneFrame("")
	for i := range flat.Codes8(0) {
		flat.Codes8(0)[i] = 128
	}
	r.show(flat)
	if x := reads(); x[0].Why != hdNoSignal {
		t.Errorf("flat: %+v", x[0])
	}
	clip := toneFrame("")
	for i := range clip.Codes8(0) {
		clip.Codes8(0)[i] = []uint8{0, 255}[i/1000%2]
	}
	r.show(clip)
	if x := reads(); x[1].Why != hdClippedWhy || x[0].Why != "" || !r.v.Channels[0].Clipped || r.v.Channels[0].Used != 1 {
		t.Errorf("clipped: %+v", x)
	}
	env := toneFrame("")
	env.Flags |= sample.Envelope
	r.show(env)
	if x := reads(); x[0].Why != hdOverview {
		t.Errorf("overview: %+v", x[0])
	}
	r.show(toneFrame(""))
	if x := reads(); x[0].Why != "" || x[1].Why != "" {
		t.Errorf("a good record: %+v", x)
	}
	set(t, r.c, "ch2.on", "Off")
	if r.fill(); r.v.Channels[1].Readings[0].Why != hdOff || r.v.State.On != [4]bool{true} {
		t.Errorf("off: %+v %v", r.v.Channels[1].Readings[0], r.v.State.On)
	}
}

// A 12-bit trace clips at its own converter's ends, and not a few codes inside
// them, where its 8-bit view already shows the ends'.
// TRLC-LINKS: REQ-DSO-403
func TestHDClipsAtTheFormatsRails(t *testing.T) {
	for _, x := range []struct {
		lo, hi uint16
		clip   bool
	}{{0x0800, 0xF7F0, true}, {0x0810, 0xF7E0, false}, {0x0800, 0xC800, true}, {0x3C00, 0xF7F0, true}, {0x6400, 0x9600, false}} {
		words, sig := make([]uint16, 4000), make([]uint8, 4000)
		for i := range words {
			words[i] = []uint16{x.lo, x.hi}[i/100%2]
			sig[i] = uint8(min(int(words[i])+0x80, 0xFFFF) >> 8)
		}
		tr := sample.Trace{Format: sample.CodeFormat{Bits: 12, Storage: sample.U16, Shift: 4, Min: 0x0800, Max: 0xF7F0, Mid: 0x8000}, Codes16: words, Valid: len(words)}
		if used, clip, _ := hdRange(&tr, sig); clip != x.clip || used <= 0 || used > 1 {
			t.Errorf("%#x to %#x: used %g, clipped %v", x.lo, x.hi, used, clip)
		}
	}
}

// T4 and the run cell: stopped, running, waiting and busy, with their notes;
// the readings are old exactly while the traces are.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestHDRunCell(t *testing.T) {
	r := newHDRig(t)
	check := func(name string, st touchui.RunState, note string, stale bool) {
		t.Helper()
		v := r.fill()
		if v.Run.State != st || v.Run.Note != note || v.Run.Stale != stale {
			t.Errorf("%s: %+v", name, v.Run)
		}
		for ch := range 2 {
			for _, x := range v.Channels[ch].Readings {
				if x.Stale != stale {
					t.Errorf("%s: reading %+v", name, x)
				}
			}
		}
		if v.Trigger.Level.Stale || v.Time.Div.Stale || v.Channels[0].Scale.Stale {
			t.Errorf("%s: a setting is marked old", name)
		}
		checkView(t, name, v)
	}
	r.eng.set(func(st *instrument.Stats) { st.Running = false })
	check("stopped, nothing yet", touchui.Stopped, "No record", false)
	r.show(toneFrame(""))
	check("stopped", touchui.Stopped, "Record held", false)
	r.eng.set(func(st *instrument.Stats) { st.Running = true })
	check("running", touchui.Running, "Triggered", false)
	r.f.Status.Triggered = false
	check("auto", touchui.Running, "No trigger", false)
	r.eng.set(func(st *instrument.Stats) { st.Notice, st.CaptureFault = "No new captures", true })
	check("captures fail", touchui.Waiting, "Not live", true)
	if r.v.Run.Word != "No captures" || r.v.Notice.Line1 != "No new captures" {
		t.Errorf("captures fail: %+v, %+v", r.v.Run, r.v.Notice)
	}
	r.eng.set(func(st *instrument.Stats) { st.Notice, st.CaptureFault = "", false })
	r.eng.set(func(st *instrument.Stats) { st.Single, st.Norm = true, true })
	check("single", touchui.Waiting, "Single", true)
	if r.v.Trigger.Mode != "Single" {
		t.Errorf("mode %s", r.v.Trigger.Mode)
	}
	r.eng.set(func(st *instrument.Stats) { st.Single, st.Busy, st.BusyMs = false, "READING", 400 })
	check("a long read", touchui.Busy, "READING", true)
	r.eng.set(func(st *instrument.Stats) { st.BusyMs = 20 })
	if r.fill(); r.v.Run.State == touchui.Busy {
		t.Error("a short read says Busy")
	}
	if got := hdWaitNote(2.44); got != "For 2.4 s" {
		t.Errorf("waiting %q", got)
	}
	if got := hdWaitNote(72.9); got != "For 72 s" {
		t.Errorf("waiting %q", got)
	}
}

// Maths is of the volts shown: with channel 1 inverted 1 + 2 is 2 - 1 of the
// record, and the held record's maths follows the invert.
// TRLC-LINKS: REQ-DSO-403
func TestHDMathsFollowsTheInvert(t *testing.T) {
	r, inv := newHDRig(t), &fakeInverter{}
	r.c.SetInverter(Inverter2(inv))
	r.put(toneFrame(""))
	line := func(mode int, on bool) []float32 {
		inv.inv[0] = on
		set(t, r.c, "cmp.math", rowByID["cmp.math"].options(r.c.snap())[mode].t)
		return slices.Clone(r.fill().Lines[0].Low)
	}
	want, upright, got := line(3, false), line(1, false), line(1, true)
	if slices.Equal(got, upright) || !slices.Equal(got, want) {
		t.Errorf("1 + 2 with 1 inverted starts %v; 2 - 1 is %v, 1 + 2 upright %v", got[:3], want[:3], upright[:3])
	}
}

// T7: maths and each reference that is On has a trace and a cell of its
// colour; the workspace's result comes first, and what was chosen after it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestHDWhatIsOnHasACell(t *testing.T) {
	r := newHDRig(t)
	r.put(toneFrame(""))
	set(t, r.c, "cmp.math", rowByID["cmp.math"].options(r.c.snap())[1].t)
	v := r.fill()
	if v.Extra.ID != "math" || len(v.Lines) != 1 || v.Lines[0].Colour != v.Extra.Colour || len(v.Lines[0].Low) != hdMathCols || v.Extra.Title != "1 + 2" {
		t.Fatalf("math: %+v, %d lines", v.Extra, len(v.Lines))
	}
	if !r.c.SheetAction("cmp.store_a", "store").OK || !r.c.SheetAction("cmp.store_b", "store").OK {
		t.Fatal("no reference stored")
	}
	set(t, r.c, "cmp.show_a", "On")
	set(t, r.c, "cmp.show_b", "On")
	r.fill()
	ids := map[string]bool{}
	for _, l := range v.Lines {
		ids[l.ID] = true
		if l.ID != "math" && !l.Dashed {
			t.Errorf("%s is not dashed", l.ID)
		}
	}
	if !ids["math"] || !ids["ref1"] || !ids["ref2"] {
		t.Errorf("lines %v", ids)
	}
	for _, id := range []string{"ref2", "ref1", "math"} {
		r.u.Result = id
		if r.fill(); v.Extra.ID != id {
			t.Errorf("%s was chosen, the cell has %s", id, v.Extra.ID)
		}
		checkView(t, id, v)
	}
	set(t, r.c, "cmp.math", "Off")
	r.u.Result = "math"
	if r.fill(); v.Extra.ID != "ref1" {
		t.Errorf("math is off and chosen: %s", v.Extra.ID)
	}
	if !r.c.SheetAction("cmp.clear_refs", "clear").OK {
		t.Fatal("not cleared")
	}
	if r.fill(); v.Extra.ID != "" || len(v.Lines) != 0 {
		t.Errorf("all off: %s, %d lines", v.Extra.ID, len(v.Lines))
	}
	set(t, r.c, "curs.mode", "Time")
	r.fill()
	if v.Extra.ID != "cursors" || len(v.Marks) != 2 || !v.Marks[0].Active || v.Marks[1].Active || v.Marks[0].Axis != touchui.TimeAxis {
		t.Errorf("cursors: %+v %+v", v.Extra, v.Marks)
	}
	if d := v.Marks[1].Value.V - v.Marks[0].Value.V; math.Abs(d-v.Extra.Values[0].Value.V) > 1e-12 {
		t.Errorf("B − A is %g, the cell says %g", d, v.Extra.Values[0].Value.V)
	}
	set(t, r.c, "curs.mode", "Volts")
	if r.fill(); v.Marks[0].Axis != touchui.LevelAxis || v.Extra.Values[0].Value.Unit != "V" {
		t.Errorf("level cursors: %+v", v.Marks)
	}
}

// A reference lies on the trace it was stored from, and keeps its volts when
// the live scale changes.
// TRLC-LINKS: REQ-DSO-403
func TestHDReferenceKeepsItsVolts(t *testing.T) {
	r := newHDRig(t)
	r.put(toneFrame(""))
	if !r.c.SheetAction("cmp.store_a", "store").OK {
		t.Fatal("not stored")
	}
	set(t, r.c, "cmp.show_a", "On")
	span := func() float64 {
		v := r.fill()
		l := v.Lines[0]
		if l.Window != v.Window {
			t.Errorf("window %v, the plot's %v", l.Window, v.Window)
		}
		return float64(slices.Max(l.Low)-slices.Min(l.Low)) * v.Channels[0].Scale.V
	}
	a := span()
	was := r.v.Channels[0].Scale.V
	if err := rowByID["ch1.vdiv"].setNumber(r.c, r.c.snap(), was*2); err != nil {
		t.Fatal(err)
	}
	b := span()
	if was == r.v.Channels[0].Scale.V || math.Abs(a-b) > a/1000 {
		t.Errorf("%g V at %g V/div, %g V at %g V/div", a, was, b, r.v.Channels[0].Scale.V)
	}
	// The cell names the scale it is drawn at, and says the other one.
	x := r.v.Extra
	if x.ID != "ref1" || math.Abs(x.Values[1].Value.V-2*was) > was/100 || !strings.HasPrefix(x.Title, "Stored at ") {
		t.Errorf("drawn at %g V/div, stored at %g: the cell says %q, %v", 2*was, was, x.Title, x.Values[1])
	}
}

// A channel that was not read holds a flat line's place in the record: a
// reference does not store it.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-403
func TestReferenceLeavesUnreadChannels(t *testing.T) {
	r := newHDRig(t)
	f := toneFrame("")
	f.Traces[1].Unread = true
	r.put(f)
	if !r.c.SheetAction("cmp.store_a", "store").OK {
		t.Fatal("not stored")
	}
	set(t, r.c, "cmp.show_a", "On")
	if v := r.fill(); len(v.Lines) != 1 || len(r.c.refs[0].cs[0]) == 0 || r.c.refs[0].cs[1] != nil {
		t.Errorf("%d lines, channel 2 stored: %t", len(v.Lines), r.c.refs[0].cs[1] != nil)
	}
}

// T9: the mask's word comes from the counts beside it.
// TRLC-LINKS: REQ-DSO-403
func TestHDMaskVerdict(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.Mask)
	r.put(toneFrame(""))
	if r.v.Mask.Phase != touchui.MaskNone || r.v.Extra.Word != "No mask" || r.v.Extra.Bad {
		t.Errorf("no mask: %+v", r.v.Extra)
	}
	for _, x := range []struct {
		pass, fail, mode int
		stopped          bool
		word             string
		phase            touchui.MaskPhase
	}{
		{0, 0, 1, false, "No captures yet", touchui.MaskTesting},
		{12034, 0, 1, false, "Passing", touchui.MaskTesting},
		{12034, 1, 1, false, "Failed", touchui.MaskTesting},
		{5, 1, 2, true, "Failed", touchui.MaskFailed},
		{5, 1, 0, false, "Paused", touchui.MaskPaused},
	} {
		r.eng.set(func(st *instrument.Stats) {
			st.MaskSet, st.MaskMode, st.MaskPass, st.MaskFail, st.MaskStopped = true, x.mode, int64(x.pass), int64(x.fail), x.stopped
		})
		v := r.fill()
		if v.Mask.Phase != x.phase || v.Extra.Word != x.word || v.Extra.Bad != (x.word == "Failed") {
			t.Errorf("%+v: %+v %+v", x, v.Mask.Phase, v.Extra)
		}
		if int(v.Extra.Values[0].Value.V) != x.fail || int(v.Extra.Values[1].Value.V) != x.pass || v.Mask.Tested != uint64(x.pass+x.fail) {
			t.Errorf("%+v: counts %+v", x, v.Extra.Values)
		}
		if v.Extra.Values[0].Value.Digits < 9 {
			t.Error("a count is rounded")
		}
	}
	for msg, want := range map[string][2]int{"MASK: building 38/64": {38, 64}, "MASK": {}, "": {}, "MASK: building 3/": {}, "a -1/4": {}, "9999999999999999999999/3": {}} {
		if a, b := hdProgress(msg); [2]int{a, b} != want {
			t.Errorf("%q: %d of %d", msg, a, b)
		}
	}
}

// The FFT's levels, peaks and marker are the panel's spectrum's.
// TRLC-LINKS: REQ-DSO-403
func TestHDSpectrum(t *testing.T) {
	r := newHDRig(t)
	r.workspace(touchui.FFT)
	r.show(toneFrame(""))
	v := r.put(toneFrame(""))
	checkView(t, "fft", v)
	a := &r.c.ana
	if len(v.FFT.Levels) != hdSpecCols || len(v.FFT.Peaks) != len(a.peaks) || v.FFT.Chosen < 1 {
		t.Fatalf("%d levels, %d of %d peaks, chosen %d, %q", len(v.FFT.Levels), len(v.FFT.Peaks), len(a.peaks), v.FFT.Chosen, v.FFT.Empty)
	}
	top := slices.Max(v.FFT.Levels)
	if top > 0 || top < -1 {
		t.Errorf("the largest level is %g divisions from the top", top)
	}
	p := v.FFT.Peaks[v.FFT.Chosen-1]
	if v.Extra.Badge != p.Name || v.Extra.Values[0].Value.V != p.Frequency.V || v.Extra.Values[1].Value.V != p.Level.V {
		t.Errorf("marker %+v, peak %+v", v.Extra, p)
	}
	names := map[string]bool{}
	for _, p := range v.FFT.Peaks {
		if names[p.Name] {
			t.Errorf("two peaks are %s", p.Name)
		}
		names[p.Name] = true
	}
	if math.Abs(v.FFT.Span.V/2-v.FFT.Centre.V) > 1 {
		t.Errorf("span %g centre %g", v.FFT.Span.V, v.FFT.Centre.V)
	}
}

// A record of another time/div stands where the axis of now says, about the
// trigger, and is the software's to draw; one that is shorter than the plot
// leaves it empty at its sides.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-404
func TestHDWindowAtAnotherTimebase(t *testing.T) {
	r := newHDRig(t)
	f := toneFrame("")
	f.WinPoints = 10000 // half the record
	v := r.put(f)
	same := v.Window
	still := same[0] + (same[1]-same[0])*r.c.snap().st.TrigPosFrac
	for _, k := range []float64{.2, 1, 5, 5000} { // now over the record's
		r.eng.set(func(st *instrument.Stats) { st.TdivSetS = k * f.Snapshot.TdivS })
		v = r.fill()
		want := [2]float64{still + (same[0]-still)*k, still + (same[1]-still)*k}
		if math.Abs(v.Window[0]-want[0]) > 1e-6*k || math.Abs(v.Window[1]-want[1]) > 1e-6*k {
			t.Errorf("time/div %g times the record's: window %v, want %v", k, v.Window, want)
		}
		if v.State.Old != (k != 1) {
			t.Errorf("time/div %g times the record's: old %v", k, v.State.Old)
		}
	}
}

// The strip's window is the part of the record that is drawn; it is cut with
// the divisions a drawer leaves in sight, and the zoom's window lies in it.
// TRLC-LINKS: REQ-DSO-404
func TestHDWindow(t *testing.T) {
	r := newHDRig(t)
	f := toneFrame("")
	f.WinPoints = 10000 // half the record
	v := r.put(f)
	s := r.c.snap()
	left, win := windowOf(hdFrameGeom(f), s)
	if want := [2]float64{left / 20000, (left + float64(win)) / 20000}; v.Window != want {
		t.Fatalf("window %v, want %v", v.Window, want)
	}
	full := v.Window
	r.u.Layout = touchui.LayoutOf // of a scope that nobody has checked
	if r.fill(); v.Window != full {
		t.Errorf("no drawer: %v", v.Window)
	}
	r.u.Drawer = hdDrawTime
	w := full[1] - full[0]
	if r.fill(); v.Window[0] != full[0] || math.Abs((v.Window[1]-v.Window[0])/w-.804) > 1e-12 {
		t.Errorf("804 of 1000 columns: %v of %v", v.Window, full)
	}
	r.u.Panned = true
	if r.fill(); math.Abs((v.Window[0]-full[0])/w-.196) > 1e-12 || math.Abs(v.Window[1]-full[1]) > 1e-12 {
		t.Errorf("panned: %v of %v", v.Window, full)
	}
	r.u.Drawer, r.u.Panned = "", false
	set(t, r.c, "time.zoom", "5x")
	r.fill()
	if !v.State.Zoom || v.Window != full || v.Factor.V != 5 || math.Abs((v.Zoomed[1]-v.Zoomed[0])/(full[1]-full[0])-.2) > 1e-3 ||
		v.Zoomed[0] < full[0]-1e-9 || v.Zoomed[1] > full[1]+1e-9 {
		t.Errorf("zoom: %v in %v, factor %+v", v.Zoomed, v.Window, v.Factor)
	}
	st := v.Memory.Strip[0]
	if !st.On || st.Ch != 0 || v.Memory.Strip[1].On || slices.Max(st.High[:]) < 1 || slices.Min(st.Low[:]) > -1 {
		t.Errorf("strip on %v ch %d", st.On, st.Ch)
	}
	if v.Memory.Rate.V != 1/f.SampleS || v.Memory.Depth.V != 20000 {
		t.Errorf("memory %+v", v.Memory.Rate)
	}
}

// Notices: each ends in its time or with an input, a refusal stands over an
// offer and an offer over a report, and the panel's own words are shown.
// TRLC-LINKS: REQ-DSO-417
func TestHDNotices(t *testing.T) {
	now := time.Unix(1000, 0)
	for a := HDChange; a < hdNoticeKinds; a++ {
		for b := HDChange; b < hdNoticeKinds; b++ {
			u := &HDState{}
			if !u.Say(a, "a", "", "", now) {
				t.Fatalf("%d is not shown", a)
			}
			got := u.Say(b, "b", "", "", now.Add(time.Second))
			if want := b.rank() >= a.rank(); got != want || (u.notice.kind == b) != (want || a == b) {
				t.Errorf("%d after %d: %v", b, a, got)
			}
			if !u.Say(b, "b", "", "", now.Add(time.Hour)) && a != HDOffer {
				t.Errorf("%d is refused an hour after %d", b, a)
			}
		}
		u := &HDState{}
		u.Say(a, "a", "", "run", now)
		ends := hdNoticeFor
		if a == HDSaveFailed {
			ends = hdFailedFor
		}
		if !u.notice.live(now.Add(ends-1)) || u.notice.live(now.Add(ends)) != (a == HDOffer) {
			t.Errorf("%d ends wrongly", a)
		}
		u.Input()
		if gone := !u.notice.live(now); gone != (a == HDRefusal || a == HDSaveFailed) {
			t.Errorf("%d after an input: gone %v", a, gone)
		}
		u.Withdraw("other")
		had := u.notice.live(now)
		u.Withdraw("run")
		if had && u.notice.live(now) == (a == HDOffer) {
			t.Errorf("%d withdrawn: %+v", a, u.notice)
		}
	}
	if (&HDState{}).Say(0, "", "", "", now) || (&HDState{}).Say(hdNoticeKinds, "", "", "", now) {
		t.Error("an unknown notice is shown")
	}

	r := newHDRig(t)
	r.put(toneFrame(""))
	r.c.amu.Lock()
	r.c.amu.Unlock() //nolint:staticcheck // SA2001: the analysis is done
	if r.v.Notice != (touchui.Notice{}) {
		t.Errorf("a notice from nowhere: %+v", r.v.Notice)
	}
	r.u.Say(HDRefusal, "Level stops at 15.0 V", "The range ends there", "", r.c.now())
	if n := r.fill().Notice; n.ID != "refusal" || !n.Refusal || n.Line2 == "" || r.v.State.Drawer {
		t.Errorf("%+v", n)
	}
	for in, want := range map[string][2]string{
		"": {}, "short": {"short", ""}, "the level stops at the end of the range": {"the level stops at the end", "of the range"},
		"averyveryverylongwordwithoutanyspace": {"averyveryverylongwordwithoutanyspace", ""},
	} {
		if a, b := hdTwoLines(in); [2]string{a, b} != want {
			t.Errorf("%q: %q, %q", in, a, b)
		}
	}
}

// fakeHistory is a list of steps.
type fakeHistory struct {
	history.History
	done, undone []history.Step
}

// TRLC-LINKS: REQ-DSO-401
func (h *fakeHistory) Steps() (done, undone []history.Step) { return h.done, h.undone }

// The undo list names the steps as the history does, newest first as it is.
// TRLC-LINKS: REQ-DSO-401
func TestHDUndoList(t *testing.T) {
	r := newHDRig(t)
	r.u.History = &fakeHistory{
		done: []history.Step{{Name: "CH2 position", From: "−3.00", To: "−6.00 V"}, {Name: "Mode", From: "Auto", To: "Normal"}}, undone: []history.Step{{Name: "Time/div"}},
	}
	v := r.fill()
	if !slices.Equal(v.Undo.Done, []touchui.UndoStep{{Name: "CH2 position", From: "−3.00", To: "−6.00 V", Age: -1}, {Name: "Mode", From: "Auto", To: "Normal", Age: -1}}) || len(v.Undo.Undone) != 1 {
		t.Errorf("%+v", v.Undo)
	}
}

// The delay is the time from the trigger to the centre, and a second view is
// the first again in every state: random settings, with the kept figures and
// without, give one view.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func TestHDKeptFiguresAreTheFigures(t *testing.T) {
	r := newHDRig(t)
	r.put(toneFrame(""))
	set(t, r.c, "time.trig_pos", "30")
	if d := r.fill().Time.Delay; math.Abs(d.V-.2*10*500e-6) > 1e-12 || d.Unit != "s" {
		t.Errorf("delay %+v", d)
	}
	rnd := rand.New(rand.NewPCG(9, 9))
	var ids []string
	for id := range rowByID {
		switch {
		case strings.HasPrefix(id, "file."), strings.HasPrefix(id, "sys."), strings.HasPrefix(id, "snd."), id == "bus.stream":
		default:
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	drawers := make([]string, 0, len(hdDrawerDefs))
	for id := range hdDrawerDefs {
		drawers = append(drawers, id)
	}
	slices.Sort(drawers)
	stack := func() string {
		s := r.c.snap()
		return fmt.Sprint(s.srActive, s.srSeeding, s.srStatus)
	}
	steps := 600
	if testing.Short() {
		steps = 60
	}
	for i := range steps {
		w := rowByID[ids[rnd.IntN(len(ids))]]
		s := r.c.snap()
		if !rowShown(w.id, rowShape{nch: s.nch, boot: s.boot, touch: true}) {
			continue
		}
		switch o := w.options(s); {
		case len(o) > 0:
			r.c.SheetSet(w.id, nil, o[rnd.IntN(len(o))].t)
		case w.acts != nil:
			if a := w.acts(s); len(a) > 0 && !a[0].dim && !strings.HasPrefix(w.id, "acq.") && w.id != "bus.auto_detect" && w.id != "cmp.build_mask" && w.id != "cmp.stack_master" {
				r.c.SheetAction(w.id, a[rnd.IntN(len(a))].id)
			}
		case w.step != nil:
			_ = w.setNumber(r.c, s, w.val(s)+float64(rnd.IntN(7)-3)*w.step(s)) // past an end is refused
		}
		if i%5 == 0 {
			r.show([]*sample.Frame{toneFrame(""), uartFrame([]string{"ab", "c"}, 115200, 1e-3, 1e-6, 20000), i2cEEPROMFrame()}[rnd.IntN(3)])
		}
		if i%11 == 0 {
			r.workspace(touchui.Workspace(rnd.IntN(5)))
		}
		r.u.Drawer, r.u.Page = drawers[rnd.IntN(len(drawers))], 1+rnd.IntN(4)
		r.u.Reference, r.u.Selected = rnd.IntN(2), rnd.IntN(2)
		var v2 touchui.View
		for range 50 { // a stack that builds beside the test changes its line: both views are to be of one
			was := stack()
			r.fill()
			u2 := HDState{Frame: r.u.Frame, Drawer: r.u.Drawer, Page: r.u.Page, Reference: r.u.Reference, Selected: r.u.Selected}
			k, k2 := &r.u.cache.spec, &u2.cache.spec // the spectrum's top is the one before while it is right
			k2.ch, k2.vpc, k2.top, k2.levels = k.ch, k.vpc, k.top, slices.Clone(k.levels)
			v2 = touchui.View{}
			r.c.HDView(&v2, &u2)
			if stack() == was {
				break
			}
		}
		name := fmt.Sprintf("step %d, %s", i, w.id)
		checkView(t, name, &r.v)
		for k := range v2.Measure.Rows { // the bars are of the views before
			v2.Measure.Rows[k].Bars = r.v.Measure.Rows[k].Bars
		}
		if a, b := fmt.Sprintf("%+v", r.v), fmt.Sprintf("%+v", v2); a != b {
			at := 0
			for at < min(len(a), len(b)) && a[at] == b[at] {
				at++
			}
			t.Fatalf("%s: drawer %s: kept …%s, fresh …%s", name, r.u.Drawer, a[max(at-200, 0):min(at+80, len(a))], b[max(at-80, 0):min(at+80, len(b))])
		}
		if t.Failed() {
			return
		}
	}
}

// A second view of an unchanged state allocates nothing, in every workspace
// with every drawer: on a HAL scope's controller and on the software one's.
// TRLC-LINKS: REQ-DSO-416
func TestHDViewAllocatesNothing(t *testing.T) {
	r := newHDRig(t)
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	set(t, r.c, "meas.freq", "3")
	set(t, r.c, "cmp.math", rowByID["cmp.math"].options(r.c.snap())[1].t)
	r.show(uartFrame([]string{"hello", "abc"}, 115200, 1e-3, 1e-6, 20000))
	r.c.SheetAction("cmp.store_a", "store")
	set(t, r.c, "cmp.show_a", "On")
	set(t, r.c, "curs.mode", "Time")
	base := LeastAllocs(r.c.ReadState)
	for ws := range touchui.Workspace(5) {
		r.workspace(ws)
		r.show(uartFrame([]string{"hello", "abc"}, 115200, 1e-3, 1e-6, 20000))
		for id, def := range hdDrawerDefs {
			for page := range max(1, len(def.pages)) {
				r.open(id, page+1)
				if n := LeastAllocs(func() { r.c.HDView(&r.v, &r.u) }); n > base {
					t.Errorf("workspace %d, %s page %d: %g allocations, %g of them the controller's state", ws, id, page+1, n, base)
				}
			}
		}
	}
	if base != 0 {
		t.Logf("reading the state takes %g", base)
	}
}

// The view is filled while captures are analysed and settings change on other
// goroutines, as on the scope: nothing is read without its lock, and each
// view keeps the rules.
// TRLC-LINKS: REQ-DSO-403
func TestHDViewBesideTheAnalysis(t *testing.T) {
	r := newHDRig(t)
	set(t, r.c, "bus.protocol", "UART")
	set(t, r.c, "bus.baud", "115200")
	set(t, r.c, "meas.freq", "3")
	fs := []*sample.Frame{uartFrame([]string{"ab"}, 115200, 1e-3, 1e-6, 20000), toneFrame("")}
	for _, f := range fs {
		r.show(f)
	}
	stop, begun, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			r.c.OnFrame(fs[i%2])
			r.c.SheetSet("time.zoom", nil, []string{"Off", "10x"}[i%2])
			if i == 0 {
				close(begun)
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	defer func() { close(stop); <-done }()
	<-begun
	for i := range 60 {
		r.u.Frame, r.u.Drawer = fs[i%2], []string{hdDrawBus, hdDrawTime, ""}[i%3]
		r.c.HDView(&r.v, &r.u)
		checkView(t, "beside", &r.v)
	}
}
