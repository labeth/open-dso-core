// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Of a record of peak detect, which holds extremes and no samples, SPECTRUM shows no
// spectrum and says why, on both layouts and also where one stood before, and a bus
// search that finds nothing in it says so too; the next record of samples has its
// spectrum again.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-214, REQ-DSO-216
func TestPeakDetectHasNoSpectrum(t *testing.T) {
	for _, touch := range []bool{false, true} {
		r := newViewRig(t)
		r.c.mu.Lock()
		r.c.ui.ws, r.c.viewMode, r.c.ui.touch = wsview.Spectrum, viewFFT, touch
		r.c.mu.Unlock()
		pane := func() (bool, string, string) {
			s := r.c.snap()
			r.c.amu.Lock()
			ok := r.c.ana.specOK
			r.c.amu.Unlock()
			return ok, r.c.specPane(s).Empty, r.c.noBusNote("no bus found")
		}
		r.show(toneFrame(""))
		if ok, why, _ := pane(); !ok || strings.Contains(why, "peak detect") {
			t.Fatalf("touch %v, samples: spectrum %v, %q", touch, ok, why)
		}
		r.eng.set(func(st *instrument.Stats) { st.AcqMode = engine.AcqPeak })
		f := toneFrame("")
		f.Content, f.AcqDecim = sample.PeakPairs, 256
		r.show(f)
		ok, why, bus := pane()
		if ok || why != noSpectrumPeak {
			t.Errorf("touch %v, extremes: spectrum %v, %q", touch, ok, why)
		}
		if !strings.Contains(bus, "peak detect records extremes") {
			t.Errorf("touch %v: a bus search says %q", touch, bus)
		}
		f = toneFrame("")
		f.AcqDecim = 1
		r.show(f)
		if ok, why, bus := pane(); !ok || strings.Contains(why+bus, "peak detect") {
			t.Errorf("touch %v, samples again: spectrum %v, %q, %q", touch, ok, why, bus)
		}
	}
}
