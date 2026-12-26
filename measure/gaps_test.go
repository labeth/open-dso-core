// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// rolled is a screen of 3,815 samples as a chunked roll at 100 ms/div leaves it:
// chunks of 190 samples, 60 held at the last value after each, and one chunk of
// 260. period is that of a 50 % square of 0 and 3.3 V, 25 codes a volt, in samples;
// pairs: every bucket's (min, max).
// TRLC-LINKS: REQ-DSO-010
func rolled(period int, pairs bool) (*sample.Frame, []uint16) {
	const n, zero, high = 3816, 60, 60 + 82
	f := &sample.Frame{SampleS: 262e-6, Content: sample.RawDecimated}
	if pairs {
		f.Content = sample.PeakPairs
	}
	t := sample.Trace{Valid: n, Codes8: make([]uint8, n), Precision: make([]uint16, n), PrecisionFrac: 8, Held: make([]bool, n)}
	var shown []uint16
	for i := range n {
		at := i % 250
		t.Held[i] = at >= 190 && (i < 1000 || i >= 1070)
		w := uint16(zero<<8 + i%8*16)
		if i%period < period/2 {
			w = high<<8 + uint16(i%8*16)
		}
		if t.Held[i] {
			w = t.Precision[i-1]
		} else {
			shown = append(shown, w)
		}
		t.Precision[i], t.Codes8[i] = w, uint8(w>>8)
	}
	f.Traces = []sample.Trace{t}
	return f, shown
}

// A roll with gaps reads the levels of every sample on the screen, not those of the
// longest stretch without a gap: a slow square's mean was its high or its low half's.
// Its period needs time without a gap, and says why there is none.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-017, REQ-DSO-021
func TestLevelsOfARollWithGaps(t *testing.T) {
	const vpc = 1. / 25
	for _, cpl := range []int{dsp.CoupleDC, dsp.CoupleAC} {
		for _, period := range []int{900, 1700, 3000, 6000} {
			f, shown := rolled(period, false)
			whole := make([]uint8, len(shown))
			for i, w := range shown {
				whole[i] = uint8(w >> 8)
			}
			want := ComputeAcquisition(whole, shown, vpc, 0, f.SampleS, cpl)
			tr := &f.Traces[0]
			for name, got := range map[string]*Result{
				"codes": OfFrame(f, tr.Codes8, tr.Precision, func(sig []uint8, q []uint16) *Result {
					return ComputeAcquisition(sig, q, vpc, 0, f.SampleS, cpl)
				}),
				"trace": TraceOfFrame(f, tr, vpc, 0, cpl),
			} {
				for what, v := range map[string][2]float64{
					"Vpp": {got.Vpp, want.Vpp}, "Vmax": {got.Vmax, want.Vmax}, "Vmin": {got.Vmin, want.Vmin}, "Vmean": {got.Vmean, want.Vmean},
					"Vrms": {got.Vrms, want.Vrms}, "ACrms": {got.VrmsAC, want.VrmsAC}, "Vtop": {got.Vtop, want.Vtop}, "Vbase": {got.Vbase, want.Vbase},
					"Vampl": {got.Vampl, want.Vampl}, "overshoot": {got.Overshoot, want.Overshoot}, "preshoot": {got.Preshoot, want.Preshoot},
				} {
					if v[0] != v[1] {
						t.Errorf("coupling %d, period %d, %s: %s %g, of the samples shown %g", cpl, period, name, what, v[0], v[1])
					}
				}
				if got.HasTiming || !got.Gaps {
					t.Errorf("period %d, %s: timing %v, gaps %v of a period no stretch holds", period, name, got.HasTiming, got.Gaps)
				}
				if b, why := got.BoundOf("freq"); b != NoValue || why != WhyGaps {
					t.Errorf("frequency: %v %q", b, why)
				}
			}
		}
	}
}

// A period that a stretch between two gaps holds is measured there, as before.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func TestTimesOfARollWithGaps(t *testing.T) {
	const vpc = 1. / 25
	f, _ := rolled(60, false)
	tr := &f.Traces[0]
	a, b := Range(f)
	want := ComputeTrace(tr, a, b, vpc, 0, f.SampleS, 0, 0)
	got := TraceOfFrame(f, tr, vpc, 0, 0)
	if !got.HasTiming || got.Gaps || got.Freq != want.Freq || got.Duty != want.Duty || got.PosWidthS != want.PosWidthS || got.RiseS != want.RiseS || got.FallS != want.FallS {
		t.Errorf("times %+v, want the longest stretch's %+v", got, want)
	}
	if p := 60 * f.SampleS; math.Abs(got.Period-p) > p/100 {
		t.Errorf("period %g, want %g", got.Period, p)
	}
}

// The levels of a gap-free roll's pairs with a loss in it are of every pair shown.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-017
func TestMeanOfPairsWithGaps(t *testing.T) {
	const vpc = 1. / 25
	f, shown := rolled(1700, true)
	sum := 0.
	for _, w := range shown {
		sum += float64(w)/256 - 128
	}
	want := sum / float64(len(shown)) * vpc
	tr := &f.Traces[0]
	got := OfFrame(f, tr.Codes8, tr.Precision, func(sig []uint8, q []uint16) *Result {
		return ComputeAcquisition(sig, q, vpc, 0, f.SampleS, 0).OfEnvelope(f, 0, sig, vpc, 0, f.SampleS, 0)
	})
	if math.Abs(got.Vmean-want) > .02 || got.MeanUnknown || math.Abs(got.Vpp-3.28) > .1 {
		t.Errorf("mean %g (unknown %v), Vpp %g; want %g", got.Vmean, got.MeanUnknown, got.Vpp, want)
	}
}

// Nothing captured is no reading, and a record without a gap is measured as it was.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-017
func TestARollThatHoldsNothing(t *testing.T) {
	f, _ := rolled(900, false)
	tr := &f.Traces[0]
	for i := range tr.Held {
		tr.Held[i] = true
	}
	part := func(sig []uint8, q []uint16) *Result { return ComputeAcquisition(sig, q, 1, 0, 1, 0) }
	if r := OfFrame(f, tr.Codes8, tr.Precision, part); r != nil {
		t.Errorf("measured %+v of nothing", r)
	}
	if r := TraceOfFrame(f, tr, 1, 0, 0); r != nil {
		t.Errorf("measured %+v of nothing", r)
	}
	tr.Held = nil
	if r, want := OfFrame(f, tr.Codes8, tr.Precision, part), part(tr.Codes8, tr.Precision); *r != *want {
		t.Errorf("without gaps %+v, want %+v", r, want)
	}
}
