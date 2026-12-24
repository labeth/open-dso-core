// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// offset is channel ch's offset at the tip.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) offset(ch int) (v float64) {
	r.h.with(func(f *hdFill) { v = f.s.offV[ch] * f.s.probe[ch] })
	return v
}

// level is the trigger's level.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) level() (v float64) {
	r.h.with(func(f *hdFill) { v = f.s.trigV })
	return v
}

// div is the plot's rows of one division.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) div() int {
	f := &r.h.shown.frame
	return (f.Plot.Dy() - f.Ruler) / 8
}

// A tap on a cell selects its channel, or switches it on; a second one opens its
// settings, on the readings' half its readings, and a third closes them.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDTapADockCell(t *testing.T) {
	r := newHDHand(t)
	_ = rowByID["ch3.on"].set(r.c, 0)
	r.later(time.Second)
	if r.v.State.On[2] {
		t.Fatal("CH3 is on")
	}
	r.tap("ch3")
	if !r.v.State.On[2] || r.v.Selected != 2 || r.v.Drawer.ID != "" || !strings.HasPrefix(r.step(), "CH3: ") {
		t.Errorf("a tap on CH3, off: on %v, selected %d, drawer %q, step %q", r.v.State.On[2], r.v.Selected, r.v.Drawer.ID, r.step())
	}
	r.tap("ch2")
	if r.v.Selected != 1 || r.v.Drawer.ID != "" || r.done() != 1 {
		t.Errorf("a tap on CH2: selected %d, drawer %q, %d steps", r.v.Selected, r.v.Drawer.ID, r.done())
	}
	for _, half := range []struct{ id, want string }{{"ch2", "ch2"}, {"ch2", ""}, {"readings.2", "readings.2"}, {"readings.2", ""}} {
		if r.tap(half.id); r.v.Drawer.ID != half.want {
			t.Errorf("a tap on %s opens %q, want %q", half.id, r.v.Drawer.ID, half.want)
		}
	}
}

// Dragging a grip, or the selected trace, moves its value by the way of the
// finger, from the 13th pixel on; the picture shows it in the next frame, and
// the whole is one step with the setting's name.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407
func TestHDDragsMoveTheirValue(t *testing.T) {
	r := newHDHand(t)
	up := func(n int) []image.Point { return []image.Point{{Y: -20}, {Y: -40}, {Y: -n}} }
	for _, c := range []struct {
		id, name string
		ch       int
	}{{"ground.1", "CH1 position", 0}, {"trace.2", "CH2 position", 1}} {
		if c.ch == 1 {
			r.tap("ch2")
		}
		was, n := r.offset(c.ch), r.done()
		scale := r.v.Channels[c.ch].Scale.V
		at := r.take(c.id, up(2*r.div())...)
		near(t, c.id+" dragged two divisions", r.offset(c.ch)-was, 2*scale, scale*10)
		near(t, "the picture's position", r.v.Channels[c.ch].Position.V, r.offset(c.ch), scale)
		if r.done() != n || r.v.Notice.Line1 != c.name {
			t.Errorf("%s under way: %d steps more, notice %q", c.id, r.done()-n, r.says())
		}
		r.finger(0, at.Add(image.Pt(0, -2*r.div())), false, false)
		if r.done() != n+1 || !strings.HasPrefix(r.step(), c.name+": ") {
			t.Errorf("%s: %d steps, the last %q", c.id, r.done()-n, r.step())
		}
	}
	r.tap("ch1")
	was := r.level()
	r.drag(touchui.GripLevel, up(r.div())...)
	near(t, "the level dragged one division", r.level()-was, r.v.Channels[0].Scale.V, 10*r.v.Channels[0].Scale.V)
	if !strings.HasPrefix(r.step(), "Trigger level: ") {
		t.Errorf("the level's step is %q", r.step())
	}
	before := r.c.eng.Snapshot().TrigPosFrac
	r.drag(touchui.GripPosition, image.Pt(-20, 0), image.Pt(-80, 0))
	near(t, "T dragged 80 px", r.c.eng.Snapshot().TrigPosFrac-before, -80/(10*r.h.shown.frame.DivPx), 1)
	if !strings.HasPrefix(r.step(), "Delay: ") {
		t.Errorf("T's step is %q", r.step())
	}
}

