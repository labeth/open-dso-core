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

// One short message of a fast SPI bus, its lines rounded by the front end, is
// named: its clock rests before and after it, as no sine does. The same clock
// running through is a sine beside a line, on as few of its edges.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAShortFastSPIMessageIsNamed(t *testing.T) {
	const half, looks = 10, 40 // 50 MHz at 1 GS/s
	r := rand.New(rand.NewPCG(5, 8))
	round := func(level []float64) []uint8 { // one pole, 0.2 of a bit
		c, v := make([]uint8, len(level)), level[0]
		for i := range c {
			v += (level[i] - v) * (1 - math.Exp(-1/(0.2*2*half)))
			c[i] = uint8(math.Round(65 + 125*v + r.NormFloat64()))
		}
		return c
	}
	for _, bytes := range []int{4, 6, 8, 12} {
		for _, rest := range []int{40, 100} {
			named, sine := 0, 0
			for range looks {
				burst := 16 * bytes * half
				clk, data := make([]float64, burst+2*rest), make([]float64, burst+2*rest)
				for i := range burst {
					if i%(2*half) == 0 && r.IntN(2) == 1 {
						for j := range 2 * half {
							data[rest+i+j] = 1
						}
					}
					clk[rest+i] = float64(i / half % 2)
				}
				if res, _ := AutodetectFast(round(clk), round(data), 1e-9, "hex"); res.Proto == protoSPI {
					named++
				}
				for i := range clk {
					clk[i] = 0.5 - 0.5*math.Cos(math.Pi*float64(i-rest)/half)
				}
				if res, _ := AutodetectFast(round(clk), round(data), 1e-9, "hex"); res.Proto == protoSPI {
					sine++
				}
			}
			if named < looks*8/10 {
				t.Errorf("%d bytes, the clock at rest for %d samples: %d of %d named SPI", bytes, rest, named, looks)
			}
			if bytes <= 6 && sine > 0 { // under sineEdges edges
				t.Errorf("%d bytes beside a sine: %d of %d named SPI", bytes, sine, looks)
			}
		}
	}
}
