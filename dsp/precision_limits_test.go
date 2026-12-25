// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import (
	"math"
	"testing"
)

// The noise gain, the -3 dB point and the droop are those of the filter's
// impulse response, and its step never leaves its levels.
// TRLC-LINKS: REQ-DSO-037, REQ-DSO-099
func TestCIC3AgainstItsImpulse(t *testing.T) {
	for _, r := range []int{16, 32, 64, 256} {
		h := []float64{1}
		for range 3 {
			out := make([]float64, len(h)+r-1)
			for i, v := range h {
				for j := range r {
					out[i+j] += v / float64(r)
				}
			}
			h = out
		}
		power, step := 0.0, 0.0
		for _, v := range h {
			power += v * v
			if v < 0 {
				t.Fatalf("R%d: a negative tap overshoots", r)
			}
			step += v
		}
		if gain := CIC3NoiseGain(r); math.Abs(gain-1/math.Sqrt(power)) > 1e-8 || math.Abs(step-1) > 1e-9 {
			t.Errorf("R%d: noise gain %g, want %g; a step of %g", r, gain, 1/math.Sqrt(power), step)
		}
		at := func(f float64) float64 { // f of the output rate
			var re, im float64
			for i, v := range h {
				s, c := math.Sincos(2 * math.Pi * f * float64(i) / float64(r))
				re, im = re+v*c, im+v*s
			}
			return math.Hypot(re, im)
		}
		if a := 20 * math.Log10(at(CIC3Bandwidth)); math.Abs(a+3.01) > .05 {
			t.Errorf("R%d: %.2f dB at its bandwidth", r, a)
		}
		if a := 20 * math.Log10(at(CIC3Passband)); math.Abs(a+.24) > .01 {
			t.Errorf("R%d: %.2f dB at its passband's end", r, a)
		}
		if a := 20 * math.Log10(at(1-CIC3Clean)); a > -48 {
			t.Errorf("R%d: what folds back lies at %.1f dB", r, a)
		}
		for _, f := range []float64{0, .05, .1, CIC3Clean} {
			if got := CIC3Droop(f*1e6, 1e6); math.Abs(got-at(f)) > 2e-3 {
				t.Errorf("R%d: droop %.4f at %g, want %.4f", r, got, f, at(f))
			}
		}
	}
}
