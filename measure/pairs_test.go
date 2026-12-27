// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// pairsOf is the live picture of sig over 2048 buckets of 64 samples.
// TRLC-LINKS: REQ-DSO-021
func pairsOf(sig func(i int) float64) []uint8 {
	const per = 64
	env := make([]uint8, 4096)
	for b := range 2048 {
		lo, hi := 255.0, 0.0
		for i := range per {
			v := math.Round(sig(b*per + i))
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
		env[2*b], env[2*b+1] = uint8(lo), uint8(hi)
	}
	return env
}

// Pairs stand for the signal when a period spans many buckets; of a signal
// faster than that, or a pulse inside a bucket, they are only its extremes.
// TRLC-LINKS: REQ-DSO-021
func TestPairsResolve(t *testing.T) {
	const n = 2048 * 64
	sine := func(periods, amp float64) func(int) float64 {
		return func(i int) float64 { return 128 + amp*math.Sin(2*math.Pi*periods*float64(i)/n) }
	}
	square := func(period, high int) func(int) float64 {
		return func(i int) float64 {
			if i%period < high {
				return 200
			}
			return 60
		}
	}
	for _, x := range []struct {
		name string
		sig  func(int) float64
		want bool
	}{
		{"a sine of 10 periods", sine(10, 80), true},
		{"a sine of 1000 periods", sine(1000, 80), false},
		{"a sine of a period in 5 buckets", sine(400, 80), false},
		{"a square of 20 periods", square(n/20, n/40), true},
		{"a square of 4000 periods", square(32, 16), false},
		{"pulses inside a bucket", square(n/10, 8), false},
		{"flat with a code of noise", func(i int) float64 { return 128 + float64(i%2) }, true},
	} {
		env := pairsOf(x.sig)
		if got := PairsResolve(env); got != x.want {
			t.Errorf("%s: %v, want %v", x.name, got, x.want)
		}
		f := &sample.Frame{Content: sample.PeakPairs, Traces: []sample.Trace{{Codes8: env, Valid: len(env)}, {Ch: 1, Codes8: pairsOf(sine(10, 80)), Valid: len(env)}}}
		if got := Resolves(f, 1, 0); got != x.want {
			t.Errorf("%s: the frame resolves %v, want %v", x.name, got, x.want)
		}
		f.Content = sample.RawFullRate
		if !Resolves(f, 0, 1) {
			t.Errorf("%s: samples do not resolve", x.name)
		}
	}
}
