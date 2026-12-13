package framecalc

import (
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// thinFrame is a two-channel record of n 8-bit samples, win a screen,
// C1 a ramp and C2 a line toggling every sample.
func thinFrame(n, win int) *sample.Frame {
	c1, c2 := make([]uint8, n), make([]uint8, n)
	for i := range n {
		c1[i] = uint8(i / 64 % 256)
		c2[i] = uint8(40 + 160*(i%2))
	}
	return &sample.Frame{
		Traces: []sample.Trace{
			{Ch: 0, Format: sample.Format8, Codes8: c1, Valid: n},
			{Ch: 1, Format: sample.Format8, Codes8: c2, Valid: n},
		},
		Content: sample.RawDecimated, SampleS: 1e-6, AcqDecim: 512, Depth: n, WinPoints: win, TriggerAt: float64(n / 2),
	}
}

// A record deeper than asked for is cut to means: the screen keeps at
// least the samples asked for, the sample time and the trigger index
// follow, and a line faster than the thinned interval reads as its mean.
// TRLC-LINKS: REQ-DSO-214
func TestThinMeansToTheSamplesAsked(t *testing.T) {
	f := thinFrame(390000, 260000)
	v := Thin(f, 8192)
	k := 260000 / 8192 // 31
	if v == f || v.WinPoints != 260000/k || v.WinPoints < 8192 || v.Len() != 390000/k {
		t.Fatalf("thinned to %d a screen, %d in all; want %d and %d", v.WinPoints, v.Len(), 260000/k, 390000/k)
	}
	if v.SampleS != 1e-6*float64(k) || v.AcqDecim != 512*k || v.TriggerAt != float64(390000/2)/float64(k) {
		t.Fatalf("sample %g decim %d trigger %g", v.SampleS, v.AcqDecim, v.TriggerAt)
	}
	// C2 toggles 40/200: a mean of 31 samples is 117 or 123, never a rail
	for i, c := range v.Codes8(1) {
		if c < 110 || c > 130 {
			t.Fatalf("C2 sample %d is %d, not the toggling line's mean", i, c)
		}
	}
	if c := v.Codes8(0); c[0] != 0 || c[len(c)-1] == 0 {
		t.Fatalf("C1's ramp lost: %d .. %d", c[0], c[len(c)-1])
	}
	if f.Len() != 390000 || f.SampleS != 1e-6 {
		t.Fatal("Thin changed the frame it was given")
	}
}

// A record within twice the samples asked for, an envelope, or no ask
// is read as it is.
// TRLC-LINKS: REQ-DSO-214
func TestThinKeepsWhatNeedsNoThinning(t *testing.T) {
	f := thinFrame(20000, 16000)
	if Thin(f, 8192) != f || Thin(f, 0) != f {
		t.Fatal("a record within twice the ask was thinned")
	}
	e := thinFrame(390000, 260000)
	e.Content = sample.PeakPairs
	if Thin(e, 8192) != e {
		t.Fatal("an envelope was thinned")
	}
}

// A line toggling faster than the thinned record's passband (0.075 of its
// rate) reads as its mean, as the FPGA's decimated record shows it; a
// slower one keeps its swing between the rails.
// TRLC-LINKS: REQ-DSO-214
func TestThinFiltersAsTheFPGADecimates(t *testing.T) {
	const n, k = 64 * 8192, 64
	square := func(period int) *sample.Frame {
		f := thinFrame(n, n)
		for i := range n {
			f.Traces[1].Codes8[i] = uint8(40 + 160*(i/(period/2)%2))
		}
		return f
	}
	swing := func(f *sample.Frame) int {
		c := Thin(f, n/k).Codes8(1)
		lo, hi := 255, 0
		for _, x := range c[100 : len(c)-100] {
			lo, hi = min(lo, int(x)), max(hi, int(x))
		}
		return hi - lo
	}
	if s := swing(square(5 * k)); s > 40 { // 0.2 of the thinned rate
		t.Fatalf("a square at 0.2 of the thinned rate swings %d codes", s)
	}
	if s := swing(square(64 * k)); s < 140 { // 1/64 of it
		t.Fatalf("a square at 1/64 of the thinned rate swings only %d codes", s)
	}
}
