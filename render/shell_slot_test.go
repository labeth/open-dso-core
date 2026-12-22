// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/render/rendertest"
)

// A turn of the loading indicator, drawn alone between pictures, leaves the
// focus view a plot: it changes its own cell in the text line and draws no
// piece of the head; the next full picture shows the same.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-321
func TestLoadingInTheFocusView(t *testing.T) {
	h := rendertest.DesignHUD()
	h.UI.Layout.Focus, h.URL = true, "http://192.168.1.209:8080"
	f := rendertest.DesignFrame()
	idle, sf, full := render.NewImage565(&render.Metrics800x480), render.NewImage565(&render.Metrics800x480), render.NewImage565(&render.Metrics800x480)
	for _, pct := range []float64{-1, 0, 42, 100, 150} {
		h.Busy = ""
		render.Render(idle, f, h, true)
		render.Render(sf, f, h, true)
		busy := render.HUD{Busy: "READ", BusyPct: pct, BusyPhase: 2, URL: h.URL} // as the display loop calls it
		render.RedrawStatusSlot(sf, busy)
		changed := 0
		for y := range 480 {
			for x := range 800 {
				if sf.At(x, y) == idle.At(x, y) {
					continue
				}
				if changed++; y >= 20 || x < 640 || x > 710 {
					t.Fatalf("%g%%: the indicator changed (%d,%d)", pct, x, y)
				}
			}
		}
		if changed == 0 {
			t.Errorf("%g%%: no loading indicator", pct)
		}
		h.Busy, h.BusyPct, h.BusyPhase = "READ", pct, 2
		render.Render(full, f, h, true)
		if !slices.Equal(full.Pix, sf.Pix) {
			t.Errorf("%g%%: the indicator alone and the whole picture differ", pct)
		}
	}
}
