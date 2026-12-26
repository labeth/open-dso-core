// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// cutPulses is 0 to 10 V pulses at 1 V/div, their base three divisions under the
// centre, cut where the converter ends.
// TRLC-LINKS: REQ-DSO-017
func cutPulses(n, period, high int) (*sample.Frame, View) {
	f := squareFrame(n, period, high, 53, 253, false)
	return f, View{VoltsPerCode: .04, OffV: (53 - 128) * .04, SampleS: f.SampleS}
}

// Under AC coupling a record cut at one end has bounds at both, for the mean that
// is taken out is short too; the mean itself is 0.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-096
func TestBoundsOfACoupledClippedRecord(t *testing.T) {
	f, v := cutPulses(10000, 1000, 100)
	v.Coupling = dsp.CoupleAC
	for _, inv := range []bool{false, true} {
		v.Invert = inv
		r := v.Shown(f, 0)
		for id, want := range map[string]Bound{"min": AtMost, "base": AtMost, "max": AtLeast, "top": AtLeast, "mean": Exact, "pkpk": AtLeast, "rms": AtLeast, "acrms": AtLeast, "duty": NoValue} {
			if b, _ := r.BoundOf(id); b != want {
				t.Errorf("inverted %v: %s %g is %v, want %v", inv, id, r.Value(id), b, want)
			}
		}
		if r.Value("mean") != 0 {
			t.Errorf("mean %g", r.Value("mean"))
		}
	}
	v.Coupling, v.Invert = dsp.CoupleDC, false
	if b, _ := v.Shown(f, 0).BoundOf("min"); b != Exact {
		t.Errorf("DC: the end that is not cut is %v", b)
	}
}

// Pulses too short to count as clipping (0.3 % of the samples) still have their
// peak at the converter's end: the peak is a bound, the mean, the RMS and the duty
// stand. So has a live picture with the pulse in one bucket.
// TRLC-LINKS: REQ-DSO-017
func TestBoundsOfShortClippedPulses(t *testing.T) {
	f, v := cutPulses(10000, 1000, 3)
	live, _ := cutPulses(4096, 4096, 1)
	live.Content, live.Flags = sample.PeakPairs, sample.Ordered
	for name, f := range map[string]*sample.Frame{"samples": f, "live": live} {
		r := v.Shown(f, 0)
		for id, want := range map[string]Bound{"max": AtLeast, "pkpk": AtLeast, "top": AtLeast, "min": Exact, "base": Exact} {
			if b, why := r.BoundOf(id); b != want || b != Exact && why != WhyClipped {
				t.Errorf("%s: %s is %v (%s), want %v", name, id, b, why, want)
			}
		}
		if r.ClipHigh {
			t.Errorf("%s: a clipped record", name)
		}
	}
	r := v.Shown(f, 0)
	for _, id := range []string{"mean", "rms", "acrms", "duty", "freq"} {
		if b, _ := r.BoundOf(id); b != Exact || math.IsNaN(r.Value(id)) {
			t.Errorf("%s %g is %v", id, r.Value(id), b)
		}
	}
	if up := r.Inverted(); up.PeakHigh || !up.PeakLow {
		t.Error("inverted, the peak is at the other end")
	}
	// an overshoot that reaches the end over a top that does not
	f = squareFrame(10000, 1000, 500, 60, 200, false)
	for i := 0; i < 10000; i += 1000 {
		f.Traces[0].Codes8[i], f.Traces[0].Codes8[i+1] = 253, 230
	}
	if b, _ := v.Shown(f, 0).BoundOf("ovsh"); b != AtLeast {
		t.Errorf("the overshoot is %v", b)
	}
}

// What the page is told: each figure that is not a plain number, and 0 for a mean
// under what a record resolves.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func TestSaid(t *testing.T) {
	f, v := cutPulses(10000, 1000, 100)
	r := v.Said(v.Shown(f, 0))
	if s, _ := r.Of("max"); s.Mark != ">" || s.Why != WhyClipped {
		t.Errorf("max: %+v", s)
	}
	if s, is := r.Of("duty"); !is || s.Mark != "" {
		t.Errorf("duty: %+v %v", s, is)
	}
	if s, is := r.Of("min"); is {
		t.Errorf("min: %+v", s)
	}
	flat := View{VoltsPerCode: .04}.Said(&Result{Vmean: 23.4e-6, Vmax: .02})
	if flat.Vmean != 0 || flat.Vmax != .02 {
		t.Errorf("a mean of 23.4 uV at 1 V/div reads %g V", flat.Vmean)
	}
	if s, is := flat.Of("freq"); !is || s != (Saying{ID: "freq"}) {
		t.Errorf("no period: %+v %v", s, is)
	}
}
