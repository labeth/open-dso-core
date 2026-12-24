// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// Every format a profile can state clips where its own range ends and not
// four view codes inside it, each end told apart.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-1003
func TestClipEndsInEveryFormat(t *testing.T) {
	for name, fm := range map[string]sample.CodeFormat{
		"8 bits":                      sample.Format8,
		"8 bits, short of the view":   {Bits: 8, Storage: sample.U8, Min: 16, Max: 235, Mid: 128},
		"8 bits and a fraction":       {Bits: 8, Storage: sample.U16, Frac: 8, Max: 0xFFFF, Mid: 0x8000},
		"10 bits, right aligned":      {Bits: 10, Storage: sample.U16, Max: 1023, Mid: 512},
		"12 bits, right aligned":      {Bits: 12, Storage: sample.U16, Min: 0x080, Max: 0xF7F, Mid: 0x800},
		"12 bits, left aligned":       {Bits: 12, Storage: sample.U16, Shift: 4, Min: 0x0800, Max: 0xF7F0, Mid: 0x8000},
		"12 bits and a fraction":      {Bits: 12, Storage: sample.U16, Frac: 4, Min: 0x0800, Max: 0xF7F0, Mid: 0x8000},
		"14 bits":                     {Bits: 14, Storage: sample.U16, Max: 0x3FFF, Mid: 0x2000},
		"16 bits, mid off the middle": {Bits: 16, Storage: sample.U16, Min: 0x1000, Max: 0xE000, Mid: 0x7000},
	} {
		if err := fm.Validate(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// 10 view codes of this format's words: well past the 8-bit
		// calibration's 6 and 253, short of the rail
		in := uint32(10 * fm.Unit8())
		if fm.Unit8() < 1 {
			in = 10
		}
		for _, c := range []struct {
			lo, hi    uint32
			low, high bool
		}{
			{fm.Min, fm.Mid, true, false},
			{fm.Mid, fm.Max, false, true},
			{fm.Min, fm.Max, true, true},
			{fm.Min + in, fm.Max - in, false, false},
		} {
			sig := make([]uint8, 1000)
			for i := range sig {
				w := c.lo
				if i%200 < 100 {
					w = c.hi
				}
				sig[i] = fm.Code8(w)
			}
			if low, high := ClipEnds(sig, fm); low != c.low || high != c.high {
				t.Errorf("%s: words %d and %d (codes %d and %d) clip low %v high %v, want %v %v",
					name, c.lo, c.hi, fm.Code8(c.lo), fm.Code8(c.hi), low, high, c.low, c.high)
			}
		}
	}
}

// A trace that comes near the converter's end, or lies on the screen's edge short
// of it, is not clipped: on the words, on their 8-bit view, and on an 8-bit
// converter whose screen ends inside its range.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-1003
func TestNearTheEndIsNotClipped(t *testing.T) {
	wide := sample.CodeFormat{Bits: 12, Storage: sample.U16, Shift: 4, Min: 0x0800, Max: 0xF7F0, Mid: 0x8000}
	for _, c := range []struct {
		lo, hi    uint16
		low, high bool
	}{
		{0x0800, 0x8000, true, false}, {0x0810, 0x8000, false, false}, {0x8000, 0xF7F0, false, true}, {0x8000, 0xF7E0, false, false},
	} {
		w := make([]uint16, 1000)
		for i := range w {
			w[i] = c.lo
			if i%200 < 100 {
				w[i] = c.hi
			}
		}
		f := &sample.Frame{Traces: []sample.Trace{{Format: wide, Codes16: w, Valid: len(w), CodesPerDiv: 7680}}}
		for name, g := range map[string]*sample.Frame{"the words": f, "their view": sample.View8Frame(f)} {
			if low, high := TraceClips(&g.Traces[0], len(w)); low != c.low || high != c.high {
				t.Errorf("%s, %#x to %#x: clips low %v high %v", name, c.lo, c.hi, low, high)
			}
		}
	}
	// the small scopes': 8 divisions of 25 codes are 28 to 228
	sig := make([]uint8, 1000)
	for i := range sig {
		sig[i] = 28
		if i%200 < 100 {
			sig[i] = 228
		}
	}
	if low, high := TraceClips(&sample.Trace{Format: sample.Format8, Codes8: sig, Valid: len(sig)}, len(sig)); low || high {
		t.Error("a trace on the screen's first and last row reads as clipped")
	}
}

// A sine cut at its top reads its own period and another duty: what clipping
// leaves of a record's figures, measured.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func TestWhatClippingLeaves(t *testing.T) {
	cut := func(top float64) *Result {
		sig := make([]uint8, 4000)
		for i := range sig {
			sig[i] = uint8(128 + min(top, 160*math.Sin(2*math.Pi*float64(i)/1000)*.7))
		}
		return Compute(sig, .01, 0, 1e-6)
	}
	whole, r := cut(200), cut(60)
	if math.Abs(r.Freq/whole.Freq-1) > .001 || math.Abs(r.Period/whole.Period-1) > .001 {
		t.Errorf("the period changed: %g Hz, whole %g", r.Freq, whole.Freq)
	}
	if math.Abs(r.Duty-whole.Duty) < 1 || math.Abs(r.PosWidthS/whole.PosWidthS-1) < .02 {
		t.Errorf("cut, the duty is %g and the width %g; whole %g and %g: they would be worth showing", r.Duty, r.PosWidthS, whole.Duty, whole.PosWidthS)
	}
	if r.Vpp >= whole.Vpp || r.VrmsAC >= whole.VrmsAC || r.Vmean >= whole.Vmean {
		t.Errorf("cut, Vpp %g, AC RMS %g, mean %g are not under the whole's", r.Vpp, r.VrmsAC, r.Vmean)
	}
}

