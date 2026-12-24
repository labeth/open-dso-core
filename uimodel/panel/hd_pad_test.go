// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// row is the place of row id in the open drawer.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) row(id string) int {
	r.t.Helper()
	r.draw()
	i := slices.IndexFunc(r.v.Drawer.Rows, func(c touchui.Control) bool { return c.Row == id })
	if i < 0 {
		r.t.Fatalf("%s is not in drawer %s", id, r.v.Drawer.ID)
	}
	return i
}

// number opens the keypad on row id of the open drawer.
// TRLC-LINKS: REQ-DSO-409
func (r *hdHand) number(id string) {
	r.t.Helper()
	r.tap(touchui.TargetsValue[r.row(id)])
	if r.draw().Drawer.ID != render.HDKeypadDrawer {
		r.t.Fatalf("%s: a tap on the number opens %q", id, r.v.Drawer.ID)
	}
}

// types taps the keypad's keys by their words.
// TRLC-LINKS: REQ-DSO-409
func (r *hdHand) types(keys ...string) {
	r.t.Helper()
	for _, key := range keys {
		r.draw()
		found := false
		for i := 1; i < len(r.v.Drawer.Rows) && !found; i++ {
			if k := slices.Index(r.v.Drawer.Rows[i].Options, key); k >= 0 {
				found = true
				r.tap(touchui.TargetsPick[i][k])
			}
		}
		if !found {
			r.t.Fatalf("no key %q on %+v", key, r.v.Drawer.Rows)
		}
	}
	r.draw()
}

// A tap on a number opens the keypad with the drawer's head, the value as it
// was and the row's limits; its unit key sets the number as one step and goes
// back to the drawer, with Adjust on the number.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-408, REQ-DSO-409
func TestHDKeypadSetsANumber(t *testing.T) {
	r := newHDHand(t)
	r.open("ch1", 1)
	was := r.c.snap().offV[0]
	r.number("ch1.offset")
	d := &r.v.Drawer
	if d.Title != "Position" || d.Badge != "1" || !d.Sub || d.Rows[0].Value.V != was {
		t.Errorf("%+v", d)
	}
	steps := r.done()
	r.types("1", ".", "5", "V")
	if got := r.c.snap().offV[0] * r.c.snap().probe[0]; math.Abs(got-1.5) > .02 {
		t.Errorf("typed 1.5 V, set %g", got)
	}
	if r.v.Drawer.ID != "ch1" || r.done() != steps+1 || r.h.u.Pad != nil || r.h.u.Adjust != "ch1.offset" {
		t.Errorf("in %q after %d steps, Adjust on %q", r.v.Drawer.ID, r.done()-steps, r.h.u.Adjust)
	}
	r.h.undo()
	if r.draw(); r.c.snap().offV[0] != was {
		t.Errorf("undone it is %g, was %g", r.c.snap().offV[0], was)
	}

	r.number("ch1.offset")
	steps = r.done()
	r.types("9", "9", "9", "9", "V")
	if r.v.Drawer.ID != render.HDKeypadDrawer || r.v.Drawer.Rows[0].Off != "Too large" || r.done() != steps {
		t.Errorf("9999 V: in %q, %q", r.v.Drawer.ID, r.v.Drawer.Rows[0].Off)
	}
	if r.tap(touchui.TargetClose); r.draw().Drawer.ID != "ch1" || r.done() != steps {
		t.Errorf("the arrow leads to %q and makes %d steps", r.v.Drawer.ID, r.done()-steps)
	}
}

// The delay is typed in seconds, as it is shown, although its row counts the
// screen's per cent; Default is the row's own.
// TRLC-LINKS: REQ-DSO-409
func TestHDKeypadTypesTheDelay(t *testing.T) {
	r := newHDHand(t)
	r.open("time", 1)
	r.number(hdRowTrigPos)
	screen := 10 * r.c.snap().st.TdivSet()
	r.types("1", "0", "0", "µs")
	if got := r.draw().Time.Delay.V; math.Abs(got-100e-6) > screen/199 {
		t.Errorf("typed 100 µs, the delay is %g s of a screen of %g", got, screen)
	}
	r.number(hdRowTrigPos)
	if r.types(render.HDPadDefault); r.draw().Time.Delay.V != 0 || r.v.Drawer.ID != hdDrawTime {
		t.Errorf("Default gives %g s in %q", r.v.Time.Delay.V, r.v.Drawer.ID)
	}
}

