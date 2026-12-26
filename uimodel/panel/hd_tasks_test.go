// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// reach pushes Adjust until it stands on row id, named label, of the open drawer,
// page by page.
// TRLC-LINKS: REQ-DSO-408
func (r *hdHand) reach(id, label string) *touchui.Control {
	r.t.Helper()
	for range 60 {
		i := adjusted(&r.v)
		if i < 0 {
			r.key(hdPushAdjust)
			continue
		}
		ct := &r.v.Drawer.Rows[i]
		if ct.Row == id && (label == "" || ct.Label == label) {
			return ct
		}
		if ct.Kind == touchui.More {
			r.turn(KnobAdjust, 1)
		}
		r.key(hdPushAdjust)
	}
	r.t.Fatalf("Adjust does not get to %s in drawer %s", id, r.v.Drawer.ID)
	return nil
}

// hdPushAdjust is the push of Adjust.
const hdPushAdjust = KeyAdjustPush

// Every control of every drawer is to be had without a finger: pushes of Adjust
// come by each that can be used, and none twice before the first again.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func TestHDAdjustReachesEveryControl(t *testing.T) {
	r := newHDHand(t)
	for id, def := range hdDrawerDefs {
		for p := range max(len(def.pages), 1) {
			r.open(id, p+1)
			if r.v.Drawer.ID != id {
				continue
			}
			var want, got []int
			for i := range r.v.Drawer.Rows {
				if hdTurns(&r.v.Drawer.Rows[i]) {
					want = append(want, i)
				}
			}
			for range len(want) + 1 { // it may stand on none at first
				if i := adjusted(&r.v); i >= 0 && !slices.Contains(got, i) {
					got = append(got, i)
				}
				r.key(hdPushAdjust)
			}
			if len(want) > 1 {
				if slices.Sort(got); !slices.Equal(got, want) {
					t.Errorf("%s page %d: the pushes stand on %v, the controls are %v", id, p+1, got, want)
				}
			}
		}
	}
}

// The jobs of the review that a hand in a glove cannot do on the glass: the slope
// and the cursors by Adjust alone, and Undo by its key.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-408
func TestHDTheKeysDoTheWholeJob(t *testing.T) {
	r := newHDHand(t)
	r.key("trigmenu")
	if ct := r.reach(hdRowEdge, "Slope"); ct.On != 1 {
		t.Fatalf("the slope is %+v", ct)
	}
	r.turn(KnobAdjust, 1)
	if !strings.HasSuffix(r.v.Trigger.Icon, ".fall") {
		t.Errorf("after a turn the trigger is %q: %s", r.v.Trigger.Icon, r.says())
	}
	n := r.done()
	if r.key("quick"); !strings.HasSuffix(r.v.Trigger.Icon, ".rise") || r.done() != n-1 {
		t.Errorf("the key for Undo leaves %q, %d steps of %d", r.v.Trigger.Icon, r.done(), n)
	}
	r.key("cursors")
	r.reach(hdRowCursors, "")
	if r.turn(KnobAdjust, 1); !r.h.cursorsOn() {
		t.Errorf("no cursors after a turn on their row: %s", r.says())
	}
	r.key("math")
	if ct := r.reach("cmp.math", ""); ct.Kind != touchui.Link && ct.Kind != touchui.Choice {
		t.Errorf("maths is %+v", ct)
	}
}

// What a tap types into is underlined, and nothing else is: a number that has no
// keypad turns, and digits land in no other control.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func TestHDOnlyWhatIsTypedIsUnderlined(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, "bus.protocol", "UART")
	typed, turned := 0, 0
	for id, def := range hdDrawerDefs {
		for p := range max(len(def.pages), 1) {
			r.open(id, p+1)
			if r.v.Drawer.ID != id {
				continue
			}
			for i := range slices.Clone(r.v.Drawer.Rows) {
				r.open(id, p+1)
				ct := r.v.Drawer.Rows[i]
				if ct.Kind != touchui.Stepper || ct.Off != "" || !hasTarget(r, touchui.TargetsValue[i]) {
					continue
				}
				r.tap(touchui.TargetsValue[i])
				if open := r.h.u.Pad != nil; open != ct.Typed {
					t.Errorf("%s page %d, %s: underlined %v, keypad %v", id, p+1, ct.Row, ct.Typed, open)
				}
				typed, turned = typed+b2ic(ct.Typed), turned+b2ic(!ct.Typed)
			}
		}
	}
	if typed < 10 || turned < 3 {
		t.Errorf("only %d and %d numbers were tried", typed, turned)
	}
}

