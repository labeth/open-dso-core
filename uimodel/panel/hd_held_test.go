// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// A held record keeps its volts whatever knob is turned, is drawn by software
// then, and reads ten times more behind another probe factor. (Found by hand on
// the demo: 3 V pp became 6 V pp with the next V/div.)
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-403
func TestHDAHeldRecordKeepsItsVolts(t *testing.T) {
	for name, flag := range map[string]sample.ContentFlag{"a capture": 0, "a roll": sample.Roll} {
		t.Run(name, func(t *testing.T) { heldKeepsItsVolts(t, flag) })
	}
}

// heldKeepsItsVolts is the test above on a record with flag.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-403
func heldKeepsItsVolts(t *testing.T, flag sample.ContentFlag) {
	t.Helper()
	r := newHDHand(t)
	f := toneFrame("")
	f.Flags |= flag
	for i := range f.Traces {
		tr := &f.Traces[i]
		st := r.m.State().Channels[i]
		tr.Format, tr.CodesPerDiv, tr.Probe = sample.Format8, 25, st.Probe
		tr.Scale = sample.Scale{Zero: 128, PerCode: st.VoltsDiv / tr.CodesPerDiv, OffsetV: st.OffsetV}
	}
	f.Snapshot.TdivS = r.c.snap().st.TdivSet()
	r.show(f)
	r.key(KeyRunStop)
	v := r.draw()
	vpp := v.Channels[0].Readings[1].V
	if !(vpp > 0) || v.State.Old {
		t.Fatalf("held: %v V pp, old %v", vpp, v.State.Old)
	}
	r.turn("ch1vdiv", -1)
	v = r.draw()
	near(t, "the swing after V/div", v.Channels[0].Readings[1].V, vpp, vpp)
	if !v.State.Old {
		t.Error("the FPGA draws a record of another scale")
	}
	r.turn("ch1pos", 5)
	near(t, "the swing after the position", r.draw().Channels[0].Readings[1].V, vpp, vpp)
	was := r.c.snap().probe[0]
	r.c.fe.SetProbe(0, 10*was)
	v = r.draw()
	near(t, "the swing behind another probe", v.Channels[0].Readings[1].V, 10*vpp, 10*vpp)
	near(t, "the probe's factor", v.Channels[0].Probed, 10, 10)
}

// A copy of the screen has no plane under it, so software draws its traces,
// while the screen leaves them to the FPGA. (Found in the simulator: the page's
// picture of the screen had none.)
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-401, REQ-DSO-402
func TestHDACopyHasItsTraces(t *testing.T) {
	r := newHDHand(t)
	f := toneFrame("")
	f.Snapshot.TdivS = r.c.eng.Snapshot().TdivSet() // else software draws it
	r.show(f)
	if v := r.draw(); touchui.LayoutOf(v.State).Traces != touchui.ByFPGA {
		t.Fatal("the FPGA does not draw the screen's traces")
	}
	for name, view := range map[string]func(*touchui.View, *sample.Frame){"the screen's": r.h.MirrorView, "the saved": r.h.PrintView} {
		var v touchui.View
		if view(&v, f); touchui.LayoutOf(v.State).Traces != touchui.BySoftware {
			t.Errorf("%s copy leaves its traces to the FPGA", name)
		}
	}
}

