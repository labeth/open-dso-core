// ENGMODEL-OWNER-UNIT: FU-DSO-SOUND

package sound

import (
	"math"
	"testing"
)

// Silence has no harmonics, and noise no hum.
// TRLC-LINKS: REQ-DSO-270
func TestSilenceAndNoiseHaveNoLines(t *testing.T) {
	for _, n := range []int{4096, 8192, 16384, 32768} {
		silent := AudioSpectrum(make([]float64, n), fsTest, n)
		for _, f0 := range []float64{0, 35, 440} {
			if r := Harmonics(silent, f0); r.OK || r.Hum.Found || !math.IsNaN(r.THDPct) {
				t.Errorf("silence, %d samples at %g Hz: %+v", n, f0, r)
			}
		}
		hums := 0
		for seed := range int64(20) {
			if FindHum(AudioSpectrum(gen(n, fsTest, func(float64) float64 { return 0 }, .1, seed), fsTest, n)).Found {
				hums++
			}
		}
		if hums > 1 {
			t.Errorf("noise, %d samples: hum in %d of 20", n, hums)
		}
	}
	// a real one is found in a long and in a short stretch
	for _, n := range []int{8192, 32768} {
		h := FindHum(AudioSpectrum(gen(n, fsTest, func(t float64) float64 { return sine(.1, 50, 0)(t) + sine(1, 1000, 0)(t) }, 1e-3, 7), fsTest, n))
		if !h.Found {
			t.Errorf("%d samples: no hum in a 50 Hz tone 20 dB down: %+v", n, h)
		}
	}
}

// A signal cut off at the low rail, code 6, is clipped; one that comes near the
// ends is not.
// TRLC-LINKS: REQ-DSO-266
func TestClipAtTheLowRail(t *testing.T) {
	codes := func(lo, hi int) []uint16 {
		q := make([]uint16, 1000)
		for i := range q {
			q[i] = uint16(lo) << 8
			if i%2 == 1 {
				q[i] = uint16(hi) << 8
			}
		}
		return q
	}
	for _, x := range []struct {
		lo, hi int
		want   bool
	}{{6, 128, true}, {0, 128, true}, {128, 253, true}, {8, 249, false}, {128, 128, false}} {
		if got := ClipCodes(codes(x.lo, x.hi)); got != x.want {
			t.Errorf("codes %d and %d: clipped %v", x.lo, x.hi, got)
		}
	}
	one := codes(100, 128)
	one[3] = 6 << 8 // a spike is not
	if ClipCodes(one) {
		t.Error("one sample at the rail: clipped")
	}
}

// A dead output has no RMS gain, and an input whose THD was not measured does
// not count as a clean one.
// TRLC-LINKS: REQ-DSO-271
func TestABWithoutAReadingSaysNone(t *testing.T) {
	tone := gen(16384, fsTest, sine(1, 700, 0), 1e-3, 1)
	if r := CompareAB(tone, make([]float64, len(tone)), fsTest, 700); !math.IsNaN(r.RMSGainDB) || !math.IsNaN(r.AddedPct) {
		t.Errorf("a dead output: %+v", r)
	}
	noise := gen(16384, fsTest, func(float64) float64 { return 0 }, .3, 2)
	if r := CompareAB(noise, tone, fsTest, 700); math.IsNaN(r.THDA) && !math.IsNaN(r.AddedPct) {
		t.Errorf("noise in, a tone out: added %g %%", r.AddedPct)
	}
}

// An attack faster than a block of the envelope is short, never negative.
// TRLC-LINKS: REQ-DSO-268
func TestAFastAttackIsNotNegative(t *testing.T) {
	env := []float64{0, 0, 0, 1, 1, 1, .8, .7, .7, .7, .7, .7, .7, .7, .7, .3, .1, 0, 0, 0}
	for _, on := range []float64{2.1, 2.5, 2.9} {
		if r := AnalyzeADSR(env, 1000, on/1000, -1); r.OK && (r.Attack1090 < 0 || r.Attack0100 < 0) {
			t.Errorf("gate at %g ms: attack %g s, %g s", on, r.Attack1090, r.Attack0100)
		}
	}
	if at := crossUp([]float64{1, 1}, 0, 2, .5); at != 0 {
		t.Errorf("above the level from the start: crossed at %g", at)
	}
}

// A high note is read as itself in the long window of a low one before it.
// TRLC-LINKS: REQ-DSO-267
func TestAHighNoteInALongWindow(t *testing.T) {
	for _, f := range []float64{27.5, 41.2, 1000, 3000, 3900, 4186, 4800} {
		for _, fn := range []func(float64) float64{sine(1, f, 0), square(1, f, fsTest)} {
			if p := DetectPitch(gen(65536, fsTest, fn, .003, 5), fsTest, DefaultPitchOpts); !p.OK || math.Abs(Cents(p.Hz, f)) > 5 {
				t.Errorf("%g Hz reads %g", f, p.Hz)
			}
		}
	}
}