// A clipped record's figures are bounds, by the end it stands at; turned
// over, the ends change places.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func TestBoundOf(t *testing.T) {
	r := (&Result{Vpp: 1.6, RiseLimS: 2e-9}).WithClip(false, true)
	for id, want := range map[string]Bound{
		"pkpk": AtLeast, "max": AtLeast, "min": Exact, "base": Exact, "mean": AtLeast, "rms": NoValue,
		"rise": NoValue, "freq": Exact, "period": Exact, "duty": NoValue, "pwid": NoValue, "nwid": NoValue,
	} {
		b, why := r.BoundOf(id)
		if b != want || (why == WhyClipped) != (want != Exact) {
			t.Errorf("clipped high, %s: %v %q, want %v", id, b, why, want)
		}
	}
	i := r.Inverted()
	if b, _ := i.BoundOf("min"); b != AtMost {
		t.Errorf("inverted, min: %v", b)
	}
	if b, _ := i.BoundOf("max"); b != Exact {
		t.Errorf("inverted, max: %v", b)
	}
	if b, why := (&Result{RiseLimS: 2e-9}).BoundOf("rise"); b != AtMost || why != WhyTooFast {
		t.Errorf("a coarse rise: %v %q", b, why)
	}
	if b, _ := (&Result{}).WithClip(true, true).BoundOf("mean"); b != NoValue {
		t.Errorf("clipped at both ends, mean: %v", b)
	}
}

// An edge between two samples took less than the interval between them.
// TRLC-LINKS: REQ-DSO-017
func TestACoarseEdgeHasALimit(t *testing.T) {
	sig := make([]uint8, 1000)
	for i := range sig {
		sig[i] = 40
		if i%100 < 50 {
			sig[i] = 200
		}
	}
	r := Compute(sig, .01, 0, 1e-9)
	if !r.RiseCoarse || r.RiseLimS != 1e-9 || r.FallLimS != 1e-9 || r.RiseS > r.RiseLimS {
		t.Errorf("rise %g under %g, fall under %g", r.RiseS, r.RiseLimS, r.FallLimS)
	}
}
