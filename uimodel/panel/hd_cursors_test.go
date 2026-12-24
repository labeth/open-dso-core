// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// cursorAt is where cursor k stands, in seconds from the trigger.
// TRLC-LINKS: REQ-DSO-405
func (r *hdHand) cursorAt(k int) float64 {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	return r.c.curT[k]
}

// A detent of Adjust moves a cursor by one column of the plot, in a Zoom as
// well; a quick spin goes faster, and the next slow detent is one column again.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408
func TestHDCursorMovesByAPixel(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, hdRowCursors, "Time")
	for _, z := range []int{1, 10} {
		if err := r.c.setZoom(z); err != nil {
			t.Fatal(err)
		}
		_ = r.c.setZoomOff(0)
		r.c.setCursorAt(0, 0)
		r.draw()
		r.later(1) // the hand has seen it
		px := r.h.scr.pixelS()
		by := func(n int) float64 {
			from := r.cursorAt(0)
			r.h.adjust(n)
			r.draw()
			return (r.cursorAt(0) - from) / px
		}
		r.clk.advance(time.Second)
		r.h.closeAll()
		if z > 1 { // there Adjust has nothing; the drawer's row turns
			r.open(hdDrawCursors, 1)
			r.reach(rowCursA, "")
		}
		if d := by(1); math.Abs(d-1) > .01 {
			t.Errorf("%d×: a detent moves %.2f columns", z, d)
		}
		quick := 0.0
		for range 20 {
			r.clk.advance(20 * time.Millisecond)
			quick += by(1)
		}
		if quick < 60 || quick > 200 {
			t.Errorf("%d×: 20 quick detents move %.0f columns", z, quick)
		}
		r.clk.advance(time.Second)
		if d := by(-1); math.Abs(d+1) > .01 {
			t.Errorf("%d×: a slow detent after it moves %.2f columns", z, d)
		}
	}
}

// A finger that comes near an edge puts the cursor on it, better than it sees;
// away from edges, and with the switch off, the cursor is where the finger is.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405
func TestHDCursorSnapsToAnEdge(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, hdRowCursors, "Time")
	r.later(1) // the hand has seen it
	s, g := &r.h.scr, hdFrameGeom(r.f)
	px := s.pixelS()
	half := int(100 * px / g.sampleS) // the square's edges, in samples
	f := toneFrame("")
	sig := f.Codes8(0)
	for i := range sig {
		sig[i] = 90
		if i/half%2 == 1 {
			sig[i] = 170
		}
	}
	for ch := 1; ch < len(f.Traces); ch++ { // they have no edges
		for i := range f.Codes8(ch) {
			f.Codes8(ch)[i] = 128
		}
	}
	r.show(f)
	r.later(1)
	g = hdFrameGeom(r.f)
	edges := func(at float64) float64 { // how far the nearest edge is, in columns
		x := at/g.sampleS + g.edge()
		return math.Abs(math.Remainder(x+.5, float64(half))) * g.sampleS / px
	}
	drag := func(want float64) float64 { // to want columns from an edge
		r.c.setCursorAt(0, 0)
		r.draw()
		first := math.Ceil((g.edge()+60*px/g.sampleS)/float64(half)) * float64(half) // an edge to the right
		dx := int(math.Round((first-.5-g.edge())*g.sampleS/px + want))
		to := image.Pt(dx, 0)
		at := r.take(hdCursorMarks[0], to.Div(2), to)
		for range 3 { // the finger rests
			r.later(100 * time.Millisecond)
		}
		r.finger(0, at.Add(to), false, false)
		return r.cursorAt(0)
	}
	if at := drag(7); edges(at) > .1 {
		t.Errorf("a finger 7 columns off: the cursor stands %.2f from the edge", edges(at))
	}
	if d := edges(drag(20)); math.Abs(d-20) > 1.5 {
		t.Errorf("a finger 20 columns off: the cursor stands %.2f from the edge", d)
	}
	r.open(hdDrawCursors, 1)
	for i := range r.v.Drawer.Rows {
		if r.v.Drawer.Rows[i].Row == hdSnap {
			r.tap(touchui.TargetsRow[i])
			break
		}
	}
	if !r.h.u.NoSnap {
		t.Fatalf("the switch does nothing: %s", r.says())
	}
	r.h.closeAll()
	if d := edges(drag(7)); math.Abs(d-7) > 1.5 {
		t.Errorf("without snap, 7 columns off: %.2f from the edge", d)
	}
}

