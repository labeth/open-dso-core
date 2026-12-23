// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"testing"
)

// burst is bursts of n clock periods of period samples, high of them high,
// with gap samples idle at the idle level after each.
// TRLC-LINKS: REQ-DSO-017
func burst(bursts, n, period, high, gap int, idleHigh bool) []uint8 {
	level := func(h bool) uint8 {
		if h {
			return 200
		}
		return 60
	}
	var out []uint8
	for range bursts {
		for i := range n * period {
			out = append(out, level(i%period < high != idleHigh))
		}
		for range gap {
			out = append(out, level(idleHigh))
		}
	}
	return out
}

// Period, both widths and duty are one family: on a burst clock too, whose
// idle gaps are no part of a cycle, the widths make the period and the duty
// is the high one's share.
// TRLC-LINKS: REQ-DSO-017
func TestBurstWidthsMakeThePeriod(t *testing.T) {
	const dt = 1e-8
	for name, sig := range map[string][]uint8{
		"steady": burst(1, 50, 500, 200, 0, false), "bursts idle low": burst(3, 32, 500, 200, 20000, false),
		"bursts idle high": burst(3, 32, 500, 300, 20000, true), "two clocks a burst": burst(8, 3, 500, 200, 3000, false),
	} {
		r := Compute(sig, .01, 0, dt)
		if !r.HasTiming || math.Abs(r.Period-5e-6) > dt || math.Abs(r.PosWidthS-2e-6) > dt || math.Abs(r.NegWidthS-3e-6) > dt {
			t.Errorf("%s: period %g, +width %g, -width %g; want 5, 2 and 3 us", name, r.Period, r.PosWidthS, r.NegWidthS)
		}
		if math.Abs(r.PosWidthS+r.NegWidthS-r.Period) > 1e-12 || math.Abs(r.Duty-100*r.PosWidthS/r.Period) > 1e-9 {
			t.Errorf("%s: widths %g + %g, period %g, duty %g contradict", name, r.PosWidthS, r.NegWidthS, r.Period, r.Duty)
		}
	}
	// one pulse is no cycle: its width stands alone
	if r := Compute(append(make([]uint8, 1000), burst(1, 1, 500, 200, 1000, false)...), .01, 0, dt); r.HasTiming || math.Abs(r.PosWidthS-2e-6) > dt {
		t.Errorf("a lone pulse: timing %v, +width %g", r.HasTiming, r.PosWidthS)
	}
}

// A mean that is only what floating point left of code less offset is 0.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func TestResidueLevelsAreZero(t *testing.T) {
	for _, vpc := range []float64{.008, .0004, .04, .1 / 3} {
		for code := 1; code < 255; code++ {
			sig := make([]uint8, 300)
			for i := range sig {
				sig[i] = uint8(code)
			}
			off := float64(code)*vpc - 128*vpc
			for _, r := range []*Result{Compute(sig, vpc, off, 1e-9), Compute(sig, vpc, off, 1e-9).Inverted()} {
				for _, v := range []float64{r.Vmean, r.Vmax, r.Vmin, r.Vrms, r.Vtop, r.Vbase} {
					if v != 0 {
						t.Fatalf("code %d at %g V a code less its own level reads %g", code, vpc, v)
					}
				}
			}
		}
	}
}