// The bytes to match and an address are typed in hex figures.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func TestHDKeypadTypesBytes(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, hdRowProto, "I2C")
	if !r.c.snap().hasSerial {
		t.Skip("this engine has no serial trigger")
	}
	r.open(hdDrawBus, 3)
	r.tap(touchui.TargetsRow[r.row("bus.match")])
	r.types("5", "A", "?", "Set")
	if r.v.Drawer.ID != render.HDKeypadDrawer || r.v.Drawer.Rows[0].Off == "" {
		t.Errorf("half a byte is taken: %q", r.v.Drawer.Rows[0].Off)
	}
	r.types("?", "C", "3", "Set")
	if got := matchText(r.c.snap()); got != "5A ?? C3" || r.v.Drawer.ID != hdDrawBus || r.v.Drawer.Page != 3 {
		t.Errorf("the match is %q, in %s page %d", got, r.v.Drawer.ID, r.v.Drawer.Page)
	}
	r.number("bus.i2c_address")
	if r.types("5", "0", "Set"); r.c.snap().serial.Addr != 0x50 {
		t.Errorf("the address is %#x", r.c.snap().serial.Addr)
	}
	r.number("bus.i2c_address")
	if r.types("Any"); r.c.snap().serial.Addr != -1 {
		t.Errorf("any address is %d", r.c.snap().serial.Addr)
	}
}

// Every number of every drawer opens the keypad or goes to Adjust, and the
// keypad knows the limits and has a head.
// TRLC-LINKS: REQ-DSO-409, REQ-DSO-412
func TestHDEveryNumberCanBeTyped(t *testing.T) {
	typed := map[string]bool{}
	r := newHDHand(t)
	for _, set := range [][2]string{{hdRowProto, "I2C"}, {hdRowProto, "SPI"}, {hdRowType, "Pulse"}, {"trig.pulse_when", "In range"}, {hdRowType, "Slope"}, {"trig.slope_when", "In range"}, {hdRowCursors, "Time"}, {"acq.superres", "On"}} {
		if res := r.c.SheetSet(set[0], nil, set[1]); !res.OK {
			t.Logf("%v: %s", set, res.Error)
		}
		for id, def := range hdDrawerDefs {
			for page := range max(len(def.pages), 1) {
				r.open(id, page+1)
				for i, ct := range slices.Clone(r.draw().Drawer.Rows) {
					rw := rowByID[ct.Row]
					if ct.Kind != touchui.Stepper || ct.Off != "" || rw == nil || rw.kind != wsview.Number {
						continue
					}
					r.open(id, page+1)
					r.draw()
					r.tap(touchui.TargetsValue[i])
					if d := &r.draw().Drawer; d.ID == render.HDKeypadDrawer {
						typed[ct.Row] = true
						if d.Title == "" || d.Colour == "" || strings.Contains(d.Rows[0].Options[0], "NaN") {
							t.Errorf("%s: %+v", ct.Row, d)
						}
					}
				}
			}
		}
	}
	for _, id := range []string{"ch1.vdiv", "ch2.offset", hdRowLevel, hdRowTdiv, hdRowTrigPos, hdRowHoldoff, "trig.pulse_min", "trig.slope_max", "bus.spi_clock", "curs.a", "view.peaks"} {
		if !typed[id] {
			t.Errorf("%s cannot be typed", id)
		}
	}
}

// A long Undo list is dragged like any other: the steps out of sight come under
// the finger, a tap goes back to the one that stands there, and then the bar is
// in sight again. It ends at its last step.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407
func TestHDUndoListScrolls(t *testing.T) {
	r := newHDHand(t)
	for i := range 30 {
		r.h.hist.Add(history.Step{Name: fmt.Sprintf("Step %d", i), To: "x", At: r.c.now().Add(-time.Duration(30-i) * time.Second)})
		r.h.steps++
	}
	r.h.publish()
	r.open(hdDrawUndo, 1)
	if n, _ := r.draw().Undo.At(touchui.DrawerRows - 1); n != 6 || r.v.Undo.Done[0].Age < 1 {
		t.Fatalf("the last place has step %d, the newest is %g s old", n, r.v.Undo.Done[0].Age)
	}
	r.drag(touchui.TargetsDone[4], image.Pt(0, -4*touchui.DrawerRowH))
	if n, _ := r.draw().Undo.At(0); n != 4 {
		t.Errorf("dragged four rows, the first place has step %d", n)
	}
	r.drag(touchui.TargetsDone[8], image.Pt(0, -5000))
	if n, ok := r.draw().Undo.At(touchui.DrawerRows - 1); n != 30 || !ok {
		t.Errorf("at the end the last place has step %d", n)
	}
	for i := range r.h.shown.targets {
		if g := &r.h.shown.targets[i]; strings.Contains(g.ID, "done.") && g.Area != gesture.Grip {
			t.Errorf("%s cannot be dragged", g.ID)
		}
	}
	r.tap(touchui.TargetsDone[27])
	if done, undone := r.h.hist.Steps(); len(done) != 2 || len(undone) != 28 {
		t.Errorf("%d steps done, %d undone", len(done), len(undone))
	}
	if n, _ := r.draw().Undo.At(4); n != 0 { // two done steps under it end the list
		t.Errorf("the bar is not in sight: place 4 has %d", n)
	}
}

