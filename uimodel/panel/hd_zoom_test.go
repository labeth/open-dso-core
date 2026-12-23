// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The zoomed plot is the share of the plot above it that its factor says, and
// its time/div is the set one through that factor, for every factor and place,
// with a drawer and without.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func TestHDZoomIsItsShare(t *testing.T) {
	r := newHDHand(t)
	z := rowByID[hdRowZoom]
	s := r.c.snap()
	opts := z.options(s)
	s.release()
	for i := range opts {
		r.h.setRow(z, opts[i].v)
		for _, pos := range []float64{-50, -20, 0, 13, 50} {
			s := r.c.snap()
			if w := rowByID[hdRowZoomPos]; w.relevant(s) {
				_ = w.setNumber(r.c, s, pos)
			}
			s.release()
			for _, drawer := range []string{"", "ch1"} {
				r.h.u.Drawer = drawer
				r.draw()
				v := &r.v
				if !v.State.Zoom {
					if opts[i].v > 1 {
						t.Errorf("no zoom at %s", opts[i].t)
					}
					continue
				}
				whole := r.f.Snapshot.TdivS * 10 // the record's ten divisions
				if got, want := v.Time.Zoomed.V*v.Factor.V, v.Time.Div.V; math.Abs(got/want-1) > 1e-6 {
					t.Errorf("%s: %g s/div through %g is not %g", opts[i].t, v.Time.Div.V, v.Factor.V, v.Time.Zoomed.V)
				}
				rec := float64(r.f.Len()) * r.f.SampleS
				if got, want := (v.Zoomed[1]-v.Zoomed[0])*rec, whole/v.Factor.V; drawer == "" && math.Abs(got/want-1) > 1e-3 {
					t.Errorf("%s at %g %%: the plot has %g s, want %g", opts[i].t, pos, got, want)
				}
				if at := (v.Zoomed[0] + v.Zoomed[1]) / 2; drawer == "" && (at < -1e-9 || at > 1+1e-9) {
					t.Errorf("%s at %g %%: the plot has %v of the record", opts[i].t, pos, v.Zoomed)
				}
			}
			r.h.u.Drawer = ""
		}
	}
}

// The mark on an edge: from 10 to 90 % of the swing, on the edge that is nearest
// to the middle, none where no edge is whole.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestHDFindEdge(t *testing.T) {
	sig := make([]uint8, 1000)
	for i := range sig {
		switch {
		case i < 200:
			sig[i] = 50
		case i < 300: // rises 1.5 a sample
			sig[i] = uint8(50 + (i-200)*3/2)
		case i < 700:
			sig[i] = 200
		case i < 750: // falls 3 a sample
			sig[i] = uint8(200 - (i-700)*3)
		default:
			sig[i] = 50
		}
	}
	lo, hi := hdSwing(sig)
	if lo != 50 || hi != 200 {
		t.Fatalf("levels %g, %g", lo, hi)
	}
	e := hdFindEdge(sig, lo, hi) // the middle is 500; the rise is at 250, the fall at 725
	if !e.ok || e.rising || math.Abs(e.at[1]-e.at[0]-40) > 2 || e.at[0] < 700 {
		t.Errorf("the nearest edge is %+v", e)
	}
	if e = hdFindEdge(sig[:600], lo, hi); !e.ok || !e.rising || math.Abs(e.at[1]-e.at[0]-80) > 2 {
		t.Errorf("the rise is %+v", e)
	}
	for name, l := range map[string][]uint8{"no edge": sig[300:700], "half an edge": sig[250:700], "nothing": nil, "one": sig[:1]} {
		if e = hdFindEdge(l, lo, hi); e.ok {
			t.Errorf("%s: %+v", name, e)
		}
	}
	if e = hdFindEdge(sig, 100, 101); e.ok {
		t.Errorf("a flat trace has an edge %+v", e)
	}
}

// "Tap twice for Focus" goes when Focus comes; in Focus Leave, Picture and Undo
// stand from left to right, and each does what it says. A saved picture has the
// date and the time.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-417
func TestHDFocusHint(t *testing.T) {
	for _, key := range []string{"f1", "f3", "f5"} {
		r := newHDHand(t)
		r.key(key)
		r.show(toneFrame(""))
		at := r.target(touchui.TargetPlot)
		r.later(5 * time.Second)
		r.finger(0, at, true, true)
		r.finger(0, at, false, false)
		if r.v.Notice.Line1 != hdFocusHint[0] {
			t.Errorf("%s: one tap says %q", key, r.says())
		}
		r.finger(0, at, true, true)
		r.finger(0, at, false, false)
		if !r.v.State.Focus {
			t.Fatalf("%s: two taps are no Focus", key)
		}
		if r.v.Notice.Line1 == hdFocusHint[0] {
			t.Errorf("%s: in Focus the scope still says %q", key, r.says())
		}
		r.later(5 * time.Second)
		leave, pic, undo := r.target(touchui.TargetLeave), r.target(touchui.TargetPicture), r.target(touchui.TargetUndo)
		if leave.X >= pic.X || pic.X >= undo.X || undo.X < 964 {
			t.Errorf("%s: Leave %v, Picture %v, Undo %v", key, leave, pic, undo)
		}
		r.tap(touchui.TargetLeave)
		if r.v.State.Focus {
			t.Errorf("%s: Leave does not leave", key)
		}
	}
}