// A drag of less than 13 px, one on empty plot or on a trace that is not
// selected, changes nothing.
// TRLC-LINKS: REQ-DSO-405
func TestHDWhatDragsNothing(t *testing.T) {
	r := newHDHand(t)
	was := r.h.settings()
	r.drag("ground.1", image.Pt(0, -12))
	r.same(was, "12 px on a grip")
	r.drag("plot", image.Pt(0, -30), image.Pt(60, -90))
	r.same(was, "a drag on the plot")
	r.drag("trace.2", image.Pt(0, -30), image.Pt(60, -90))
	r.same(was, "a drag of a trace that is not selected")
	if r.done() != 0 {
		t.Errorf("%d steps", r.done())
	}
}

// An inverted channel's trace, and its trigger level, go with the finger.
// TRLC-LINKS: REQ-DSO-405
func TestHDDragsAnInvertedChannel(t *testing.T) {
	r := newHDHand(t)
	r.inv.on[0] = true
	r.draw()
	ground := r.v.Channels[0].Ground
	r.drag("ground.1", image.Pt(0, -20), image.Pt(0, -r.div()))
	near(t, "the ground of an inverted channel", r.v.Channels[0].Ground-ground, 1, 20)
	levelDiv := func() float64 {
		c := &r.v.Channels[0]
		return c.Ground - r.v.Trigger.Level.V/c.Scale.V
	}
	was := levelDiv()
	r.drag(touchui.GripLevel, image.Pt(0, -20), image.Pt(0, -r.div()))
	near(t, "the level on an inverted channel", levelDiv()-was, 1, 20)
}

// A grip at the plot's edge, whose value lies beyond it, starts from the edge:
// it does not jump, and the finger brings it back at once.
// TRLC-LINKS: REQ-DSO-405
func TestHDAGripOffThePlotStartsAtTheEdge(t *testing.T) {
	r := newHDHand(t)
	if err := r.c.setOffsetTip(0, 7*r.v.Channels[0].Scale.V); err != nil {
		t.Skip("the scope has no such offset:", err)
	}
	r.later(time.Second)
	if g := r.v.Channels[0].Ground; g <= 4 {
		t.Skip("the ground is on the plot at", g)
	}
	r.drag("ground.1", image.Pt(0, 20), image.Pt(0, r.div()))
	near(t, "a ground from above the plot, one division down", r.v.Channels[0].Ground, 3, 20)
}

// Two fingers: sideways together the delay, apart the time/div, up and down on
// a trace its scale; each is one step.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-407
func TestHDTwoFingers(t *testing.T) {
	r := newHDHand(t)
	p := r.h.shown.frame.Plot
	mid := p.Min.Add(p.Max).Div(2)
	was := r.c.eng.Snapshot().TrigPosFrac
	r.two(mid.Add(image.Pt(-100, 60)), mid.Add(image.Pt(100, 60)), image.Pt(60, 0), image.Pt(60, 0))
	near(t, "a pan of 60 px", r.c.eng.Snapshot().TrigPosFrac-was, 60/(10*r.h.shown.frame.DivPx), 5)
	if r.done() != 1 || !strings.HasPrefix(r.step(), "Delay: ") {
		t.Errorf("a pan: %d steps, %q", r.done(), r.step())
	}
	tdiv := r.c.eng.Snapshot().TdivSet()
	r.two(mid.Add(image.Pt(-40, 60)), mid.Add(image.Pt(40, 60)), image.Pt(-280, 0), image.Pt(280, 0))
	if now := r.c.eng.Snapshot().TdivSet(); now > tdiv || r.done() > 2 {
		t.Errorf("a pinch apart takes the time/div from %g to %g in %d steps", tdiv, now, r.done()-1)
	}
	r.tap("ch1")
	at, n, scale := r.target("trace.1"), r.done(), r.v.Channels[0].Scale.V
	other := image.Pt(at.X+40, at.Y+30)
	r.two(at, other, image.Pt(0, -60), image.Pt(0, 60))
	if now := r.v.Channels[0].Scale.V; now >= scale || r.done() != n+1 || !strings.HasPrefix(r.step(), "CH1 scale: ") {
		t.Errorf("a pinch on the trace: %g V from %g V, %d steps, %q", now, scale, r.done()-n, r.step())
	}
}

