// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// ctl is the control of row id in the open drawer, nil none.
// TRLC-LINKS: REQ-DSO-401
func (r *hdHand) ctl(id string) *touchui.Control {
	for i := range r.v.Drawer.Rows {
		if r.v.Drawer.Rows[i].Row == id {
			return &r.v.Drawer.Rows[i]
		}
	}
	return nil
}

// A width's limit says which way it goes: "Shorter than 1 us", not "Shortest".
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func TestHDLimitsSayWhichWay(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, hdRowType, "Pulse")
	for when, want := range map[string][2]string{"< min": {"Shorter than", ""}, "> max": {"", "Longer than"}, "In range": {"At least", "At most"}} {
		set(t, r.c, "trig.pulse_when", when)
		r.open(hdDrawTrigger, 2)
		for i, id := range []string{"trig.pulse_min", "trig.pulse_max"} {
			got := ""
			if ct := r.ctl(id); ct != nil {
				got = ct.Label
			}
			if got != want[i] {
				t.Errorf("%s: %s is %q, want %q", when, id, got, want[i])
			}
		}
	}
}

// The tools say what is on, and Zoom is the switch that it behaves as.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func TestHDToolsSayWhatIsOn(t *testing.T) {
	r := newHDHand(t)
	r.open(hdDrawTools, 1)
	zoom, cursors, maths := r.ctl(hdRowZoom), r.ctl(hdOpen+hdDrawCursors), r.ctl(hdOpen+hdDrawMath)
	if zoom.Kind != touchui.Switch || zoom.On != 0 || cursors.On != 0 || maths.On != 0 {
		t.Fatalf("nothing is on: %+v, %+v, %+v", zoom, cursors, maths)
	}
	r.reach(hdRowZoom, "")
	if r.turn(KnobAdjust, 1); !r.v.State.Zoom || r.ctl(hdRowZoom).On != 1 {
		t.Errorf("Zoom switched on: %v, %+v", r.v.State.Zoom, r.ctl(hdRowZoom))
	}
	if r.turn(KnobAdjust, -1); r.v.State.Zoom || r.ctl(hdRowZoom).On != 0 {
		t.Errorf("Zoom switched off: %v, %+v", r.v.State.Zoom, r.ctl(hdRowZoom))
	}
	set(t, r.c, hdRowCursors, "Time")
	set(t, r.c, hdRowMath, "C1+C2")
	r.draw()
	if r.ctl(hdOpen+hdDrawCursors).On != 1 || r.ctl(hdOpen+hdDrawMath).On != 1 {
		t.Errorf("cursors %+v, maths %+v", r.ctl(hdOpen+hdDrawCursors), r.ctl(hdOpen+hdDrawMath))
	}
}

// Setups is a list of names, and one row of keys for the chosen one; an empty
// one can only be saved in.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func TestHDSetupsAreAList(t *testing.T) {
	r := newHDHand(t)
	r.open(hdDrawSetups, 1)
	names := r.ctl(hdWhichSetup)
	if names == nil || names.Options[0] != "Setup 1" || names.Options[1] != "Empty 2" || names.On != 0 {
		t.Fatalf("the setups: %+v", names)
	}
	seen := 0
	for p := 1; p <= r.v.Drawer.Pages; p++ {
		r.open(hdDrawSetups, p)
		seen += len(r.ctl(hdWhichSetup).Options)
	}
	if seen != setupSlots {
		t.Errorf("%d setups of %d", seen, setupSlots)
	}
	r.open(hdDrawSetups, 1)
	at := 0
	for i := range r.v.Drawer.Rows {
		if r.v.Drawer.Rows[i].Row == hdWhichSetup {
			at = i
		}
	}
	r.tap(touchui.TargetsPick[at][0])
	if ct := r.ctl("file.setup1"); ct == nil || strings.Join(ct.Options, " ") != "Replace Recall" {
		t.Fatalf("the keys of a used one: %+v", ct)
	}
	r.tap(touchui.TargetsPick[at][1])
	ct := r.ctl("file.setup2")
	if ct == nil || ct.Label != "Save in 2" || len(ct.Options) != 0 {
		t.Fatalf("the keys of an empty one: %+v", ct)
	}
	if r.tap(touchui.TargetsRow[at+1]); r.v.Notice.Line2 != "Saved" {
		t.Errorf("setup 2 was not saved: %s", r.says())
	}
}

