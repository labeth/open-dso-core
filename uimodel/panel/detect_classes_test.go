// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// sweepClass is traffic the catalog's one message a bus does not hold: its waves
// and the names it may have (none: it is no bus).
type sweepClass struct {
	name  string
	waves []*edgeWave
	own   []string
}

// pausedSPI is SPI of the given clock, mode 0, sending the byte data and pausing
// for pause.
// TRLC-LINKS: REQ-DSO-214
func pausedSPI(clock, pause float64, data int) []*edgeWave {
	half := .5 / clock
	var clk, mosi bitLine
	clk.to(0, 0)
	mosi.to(0, 0)
	at := pause
	for _, v := range msbFirst(data, 8) {
		mosi.to(at, v)
		clk.to(at+half, 1)
		at += 2 * half
		clk.to(at, 0)
	}
	mosi.to(at, 0)
	at += half
	return []*edgeWave{clk.wave(at), mosi.wave(at)}
}

// squares is a square of f and one of n times f, in step.
// TRLC-LINKS: REQ-DSO-214
func squares(f float64, n int) []*edgeWave {
	var slow, fast bitLine
	half := .5 / f
	slow.to(0, 1)
	slow.to(half, 0)
	for k := range n {
		fast.to(float64(2*k)*half/float64(n), 1)
		fast.to(float64(2*k+1)*half/float64(n), 0)
	}
	return []*edgeWave{slow.wave(2 * half), fast.wave(2 * half)}
}

// The sweep over traffic that was named wrong or not at all: no look at it, on
// any scope at any timebase, gives a name that the search takes and that is not
// its own, and a bus among them is named somewhere.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223
func TestDetectionSweepOfTrafficClasses(t *testing.T) {
	const places = 3
	classes := []sweepClass{
		{"I2C without a pause", repeatedI2C(200e3, 2e-6), []string{"i2c"}},
		{"I2C 4 us apart", repeatedI2C(200e3, 4e-6), []string{"i2c"}},
		{"I2C 400 kHz without a pause", repeatedI2C(400e3, 1.3e-6), []string{"i2c"}},
	}
	for _, data := range []int{0x55, 0xaa} {
		for _, clock := range []float64{200e3, 1e6} {
			classes = append(classes, sweepClass{fmt.Sprintf("SPI %.0f kHz of %#x", clock/1e3, data), pausedSPI(clock, 20/clock, data), []string{"spi"}})
		}
	}
	for _, n := range []int{1, 2, 3, 4, 8, 9, 10, 16, 20} {
		classes = append(classes, sweepClass{fmt.Sprintf("squares of 50 kHz and %d times it", n), squares(50e3, n), nil})
	}
	for _, c := range classes {
		t.Run(c.name, func(t *testing.T) {
			for _, sc := range sweepScopes {
				named := 0
				for _, div := range sweepTdivs {
					for place := range places {
						r := rand.New(rand.NewPCG(uint64(place), math.Float64bits(div)))
						l := busLook(sc, div, c.waves, "", r)
						own := false
						for _, name := range c.own {
							own = own || l.res.Proto == name
						}
						switch {
						case !l.found || !stands(l) && !own:
						case own:
							named++
						case weakFind(l.res):
						default:
							t.Errorf("%s at %s/div, place %d: named %q, %s of a feature (%s)", sc.name, si(div, "s"), place, l.res.Proto, si(featureOf(l), "s"), l.res.Src)
						}
					}
				}
				if len(c.own) > 0 && named == 0 {
					t.Errorf("%s: named at no timebase", sc.name)
				}
			}
		})
	}
}

// featureOf is the shortest feature of the bus look l named, in seconds.
// TRLC-LINKS: REQ-DSO-214
func featureOf(l look) float64 { return l.res.SPB * l.sampleS }
