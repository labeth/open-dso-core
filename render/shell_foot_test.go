// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// The foot's parts keep apart at the longest channel strings, and a knob's
// job is written whole or, after the first, left out: never "Finer sampl…".
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-213
func TestFootCutsNoSecondJob(t *testing.T) {
	for _, s := range rendertest.ShellScenes() {
		if s.HUD.UI.Sheet != nil || s.HUD.UI.Confirm != nil {
			continue
		}
		for _, probe := range []float64{1, 10, 1000} {
			for cpl := range 3 {
				h := s.HUD
				for ch := range 2 {
					h.Ch[ch] = render.Channel{Show: true, VdivV: 0.5, Probe: probe, Cpl: cpl}
				}
				sf := render.NewImage565(&render.Metrics800x480)
				runs := render.RecordTexts(sf, func() { render.Render(sf, s.Frame, h, true) })
				foot, knobs := runs[:0:0], 0
				for _, r := range runs {
					if r.Y < 456 {
						continue
					}
					foot = append(foot, r)
					if r.S == "Adjust" || r.S == "Position" || r.S == "Zoom" {
						knobs++
					}
					if strings.HasSuffix(r.S, "…") && knobs > 1 {
						t.Errorf("%s at %g×, coupling %d: %q", s.Name, probe, cpl, r.S)
					}
				}
				if c := clash(foot, sf); c != "" {
					t.Errorf("%s at %g×, coupling %d: %s", s.Name, probe, cpl, c)
				}
			}
		}
	}
}
