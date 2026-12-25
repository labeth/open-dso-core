// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"

	"github.com/labeth/open-dso-core/dsp"
)

// DrawFine draws a record's Q8.8 words into rectangle r of sf by fine.go: the
// reference for the touch layout's tracer, and what it is measured against.
// TRLC-LINKS: REQ-DSO-021
func DrawFine(sf Canvas, r image.Rectangle, seq uint64, ch int, q []uint16, held []bool, from float64, span int, interp bool, col Color) {
	wm := winMetrics(metricsOf(sf), r.Dx(), r.Dy())
	drawFineTraceID(windowOf(sf, r.Min.X, r.Min.Y, wm), hdRefPlot(wm, 30), traceID{seq: seq, ch: 1 + ch}, q, held, span, from, interp, col, 0, lens{z: 1}, dsp.CoupleDC, false)
}

// hdRefPlot is the plot fine.go draws a window of table wm on, cpd codes a
// division.
// TRLC-LINKS: REQ-DSO-021
func hdRefPlot(wm *Metrics, cpd float64) plotArea {
	p := plotArea{w: wm.W, h: wm.H, bot: wm.H - 1, m: wm}
	p.setCodesPerDiv(cpd)
	return p
}
