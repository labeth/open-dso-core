// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"sync"
	"unsafe"

	"github.com/labeth/open-dso-core/dsp"
)

// What the renderer keeps of a record between redraws of the same frame (the
// display redraws as the HUD changes around it): a dense trace's column
// extremes and an AC-coupled trace's mean. Both are of the raw record;
// coupling, invert, zoom, offset and the plot's rows are applied to them at
// every draw. The display loop and a screen grab may draw at once, so
// nothing kept is handed out: a hit is copied under the lock.

// code is a sample as a record holds it: an 8-bit code or a Q8.8 word.
type code interface{ uint8 | uint16 }

// recordKey names a record: its frame and channel role, its length and
// buffer, and a spread of its samples against a reused Seq.
type recordKey[T code] struct {
	id    traceID
	n     int
	ptr   uintptr // where it lies, only compared: a kept record would stay in memory
	probe [16]T
}

// recordKeyOf is the key of record s (not empty).
// TRLC-LINKS: REQ-DSO-021
func recordKeyOf[T code](id traceID, s []T) recordKey[T] {
	k := recordKey[T]{id: id, n: len(s), ptr: uintptr(unsafe.Pointer(&s[0]))} //nolint:gosec // compared, never read through
	for i := range k.probe {
		k.probe[i] = s[i*(len(s)-1)/(len(k.probe)-1)]
	}
	return k
}

// recordSlots is a slot per channel role: the records' and the zoomed views'.
const recordSlots = zoomTraceID + MaxChans

// recordValues keeps a value worked out over each channel's whole record.
type recordValues[T code, V any] struct {
	mu   sync.Mutex
	slot [recordSlots]struct {
		key recordKey[T]
		v   V
	}
}

// of is work(s), kept for record id (a zero seq is never kept).
// TRLC-LINKS: REQ-DSO-021
func (c *recordValues[T, V]) of(id traceID, s []T, work func([]T) V) V {
	if id.seq == 0 || len(s) == 0 {
		return work(s)
	}
	key := recordKeyOf(id, s)
	slot := &c.slot[id.ch%len(c.slot)]
	c.mu.Lock()
	hit, v := slot.key == key, slot.v
	c.mu.Unlock()
	if hit {
		return v
	}
	v = work(s)
	c.mu.Lock()
	slot.key, slot.v = key, v
	c.mu.Unlock()
	return v
}

// dcShifts are the records' AC coupling shifts (dsp.DCShift), qMeans the
// means of their Q8.8 words.
var (
	dcShifts recordValues[uint8, int]
	qMeans   recordValues[uint16, float64]
)

// denseCols are a dense trace's per-column extremes and last sample.
type denseCols[T code] struct {
	mn, mx, last []T // a column each
}

// grow gives c room for ncols columns; it keeps the widest it saw.
// TRLC-LINKS: REQ-DSO-021
func (c *denseCols[T]) grow(ncols int) {
	if len(c.mn) < ncols {
		buf := make([]T, 3*ncols)
		c.mn, c.mx, c.last = buf[:ncols], buf[ncols:2*ncols], buf[2*ncols:]
	}
}

// copyFrom makes c the first ncols columns of o.
// TRLC-LINKS: REQ-DSO-021
func (c *denseCols[T]) copyFrom(o *denseCols[T], ncols int) {
	c.grow(ncols)
	copy(c.mn, o.mn[:ncols])
	copy(c.mx, o.mx[:ncols])
	copy(c.last, o.last[:ncols])
}

// denseKey names a dense trace's columns: the record and the window.
type denseKey[T code] struct {
	rec       recordKey[T]
	win, cols int
	left      float64
}

// denseCache keeps the column extremes of the last traces drawn, one slot
// per channel role: scanning a deep record is most of an LCD frame's cost.
type denseCache[T code] struct {
	mu   sync.Mutex
	slot [recordSlots]struct {
		key  denseKey[T]
		cols denseCols[T]
	}
}

var (
	denseCache8  denseCache[uint8]
	denseCache16 denseCache[uint16]
)

var (
	denseColsPool   = sync.Pool{New: func() any { return new(denseCols[uint8]) }}
	denseCols16Pool = sync.Pool{New: func() any { return new(denseCols[uint16]) }}
)