// Contacts at rest change nothing, however many come and go; nor does one that
// moves beside one that rests.
// TRLC-LINKS: REQ-DSO-405
func TestHDRestingContactsChangeNothing(t *testing.T) {
	r := newHDHand(t)
	was := r.h.settings()
	a, b := image.Pt(300, 300), image.Pt(500, 300)
	r.report(0, a, true, true)
	r.report(1, b, true, true)
	for i := range 40 {
		r.finger(0, a.Add(image.Pt(i%5, 0)), true, false)
		r.finger(1, b.Add(image.Pt(0, i%4)), true, false)
	}
	r.finger(1, b.Add(image.Pt(200, 0)), true, false)
	r.finger(0, a, false, false)
	r.finger(1, b, false, false)
	r.same(was, "two contacts at rest, then one that moves")
	if r.done() != 0 {
		t.Errorf("%d steps", r.done())
	}
}

// A third contact cancels a drag and a pinch: the value is what it was, there is
// no step, and touch rests for 300 ms.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func TestHDThreeContactsRestoreTheValue(t *testing.T) {
	r := newHDHand(t)
	was := r.h.settings()
	at := r.take("ground.1", image.Pt(0, -20), image.Pt(0, -100))
	if len(hdDiff(was, r.h.settings())) == 0 {
		t.Fatal("the drag did nothing")
	}
	r.finger(1, image.Pt(400, 200), true, true)
	r.finger(2, image.Pt(500, 200), true, true)
	r.same(was, "a drag with two more contacts")
	r.finger(0, at.Add(image.Pt(0, -160)), true, false)
	r.same(was, "the finger goes on after that")
	for n := range 3 {
		r.finger(n, image.Pt(400, 200), false, false)
	}
	if r.done() != 0 || r.v.Notice.Line2 != "Back where it was" {
		t.Errorf("%d steps, notice %q", r.done(), r.says())
	}
	p := r.h.shown.frame.Plot
	mid := p.Min.Add(p.Max).Div(2).Add(image.Pt(0, 60))
	r.later(time.Second)
	r.report(0, mid.Sub(image.Pt(100, 0)), true, true)
	r.report(1, mid.Add(image.Pt(100, 0)), true, true)
	for i := 1; i <= 3; i++ {
		r.finger(0, mid.Add(image.Pt(-100+25*i, 0)), true, false)
		r.finger(1, mid.Add(image.Pt(100+25*i, 0)), true, false)
	}
	if len(hdDiff(was, r.h.settings())) == 0 {
		t.Fatal("the pan did nothing")
	}
	r.finger(2, mid, true, true)
	r.same(was, "a pan with a third contact")
	if r.done() != 0 {
		t.Errorf("%d steps", r.done())
	}
}

// A contact whose end was lost: the drag ends with its value and as a step, and
// the new finger does its own.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-407
func TestHDALostEndKeepsTheValue(t *testing.T) {
	r := newHDHand(t)
	r.take("ground.1", image.Pt(0, -20), image.Pt(0, -r.div()))
	is := r.offset(0)
	r.finger(0, r.target(touchui.TargetsHead[2]), true, true) // number 0 lands anew
	near(t, "the position after a lost end", r.offset(0), is, 1)
	if r.done() != 1 || !strings.HasPrefix(r.step(), "CH1 position: ") {
		t.Errorf("%d steps, %q", r.done(), r.step())
	}
}

