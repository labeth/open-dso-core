// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render_test

import (
	"slices"
	"strings"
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

// The longest IPv4 page address is whole in the head, and a qualified
// trigger whose condition has no room there still names its type and source.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168, REQ-DSO-321
func TestHeadCutsNeitherAddressNorTrigger(t *testing.T) {
	h := rendertest.DesignHUD()
	h.TdivS, h.TrigSrc = 250e-6, 1
	for _, tc := range []struct {
		typ       int
		qual      render.TrigQual
		url, want string
	}{
		{0, render.TrigQual{}, "http://192.168.1.209:8080", "http://192.168.1.209:8080"},
		{0, render.TrigQual{}, "http://255.255.255.255:8080", "255.255.255.255:8080"},
		{1, render.TrigQual{PulseCond: 1, PulseMinNs: 5}, "", "PULSE <5 ns CH2"},
		{1, render.TrigQual{PulseCond: 3, PulseMinNs: 125, PulseMaxNs: 250000}, "", "PULSE CH2"},
		{2, render.TrigQual{SlopeCond: 3, SlopeMinNs: 1250, SlopeMaxNs: 9.99e6}, "", "SLOPE CH2"},
		{3, render.TrigQual{VideoLine: 625}, "", "VIDEO L625 CH2"},
	} {
		h.TrigType, h.TrigQual, h.URL = tc.typ, tc.qual, tc.url
		runs, _, _ := drawnTexts(h)
		first, last, _ := strings.Cut(tc.want, " ") // the type first, the source last, whatever fits between
		if i := strings.LastIndexByte(last, ' '); i >= 0 {
			last = last[i+1:]
		}
		if !slices.ContainsFunc(runs, func(r render.TextRun) bool {
			return r.Ink.Max.Y < 24 && (r.S == tc.want || tc.url == "" && strings.HasPrefix(r.S, first+" ") && strings.HasSuffix(r.S, " "+last) && !strings.Contains(r.S, "…"))
		}) {
			t.Errorf("trigger %d, address %q: no %q in the head", tc.typ, tc.url, tc.want)
		}
	}
}

// X-Y plots the whole record: its sub-bar tells that span, whatever zoom
// the Y-T view was left at.
// TRLC-LINKS: REQ-DSO-211
func TestXYSpanIgnoresALeftoverZoom(t *testing.T) {
	h := rendertest.DesignHUD()
	h.TdivS, h.ViewMode, h.Zoom = 1e-3, 1, 10
	runs, _, _ := drawnTexts(h)
	for _, r := range runs {
		if r.Ink.Min.Y >= 24 && r.Ink.Max.Y <= 46 && strings.Contains(r.S, "×") {
			t.Errorf("the X-Y sub-bar tells a zoom: %q", r.S)
		}
	}
	if !slices.ContainsFunc(runs, func(r render.TextRun) bool {
		return r.Ink.Max.Y <= 46 && strings.HasPrefix(r.S, "10") && strings.HasSuffix(r.S, "ms")
	}) {
		t.Error("the X-Y sub-bar does not tell the record's 10 ms")
	}
}

// With a bus decoded under the plot, Scope's readings stand over the time
// ruler above the decoded bytes, not on them.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-321
func TestReadingsStandOverTheDecodedBytes(t *testing.T) {
	rowOf := func(h render.HUD) int {
		runs, _, _ := drawnTexts(h)
		for _, r := range runs {
			if strings.HasSuffix(r.S, "Vpp") && r.Ink.Min.Y > 60 {
				return r.Ink.Max.Y
			}
		}
		t.Fatal("no Vpp reading in the plot")
		return 0
	}
	h := rendertest.DesignHUD()
	plain := rowOf(h)
	h.DecProto = 1
	if dec := rowOf(h); dec > plain-20 {
		t.Errorf("decoding, the readings end at row %d; without, at %d: they are on the decoded bytes", dec, plain)
	}
}
