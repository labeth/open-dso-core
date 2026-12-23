// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"
)

// A peak below the resolution bandwidth is no harmonic of anything, and none
// is counted from it: the largest one above it is H1.
// TRLC-LINKS: REQ-DSO-216
func TestHarmonicsStartAboveTheResolution(t *testing.T) {
	ps := []Peak{{Bin: 1, Freq: 992, DB: -5}, {Bin: 100, Freq: 200e3, DB: -12}, {Bin: 300, Freq: 600e3, DB: -22}}
	th := resolvedHarmonics(ps, 2860)
	if th.Fund != 1 || th.F0 != 200e3 || math.IsNaN(th.Pct) {
		t.Fatalf("fundamental %d at %g Hz, THD %g", th.Fund, th.F0, th.Pct)
	}
	for i, want := range []string{belowRBW, "H1", "H3"} {
		if got := harmName(ps[i], 2860); got != want {
			t.Errorf("%g Hz named %q, want %q", ps[i].Freq, got, want)
		}
	}
	if th := resolvedHarmonics(ps[:1], 2860); th.Fund != -1 || !math.IsNaN(th.Pct) || ps[0].Harm != 0 {
		t.Errorf("nothing above the resolution: %+v, harmonic %d", th, ps[0].Harm)
	}
}