// A grip lies over the mark of the hidden divisions: the finger has the grip,
// and the mark can be tapped beside it, which pans the still plot. Closing the
// drawer ends that.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-405
func TestHDTheCutMark(t *testing.T) {
	r := newHDHand(t)
	r.open("trigger", 1)
	if _, ok := r.find(touchui.TargetCut); !ok {
		t.Fatal("a still plot has no mark")
	}
	r.tap(touchui.TargetCut)
	if !r.v.State.Panned {
		t.Error("the mark does not pan")
	}
	r.tap(touchui.TargetCut)
	if r.v.State.Panned {
		t.Error("a second tap does not pan back")
	}
	r.tap(touchui.TargetCut)
	r.tap(touchui.TargetClose)
	if r.v.State.Panned || r.v.Drawer.ID != "" {
		t.Error("closing the drawer leaves the plot panned")
	}
	if r.done() != 0 {
		t.Errorf("%d steps", r.done())
	}
}

// The plot: held it opens Tools for that place, tapped twice it is Focus, and
// again it is not; Leave leaves it. Held Undo is the list of steps.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDThePlotAndUndoHeld(t *testing.T) {
	r := newHDHand(t)
	r.hold("plot")
	if r.v.Drawer.ID != "tools" || !r.h.spot.ok {
		t.Fatalf("held plot: drawer %q, place %v", r.v.Drawer.ID, r.h.spot)
	}
	spot := r.h.spot.t
	r.h.follow(hdOpen + hdDrawCursors)
	r.h.done()
	r.draw()
	r.c.mu.Lock()
	cur := r.c.curT[0]
	r.c.mu.Unlock()
	near(t, "cursor A at the finger", cur, spot, math.Abs(spot)+1e-9)
	r.h.closeAll()
	r.h.done()
	r.draw()
	at := r.target("plot")
	for _, want := range []bool{true, false} {
		r.later(time.Second)
		for range 2 {
			r.finger(0, at, true, true)
			r.finger(0, at, false, false)
		}
		if r.v.State.Focus != want {
			t.Errorf("Focus after a double tap is %v", r.v.State.Focus)
		}
	}
	r.hold(touchui.TargetsHead[touchui.HeadUndo])
	if r.v.Drawer.ID != "undo" {
		t.Errorf("held Undo opens %q (%s)", r.v.Drawer.ID, r.says())
	}
}

// A button lights while a finger is on it, gives its action on release, and
// nothing when the finger slid off.
// TRLC-LINKS: REQ-DSO-406
func TestHDButtonsActOnRelease(t *testing.T) {
	r := newHDHand(t)
	at := r.target("ch2")
	r.later(time.Second)
	r.finger(0, at, true, true)
	if r.h.Lit() != "ch2" || r.v.Selected != 0 {
		t.Errorf("under the finger: lit %q, selected %d", r.h.Lit(), r.v.Selected)
	}
	r.finger(0, at.Add(image.Pt(0, -200)), true, false)
	r.finger(0, at.Add(image.Pt(0, -200)), false, false)
	if r.h.Lit() != "" || r.v.Selected != 0 {
		t.Errorf("slid off: lit %q, selected %d", r.h.Lit(), r.v.Selected)
	}
}

// The divider and a list move what is shown and no setting.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDDividerAndList(t *testing.T) {
	r := newHDHand(t)
	r.key("measure")
	r.h.closeAll()
	r.h.done()
	r.draw()
	was, y, n := r.h.settings(), r.h.shown.frame.List.Min.Y, r.done()
	r.drag(touchui.GripDivider, image.Pt(0, -20), image.Pt(0, -60))
	if now := r.h.shown.frame.List.Min.Y; now != y-60 {
		t.Errorf("the divider dragged up 60 px went from %d to %d", y, now)
	}
	at := r.take(touchui.GripDivider, image.Pt(0, 20), image.Pt(0, 40))
	r.finger(1, image.Pt(200, 200), true, true)
	r.finger(2, image.Pt(300, 200), true, true)
	if now := r.h.shown.frame.List.Min.Y; now != y-60 {
		t.Errorf("a cancelled divider stands at %d, not %d", now, y-60)
	}
	for i := range 3 {
		r.finger(i, at, false, false)
	}
	if len(r.v.Measure.Rows) < 2 {
		t.Fatalf("%d rows", len(r.v.Measure.Rows))
	}
	r.drag(touchui.TargetList, image.Pt(0, -20), image.Pt(0, -touchui.ListRowH(touchui.Measure, false)-5))
	if m := &r.v.Measure; m.Chosen != 1 || m.First != 2 { // looking ahead chooses nothing
		t.Errorf("a drag by a row: row %d is chosen, row %d the first in sight", m.Chosen, m.First)
	}
	p := r.h.shown.rowAt[1]
	r.later(time.Second)
	place := image.Pt(r.target(touchui.TargetList).X, (p.y0+p.y1)/2)
	r.finger(0, place, true, true)
	r.finger(0, place, false, false)
	if r.v.Measure.Chosen != p.n || p.n == 1 {
		t.Errorf("a tap on row %d chose row %d", p.n, r.v.Measure.Chosen)
	}
	r.same(was, "the divider and the list")
	if r.done() != n {
		t.Error("they made steps")
	}
}

