// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"sync"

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

// spanIdxScratch holds per-column [lo, hi] sample bounds for dsp.MinMax*Spans.
type spanIdxScratch struct {
	lo, hi [MaxW]int32
}

var spanIdxPool = sync.Pool{New: func() any { return new(spanIdxScratch) }}

// getSpanIdxScratch borrows a spanIdxScratch from the pool.
// TRLC-LINKS: REQ-DSO-021
func getSpanIdxScratch() *spanIdxScratch {
	if sc, ok := spanIdxPool.Get().(*spanIdxScratch); ok {
		return sc
	}
	return new(spanIdxScratch)
}

// denseCols16 are a dense fine trace's per-column extremes and last sample.
type denseCols16 struct {
	key          denseKey16
	mn, mx, last []uint16
}

// grow gives c room for ncols columns: a cache slot keeps the widest it saw.
// TRLC-LINKS: REQ-DSO-021
func (c *denseCols16) grow(ncols int) {
	if len(c.mn) < ncols {
		buf := make([]uint16, 3*ncols)
		c.mn, c.mx, c.last = buf[:ncols], buf[ncols:2*ncols], buf[2*ncols:]
	}
}

type denseKey16 struct {
	seq    uint64
	ch     int
	n, win int
	cols   int
	left   float64
	ptr    *uint16
	probe  [16]uint16
}

// denseCache16 keeps the raw Q8.8 column extremes of the last fine traces
// drawn (one slot per channel role); AC coupling and invert apply monotonically
// to the column results so the cache hits across coupling/invert toggles too.
var denseCache16 struct {
	sync.Mutex
	slot [zoomTraceID + MaxChans]denseCols16
}

var denseCols16Pool = sync.Pool{New: func() any { return new(denseCols16) }}

// getDenseCols16 borrows an uncached denseCols16 from the pool.
// TRLC-LINKS: REQ-DSO-021
func getDenseCols16() *denseCols16 {
	if c, ok := denseCols16Pool.Get().(*denseCols16); ok {
		return c
	}
	return new(denseCols16)
}

// denseColumns16 returns per-column raw Q8.8 min/max/last for q over
// [left, left+win) across ncols columns. When pooled is true, the caller must
// return c to denseCols16Pool.
// TRLC-LINKS: REQ-DSO-021
func denseColumns16(id traceID, q []uint16, left float64, win, ncols int) (c *denseCols16, pooled bool) {
	ncols = min(max(ncols, 1), MaxW)
	n := len(q)
	key := denseKey16{seq: id.seq, ch: id.ch, n: n, win: win, cols: ncols, left: left, ptr: &q[0]}
	for i := range key.probe {
		key.probe[i] = q[i*(n-1)/(len(key.probe)-1)]
	}
	if id.seq != 0 {
		denseCache16.Lock()
		defer denseCache16.Unlock()
		c = &denseCache16.slot[id.ch%len(denseCache16.slot)]
		if c.key == key {
			return c, false
		}
	} else {
		c, pooled = getDenseCols16(), true
	}
	c.grow(ncols)
	idx := getSpanIdxScratch()
	defer spanIdxPool.Put(idx)
	loIdx, hiIdx := idx.lo[:ncols], idx.hi[:ncols]
	fWin, fCols := float64(win), float64(ncols)
	trunc := left >= 0 && left+float64(ncols+1)*fWin/fCols < 1<<31
	next := floorInt(left)
	for x := range ncols {
		a := next
		if pos := left + float64(x+1)*fWin/fCols; trunc {
			next = int(pos)
		} else {
			next = floorInt(pos)
		}
		b := next - 1
		// b is clamped against the clamped a: a column left of the
		// record (a pan past its start) has both below 0.
		a = min(max(a, 0), n-1)
		b = min(max(b, a), n-1)
		loIdx[x], hiIdx[x] = int32(a), int32(b) //nolint:gosec // n fits int32
		c.last[x] = q[b]
	}
	dsp.MinMax16Spans(q, loIdx, hiIdx, c.mn[:ncols], c.mx[:ncols])
	if id.seq != 0 {
		c.key = key
	} else {
		c.key = denseKey16{}
	}
	return c, pooled
}

type meanQ16Key struct {
	seq   uint64
	ch, n int
	ptr   *uint16
	probe [16]uint16
}

