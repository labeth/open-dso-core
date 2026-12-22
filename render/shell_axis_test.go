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

// The ruler's numbers are the time from the trigger at each division, within
// a twentieth of one, at any trigger position, zoom and pan, no two alike.
// TRLC-LINKS: REQ-DSO-321
func TestRulerTellsTheTime(t *testing.T) {
	units := map[string]float64{"s": 1, "ms": 1e-3, "µs": 1e-6, "ns": 1e-9}
	for _, tdiv := range []float64{2.5e-9, 1e-6, 500e-6, 2.5e-3, 50} {
		for _, pos := range []float64{0.02, 0.03, 0.5, 0.51, 0.75, 1} {
			for _, z := range []struct {
				zoom int
				pan  float64
			}{{1, 0}, {2, 0}, {50, 0}, {50, 0.02}, {50, -0.38}} {
				h := rendertest.DesignHUD()
				h.TdivS, h.TrigPosFrac, h.Zoom, h.ZoomOff = tdiv, pos, z.zoom, z.pan
				runs, g, _ := drawnTexts(h)
				var labels []render.TextRun
				unit := 0.0
				for _, r := range runs {
					if _, u, ok := number(r.S); ok && r.F == design.Sans11 && r.Ink.In(g.Plot) && r.Y > g.Plot.Max.Y-20 {
						labels = append(labels, r)
						unit = max(unit, units[u])
					}
				}
				left := -pos // the plot's left end, in screens from the trigger
				if z.zoom > 1 {
					left = -0.5*float64(5120/z.zoom)/5120 + z.pan*4 // the record is four screens
				}
				seen := map[string]bool{}
				for i, r := range labels {
					v, _, _ := number(r.S)
					div := math.Round(float64((r.Ink.Min.X+r.Ink.Max.X)/2-g.Plot.Min.X) * 10 / float64(g.Plot.Dx()))
					if i == 0 {
						div = 0
					}
					step := tdiv / float64(z.zoom)
					want := left*10*tdiv + div*step
					if math.Abs(v*unit-want) > 0.1*step || seen[r.S] { // the view is whole samples: 102 of 102.4
						t.Errorf("%g s/div at %g, zoom %d pan %g: division %g reads %q, is %g s", tdiv, pos, z.zoom, z.pan, div, r.S, want)
					}
					seen[r.S] = true
				}
				if len(labels) < 10 {
					t.Errorf("%g s/div at %g zoom %d: %d numbers", tdiv, pos, z.zoom, len(labels))
				}
			}
		}
	}
}
