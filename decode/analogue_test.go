// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math"
	"math/rand/v2"
	"testing"
)

// A sine, a triangle and noise are no digital line, however many cycles the
// record holds and from wherever it starts; a logic line, a bipolar one and a
// fast clock the front end rounds are.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAnalogueLinesAreToldFromDigital(t *testing.T) {
	const n = 8192
	r := rand.New(rand.NewPCG(1, 2))
	codes := func(at func(i int) float64) []uint8 {
		c := make([]uint8, n)
		for i := range c {
			c[i] = uint8(max(0, min(255, math.Round(65+125*at(i)+r.NormFloat64()))))
		}
		return c
	}
	of := func(c []uint8, sampleS float64) bool { s := sliceChannel(c, 0, false); return s.analogue(sampleS) }
	missed := map[string]int{}
	for range 1000 {
		cycles, ph := math.Exp(r.Float64()*math.Log(300)), r.Float64()
		turn := func(i int) float64 { _, f := math.Modf(ph + cycles*float64(i)/n); return f }
		for name, at := range map[string]func(int) float64{
			"sine":     func(i int) float64 { return 0.5 + 0.5*math.Sin(2*math.Pi*turn(i)) },
			"triangle": func(i int) float64 { return math.Abs(2*turn(i) - 1) },
			"noise":    func(int) float64 { return 0.5 + r.NormFloat64()/6 },
		} {
			c := codes(at)
			if s := sliceChannel(c, 0, false); s.ok && len(s.edges) >= 2 && !s.analogue(200e-9) {
				missed[name]++
			}
		}
		square := func(i int) float64 { return float64(b2i(turn(i) < 0.5)) }
		bipolar := func(i int) float64 { return []float64{0.5, 1, 0.5, 0}[int(4*turn(i))] }
		if of(codes(square), 200e-9) {
			missed["square"]++
		}
		if of(codes(bipolar), 200e-9) {
			missed["bipolar"]++
		}
	}
	if len(missed) > 0 {
		t.Errorf("told wrong, of 1000 each: %v", missed)
	}
	// 25 MHz at 500 MS/s, its edges 12 ns: near a sine, and a clock
	clock := func(i int) float64 { return max(0, min(1, 0.5+(10/6.0)*math.Sin(2*math.Pi*float64(i)/20)/2)) }
	if of(codes(clock), 2e-9) {
		t.Error("a 25 MHz clock at 2 ns a sample is a digital line")
	}
}
