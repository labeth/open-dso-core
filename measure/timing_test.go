// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"math/rand"
	"testing"
)

// timingRecord is a record of per periods of spp samples, 120 codes high, from a
// chance phase, with noise codes rms: a sine, or a square of 36 % duty whose
// edges last 2 % of the period.
// TRLC-LINKS: REQ-DSO-017
func timingRecord(square bool, spp, per, noise float64, seed int64) []uint16 {
	r := rand.New(rand.NewSource(seed))
	from := r.Float64()
	sig := make([]uint16, int(spp*per))
	for i := range sig {
		x := float64(i)/spp + from
		x -= math.Floor(x)
		v := 60 * math.Sin(2*math.Pi*x)
		switch {
		case square && x < .02:
			v = -60 + 120*x/.02
		case square:
			v = max(-60, min(60, 60-120*(x-.36)/.02))
		}
		sig[i] = uint16(math.Round((128+v+noise*r.NormFloat64())*16) * 16)
	}
	return sig
}

// A sine's frequency and duty are right whatever its samples a period, its
// phase and the periods the record holds, and a tenth as noisy as the crossing
// between two samples was; a square's are too.
// TRLC-LINKS: REQ-DSO-017
func TestTimingOfNoisySignals(t *testing.T) {
	const f0, seeds = 100e3, 30
	for _, c := range []struct {
		square           bool
		spp, per, noise  float64
		mean, worst, dty float64 // the most the frequency is off, on average and once (ppm), and the duty (%)
	}{
		{false, 8.13, 50.2, 0, 20, 100, .1},
		{false, 100.37, 5.37, 0, 10, 50, .1},
		{false, 100.37, 50.2, .3, 20, 100, .1},
		{false, 1000.7, 4, .3, 40, 250, .1},
		{false, 1000.7, 5.37, .3, 40, 200, .1},
		{false, 5000, 4, 0, 1, 1, .01},
		{false, 5000, 4, .3, 25, 150, .1},
		{false, 5000, 4, 1, 80, 450, .1},
		{false, 5000, 20.6, 1, 20, 100, .1},
		{false, 10000.3, 5.37, .3, 25, 100, .1},
		{true, 100.37, 5.37, .3, 10, 80, .05},
		{true, 1000.7, 4, .3, 10, 80, .05},
		{true, 5000, 5.37, .3, 10, 80, .05},
		{true, 10000.3, 4, .3, 10, 80, .05},
	} {
		duty, rise := 50., 0.
		if c.square {
			duty, rise = 36, .8*.02/f0
		}
		var sum, worst, sumDuty float64
		for seed := range int64(seeds) {
			m := ComputeQ8(timingRecord(c.square, c.spp, c.per, c.noise, seed), 1, 0, 1/(c.spp*f0))
			if !m.HasTiming {
				t.Fatalf("%+v: no timing", c)
			}
			off := (m.Freq/f0 - 1) * 1e6
			sum, worst, sumDuty = sum+off, max(worst, math.Abs(off)), sumDuty+m.Duty
			if rise > 0 && c.spp > 500 && math.Abs(m.RiseS/rise-1) > .03 {
				t.Errorf("%+v: rise %g s, want %g", c, m.RiseS, rise)
			}
		}
		if mean := sum / seeds; math.Abs(mean) > c.mean || worst > c.worst {
			t.Errorf("%+v: the frequency is %.1f ppm off on average, %.1f at worst", c, mean, worst)
		}
		if d := sumDuty / seeds; math.Abs(d-duty) > c.dty {
			t.Errorf("%+v: duty %.3f %%, want %g", c, d, duty)
		}
	}
}
