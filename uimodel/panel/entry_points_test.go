// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/framecalc"
)

// A setting takes effect the same from every place that sets it: a key, a page,
// SCPI, a recalled setup, Default Setup and undo.

// The FFT's window of a recalled setup and of Default Setup is the one SCOPE's
// FFT is drawn with, not only what its row says.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-216
func TestTheFFTWindowComesWithTheSetup(t *testing.T) {
	t.Cleanup(func() { framecalc.SetSpectrumWindow(framecalc.Hann) })
	c, _, _ := newC(t)
	total := func() (sum float64) {
		f := toneFrame("")
		sp, ok := framecalc.Spectrum(f, 0, f.SampleS)
		if !ok {
			t.Fatal("no spectrum")
		}
		for _, m := range sp.Mags {
			sum += m
		}
		return sum
	}
	framecalc.SetSpectrumWindow(framecalc.Rectangular)
	rect := total()
	framecalc.SetSpectrumWindow(framecalc.Hann)
	hann := total()
	if rect == hann {
		t.Fatal("the windows are not told apart here")
	}
	set(t, c, "view.fft_window", framecalc.Rectangular.Name())
	saved := c.SettingsView()
	c.DefaultSetup()
	if p := total(); p != hann {
		t.Errorf("after Default Setup the spectrum's bins add up to %g, with Hann to %g", p, hann)
	}
	c.ApplySettingsView(saved)
	if p := total(); p != rect {
		t.Errorf("a setup with Rectangular recalled: the spectrum's bins add up to %g, want %g", p, rect)
	}
}
