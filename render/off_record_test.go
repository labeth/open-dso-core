// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"fmt"
	"image"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// inkColumns says which of the first w columns from x0 on hold a pixel of c in
// rows y0 to y1.
// TRLC-LINKS: REQ-DSO-021
func inkColumns(im *Image32, x0, w, y0, y1 int, c Color) []bool {
	want := NewImage32(&Metrics1024x600, hal.ARGB8888)
	want.Fill(c)
	ink := make([]bool, w)
	for x := range ink {
		for y := y0; y < y1; y++ {
			ink[x] = ink[x] || im.pix[y*im.m.W+x0+x] == want.pix[0]
		}
	}
	return ink
}

// A screen that reaches past a record's ends is empty there: a line drawn on
// would be taken for a signal that nobody recorded.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestNothingIsDrawnOffTheRecord(t *testing.T) {
	const w, h = 700, 400
	wm := winMetrics(&Metrics1024x600, w, h)
	for _, n := range []int{100, 600, 20000} {
		rec := hdRecord(n, 3)
		rec.Held = nil
		codes := make([]uint8, n)
		env := &sample.Trace{Format: hdFormat12, CodesPerDiv: 30 * 256, Valid: 2 * n, Codes16: make([]uint16, 2*n), Min16: rec.Codes16, Max16: rec.Codes16}
		for i, q := range rec.Codes16 {
			codes[i] = uint8(q >> 8) //nolint:gosec // the word's whole codes
		}
		for _, interp := range []bool{false, true} {
			for _, from := range []float64{-.3, .4, -1.5} { // the share of the record left of the screen
				if interp && n > w {
					continue
				}
				left := from * float64(n)
				p := hdRefPlot(wm, 30)
				flags := sample.ContentFlag(0)
				flags.Set(sample.Interp, interp)
				hd := func(tr *sample.Trace, f sample.ContentFlag, pair int) func(*Image32) {
					return func(im *Image32) {
						(&HDTracer{}).Draw(im, &HDPlot{R: image.Rect(0, 0, w, h), Traces: []HDTrace{{Rec: tr, Color: colC1, Zoom: 1}}, From: left * float64(pair), Span: n * pair, Flags: f})
					}
				}
				for name, draw := range map[string]func(*Image32){
					"codes": func(im *Image32) {
						drawTraceXform(windowOf(im, 0, 0, wm), p, traceID{}, codes, nil, nil, n, left, interp, colC1, 0, lens{z: 1}, dsp.CoupleDC, false)
					},
					"words": func(im *Image32) {
						drawFineTraceID(windowOf(im, 0, 0, wm), p, traceID{}, rec.Codes16, nil, n, left, interp, colC1, 0, lens{z: 1}, dsp.CoupleDC, false)
					},
					"touch":          hd(rec, flags, 1),
					"touch envelope": hd(env, sample.Envelope, 2),
				} {
					im := NewImage32(&Metrics1024x600, hal.ARGB8888)
					im.Fill(hdTestGround)
					draw(im)
					what := fmt.Sprintf("%s: %d samples from %g on, interp %v", name, n, left, interp)
					step := float64(n) / w // samples a column
					for x, ink := range inkColumns(im, 0, w, 0, h, colC1) {
						a, b := left+float64(x)*step, left+float64(x+1)*step
						off := b < -1 || a > float64(n)+1
						on := a > 1+step && b < float64(n)-1-step
						if ink && off || !ink && on {
							t.Fatalf("%s: column %d, of samples %.1f to %.1f, drawn: %v", what, x, a, b, ink)
						}
					}
				}
			}
		}
	}
}
