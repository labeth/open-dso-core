// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// drawnTexts draws the frame of hud over the design's record and gives its
// texts and regions.
// TRLC-LINKS: REQ-DSO-321
func drawnTexts(hud render.HUD) ([]render.TextRun, render.ShellRegions, *render.Image565) {
	f := rendertest.DesignFrame()
	f.Snapshot.TdivS = hud.TdivS
	sf := render.NewImage565(&render.Metrics800x480)
	runs := render.RecordTexts(sf, func() { render.Render(sf, f, hud, true) })
	return runs, render.ShellRegionsOf(&render.Metrics800x480, hud), sf
}

// number reads an axis number ("-2.55", "2.5 ms") and its unit's scale.
// TRLC-LINKS: REQ-DSO-321
func number(s string) (v float64, unit string, ok bool) {
	n, unit, _ := strings.Cut(s, " ")
	v, err := strconv.ParseFloat(n, 64)
	return v, unit, err == nil
}

// An offset between whole divisions reads true on the axis: every number is
// within a twentieth of a division of its line's volts, no two alike.
// TRLC-LINKS: REQ-DSO-321
func TestAxisNumbersTellTheOffset(t *testing.T) {
	for _, vdiv := range []float64{2e-3, 5e-3, 10e-3, 20e-3, 50e-3, 0.1, 0.2, 0.5, 1, 2, 5, 10} {
		for _, probe := range []float64{1, 1000} {
			for _, off := range []float64{0, 0.5, -0.5, 1, 0.3178, -3.46, 7.5} {
				h := rendertest.DesignHUD()
				h.Ch[0].VdivV, h.Ch[0].Probe, h.Ch[0].OffV = vdiv, probe, off*vdiv
				h.Ch[1].Show = false
				runs, g, _ := drawnTexts(h)
				scale, seen, n := 1.0, map[string]bool{}, 0
				for _, r := range runs {
					if r.S == "mV" {
						scale = 1000
					}
				}
				for _, r := range runs {
					v, _, ok := number(r.S)
					if !ok || r.F != design.Sans11 || r.Ink.Max.X > g.Plot.Min.X {
						continue
					}
					line := math.Round(float64(r.Y+8-g.Plot.Min.Y) * 8 / float64(g.Plot.Dy()-1))
					want := (4 - line - off) * vdiv * probe * scale
					if math.Abs(v-want) > 0.0501*vdiv*probe*scale || seen[r.S] {
						t.Errorf("%g V/div %g×, offset %g divisions: line %g reads %q, is %g (seen before: %v)", vdiv, probe, off, line, r.S, want, seen[r.S])
					}
					seen[r.S], n = true, n+1
				}
				if n < 7 {
					t.Errorf("%g V/div offset %g: %d axis numbers", vdiv, off, n)
				}
			}
		}
	}
}
