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
	th := resolvedHarmonics(ps, 2860, 2000)
	if th.Fund != 1 || th.F0 != 200e3 || math.IsNaN(th.Pct) {
		t.Fatalf("fundamental %d at %g Hz, THD %g", th.Fund, th.F0, th.Pct)
	}
	for i, want := range []string{belowRBW, "H1", "H3"} {
		if got := harmName(ps[i], 2860); got != want {
			t.Errorf("%g Hz named %q, want %q", ps[i].Freq, got, want)
		}
	}
	if th := resolvedHarmonics(ps[:1], 2860, 2000); th.Fund != -1 || !math.IsNaN(th.Pct) || ps[0].Harm != 0 {
		t.Errorf("nothing above the resolution: %+v, harmonic %d", th, ps[0].Harm)
	}
}

// The lobes of a burst are no harmonics: these peaks of a 200 kHz SPI bus at
// 50 us/div read "H1", "", "H3", "" and "H4" of their second, the places
// within 1.5 bins of a multiple of 5.9 bins being half of all. A square wave
// as low keeps its harmonics, and a tone among a high one's does not take
// them.
// TRLC-LINKS: REQ-DSO-216
func TestLobesOfABurstAreNoHarmonics(t *testing.T) {
	const bin = 1953.
	peak := func(hz, db float64) Peak { return Peak{Bin: int(hz/bin + .5), Freq: hz, DB: db} }
	burst := []Peak{peak(993, -3.49), peak(11.6e3, -4.19), peak(28.9e3, -12.03), peak(33.9e3, -12.43), peak(39.4e3, -16.01), peak(44.5e3, -17)}
	if th := resolvedHarmonics(burst, 2860, bin); th.Fund != -1 || !math.IsNaN(th.Pct) {
		t.Errorf("the burst has a fundamental: %+v", th)
	}
	for _, p := range burst {
		if p.Harm != 0 {
			t.Errorf("%g Hz is H%d", p.Freq, p.Harm)
		}
	}
	square := []Peak{peak(11.7e3, 0), peak(35.1e3, -9.5), peak(58.6e3, -14)}
	if th := resolvedHarmonics(square, 2860, bin); th.Fund != 0 || square[1].Harm != 3 || square[2].Harm != 5 {
		t.Errorf("a square wave: %+v, %+v", th, square)
	}
	tones := []Peak{peak(200e3, 0), peak(270e3, -3), peak(400e3, -20)}
	if th := resolvedHarmonics(tones, 2860, bin); th.Fund != 0 || tones[1].Harm != 0 || tones[2].Harm != 2 {
		t.Errorf("a tone beside a harmonic one: %+v, %+v", th, tones)
	}
}
