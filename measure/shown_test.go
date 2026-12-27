// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// squareFrame is a square of codes lo and hi, high for the first of each
// period's samples, on channel 0.
// TRLC-LINKS: REQ-DSO-017
func squareFrame(n, period, high int, lo, hi uint8, words bool) *sample.Frame {
	t := sample.Trace{Format: sample.Format8, Codes8: make([]uint8, n), Valid: n, CodesPerDiv: 25}
	for i := range t.Codes8 {
		t.Codes8[i] = lo
		if i%period < high {
			t.Codes8[i] = hi
		}
		if words {
			t.Precision = append(t.Precision, uint16(t.Codes8[i])<<8)
		}
	}
	return &sample.Frame{SampleS: 1e-6, Traces: []sample.Trace{t}}
}

// A 0 to 3.28 V square reads +-1.64 V under AC coupling and 0 V grounded, with
// precision words and without, whatever the position.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-096
func TestCouplingWithAndWithoutPrecisionWords(t *testing.T) {
	const vpc = .04
	for _, words := range []bool{true, false} {
		f := squareFrame(4000, 200, 100, 100, 182, words)
		off := (100. - 128) * vpc // the low level is 0 V
		dc := View{VoltsPerCode: vpc, OffV: off, SampleS: f.SampleS}.Shown(f, 0)
		if math.Abs(dc.Vmin) > 1e-9 || math.Abs(dc.Vmax-3.28) > 1e-9 {
			t.Fatalf("words %v, DC: %g to %g V", words, dc.Vmin, dc.Vmax)
		}
		ac := View{VoltsPerCode: vpc, OffV: off, SampleS: f.SampleS, Coupling: dsp.CoupleAC}.Shown(f, 0)
		for what, v := range map[string][2]float64{
			"Vmax": {ac.Vmax, 1.64}, "Vmin": {ac.Vmin, -1.64}, "Vtop": {ac.Vtop, 1.64}, "Vbase": {ac.Vbase, -1.64},
			"Vmean": {ac.Vmean, 0}, "Vrms": {ac.Vrms, 1.64}, "Vpp": {ac.Vpp, 3.28}, "freq": {ac.Freq, 5000},
		} {
			if math.Abs(v[0]-v[1]) > 1e-6*max(1, math.Abs(v[1])) {
				t.Errorf("words %v, AC: %s %g, want %g", words, what, v[0], v[1])
			}
		}
		gnd := View{VoltsPerCode: vpc, OffV: off, SampleS: f.SampleS, Coupling: dsp.CoupleGND}.Shown(f, 0)
		if gnd.Vpp != 0 || gnd.Vmax != 0 || gnd.Vrms != 0 || gnd.HasTiming {
			t.Errorf("words %v, grounded: %+v", words, gnd)
		}
	}
}

// Of an envelope whose mean comes from its edge windows alone, the mean under AC
// coupling is 0 and its RMS the AC RMS; the windows' codes are as they were read.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func TestACMeanFromEdgeWindows(t *testing.T) {
	const vpc, n = .04, 4096
	f := squareFrame(n, 2, 1, 100, 182, false) // every bucket spans the swing
	f.Content, f.Flags = sample.PeakPairs, sample.Ordered
	w := squareFrame(2000, 100, 25, 100, 182, false) // a quarter high
	w.Content, w.SampleS = sample.RawFullRate, 2e-9
	f.Details = []sample.Detail{{Role: sample.Edge, Frame: w}}
	r := View{VoltsPerCode: vpc, SampleS: f.SampleS, Coupling: dsp.CoupleAC}.Shown(f, 0)
	want := 3.28 * math.Sqrt(.25*.75)
	if !r.WindowMean || r.Vmean != 0 || r.Vrms != r.VrmsAC || math.Abs(r.VrmsAC-want) > .01 {
		t.Errorf("mean %g V, RMS %g, AC RMS %g (from windows: %v), want 0 and %g twice", r.Vmean, r.Vrms, r.VrmsAC, r.WindowMean, want)
	}
}