// hasTarget reports whether a finger finds target id.
// TRLC-LINKS: REQ-DSO-401
func hasTarget(r *hdHand, id string) bool {
	_, ok := r.find(id)
	return ok
}

// The pages of a long list have numbers and lead both ways; at the ends the
// scope says so.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func TestHDPagesLeadBothWays(t *testing.T) {
	r := newHDHand(t)
	r.open(hdRowProto, 1)
	d := &r.v.Drawer
	pages, more := d.Pages, func() int { return len(d.Rows) - 1 } // the page row is the last
	if pages < 3 {
		t.Fatalf("%d pages", pages)
	}
	for p := 1; p < pages; p++ {
		if want := join("Page ", itoa(p), " of ", itoa(pages)); d.Rows[more()].Label != want || len(d.Rows[more()].Options) == 0 {
			t.Errorf("page %d says %+v", p, d.Rows[more()])
		}
		if r.tap(touchui.TargetsPage[more()]); d.Page != p+1 {
			t.Fatalf("on from page %d is %d", p, d.Page)
		}
	}
	if r.tap(touchui.TargetsPage[more()]); d.Page != pages || !strings.HasPrefix(r.says(), "This is the last page") {
		t.Errorf("on from the last page: %d, %s", d.Page, r.says())
	}
	if r.tap(touchui.TargetsLess[more()]); d.Page != pages-1 {
		t.Errorf("back from the last page: %d", d.Page)
	}
	// a swipe on the names turns the page too, and chooses nothing
	proto := rowByID[hdRowProto]
	was := proto.get(r.c.snap())
	if r.drag(touchui.TargetsPick[0][0], image.Pt(0, -30), image.Pt(0, -100)); d.Page != pages {
		t.Errorf("a swipe up from page %d leads to %d", pages-1, d.Page)
	}
	if proto.get(r.c.snap()) != was {
		t.Error("the swipe chose a protocol")
	}
}

// In a Zoom a detent of the horizontal position moves a tenth of what is seen, at
// every factor: nothing is skipped. What moved is told in time.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-408, REQ-DSO-417
func TestHDZoomMovesByWhatIsSeen(t *testing.T) {
	r := newHDHand(t)
	for _, z := range []int{2, 10, 50} {
		if err := r.c.setZoom(z); err != nil {
			t.Fatal(err)
		}
		_ = r.c.setZoomOff(0)
		r.draw()
		a := r.v.Zoomed
		r.turn(KnobHorizPos, 1)
		b := r.v.Zoomed
		if part := math.Abs(b[0]-a[0]) / (a[1] - a[0]); part < .05 || part > .2 {
			t.Errorf("%d×: a detent moves %.0f %% of the window", z, 100*part)
		}
		if s := r.says(); strings.Contains(s, "%") || !strings.Contains(s, "s") {
			t.Errorf("%d×: %s", z, s)
		}
	}
}

// The first look at a spectrum shows the signal and its harmonics, one key shows
// the whole span and another the harmonics again.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func TestHDTheFirstSpectrumShowsTheSignal(t *testing.T) {
	r := hdFFTHand(t)
	fund := r.v.FFT.Peaks[0].Frequency.V
	ax := r.v.FreqAxis()
	if n := (ax.High - ax.Low) / fund; ax.Low > fund || n < 10 || n > 60 {
		t.Errorf("%g to %g Hz shows %g harmonics of %g Hz", ax.Low, ax.High, n, fund)
	}
	if r.done() != 0 {
		t.Errorf("a way of looking is no step: %s", r.step())
	}
	row := func() int {
		for p := 1; p <= 3; p++ {
			r.open(hdDrawFFT, p)
			for i := range r.v.Drawer.Rows {
				if r.v.Drawer.Rows[i].Row == hdSpanKeys {
					return i
				}
			}
		}
		t.Fatal("no keys for the span")
		return 0
	}
	r.tap(touchui.TargetsPick[row()][0])
	if whole := r.v.FreqAxis(); whole.Low != 0 || whole.High-whole.Low < 5*(ax.High-ax.Low) {
		t.Errorf("the whole span is %g to %g Hz", whole.Low, whole.High)
	}
	r.tap(touchui.TargetsPick[row()][1])
	if again := r.v.FreqAxis(); again != ax {
		t.Errorf("the harmonics again: %+v, were %+v", again, ax)
	}
}