// meanQ16Cache keeps the mean of the last AC-coupled Q8.8 records so redraws
// of the same frame do not rescan all valid samples.
var meanQ16Cache struct {
	sync.Mutex
	slot [MaxChans]struct {
		key  meanQ16Key
		mean float64
	}
}

// meanQ16 returns the arithmetic mean of q, cached per (seq, ch) when seq != 0.
// TRLC-LINKS: REQ-DSO-021
func meanQ16(id traceID, q []uint16) float64 {
	n := len(q)
	if n == 0 {
		return 0
	}
	if id.seq != 0 {
		key := meanQ16Key{seq: id.seq, ch: id.ch, n: n, ptr: &q[0]}
		for i := range key.probe {
			key.probe[i] = q[i*(n-1)/(len(key.probe)-1)]
		}
		meanQ16Cache.Lock()
		slot := &meanQ16Cache.slot[id.ch%len(meanQ16Cache.slot)]
		if slot.key == key {
			m := slot.mean
			meanQ16Cache.Unlock()
			return m
		}
		meanQ16Cache.Unlock()
		var sum uint64
		for _, v := range q {
			sum += uint64(v)
		}
		m := float64(sum) / float64(n)
		meanQ16Cache.Lock()
		slot.key, slot.mean = key, m
		meanQ16Cache.Unlock()
		return m
	}
	var sum uint64
	for _, v := range q {
		sum += uint64(v)
	}
	return float64(sum) / float64(n)
}

// drawFineTrace is drawTraceHeld for Q8.8 words: each sample's row from its
// word, not its rounded code. A record with more samples than columns is
// drawn as each column's extent joined to the last column's end, as
// drawDenseTrace draws codes.
// TRLC-LINKS: REQ-DSO-021
func drawFineTrace(sf Canvas, p plotArea, q []uint16, held []bool, win int, xc float64, interp bool, col Color, posFrac float64, zoom int) {
	drawFineTraceID(sf, p, traceID{}, q, held, win, xc, interp, col, posFrac, zoom, dsp.CoupleDC, false)
}

