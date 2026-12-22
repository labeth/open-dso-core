// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// Traces of a converter finer than eight bits are drawn from their Q8.8
// words (the 8-bit view's precision, sample.View8Frame), so a screen with
// more rows a division than the view has codes shows every row the
// converter resolves: a 12-bit trace at 30 codes a division on a 600-row
// screen steps one row, not two. An 8-bit scope's traces are drawn from
// their precision words where the record carries them (a converter
// calibration's sub-code corrections: rounded back to codes, an interleaved
// scope's cores a fraction of a code apart step a whole code, two rows on a
// 25-code division), else from their codes.

// hasPrecision reports whether a trace of f carries a precision word for
// every sample.
// TRLC-LINKS: REQ-DSO-021
func hasPrecision(f *sample.Frame) bool {
	for ch := range f.Traces {
		if n := f.Len(); n > 0 && len(f.Precision(ch)) >= n {
			return true
		}
	}
	return false
}

// qCode is Q8.8 word w as a code of the 8-bit view.
// TRLC-LINKS: REQ-DSO-021
func qCode(w uint16) float64 { return float64(w) / 256 }

// meanQ16 is the mean of words q (not empty).
// TRLC-LINKS: REQ-DSO-021
func meanQ16(q []uint16) float64 {
	var sum uint64
	for _, v := range q {
		sum += uint64(v)
	}
	return float64(sum) / float64(len(q))
}

// wordView is codeView for Q8.8 words: AC takes them about mean.
type wordView struct {
	cpl  int
	mean float64
	inv  bool
}

// of is word w as shown.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func (v wordView) of(w uint16) uint16 {
	switch v.cpl {
	case dsp.CoupleGND:
		w = sample.Mid8 << 8
	case dsp.CoupleAC:
		w = uint16(math.Max(0, math.Min(0xFFFF, math.Round(float64(w)-v.mean+sample.Mid8*256))))
	}
	if v.inv {
		w = 0xFFFF - w
	}
	return w
}

// drawFineTraceID is drawTraceXform for record id's Q8.8 words: each sample's
// row from its word, not its rounded code. A record with more samples than
// columns is drawn as each column's extent joined to the last column's end,
// as drawDenseView draws codes. Coupling cpl and invert inv are applied to
// the samples and column extremes drawn, not to a copy of the record.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096
func drawFineTraceID(sf Canvas, p plotArea, id traceID, q []uint16, held []bool, win int, xc float64, interp bool, col Color, posFrac float64, zoom, cpl int, inv bool) {
	n := len(q)
	if n == 0 {
		return
	}
	if len(held) != n {
		held = nil
	}
	z := float64(max(zoom, 1))
	win = min(win, n)
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	left := xc - float64(win)*posFrac
	view := wordView{cpl: cpl, inv: inv}
	if cpl == dsp.CoupleAC {
		view.mean = qMeans.of(id, q, meanQ16)
	}
	row := func(code float64) int16 { return int16(p.sy(sample.Mid8 + (code-sample.Mid8)*z)) } //nolint:gosec // a plot row
	rowOf := func(w uint16) int16 { return row(qCode(view.of(w))) }
	sc := getSpanScratch()
	defer spanScratchPool.Put(sc)
	w := min(p.w, MaxW)
	fWin, fW := float64(win), float64(p.w)
	if interp || !(fWin > 1.5*fW) {
		ys := sc.top[:w]
		for x := range ys {
			pos := min(max(left+float64(x)*fWin/fW, 0), float64(n-1))
			i := int(pos)
			if !interp || i+1 >= n {
				ys[x] = rowOf(q[i])
				continue
			}
			v := qCode(view.of(q[i]))
			ys[x] = row(v + (qCode(view.of(q[i+1]))-v)*(pos-float64(i)))
		}
		drawSteps(sf, ys, heldColumns(sc, held, left, fWin, fW, w), col, false)
		return
	}
	cols := getDenseCols16()
	defer denseCols16Pool.Put(cols)
	denseColumns16(cols, id, q, left, win, p.w)
	mn, mx, end := cols.mn[:w], cols.mx[:w], cols.last[:w]
	if inv {
		mn, mx = mx, mn
	}
	top, bot := sc.top[:w], sc.bot[:w]
	prevY := rowOf(mx[0]) // the first column joins nothing: a row of its own
	for x := range w {
		top[x], bot[x] = min(rowOf(mx[x]), prevY), max(rowOf(mn[x]), prevY)
		prevY = rowOf(end[x])
	}
	if held == nil {
		fillSpansSolid(sf, top, bot, col)
		return
	}
	hCol := heldColor(sf.Format(), col)
	cc := sc.cc[:w]
	for x := range cc {
		cc[x] = col
		if held[min(max(floorInt(left+float64(x)*fWin/fW), 0), n-1)] {
			cc[x] = hCol
		}
	}
	fillSpans(sf, top, bot, cc)
}