// A running scope says that it reads around every record. However long that
// takes, the picture is not old and stays the hardware's; a stopped one, and one
// that loads an image, is busy. (Found in the simulator: the plane was hidden for
// a moment now and then.)
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func TestHDReadingARecordIsNotBusy(t *testing.T) {
	r := newHDHand(t)
	r.show(toneFrame(""))
	for _, c := range []struct {
		what  string
		ms    float64
		state touchui.RunState
		note  string
		old   bool
	}{
		{"reading", 200, touchui.Running, "", false},
		{"processing", 5000, touchui.Running, "Reading a record", false},
		{"loading serial image", 200, touchui.Busy, "loading serial image", true},
	} {
		f := hdFill{c: r.c, s: r.c.snap(), u: &HDState{}, v: &touchui.View{}, f: r.f}
		f.s.st.Busy, f.s.st.BusyMs = c.what, c.ms
		f.run()
		if g := f.v.Run; g.State != c.state || g.Stale != c.old || c.note != "" && g.Note != c.note {
			t.Errorf("%s for %v ms: %+v", c.what, c.ms, g)
		}
		f.s.st.Running, f.v.Run = false, touchui.Run{}
		if f.run(); f.v.Run.State != touchui.Busy || !f.v.Run.Stale {
			t.Errorf("stopped, %s: %+v", c.what, f.v.Run)
		}
	}
}

// hdLate is a source whose contacts come late.
type hdLate struct {
	q     []gesture.Contact
	reset bool
}

// TRLC-LINKS: REQ-DSO-405
func (f *hdLate) Wake() <-chan struct{} { return nil }

// TRLC-LINKS: REQ-DSO-405
func (f *hdLate) Take(dst []gesture.Contact) (int, bool) {
	n, r := copy(dst, f.q), f.reset
	f.q, f.reset = f.q[n:], false
	return n, r
}

// A slow picture brings the board's contacts late, stamped before the last tick.
// A tap is still a tap, after a reset too; a finger that rests holds, and still
// drags after a minute, though the driver says nothing of a finger at rest.
// (Found in the simulator on a loaded host: the recogniser's time had run ahead
// and every other tap was cancelled.)
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func TestHDLateContacts(t *testing.T) {
	r := newHDHand(t)
	in := &hdLate{}
	r.h.opt.Contacts = in
	pass := func(d time.Duration) {
		for ; d > 0; d -= hdTickEvery {
			r.later(hdTickEvery)
		}
	}
	say := func(at image.Point, down, began bool, ago time.Duration) {
		in.q = append(in.q, gesture.Contact{At: at, Down: down, Began: began, T: r.clk.now().Add(-ago)})
	}
	pass(time.Second)
	for _, late := range []time.Duration{0, 5 * time.Millisecond, 100 * time.Millisecond, 700 * time.Millisecond} {
		for _, reset := range []bool{false, true} {
			for i, id := range []string{touchui.TargetTools, touchui.TargetClose, touchui.TargetTools, touchui.TargetClose} {
				at := r.target(id)
				in.reset = reset
				say(at, true, true, late+80*time.Millisecond)
				say(at, false, false, late)
				pass(time.Second)
				if open := r.h.u.Drawer != ""; open != (i%2 == 0) {
					t.Fatalf("%v late, reset %v: tap %d on %s: a drawer is open: %v", late, reset, i, id, open)
				}
			}
		}
	}
	at := r.target(touchui.TargetTools)
	say(at, true, true, 0)
	pass(gesture.HoldAfter + 2*hdTickEvery)
	if n := len(r.h.events); r.h.Lit() != "" && n != 0 {
		t.Errorf("a hold leaves the key lit")
	}
	say(at, false, false, 0)
	pass(time.Second)
	r.key(KeyMenu)
	for r.h.u.Drawer != "" {
		r.key(KeyMenu)
	}
	grip := r.take(touchui.TargetsGround[0], image.Point{})
	was := r.draw().Channels[0].Position.V
	say(grip, true, true, 0)
	pass(time.Minute)
	for i := range 10 {
		say(grip.Add(image.Pt(0, 10*i)), true, false, 0)
		pass(30 * time.Millisecond)
	}
	say(grip.Add(image.Pt(0, 90)), false, false, 0)
	pass(200 * time.Millisecond)
	if now := r.draw().Channels[0].Position.V; math.Abs(now-was) < 1e-9 {
		t.Error("a finger that rested a minute does not drag")
	}
	if !slices.Contains(r.ids(), touchui.TargetTools) {
		t.Error("no tools")
	}
}