// drawFineTraceID is drawFineTrace with cache identity id and display-level
// coupling/invert applied directly at the column or sample level without
// copying q.
// TRLC-LINKS: REQ-DSO-021
func drawFineTraceID(sf Canvas, p plotArea, id traceID, q []uint16, held []bool, win int, xc float64, interp bool, col Color, posFrac float64, zoom, cpl int, inv bool) {
	n := len(q)
	if n == 0 {
		return
	}
	if len(held) != n {
		held = nil
	}
	z := 1.0
	if zoom > 1 {
		z = float64(zoom)
	}
	win = min(win, n)
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	left := xc - float64(win)*posFrac
	row := func(v float64) int { return p.sy(sample.Mid8 + (v-sample.Mid8)*z) }
	// Bit-exact equivalent of row(qCode(w)) = p.sy(128 + (w/256 - 128)*z):
	// z/256 is exact in IEEE-754 (power-of-two shift) and keeping /p.span
	// preserves exact rounding at row boundaries.
	z256, span, dy := z/256.0, p.span, float64(p.bot-p.top)
	y0, yLast, bot := p.y0, p.last(), p.bot
	rowOfQ := func(w uint16) int {
		y := bot - int((float64(int(w)-sample.Mid8*256)*z256/span+0.5)*dy+0.5)
		return min(max(y, y0), yLast)
	}
	if cpl == dsp.CoupleGND {
		w := uint16(sample.Mid8 << 8)
		if inv {
			w = 0xFFFF - w
		}
		y := rowOfQ(w)
		if held == nil {
			hline(sf, 0, p.w-1, y, col)
			return
		}
		hCol := heldColor(sf.Format(), col)
		fWin, fW := float64(win), float64(p.w)
		for x := range p.w {
			var idx int
			if !interp && float64(win) > 1.5*float64(p.w) {
				idx = min(max(floorInt(left+float64(x)*fWin/fW), 0), n-1)
			} else {
				idx = min(max(int(left+float64(x)*fWin/fW), 0), n-1)
			}
			c := col
			if held[idx] {
				c = hCol
			}
			sf.SetPixel(x, y, c)
		}
		return
	}
	var mean float64
	if cpl == dsp.CoupleAC {
		mean = meanQ16(id, q)
	}
	xform := func(v uint16) uint16 {
		if cpl == dsp.CoupleAC {
			v = uint16(math.Max(0, math.Min(0xFFFF, math.Round(float64(v)-mean+sample.Mid8*256))))
		}
		if inv {
			v = 0xFFFF - v
		}
		return v
	}
	if !interp && float64(win) > 1.5*float64(p.w) {
		cols, pooled := denseColumns16(id, q, left, win, p.w)
		if pooled {
			defer denseCols16Pool.Put(cols)
		}
		sc := getSpanScratch()
		defer spanScratchPool.Put(sc)
		top, botSpan := &sc.top, &sc.bot
		w := min(p.w, MaxW)
		lastRow := p.m.H - 1
		prevY := -1
		plain := cpl == dsp.CoupleDC && !inv
		mn, mx, last := cols.mn[:w], cols.mx[:w], cols.last[:w]
		if held == nil {
			for x := range w {
				var lo, hi, lv uint16
				if plain {
					lo, hi, lv = mn[x], mx[x], last[x]
				} else if inv {
					lo, hi, lv = xform(mx[x]), xform(mn[x]), xform(last[x])
				} else {
					lo, hi, lv = xform(mn[x]), xform(mx[x]), xform(last[x])
				}
				yTop, yBot := rowOfQ(hi), rowOfQ(lo)
				if prevY >= 0 {
					yTop, yBot = min(yTop, prevY), max(yBot, prevY)
				}
				top[x], botSpan[x] = int16(max(yTop, 0)), int16(min(yBot, lastRow)) //nolint:gosec // clamped to plot rows
				prevY = rowOfQ(lv)
			}
			fillSpansSolid(sf, top[:w], botSpan[:w], col)
			return
		}
		cc := &sc.cc
		hCol := heldColor(sf.Format(), col)
		fWin, fW := float64(win), float64(p.w)
		for x := range w {
			var lo, hi, lv uint16
			if plain {
				lo, hi, lv = mn[x], mx[x], last[x]
			} else if inv {
				lo, hi, lv = xform(mx[x]), xform(mn[x]), xform(last[x])
			} else {
				lo, hi, lv = xform(mn[x]), xform(mx[x]), xform(last[x])
			}
			yTop, yBot := rowOfQ(hi), rowOfQ(lo)
			if prevY >= 0 {
				yTop, yBot = min(yTop, prevY), max(yBot, prevY)
			}
			c := col
			a := min(max(floorInt(left+float64(x)*fWin/fW), 0), n-1)
			if held[a] {
				c = hCol
			}
			top[x], botSpan[x], cc[x] = int16(max(yTop, 0)), int16(min(yBot, lastRow)), c //nolint:gosec // clamped to plot rows
			prevY = rowOfQ(lv)
		}
		fillSpans(sf, top[:w], botSpan[:w], cc[:w])
		return
	}
	var hCol Color
	if held != nil {
		hCol = heldColor(sf.Format(), col)
	}
	plain := cpl == dsp.CoupleDC && !inv
	prevX, prevY := -1, 0
	for x := range p.w {
		pos := left + float64(x)*float64(win)/float64(p.w)
		var y int
		if !interp {
			i := min(max(int(pos), 0), n-1)
			if pos < 0 {
				i = 0
			}
			w := q[i]
			if !plain {
				w = xform(w)
			}
			y = rowOfQ(w)
		} else {
			y = row(fineAtXform(q, pos, plain, xform))
		}
		c := col
		if held != nil && held[min(max(int(pos), 0), n-1)] {
			c = hCol
		}
		if prevX >= 0 {
			drawLine(sf, prevX, prevY, x, y, c)
		} else {
			sf.SetPixel(x, y, c)
		}
		prevX, prevY = x, y
	}
}

// fineAtXform is fineAt with an optional per-sample Q8.8 transform applied
// only to the two neighbouring samples read for interpolation.
// TRLC-LINKS: REQ-DSO-021
func fineAtXform(q []uint16, pos float64, plain bool, xform func(uint16) uint16) float64 {
	n := len(q)
	pos = min(max(pos, 0), float64(n-1))
	i := int(pos)
	w0 := q[i]
	if !plain {
		w0 = xform(w0)
	}
	v := qCode(w0)
	if i+1 < n {
		w1 := q[i+1]
		if !plain {
			w1 = xform(w1)
		}
		v += (qCode(w1) - v) * (pos - float64(i))
	}
	return v
}
