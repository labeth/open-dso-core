// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"regexp"
	"strings"
	"testing"
)

// Whatever floating point leaves of nothing reads 0, without a sign and in
// the scale's unit or the bare one, in every reading's formatter: a mean of
// -2.2e-16 V read "-0.000222 pV".
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func TestResidueReadsZero(t *testing.T) {
	g := readGrid{stepV: .2 / 25 / 256, stepS: 50e-12, vdiv: .2, tdiv: 50e-6}
	zero := regexp.MustCompile(`^0(\.0+)?( ?[munµp]?(V|s|Hz)| ?%)$`)
	for _, v := range []float64{1e-16, 2.22e-16, 5e-17, 1e-15, 1e-19, 3e-13} {
		for _, v := range []float64{v, -v} {
			for p := range measParams {
				for _, got := range []string{fmtMeas(p, v, g), qtyMeas(p, v, g)} {
					if !zero.MatchString(got) {
						t.Errorf("%s of %g reads %q", measParams[p].id, v, got)
					}
				}
			}
			for _, unit := range []string{"V", "s", "Hz"} {
				for name, got := range map[string]string{
					"si": si(v, unit), "sgnSI": sgnSI(v, unit), "qty": qty(v, unit, 3), "sgnQty": sgnQty(v, unit, 3), "si5": si5(v, unit),
				} {
					if !zero.MatchString(got) {
						t.Errorf("%s(%g, %s) = %q", name, v, unit, got)
					}
				}
			}
		}
	}
	mean, period := measIndex("mean"), measIndex("period")
	for _, w := range []struct{ got, want string }{
		{qtyMeas(mean, 0, g), "0.00 mV"},
		{fmtMeas(mean, -1e-16, g), "0mV"},
		{qtyMeas(period, 1e-13, g), "0.00 µs"},
		{qtyMeas(mean, 1e-5, g), "0.00 mV"},
		{qtyMeas(mean, -5e-4, g), "−500 µV"},
		{qtyMeas(mean, .2, g), "200 mV"},
		{qtyMeas(mean, 0, readGrid{vdiv: 1, stepV: 1. / 25 / 256}), "0.00 V"},
		{qtyMeas(mean, math.NaN(), g), "—"},
	} {
		if w.got != w.want {
			t.Errorf("%q, want %q", w.got, w.want)
		}
	}
	// the smallest prefix a reading can have at a scale: half of what it resolves
	for _, vd := range []float64{2e-3, 50e-3, .2, 1, 10} {
		g := readGrid{stepV: vd / 25 / 256, vdiv: vd}
		if got := qtyMeas(mean, g.stepV*.6, g); strings.Contains(got, "pV") || strings.Contains(got, "nV") && vd >= 20e-3 {
			t.Errorf("%g V/div: the least reading is %q", vd, got)
		}
	}
}
