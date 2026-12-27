// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
)

// The eye's threshold is said in the volts of its line on the screen: the
// position moves it on a DC-coupled channel only, and inverted the other way.
// TRLC-LINKS: REQ-DSO-215, REQ-DSO-217
func TestTheEyesThresholdIsTheVoltsOfItsLine(t *testing.T) {
	for _, x := range []struct {
		name string
		cpl  int
		inv  bool
		want float64 // of the line one division over the centre
	}{
		{"DC", dsp.CoupleDC, false, 10 - 5},
		{"DC inverted", dsp.CoupleDC, true, 10 + 5},
		{"AC", dsp.CoupleAC, false, 10},
		{"AC inverted", dsp.CoupleAC, true, 10},
	} {
		s := &sv{nch: 2, hasInv: true}
		s.vert[0].vdiv, s.vert[0].rng, s.probe[0], s.offV[0], s.cpl[0], s.inv[0] = 1, 1, 10, 0.5, x.cpl, x.inv
		if got := eyeVolts(s, 0, 128+s.cpdOf(0)); math.Abs(got-x.want) > 1e-9 {
			t.Errorf("%s: %g V, want %g", x.name, got, x.want)
		}
	}
}

// A reference stored from the trace on screen is nothing apart from it, on an
// AC-coupled channel moved up the screen too: the plot draws both about the
// centre.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-227
func TestAReferenceOfACoupledTraceIsNotApartFromIt(t *testing.T) {
	for _, cpl := range []int{dsp.CoupleDC, dsp.CoupleAC} {
		r := newHDHand(t)
		if err := r.c.fe.SetCoupling(0, cpl); err != nil {
			t.Fatal(err)
		}
		if err := r.c.setOffsetTip(0, 1.2); err != nil {
			t.Fatal(err)
		}
		f := takenWith(r.m.State().Channels, 1, 0, 1, false)
		f.Snapshot.TdivS = r.c.snap().st.TdivSet()
		r.show(f)
		if err := r.c.storeRef(0); err != nil {
			t.Fatal(err)
		}
		r.show(f)
		a, s := &anaState{}, r.c.snap()
		r.c.refDiffFrame(a, s, r.c.view8.Of(r.f))
		// half a code of rounding, one more for the coupling's mean
		if d := a.refDiff[0]; !d.ok || d.max > 2*dispVoltsPerCode(s, 0) {
			t.Errorf("coupling %d: %+v apart", cpl, d)
		}
	}
}
