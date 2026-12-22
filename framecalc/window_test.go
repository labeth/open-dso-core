// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// tone is n samples of a sine of amplitude a at bin position b.
// TRLC-LINKS: REQ-DSO-070
func tone(n int, a, b float64) []float64 {
	s := make([]float64, n)
	for i := range s {
		s[i] = a * math.Sin(2*math.Pi*b*float64(i)/float64(n)+0.3)
	}
	return s
}

// withWindow runs fn with every spectrum taken through w.
// TRLC-LINKS: REQ-DSO-070
func withWindow(w Window, fn func()) {
	SetSpectrumWindow(w)
	defer SetSpectrumWindow(Hann)
	fn()
}

// A sine's level reads right through every window, to what the window is
// known for where the tone falls between two bins: the flat top 0.02 dB,
// Hann 1.42 dB low, rectangular 3.92 dB low. Fifty bins off, a tone leaks to
// under -90 dB with the flat top and Hann, and to -44 dB rectangular. Two
// equal tones two bins apart are parted by the rectangular window alone.
// TRLC-LINKS: REQ-DSO-070
func TestSpectrumWindowsLevelAndLeakage(t *testing.T) {
	const n, amp = 4096, 100.0
	db := func(x float64) float64 { return 20 * math.Log10(x) }
	for _, x := range []struct {
		w              Window
		scallop, floor float64 // dB low half way between bins; the leak 50 bins off, at most
		leaks, parts   bool
		enbw           float64
	}{
		{Hann, 1.42, -90, false, false, 1.5},
		{FlatTop, 0.02, -90, false, false, 3.77},
		{Rectangular, 3.92, -40, true, true, 1},
	} {
		withWindow(x.w, func() {
			_, peak, k := Mags(tone(n, amp, 500))
			if e := db(4 * peak / n / amp); k != 500 || math.Abs(e) > 0.01 {
				t.Errorf("%s: a tone on bin 500 reads %+.3f dB at bin %d", x.w.Name(), e, k)
			}
			mags, peak, _ := Mags(tone(n, amp, 500.5))
			if e := db(4 * peak / n / amp); math.Abs(e+x.scallop) > 0.02 {
				t.Errorf("%s: between two bins %+.3f dB, want %.2f", x.w.Name(), e, -x.scallop)
			}
			if l := db(mags[550] / peak); l > x.floor || x.leaks != (l > -60) {
				t.Errorf("%s: 50 bins off the tone leaks %.1f dB", x.w.Name(), l)
			}
			two := tone(n, amp, 500)
			for i, v := range tone(n, amp, 502) {
				two[i] += v
			}
			mags, _, _ = Mags(two)
			if dip := db(mags[501] / mags[500]); x.parts != (dip < -20) {
				t.Errorf("%s: between tones two bins apart %.1f dB", x.w.Name(), dip)
			}
			if tab := magsTables(n, x.w); math.Abs(tab.enbw-x.enbw) > 0.01 {
				t.Errorf("%s: noise bandwidth %.3f bins", x.w.Name(), tab.enbw)
			}
		})
	}
	SetSpectrumWindow(Window(9))
	if spectrumWindow() != Hann {
		t.Errorf("window 9 is %s", spectrumWindow().Name())
	}
}

// A frame's cached spectrum is not answered for another window, its
// resolution bandwidth is the window's, and the waterfall's rows are of the
// same window.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-068
func TestSpectrumFollowsTheWindow(t *testing.T) {
	const n = 16384
	codes := make([]uint8, n)
	for i := range codes {
		codes[i] = uint8(128 + 90*math.Sin(2*math.Pi*float64(i)/40)) //nolint:gosec // G115: 38 to 218
	}
	f := &sample.Frame{WinPoints: n, ContentID: 0xf17e, SampleS: 1e-6, Traces: []sample.Trace{{Codes8: codes, Valid: n}}}
	var buf RowBuf
	for w := range NumWindows {
		withWindow(w, func() {
			sp, ok := Spectrum(f, 0, f.SampleS)
			if !ok || sp.Win != w || math.Abs(sp.RBWHz/sp.BinHz-magsTables(sp.N, w).enbw) > 1e-9 {
				t.Errorf("%s: %v %s, RBW %g Hz of %g Hz bins", w.Name(), ok, sp.Win.Name(), sp.RBWHz, sp.BinHz)
			}
			for _, r := range SpectrumRows(f, 0, f.SampleS, &buf) {
				if r.Win != w {
					t.Errorf("%s: a row of %s", w.Name(), r.Win.Name())
				}
			}
		})
	}
}