// A knob in the middle of a drag: what was dragged is a step, the knob makes
// its own, and the drag goes on from the new value, without a jump.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-408
func TestHDAKnobDuringADrag(t *testing.T) {
	r := newHDHand(t)
	at := r.take("ground.1", image.Pt(0, -20), image.Pt(0, -r.div()))
	one := r.offset(0)
	r.c.Input(knob("ch1pos", 2))
	r.draw()
	two := r.offset(0)
	if r.done() != 2 || two <= one {
		t.Errorf("after the knob: %d steps, %g V from %g V", r.done(), two, one)
	}
	r.finger(0, at.Add(image.Pt(0, -r.div())), true, false)
	near(t, "the finger did not move", r.offset(0), two, 1e-6)
	r.finger(0, at.Add(image.Pt(0, -2*r.div())), true, false)
	near(t, "one division more", r.offset(0)-two, r.v.Channels[0].Scale.V, 20*r.v.Channels[0].Scale.V)
	r.finger(0, at.Add(image.Pt(0, -2*r.div())), false, false)
	if r.done() != 3 {
		t.Errorf("%d steps, want the drag's two and the knob's", r.done())
	}
	r.h.undo()
	near(t, "Undo", r.offset(0), two, 1e-3)
	r.h.undo()
	near(t, "Undo of the knob", r.offset(0), one, 1e-3)
	r.h.undo()
	near(t, "Undo of the first part", r.offset(0), 0, 1e-3)
}

// A knob or a key that takes away what is dragged ends the drag.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-408
func TestHDADragWhoseThingGoes(t *testing.T) {
	r := newHDHand(t)
	at := r.take("ground.1", image.Pt(0, -20), image.Pt(0, -60))
	r.c.Input(key("f3")) // the FFT has no grounds
	r.draw()
	was := r.h.settings()
	r.finger(0, at.Add(image.Pt(0, -160)), true, false)
	r.finger(0, at.Add(image.Pt(0, -160)), false, false)
	r.same(was, "the finger after its grip went")
	if r.done() != 1 {
		t.Errorf("%d steps", r.done())
	}
}

// A slow scope is not given each place of a finger, and ends on the last.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-417
func TestHDASlowBoardEndsOnTheLastValue(t *testing.T) {
	r := newHDHand(t)
	at := r.target("ground.1")
	r.later(time.Second)
	r.report(0, at, true, true)
	set := 0
	last := math.NaN()
	for y := 20; y <= 160; y++ { // a report a millisecond
		r.clk.advance(time.Millisecond)
		r.report(0, at.Add(image.Pt(0, -y)), true, false)
		if v := r.offset(0); v != last {
			last = v
			set++
		}
	}
	if set > 16 {
		t.Errorf("the scope was set %d times in 140 ms", set)
	}
	r.report(0, at.Add(image.Pt(0, -161)), true, false)
	r.report(0, at.Add(image.Pt(0, -161)), false, false)
	want := 161 / (float64(r.h.shown.frame.Plot.Dy()-r.h.shown.frame.Ruler) / 8) * r.v.Channels[0].Scale.V
	near(t, "the last place", r.offset(0), want, 10*r.v.Channels[0].Scale.V)
	r.later(time.Second)
	if r.done() != 1 {
		t.Errorf("%d steps", r.done())
	}
}

