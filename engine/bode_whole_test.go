// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"testing"
)

// The phase is between the traces as they are shown: with one of the two inverted
// a plain wire is 180 degrees, with both or none 0. The sweep so far turns with it.
// TRLC-LINKS: REQ-DSO-066
func TestBodeFollowsInvert(t *testing.T) {
	inv := [4]bool{}
	b := NewBode()
	b.SetBodeMode(true, 2, 3)
	b.Inverted = func(ch int) bool { return inv[ch] }
	b.Frame(sineFrame(4000, 200, 80, 80, 0), nil, false) // another frequency, before
	for _, x := range []struct {
		ref, dut bool
		want     float64
	}{{false, false, 0}, {false, true, 180}, {true, true, 0}, {true, false, 180}} {
		inv[2], inv[3] = x.ref, x.dut
		b.Frame(sineFrame(4000, 100, 80, 80, 0), nil, false)
		pts := b.BodePoints()
		if len(pts) != 2 {
			t.Fatalf("%d points", len(pts))
		}
		for _, p := range pts {
			if math.Abs(math.Abs(p.PhaseDeg)-x.want) > .5 || math.Abs(p.GainDB) > .01 {
				t.Errorf("inverted %v and %v: %.2f degrees, %.2f dB at %g Hz, want %g", x.ref, x.dut, p.PhaseDeg, p.GainDB, p.FreqHz, x.want)
			}
		}
	}
}

// 4.25 cycles on the screen, a DUT of gain 1 that is 45 (or 90) degrees late: within
// 0.05 dB and 0.2 degrees, whatever part of a cycle is left over.
// TRLC-LINKS: REQ-DSO-066
func TestBodeOfWholeCycles(t *testing.T) {
	const n = 8000
	for _, cycles := range []float64{4.25, 4.5, 4.75, 5.1, 7.3} {
		for _, late := range []float64{45, 90} {
			period := n / cycles
			b := NewBode()
			b.SetBodeMode(true, 2, 3)
			b.Frame(sineFrame(n, period, 100, 100, late/360*period), nil, false)
			pts := b.BodePoints()
			if len(pts) != 1 {
				t.Fatalf("%g cycles: no point", cycles)
			}
			if p := pts[0]; math.Abs(p.GainDB) > .05 || math.Abs(p.PhaseDeg+late) > .2 {
				t.Errorf("%g cycles, %g late: %.3f dB, %.2f degrees", cycles, late, p.GainDB, p.PhaseDeg)
			}
		}
	}
}