// What is made larger stays where it is on the screen.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestHDScaleKeepsThePlace(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, hdVdivIDs[1], "1V")
	set(t, r.c, hdOffsetIDs[1], "2")
	r.draw()
	r.h.u.Selected = 1
	was := r.v.Channels[1].Ground
	if math.Abs(was) < 1 {
		t.Fatalf("the ground is at %.2f div", was)
	}
	for range 3 {
		r.turn(KnobCh1Vdiv, 1)
		if now := r.v.Channels[1].Ground; math.Abs(now-was) > .05 {
			t.Errorf("at %g V/div the ground went from %.2f to %.2f div", r.v.Channels[1].Scale.V, was, now)
		}
	}
	if n := r.done(); n != 1 && n != 3 {
		t.Errorf("%d steps", n)
	}
}

// Default setup has one channel on, as the scope when it is new, and the
// readings of a new one.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-401
func TestHDDefaultSetupIsOneChannel(t *testing.T) {
	r := newHDHand(t)
	r.h.place(0, mPkpk)
	r.h.key(KeyDefaultSetup, true)
	r.later(1)
	if on := r.v.State.On; on != [4]bool{true} {
		t.Errorf("channels %v", on)
	}
	if r.h.u.Places != ([maxChans][2]int{}) {
		t.Errorf("readings %v", r.h.u.Places)
	}
	r.key("quick")
	if on := r.v.State.On; on != [4]bool{true, true, true, true} || r.h.u.Places[0][0] != mPkpk+1 {
		t.Errorf("after Undo: %v, %v", on, r.h.u.Places)
	}
}

// A reading that takes a place in the cell says whose it was, and leaves the
// statistics of the others alone.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-414
func TestHDANewReadingAndTheOthers(t *testing.T) {
	r := newHDHand(t)
	r.h.reading(0, measIndex("period"), true)
	if r.later(1); !strings.HasPrefix(r.says(), "CH1 period | In place of ") {
		t.Errorf("the first says %q", r.says())
	}
	r.h.enter(touchui.Measure)
	for range 5 {
		r.show(toneFrame(""))
	}
	r.c.amu.Lock()
	n := r.c.ana.stats[measItem{ch: 0, param: measIndex("period")}].N()
	r.c.amu.Unlock()
	r.h.reading(0, measIndex("rms"), true)
	r.show(toneFrame(""))
	r.c.amu.Lock()
	now, late := r.c.ana.stats[measItem{ch: 0, param: measIndex("period")}].N(), r.c.ana.stats[measItem{ch: 0, param: measIndex("rms")}].N()
	r.c.amu.Unlock()
	if n < 4 || now != n+1 || late != 1 {
		t.Errorf("%d captures became %d; the new one has %d", n, now, late)
	}
}

// A report covers the memory cell: the tap on it is the cell's. A refusal is
// read, and goes.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func TestHDAReportLetsATapThrough(t *testing.T) {
	r := newHDHand(t)
	r.key(KeySingle)
	r.key(KeyRunStop)
	r.h.say(HDChange, "Report", "")
	r.later(1)
	if r.tap(touchui.TargetNotice); r.v.Drawer.ID != hdDrawAcquire {
		t.Errorf("a report: drawer %q", r.v.Drawer.ID)
	}
	r.h.closeAll()
	r.h.refuse("Refused", "")
	r.later(1)
	if r.tap(touchui.TargetNotice); r.v.Drawer.ID != "" || r.v.Notice.ID != "" {
		t.Errorf("a refusal: drawer %q, %s", r.v.Drawer.ID, r.says())
	}
}

// The Mask workspace without a mask says so and what to do.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-415
func TestHDNoMaskSaysWhatToDo(t *testing.T) {
	r := newHDHand(t)
	r.h.enter(touchui.Mask)
	r.h.closeAll()
	r.draw()
	if x := r.v.Extra; x.Word != "No mask" || x.Note[1] == "" {
		t.Fatalf("the cell says %+v", x)
	}
	if r.tap(touchui.TargetExtra); r.v.Drawer.ID != hdDrawMask {
		t.Errorf("its tap opens %q", r.v.Drawer.ID)
	}
}

