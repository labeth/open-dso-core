// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"math"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
)

// TestTraceXformMatchesCoupledInvert verifies that applying AC/GND/Invert via
// the row/code LUT produces the exact same pixels as dsp.CoupleDisplay +
// invertCodes + drawTraceHeld across dense, sparse, interpolated, thick, held,
// zoom, and rail-clamped records.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func TestTraceXformMatchesCoupledInvert(t *testing.T) {
	raw := make([]uint8, 20000)
	for i := range raw {
		v := 190 + 80*math.Sin(float64(i)*0.09) + 15*math.Cos(float64(i)*0.81) // biased high to hit top rail
		raw[i] = uint8(min(max(int(v), 0), 255))
	}
	held := make([]bool, len(raw))
	for i := 6000; i < 9000; i++ {
		held[i] = true
	}
	pThick := fullPlot
	pThick.thick = true
	plots := []plotArea{fullPlot, pThick}
	seq := uint64(500)
	for pi, p := range plots {
		for _, cpl := range []int{dsp.CoupleDC, dsp.CoupleAC, dsp.CoupleGND} {
			for _, inv := range []bool{false, true} {
				refCodes := raw
				if cpl != dsp.CoupleDC {
					refCodes = dsp.CoupleDisplay(refCodes, cpl)
				}
				if inv {
					refCodes = invertCodes(refCodes)
				}
				for _, tc := range []struct {
					name   string
					win    int
					xc     float64
					interp bool
					held   []bool
					zoom   int
				}{
					{"dense", 20000, 10000, false, nil, 1},
					{"dense-zoom2", 20000, 10000, false, nil, 2},
					{"dense-held-pan", 12000, -500, false, held, 1},
					{"sparse", 500, 10000, false, nil, 1},
					{"interp", 500, 10000, true, held, 2},
				} {
					seq++
					got, gotCached, want := NewImage565(m800), NewImage565(m800), NewImage565(m800)
					drawTraceXform(got, p, traceID{seq: seq, ch: 1}, raw, raw, tc.held, tc.win, tc.xc, tc.interp, colC1, 0.5, lens{z: float64(max(tc.zoom, 1))}, cpl, inv)
					// Second draw with same seq hits denseCache + dcShiftCache.
					drawTraceXform(gotCached, p, traceID{seq: seq, ch: 1}, raw, raw, tc.held, tc.win, tc.xc, tc.interp, colC1, 0.5, lens{z: float64(max(tc.zoom, 1))}, cpl, inv)
					drawTraceHeld(want, p, traceID{}, refCodes, tc.held, tc.win, tc.xc, tc.interp, colC1, 0.5, tc.zoom)
					if !bytes.Equal(got.Pix, want.Pix) {
						t.Fatalf("plot %d cpl=%d inv=%v %s: first draw differs from ref", pi, cpl, inv, tc.name)
					}
					if !bytes.Equal(gotCached.Pix, want.Pix) {
						t.Fatalf("plot %d cpl=%d inv=%v %s: cached draw differs from ref", pi, cpl, inv, tc.name)
					}
				}
			}
		}
	}
}

// TestStepLineMatchesDrawLine verifies stepLinePx matches Bresenham drawLine
// pixel-for-pixel across all vertical deltas, directions, and edge clips.
// TRLC-LINKS: REQ-DSO-021
func TestStepLineMatchesDrawLine(t *testing.T) {
	const w, h = 16, 40
	m := &Metrics{W: w, H: h}
	for _, x := range []int{0, 1, 5, w - 1, w} {
		for y0 := -2; y0 <= h+1; y0++ {
			for y1 := -2; y1 <= h+1; y1++ {
				a, b := NewImage565(m), NewImage565(m)
				stepLinePx(a.pix, a.s, a.w, a.h, x, y0, y1, pack565(colC1))
				drawLine(b, x-1, y0, x, y1, colC1)
				if !bytes.Equal(a.Pix, b.Pix) {
					t.Fatalf("x=%d y0=%d y1=%d: stepLinePx differs from drawLine", x, y0, y1)
				}
			}
		}
	}
}