// The cursors' cell says where each stands besides how far apart they are.
// TRLC-LINKS: REQ-DSO-403
func TestHDCursorsCellHasAAndB(t *testing.T) {
	r := newHDHand(t)
	for i, kind := range []string{"Time", "Volts"} {
		set(t, r.c, hdRowCursors, kind)
		r.c.setCursorAt(0, 1e-5)
		r.c.setCursorAt(1, 4e-5)
		r.draw()
		x := &r.v.Extra
		if a, b, d := x.Values[2], x.Values[3], x.Values[0].Value; a.Label != "A" || b.Label != "B" ||
			math.Abs(b.Value.V-a.Value.V-d.V) > 1e-12 || a.Value.Unit != [2]string{"s", "V"}[i] {
			t.Errorf("%s: %+v", kind, x.Values)
		}
	}
}

// Volts cursors read the volts of the selected channel, whose ruler is beside
// them: chosen before or after they are switched on, and whose they are is said
// in the cell and in the drawer. Another channel's choice moves none of them,
// and is no step; Undo of a move brings back where it stood.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-403, REQ-DSO-407
func TestHDVoltsCursorsAreTheSelectedChannels(t *testing.T) {
	r := newHDHand(t)
	set(t, r.c, hdVdivIDs[0], "2V")
	set(t, r.c, hdVdivIDs[1], "500mV")
	r.h.tapTrace(1)
	r.later(1)
	set(t, r.c, hdRowCursors, "Volts")
	r.later(1)
	line := func() float64 { // A's volts by the ruler beside the plot
		ch := &r.v.Channels[r.v.Selected]
		for _, m := range r.v.Marks {
			if m.ID == hdCursorMarks[0] {
				return (m.From[1] - ch.Ground) * ch.Scale.V
			}
		}
		t.Fatal("no cursor A")
		return 0
	}
	check := func(when string) {
		t.Helper()
		x := r.v.Extra
		if got, want := x.Values[2].Value.V, line(); math.Abs(got-want) > .02*r.v.Channels[r.v.Selected].Scale.V {
			t.Errorf("%s: A reads %g V, its line stands at %g V of CH%d", when, got, want, r.v.Selected+1)
		}
		if x.Badge != hdBadges[r.v.Selected] || x.Colour != hdChanTokens[r.v.Selected] {
			t.Errorf("%s: the cell is CH%s's, selected is CH%d", when, x.Badge, r.v.Selected+1)
		}
	}
	check("CH2 before the cursors")
	r.drag(hdCursorMarks[0], image.Pt(0, 15), image.Pt(0, 60))
	r.later(1)
	check("dragged")
	was, steps := line(), r.done()
	r.h.tapTrace(0)
	r.later(1)
	check("CH1 selected")
	if r.done() != steps {
		t.Error("the choice of a channel is a step")
	}
	r.open(hdDrawCursors, 1)
	if r.v.Drawer.Badge != "1" {
		t.Errorf("the drawer is of channel %q", r.v.Drawer.Badge)
	}
	r.drag(hdCursorMarks[0], image.Pt(0, -15), image.Pt(0, -60))
	r.h.tapTrace(1)
	r.later(1)
	r.h.undo()
	r.later(1)
	check("undone with CH2 selected")
	if now := line(); math.Abs(now-was) > .02 {
		t.Errorf("Undo puts A at %g V of CH2, it was at %g", now, was)
	}
}