// The key that triggers on a packet writes its bytes as the list does.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func TestHDMatchInTheListsFormat(t *testing.T) {
	m := hdMatch{addr: -1, n: 4, bytes: [4]byte{'H', 'e', 'l', 'l'}}
	for _, c := range []struct {
		text, more bool
		want       string
	}{{true, true, "\"Hell\"…"}, {true, false, "\"Hell\""}, {false, true, "48 65 6C 6C…"}} {
		if got := string(m.write(nil, c.text, c.more)); got != c.want {
			t.Errorf("text %v, more %v: %s, want %s", c.text, c.more, got, c.want)
		}
	}
}

// The pulse trigger has one level: one that is set in volts is told as its share
// of the signal's swing where the width's level stands in percent, and a step
// goes on from there. Off the signal there is no share, and it says why.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-401, REQ-DSO-403
func TestHDPulseLevelIsTheLevel(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, hdRowType, "Pulse")
	r.show(hdMaskTone())
	r.open(hdDrawTrigger, 2)
	d := r.v.Channels[0].Scale.V / 25
	z := float64(hdZeroCode(r)) // the tone's codes are 60 and 196
	lo, hi := (60-z)*d, (196-z)*d
	for _, share := range []float64{.8, .25} {
		r.c.lv.SetTrigLevel(lo+share*(hi-lo), 0)
		r.draw()
		if v := r.ctl(hdRowPulseAt).Value; math.Abs(v.V-100*share) > 3 || v.Why != "" {
			t.Errorf("the level is at %.0f %% of the swing, the row says %+v", 100*share, v)
		}
	}
	was := r.ctl(hdRowPulseAt).Value.V
	r.h.stepRow(rowByID[hdRowPulseAt], 1)
	r.draw()
	if v := r.ctl(hdRowPulseAt).Value; v.V != was+5 {
		t.Errorf("a step from %g %% gives %+v", was, v)
	}
	r.c.lv.SetTrigLevel(hi+(hi-lo)/3, 0)
	r.draw()
	if v := r.ctl(hdRowPulseAt).Value; v.Why == "" {
		t.Errorf("a level above the signal is told as %+v", v)
	}
}

// hdZeroCode is the code of channel 1's zero.
// TRLC-LINKS: REQ-DSO-403
func hdZeroCode(r *hdHand) float64 { return 128 + 25*r.v.Channels[0].Ground }

// A reference goes with its channel, so that its volts can be read off the same
// ruler, or stays as it was stored, so that the channel can be set apart from
// it; that is a step of its own. Storing over one asks first.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-401, REQ-DSO-407, REQ-DSO-417
func TestHDAReferenceCanStayAsStored(t *testing.T) {
	r := newHDHand(t)
	line := func() *touchui.Line {
		t.Helper()
		r.h.publish()
		r.draw()
		for i := range r.v.Lines {
			if r.v.Lines[i].Badge == "R1" {
				return &r.v.Lines[i]
			}
		}
		t.Fatal("no R1 on the plot")
		return nil
	}
	r.open(hdDrawRef, 1)
	r.h.act("cmp.store_a", 0)
	was, zero := slices.Clone(line().Low), line().Ground
	move := func() { r.turn("ch1vdiv", 1); r.turn("ch1pos", 3) }
	move()
	if now := line(); slices.Equal(now.Low, was) || now.Ground == zero {
		t.Error("the reference did not go with its channel")
	}
	n := r.done()
	r.h.choice(r.ctl(hdRefDrawn), 1)
	if now := line(); !slices.Equal(now.Low, was) || now.Ground != zero || r.done() != n+1 {
		t.Errorf("as stored it is elsewhere than when it was stored: zero %g, was %g; %d steps", now.Ground, zero, r.done()-n)
	}
	move()
	if now := line(); !slices.Equal(now.Low, was) || now.Ground != zero {
		t.Error("as stored it goes with its channel")
	}
	n = r.done()
	r.h.act("cmp.store_a", 0)
	if r.done() != n || !strings.HasPrefix(r.h.u.notice.lines[0], "R1 is in use") {
		t.Errorf("storing over R1: %d steps, %q", r.done()-n, r.h.u.notice.lines[0])
	}
	r.h.offered(r.h.u.notice.act)
	if r.done() != n+1 || !r.c.refs[0].own {
		t.Errorf("the tap on the offer: %d steps, %q", r.done()-n, r.step())
	}
}
