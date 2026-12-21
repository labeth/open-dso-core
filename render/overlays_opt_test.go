// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"math"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// TestDrawMathMatchesReference verifies drawMath across coupling modes
// (DC/AC/GND), zoom slicing, dense caching (cold miss + warm hit), and all 4
// math modes against the unoptimized coupledDisplay + full mathCodes reference.
// TRLC-LINKS: REQ-DSO-021
func TestDrawMathMatchesReference(t *testing.T) {
	const n = 8000
	c1 := make([]uint8, n)
	c2 := make([]uint8, n)
	for i := range n {
		c1[i] = uint8(150 + 50*math.Sin(float64(i)*0.07))
		c2[i] = uint8(100 + 40*math.Cos(float64(i)*0.11))
	}
	f := &sample.Frame{
		Seq:       42,
		WinPoints: n,
		TriggerAt: 4000,
		SampleS:   1e-6,
		Traces: []sample.Trace{
			{Ch: 0, Codes8: c1, Valid: n},
			{Ch: 1, Codes8: c2, Valid: n},
		},
	}
	for _, tc := range []struct {
		name      string
		win       int
		xc, pfrac float64
		cplA      int
		cplB      int
		mode      int
	}{
		{"dense-dc-add", n, 4000, 0.5, dsp.CoupleDC, dsp.CoupleDC, 1},
		{"dense-ac-sub", n, 4000, 0.5, dsp.CoupleAC, dsp.CoupleAC, 2},
		{"zoom-dense-ac-mul", 2000, 5200, 0.5, dsp.CoupleAC, dsp.CoupleDC, 4},
		{"zoom-sparse-gnd-sub", 400, 2700, 0.25, dsp.CoupleGND, dsp.CoupleAC, 3},
		{"panned-past-left", 2000, 200, 0.5, dsp.CoupleDC, dsp.CoupleAC, 1},
	} {
		h := defaultHUD()
		h.Ch[0].Cpl, h.Ch[1].Cpl = tc.cplA, tc.cplB
		h.Ch[0].OffV, h.Ch[1].OffV = 0.25, -0.15
		h.MathMode = tc.mode
		// Reference: full coupledDisplay + full mathCodes + drawTraceID.
		want := NewImage565(m800)
		rc1 := coupledDisplay(c1, tc.cplA)
		rc2 := coupledDisplay(c2, tc.cplB)
		rm := mathCodes(rc1, rc2, h, fullPlot.cpd)
		drawTraceID(want, fullPlot, traceID{}, rm, tc.win, tc.xc, false, colMath, tc.pfrac)
		unit := "V/div"
		if h.MathMode == 4 {
			unit = "V^2/div"
		}
		DrawText(want, 300, 12, "M "+fmtMathScaleForTest(h, unit), colMath, 1)

		// First draw (cache miss) and second draw (cache hit).
		got1, got2 := NewImage565(m800), NewImage565(m800)
		drawMath(got1, fullPlot, f, h, tc.win, tc.xc, tc.pfrac)
		drawMath(got2, fullPlot, f, h, tc.win, tc.xc, tc.pfrac)
		if !bytes.Equal(got1.Pix, want.Pix) {
			t.Fatalf("%s (cold): drawMath differs from reference", tc.name)
		}
		if !bytes.Equal(got2.Pix, want.Pix) {
			t.Fatalf("%s (cached): drawMath differs from reference", tc.name)
		}
	}
}

// fmtMathScaleForTest mirrors drawMath's label string.
// TRLC-LINKS: REQ-DSO-021
func fmtMathScaleForTest(h HUD, unit string) string {
	return si3(mathScale(h)) + " " + unit
}

// TestDrawMaskBoundsMatchesPixelSurface verifies drawMaskBounds on Image565
// matches pixelSurface for both mw == win and time-mapped modes.
// TRLC-LINKS: REQ-DSO-021
func TestDrawMaskBoundsMatchesPixelSurface(t *testing.T) {
	lo, hi := make([]uint8, 1000), make([]uint8, 1000)
	for i := range lo {
		lo[i] = uint8(40 + i%50)
		hi[i] = uint8(180 + (i*3)%40)
	}
	hud := HUD{MaskMode: 1, MaskLo: lo, MaskHi: hi, MaskWin: 1000, MaskTdivS: 100e-9, MaskSampleS: 1e-9, TrigPosFrac: 0.5}
	for _, tc := range []struct {
		win     int
		sampleS float64
		left    float64
	}{
		{1000, 1e-9, 0},
		{250, 4e-9, -20},
		{2000, 0.5e-9, 100},
	} {
		f := &sample.Frame{
			WinPoints: tc.win,
			TriggerAt: float64(tc.win) / 2,
			SampleS:   tc.sampleS,
			Snapshot:  sample.Settings{TdivS: 100e-9},
		}
		fast, ref := NewImage565(m800), NewImage565(m800)
		drawMaskBounds(fast, fullPlot, f, hud, tc.win, tc.left)
		drawMaskBounds(pixelSurface{ref}, fullPlot, f, hud, tc.win, tc.left)
		if !bytes.Equal(fast.Pix, ref.Pix) {
			t.Fatalf("drawMaskBounds(win=%d, dt=%g) differs from pixelSurface", tc.win, tc.sampleS)
		}
	}
}

// mathCodes is mathCodesInto over whole records of codes already shown.
// TRLC-LINKS: REQ-DSO-021
func mathCodes(c1, c2 []uint8, hud HUD, cpd float64) []uint8 {
	m := make([]uint8, min(len(c1), len(c2)))
	mathCodesInto(m, c1, c2, hud, cpd, codeView{}, codeView{})
	return m
}

// coupledDisplay applies the software coupling model for a channel (mirrors the
// Y-T path so the alternate views see the same trace).
// TRLC-LINKS: REQ-DSO-021
func coupledDisplay(sig []uint8, cpl int) []uint8 {
	if cpl != dsp.CoupleDC {
		return dsp.CoupleDisplay(sig, cpl)
	}
	return sig
}

// TestXYCouplesAsACopyDoes draws X-Y under each coupling of both channels
// and compares it with the coupled records drawn as they are.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func TestXYCouplesAsACopyDoes(t *testing.T) {
	f := deepFrame(9000, 77, 1, false)
	for cx := range 3 {
		for cy := range 3 {
			h := defaultHUD()
			h.Ch[0].Cpl, h.Ch[1].Cpl = cx, cy
			g := *f
			g.Seq = 0
			g.Traces = []sample.Trace{f.Traces[0], f.Traces[1]}
			g.Traces[0].Codes8 = coupledDisplay(f.Codes8(0), cx)
			g.Traces[1].Codes8 = coupledDisplay(f.Codes8(1), cy)
			got, want := NewImage565(m800), NewImage565(m800)
			drawXY(got, fullPlot, f, h)
			h.Ch[0].Cpl, h.Ch[1].Cpl = dsp.CoupleDC, dsp.CoupleDC
			drawXY(want, fullPlot, &g, h)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("X coupling %d, Y %d: not the coupled records' picture", cx, cy)
			}
		}
	}
}
