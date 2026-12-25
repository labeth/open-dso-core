// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// White noise of one code comes out of the average of N at 1/sqrt(N) once N
// captures are in, at 1/sqrt(2N-1) in the running average after them, and out of
// a boxcar of L points at 1/sqrt(L); an edge that comes at a random fraction of
// a sample stays as steep as a line between two samples can be.
// TRLC-LINKS: REQ-DSO-012
func TestTheModesTakeWhiteNoiseByTheirFactor(t *testing.T) {
	const n, edge = 20000, 10000
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404: noise, no secret
	frame := func(frac, step, noise float64) *sample.Frame {
		q, codes := make([]uint16, n), make([]uint8, n)
		for i := range q {
			v := 100 + noise*rng.NormFloat64()
			if x := float64(i) - edge - frac; x >= 1 {
				v += step
			} else if x > 0 {
				v += step * x
			}
			q[i] = uint16(math.Round(v * 256))
			codes[i] = uint8(math.Round(v))
		}
		fm := sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128}
		return &sample.Frame{
			Content: sample.RawDecimated, SampleS: 1e-6, WinPoints: n, TriggerAt: edge + frac,
			Traces: []sample.Trace{{Format: fm, Valid: n, Codes8: codes, Precision: q, PrecisionFrac: 8}},
		}
	}
	std := func(f *sample.Frame) float64 {
		var sum, sq float64
		p := f.Precision(0)[100 : edge-100]
		for _, v := range p {
			x := float64(v) / 256
			sum, sq = sum+x, sq+x*x
		}
		m := sum / float64(len(p))
		return math.Sqrt(sq/float64(len(p)) - m*m)
	}
	near := func(what string, got, want float64) {
		t.Helper()
		t.Logf("%s: %.4f codes, expected %.4f", what, got, want)
		if math.Abs(got/want-1) > .06 {
			t.Errorf("%s: %.4f codes, want %.4f", what, got, want)
		}
	}
	near("one capture", std(frame(0, 0, 1)), 1)
	var f *sample.Frame
	avg := average{n: 16}
	for i := range 200 {
		f = frame(0, 0, 1)
		avg.add(f)
		if i == 15 {
			near("16 captures averaged", std(f), 1/math.Sqrt(16))
		}
	}
	near("the running average of 16", std(f), 1/math.Sqrt(31))
	for _, l := range []int{15, 63} {
		f = frame(0, 0, 1)
		Eres(f, l)
		near("a boxcar", std(f), 1/math.Sqrt(float64(l)))
	}
	avg = average{n: 16}
	for range 100 {
		f = frame(rng.Float64()-.5, 100, 0)
		avg.add(f)
	}
	between := 0
	for _, v := range f.Precision(0)[edge-20 : edge+20] {
		if x := float64(v) / 256; x > 101 && x < 199 {
			between++
		}
	}
	t.Logf("samples on the averaged edge: %d", between)
	if between > 3 {
		t.Errorf("the averaged edge takes %d samples, a single one's at most 2", between)
	}
}