// getDenseCols borrows columns from denseColsPool.
// TRLC-LINKS: REQ-DSO-021
func getDenseCols() *denseCols[uint8] {
	if c, ok := denseColsPool.Get().(*denseCols[uint8]); ok {
		return c
	}
	return new(denseCols[uint8])
}

// getDenseCols16 borrows columns from denseCols16Pool.
// TRLC-LINKS: REQ-DSO-021
func getDenseCols16() *denseCols[uint16] {
	if c, ok := denseCols16Pool.Get().(*denseCols[uint16]); ok {
		return c
	}
	return new(denseCols[uint16])
}

// denseColumns puts in c the extremes and last samples of the ncols columns
// showing record sig from left, win samples across.
// TRLC-LINKS: REQ-DSO-021
func denseColumns(c *denseCols[uint8], id traceID, sig []uint8, left float64, win, ncols int) {
	denseCache8.columns(c, id, sig, left, win, ncols, false, dsp.MinMax8Spans)
}

// denseColumns16 is denseColumns for Q8.8 words.
// TRLC-LINKS: REQ-DSO-021
func denseColumns16(c *denseCols[uint16], id traceID, q []uint16, left float64, win, ncols int) {
	denseCache16.columns(c, id, q, left, win, ncols, true, dsp.MinMax16Spans)
}

// columns fills c as denseColumns says, spans finding the extremes; late as
// in scanColumns.
// TRLC-LINKS: REQ-DSO-021
func (d *denseCache[T]) columns(c *denseCols[T], id traceID, s []T, left float64, win, ncols int, late bool, spans func(s []T, lo, hi []int32, mn, mx []T)) {
	ncols = min(max(ncols, 1), MaxW)
	if id.seq == 0 {
		scanColumns(c, s, left, win, ncols, late, spans)
		return
	}
	key := denseKey[T]{rec: recordKeyOf(id, s), win: win, cols: ncols, left: left}
	slot := &d.slot[id.ch%len(d.slot)]
	d.mu.Lock()
	hit := slot.key == key
	if hit {
		c.copyFrom(&slot.cols, ncols)
	}
	d.mu.Unlock()
	if hit {
		return
	}
	scanColumns(c, s, left, win, ncols, late, spans)
	d.mu.Lock()
	slot.key = key
	slot.cols.copyFrom(c, ncols)
	d.mu.Unlock()
}

// spanIdx holds the columns' first and last samples.
type spanIdx struct{ lo, hi [MaxW]int32 }

var spanIdxPool = sync.Pool{New: func() any { return new(spanIdx) }}

// scanColumns reads the columns off record s. late divides by the columns
// after multiplying by the window, as the Q8.8 traces' columns always were:
// the two round differently, and a sample would change columns.
// TRLC-LINKS: REQ-DSO-021
func scanColumns[T code](c *denseCols[T], s []T, left float64, win, ncols int, late bool, spans func(s []T, lo, hi []int32, mn, mx []T)) {
	c.grow(ncols)
	idx, ok := spanIdxPool.Get().(*spanIdx)
	if !ok {
		idx = new(spanIdx)
	}
	defer spanIdxPool.Put(idx)
	loIdx, hiIdx := idx.lo[:ncols], idx.hi[:ncols]
	end := c.last[:ncols]
	n := len(s)
	step, den := float64(win)/float64(ncols), 1.0
	if late {
		step, den = float64(win), float64(ncols)
	}
	// From a non-negative left every position is non-negative, so the
	// floor is the conversion's truncation: no range test a column (a float
	// compare stalls this core's pipeline).
	trunc := left >= 0 && left+float64(ncols+1)*step/den < 1<<31
	next := floorInt(left)
	for x := range end {
		lo := next // column x starts where x-1 ended
		d := float64(x+1) * step
		if late {
			d /= den
		}
		if pos := left + d; trunc {
			next = int(pos)
		} else {
			next = floorInt(pos)
		}
		// The end is held to the held start: a column left of the record (a
		// pan past its start) has both below 0.
		lo = min(max(lo, 0), n-1)
		hi := min(max(next-1, lo), n-1)
		loIdx[x], hiIdx[x] = int32(lo), int32(hi) //nolint:gosec // a record's length fits int32
		end[x] = s[hi]
	}
	spans(s, loIdx, hiIdx, c.mn[:ncols], c.mx[:ncols])
}
