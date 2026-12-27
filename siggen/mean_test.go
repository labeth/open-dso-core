package siggen

import (
	"math"
	"testing"
)

// The mean over an interval is that of the signal's values in it, whatever the
// waveform, however many edges the interval holds, and of the clipped values
// where the converter's range ends.
// TRLC-LINKS: REQ-DSO-298
func TestMeansAreTheSignalsOwn(t *testing.T) {
	for _, spec := range []string{
		"i2c.scl,200000,3.3,1.65,addr=0x24,data=55aa0ff0,idle=0", "square,1000,3,1.5", "square,1000,3,1.5,inv=1",
		"pulse,1000,3,1.5,width=1e-4", "sine,900,2,0", "triangle,700,2,0.3", "square,1000,3,1.5,glitch=3:5e-5:-1", "dc,0,0,1.2",
	} {
		s, err := Parse(spec)
		if err != nil {
			t.Fatal(err)
		}
		for _, hi := range []float64{10, 1} {
			const t0, dt, fine = 1.234e-3, 37e-6, 4000
			got := make([]float64, 50)
			s.Means(got, t0, dt, 1, -10, hi)
			for i, g := range got {
				want := 0.0
				for k := range fine {
					want += min(s.V(t0+(float64(i)+(float64(k)+0.5)/fine)*dt), hi) / fine
				}
				if math.Abs(g-want) > 0.02 {
					// a sampled waveform's edge falls between two of its points
					if s.steps() || math.Abs(g-want) > s.Vpp/meanPoints {
						t.Errorf("%s to %g V, interval %d: mean %.3f, want %.3f", spec, hi, i, g, want)
						break
					}
				}
			}
		}
	}
}