// A place that waits is set by Tick, the finger being still.
// TRLC-LINKS: REQ-DSO-405
func TestHDTickSetsTheWaitingPlace(t *testing.T) {
	r := newHDHand(t)
	at := r.take("ground.1", image.Pt(0, -20))
	r.report(0, at.Add(image.Pt(0, -30)), true, false) // 0 ms later
	r.report(0, at.Add(image.Pt(0, -90)), true, false)
	was := r.offset(0)
	r.later(hdRest)
	if r.offset(0) <= was {
		t.Errorf("Tick left it at %g V", was)
	}
}

// Touch that is locked does nothing but say so; the finger that was down is
// forgotten, and both the Touch key and the Menu key free it.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408
func TestHDLockTouch(t *testing.T) {
	r := newHDHand(t)
	for _, free := range []string{hdKeyTouch, KeyMenu} {
		r.take("ground.1", image.Pt(0, -20), image.Pt(0, -90))
		r.key(hdKeyTouch)
		if !r.h.u.Locked {
			t.Fatal("not locked")
		}
		is := r.h.settings()
		r.finger(0, image.Pt(100, 100), false, false)
		r.later(time.Second)
		r.finger(0, image.Pt(300, 300), true, true)
		r.finger(0, image.Pt(300, 300), false, false)
		r.same(is, "a tap on locked glass")
		if r.v.Notice.Line1 != "Touch is locked" {
			t.Errorf("notice %q", r.says())
		}
		if r.key(free); r.h.u.Locked {
			t.Errorf("%s does not free the glass", free)
		}
	}
}

// A touch that wakes a dark screen does nothing else.
// TRLC-LINKS: REQ-DSO-405
func TestHDTheWakingTouch(t *testing.T) {
	r := newHDHand(t)
	r.c.mu.Lock()
	r.c.offMin = 1
	r.c.mu.Unlock()
	r.clk.advance(3 * time.Hour)
	at := r.target("ch2")
	if r.c.Screen() != ScreenOff {
		t.Fatal("the screen is not off")
	}
	r.finger(0, at, true, true)
	r.finger(0, at, false, false)
	if r.v.Selected != 0 {
		t.Error("the touch that woke the screen selected CH2")
	}
	r.tap("ch2")
	if r.v.Selected != 1 {
		t.Error("the next one does not")
	}
}

// Fingers past the tenth, unknown knobs and keys, and an overload do nothing.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408
func TestHDWhatIsNoInput(t *testing.T) {
	r := newHDHand(t)
	was := r.h.settings()
	r.report(-1, image.Pt(5, 5), true, true)
	r.report(10, image.Pt(5, 5), true, true)
	r.c.Input(knob("none", 1))
	r.c.Input(knob(KnobTdiv, 0))
	r.c.Input(key("none"))
	r.c.Input(hal.InputEvent{Kind: hal.Overload})
	r.same(was, "what is no input")
	if r.done() != 0 {
		t.Errorf("%d steps", r.done())
	}
}

// One finger across a plot that can be moved says that two move it; where one
// view is all there is, a hand that brushes the plot says nothing.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-417
func TestHDOneFingerSaysWhatMovesTheView(t *testing.T) {
	r := newHDHand(t)
	swipe := func() string {
		r.later(5 * time.Second)
		at := image.Pt(300, 420)
		r.finger(0, at, true, true)
		for i := range 8 {
			r.finger(0, at.Add(image.Pt(20*i, 0)), true, false)
		}
		r.finger(0, at.Add(image.Pt(140, 0)), false, false)
		return r.says()
	}
	if s := swipe(); strings.Contains(s, "Two fingers") {
		t.Errorf("with the whole view a brush says %q", s)
	}
	r.h.setRow(rowByID[hdRowZoom], 10)
	r.h.publish()
	was := r.draw().Zoomed
	if s := swipe(); !strings.HasPrefix(s, "Two fingers move the view") || r.v.Zoomed != was {
		t.Errorf("zoomed it says %q", s)
	}
}