// Setting out a list ahead of the chosen row: a swipe looks and does not choose,
// and the next choice brings the list back to it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-413
func TestHDAListIsLookedThrough(t *testing.T) {
	r := newBusHand(t)
	if r.v.Bus.Total < 6 {
		t.Skipf("%d packets", r.v.Bus.Total)
	}
	chosen := r.v.Bus.Rows[r.v.Bus.Chosen-1].Num
	r.drag(touchui.TargetList, image.Pt(0, -20), image.Pt(0, -3*touchui.ListRowH(touchui.Bus, false)))
	if n := r.v.Bus.Rows[r.v.Bus.Chosen-1].Num; n != chosen {
		t.Errorf("a swipe chose packet %d after %d", n, chosen)
	}
	if first := r.v.Bus.Rows[touchui.ListFirst(&r.h.shown.frame, &r.v)-1].Num; first == 1 {
		t.Error("the list did not move")
	}
	r.turn(KnobAdjust, 1)
	fr := &r.h.shown.frame
	if touchui.ListRowBox(fr, &r.v, r.v.Bus.Chosen).Empty() {
		t.Errorf("packet %d is chosen and out of sight", r.v.Bus.Rows[r.v.Bus.Chosen-1].Num)
	}
}

// Both edges are a choice of the slope where the trigger takes them, and shown
// as what they are, whoever set them; a new source keeps them, Undo takes them
// back, and a pulse trigger has only its two sides.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-403, REQ-DSO-407
func TestHDTheSlopeEitherIsShownAndSet(t *testing.T) {
	r := newHDHand(t)
	r.open(hdDrawTrigger, 1)
	slope := func() *touchui.Control {
		for i := range r.v.Drawer.Rows {
			if ct := &r.v.Drawer.Rows[i]; ct.Row == hdRowEdge && ct.Label != "Source" {
				return ct
			}
		}
		t.Fatal("no slope")
		return nil
	}
	if ct := slope(); !slices.Equal(ct.Options, []string{"Rising", "Falling", "Either"}) || ct.On != 1 {
		t.Fatalf("the slope %+v", ct)
	}
	if err := r.m.SetTrigEither(); err != nil { // the API's
		t.Fatal(err)
	}
	if r.later(0); slope().On != 3 || r.v.Trigger.Icon != "edge.both" {
		t.Errorf("both edges set: option %d, icon %s", slope().On, r.v.Trigger.Icon)
	}
	r.h.edge(1, true)
	if st := r.m.State().Trigger; st.Slope() != hal.Either || st.Source().Index != 1 {
		t.Errorf("another source: slope %v on %d", st.Slope(), st.Source().Index)
	}
	r.h.edge(1, false)
	n := r.done()
	r.h.edge(2, false)
	if r.m.State().Trigger.Slope() != hal.Either || r.done() != n+1 {
		t.Errorf("chosen: slope %v, %d steps", r.m.State().Trigger.Slope(), r.done()-n)
	}
	r.key("quick")
	if r.m.State().Trigger.Slope() != hal.Falling {
		t.Errorf("undone: slope %v", r.m.State().Trigger.Slope())
	}
	if err := r.m.SetTrigTypeOf(instrument.TrigPulse); err != nil {
		t.Fatal(err)
	}
	if r.later(0); len(slope().Options) != 2 {
		t.Errorf("a pulse's sides: %v", slope().Options)
	}
}