// A list opens on the page of the one that is chosen, but that of the protocols
// where the common ones are: they are never more than a tap away.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func TestHDAListOpensAtTheChosen(t *testing.T) {
	r := newHDHand(t)
	names := r.listOf(hdRowProto)
	if len(names) <= hdListLen {
		t.Fatalf("one page: %v", names)
	}
	for name, proto := range map[string]int{"I²C": framecalc.ProtoI2C, "LIN": framecalc.ProtoLIN, "S/PDIF": framecalc.ProtoSPDIF} {
		if err := rowByID[hdRowProto].set(r.c, proto); err != nil {
			t.Fatal(err)
		}
		r.open(hdDrawBus, 1)
		r.tap(touchui.TargetsRow[r.row(hdRowProto)])
		i := slices.Index(names, name)
		on := 0
		if i < hdListLen {
			on = i + 1
		}
		if d := &r.draw().Drawer; i < 0 || d.ID != hdRowProto || d.Page != 1 || d.Rows[0].On != on {
			t.Errorf("%s, place %d: %s page %d, %d of it chosen", name, i, d.ID, d.Page, d.Rows[0].On)
		}
	}
	for _, want := range []string{"Off", "Auto", "UART", "I²C", "SPI", "CAN", "LIN"} {
		if !slices.Contains(names[:hdListLen], want) {
			t.Errorf("%s is not on the first page: %v", want, names[:hdListLen])
		}
	}
	set(t, r.c, "trig.type", "Video")
	r.open(hdDrawTrigger, 1)
	r.tap(touchui.TargetsRow[r.row("trig.type")])
	if d := &r.draw().Drawer; d.ID != "trig.type" || d.Rows[0].On == 0 || d.Rows[0].Options[d.Rows[0].On-1] != "Video" {
		t.Errorf("the types open at page %d, choice %d", d.Page, d.Rows[0].On)
	}
}

// A type that cannot run as it was left, or as the scope has it by default, is
// given what it lacks when it is chosen, with either layout, and only that.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func TestHDEveryTriggerTypeCanBeChosen(t *testing.T) {
	c, m, _ := halRig(t, 4)
	left := func(typ instrument.TrigType, id, text string) {
		t.Helper()
		if err := m.Change(func(s *instrument.State) error { return s.SetTrigParam(typ, id, instrument.ParamValue{Text: text}) }); err != nil {
			t.Fatal(err)
		}
	}
	has := func(typ instrument.TrigType, id string) string {
		v, err := m.State().TrigParam(typ, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		return v.Text
	}
	left(instrument.TrigEdge, "source", "C3")
	for _, touch := range []bool{false, true} {
		if touch {
			if _, err := c.EnableHD(HDOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		_ = c.setTrigType(0)
		left(instrument.TrigPattern, "states", "X,X,X,X")
		left(instrument.TrigDelay, "states", "X,X,X,X")
		left(instrument.TrigQualified, "source", "C1")
		left(instrument.TrigQualified, "gate_source", "C1")
		for typ, want := range map[instrument.TrigType][2]string{
			instrument.TrigPattern: {"states", "X,X,H,X"}, instrument.TrigDelay: {"states", "X,X,H,X"}, instrument.TrigQualified: {"gate_source", "C3"},
		} {
			_ = c.setTrigType(0)
			if err := c.setTrigType(halTypeBase + int(typ)); err != nil {
				t.Errorf("%v: %v", typ, err)
			}
			if got := has(typ, want[0]); got != want[1] {
				t.Errorf("touch %t, %v: %s is %q, want %q", touch, typ, want[0], got, want[1])
			}
		}
	}
	left(instrument.TrigPattern, "states", "L,X,X,H")
	if _ = c.setTrigType(halTypeBase + int(instrument.TrigPattern)); has(instrument.TrigPattern, "states") != "L,X,X,H" {
		t.Error("a pattern that can run is changed")
	}
}
