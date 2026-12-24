// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// Off screen is the picture's edge and Clipped the converter's: a trace on the
// screen's first and last row is neither, one past them is off the screen and
// still measured, and only one at the converter's end is clipped.
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-021
func TestOffScreenIsNotClipped(t *testing.T) {
	sf := NewImage565(&Metrics800x480)
	half := metricsOf(sf).DivsV / 2 * 25
	for _, x := range []struct {
		name      string
		lo, hi    int
		zoom, cpl int
		off, clip bool
	}{
		{"edge to edge", 128 - half, 128 + half, 1, dsp.CoupleDC, false, false},
		{"a code past the bottom", 128 - half - 1, 128, 1, dsp.CoupleDC, true, false},
		{"a code past the top", 128, 128 + half + 1, 1, dsp.CoupleDC, true, false},
		{"magnified", 128 - 60, 128 + 60, 2, dsp.CoupleDC, true, false},
		{"its mean taken off", 128, 128 + half + 10, 1, dsp.CoupleAC, false, false},
		{"at the converter's end", 2, 128, 1, dsp.CoupleDC, true, true},
	} {
		sig := make([]uint8, 1000)
		for i := range sig {
			sig[i] = uint8(x.lo)
			if i%100 < 50 {
				sig[i] = uint8(x.hi)
			}
		}
		f := &sample.Frame{SampleS: 1e-6, WinPoints: len(sig), Traces: []sample.Trace{{Format: sample.Format8, Codes8: sig, Valid: len(sig), CodesPerDiv: 25}}}
		var hud HUD
		hud.Ch[0] = Channel{VdivV: 1, Probe: 1, Zoom: x.zoom, Cpl: x.cpl}
		if got := offScreen(sf, f, hud, 0); got != x.off {
			t.Errorf("%s: off screen %v", x.name, got)
		}
		if low, high := measure.TraceClips(&f.Traces[0], len(sig)); (low || high) != x.clip {
			t.Errorf("%s: clipped %v", x.name, low || high)
		}
	}
}
