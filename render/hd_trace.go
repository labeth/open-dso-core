// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"math/bits"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// The touch layout's traces drawn by software: Bus, Measure, FFT, Zoom,
// Focus and the light skins have no other way, a drawer beside Scope may
// need it. The pixels of a trace are fine.go's; the way there is not.
//
// A 1024-wide page of 32-bit pixels has its rows 4096 bytes apart. Drawn
// down a column, every pixel is another cache line, and lines 4096 bytes
// apart fall into the same few places of the processor's caches: each pixel
// waits for memory. So the traces are drawn a row at a time. Each column's
// span is two marks, at its first row and below its last; going down the
// rows, the marks turn bits of a row mask on and off, and the runs of bits
// are the pixels. A trace under another is masked by it, so each pixel is
// written once, whatever the signals.

// hdMaxTraces is how many traces one plot draws (the afterglow keeps the
// trace's number in three bits).
const hdMaxTraces = 8

// hdFresh is the afterglow level of a pixel just drawn; 0 is none.
const hdFresh = 31

// HDForever is the persistence that never fades.
const HDForever = time.Duration(math.MaxInt64)

// HDTrace is one trace and its look.
type HDTrace struct {
	Rec   *sample.Trace // its samples; nil draws nothing
	Color Color
	Halo  Color   // a pixel around the line; 0: none
	Zoom  float64 // vertical magnification about the centre line; 0: 1
	Shift float64 // divisions up from where the record has it, after Zoom and Inv
	Cpl   int     // dsp.CoupleDC, CoupleAC, CoupleGND
	Inv   bool
}

// HDPlot is what an HDTracer draws.
type HDPlot struct {
	R      image.Rectangle // the plot's place on the canvas; ±4 divisions on its edges
	Traces []HDTrace       // the last on top, at most hdMaxTraces
	// From and Span are the samples across the plot: Span samples from
	// sample From on. Beyond the record its nearest sample repeats.
	From float64
	Span int
	// Seq is the frame's (sample.Frame.Seq): the same one again needs no
	// new look at the record. 0 always looks.
	Seq    uint64
	Flags  sample.ContentFlag // the frame's: Interp joins samples, Envelope draws Min and Max
	Ground Color              // what old traces fade to
	// Persist is how long a trace stays (0: none, HDForever), Since the
	// time since the last picture.
	Persist, Since time.Duration
}

// SetWindow shows the part w of the record (touchui.View.Window: 0 its
// start, 1 its end), of n samples.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (p *HDPlot) SetWindow(n int, w [2]float64) {
	p.From = w[0] * float64(n)
	if r := math.Round(p.From); math.Abs(r-p.From) < 1e-6 { // a whole sample stays one
		p.From = r
	}
	p.Span = max(int(math.Round((w[1]-w[0])*float64(n))), 1)
}

// HDTracer draws one plot's traces and keeps what the next picture can use
// again: the columns read off the record, and the afterglow. A picture of an
// unchanged size allocates nothing. It belongs to one goroutine; a picture
// with two plots (Zoom) has two.
type HDTracer struct {
	w, h  int
	words int // of a row mask
	plot  plotArea
	idx   hdIndex
	table hdTable
	lanes [hdMaxTraces]hdLane
	cover []uint64 // the row's pixels taken by the traces above
	fresh []uint64 // those of them that are lines, not halo
	glow  hdGlow
}

// hdLane is one trace of a tracer.
type hdLane struct {
	key          hdKey
	mn, mx, last []uint16 // a column each, in the record's words
	mean         float64  // of the record as Q8.8 words, for AC
	wide         []uint16 // an 8-bit record's words
	top, bot     []int16  // the column's rows
	y0, y1       int      // the trace's first and last row
	head         []int16  // a row's first mark, plus one
	next         []int16  // a mark's next in its row, plus one
	// prev, cur and ahead are the masks of the row above, the row drawn and
	// the row below.
	prev, cur, ahead []uint64
	held             []uint64
	anyHeld          bool
	pix              Color
	halo             Color
}

// hdKey names the columns a lane holds.
type hdKey struct {
	rec     recordKey[uint16]
	from    float64
	span, w int
	interp  bool // the columns were not looked for
}

// hdIndex holds each column's first and last sample.
type hdIndex struct {
	n, w       int
	left, span float64
	lo, hi     []int32
}

// Clear forgets the afterglow: the settings changed, old traces mean nothing.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t *HDTracer) Clear() { t.glow.clear() }

// Draw draws the plot's traces, over what is on the canvas. It leaves every
// other pixel as it is.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t *HDTracer) Draw(sf Canvas, p *HDPlot) {
	w, h := min(p.R.Dx(), MaxW), p.R.Dy()
	if w <= 0 || h <= 0 || h > math.MaxInt16-2 {
		return
	}
	t.resize(sf, w, h)
	n := min(len(p.Traces), hdMaxTraces)
	for i := range p.Traces[:n] {
		t.prepare(&t.lanes[i], &p.Traces[i], p)
	}
	t.glow.start(p, n)
	page := hdPageOf(sf, p.R)
	t.rows(&page, n)
}

// resize gives the tracer room for w columns and h rows.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t *HDTracer) resize(sf Canvas, w, h int) {
	if t.w == w && t.h == h {
		return
	}
	t.w, t.h, t.words = w, h, (w+63)/64
	t.plot = plotArea{w: w, h: h, bot: h - 1, m: winMetrics(metricsOf(sf), w, h)}
	t.cover, t.fresh = make([]uint64, t.words), make([]uint64, t.words)
	t.idx = hdIndex{lo: make([]int32, w), hi: make([]int32, w)}
	t.glow = hdGlow{}
	t.lanes = [hdMaxTraces]hdLane{} // each finds its room when first used
}

// room gives the lane its buffers for w columns and h rows.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (l *hdLane) room(w, h, words int) {
	if len(l.top) == w {
		return
	}
	u16 := make([]uint16, 3*w)
	l.mn, l.mx, l.last = u16[:w:w], u16[w:2*w:2*w], u16[2*w:]
	i16 := make([]int16, 4*w+h+1)
	l.top, l.bot, l.next, l.head = i16[:w:w], i16[w:2*w:2*w], i16[2*w:4*w:4*w], i16[4*w:]
	u64 := make([]uint64, 4*words)
	l.prev, l.cur, l.ahead, l.held = u64[:words:words], u64[words:2*words:2*words], u64[2*words:3*words:3*words], u64[3*words:]
}

// prepare works out the rows each column of trace tr covers and marks them.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402, REQ-DSO-096
func (t *HDTracer) prepare(l *hdLane, tr *HDTrace, p *HDPlot) {
	l.y0, l.y1 = 1, 0 // nothing
	if tr.Rec == nil {
		return
	}
	l.room(t.w, t.h, t.words)
	l.pix, l.halo = tr.Color, tr.Halo
	cpd := float64(defaultCodesPerDiv)
	if tr.Rec.CodesPerDiv > 0 {
		cpd = tr.Rec.CodesPerDiv8()
	}
	t.plot.setCodesPerDiv(cpd)
	if p.Flags.Has(sample.Envelope) && hdEnvelopeLen(tr.Rec) > 0 {
		t.envelope(l, tr, p)
	} else if !t.record(l, tr, p) {
		return
	}
	l.mark()
}

// hdRows maps a record's words to a plot's rows.
type hdRows struct {
	view   wordView
	z      float64
	shift  float64 // codes of the 8-bit view
	p      *plotArea
	format sample.CodeFormat
	direct bool // the words are Q8.8 as they are
	table  *[4096]int16
}

// hdTable is the row of each code of a 12-bit converter: the channels of a
// frame share it, and it lasts until the plot, the zoom or the scale changes.
type hdTable struct {
	made bool
	p    plotArea
	z    float64
	up   float64
	inv  bool
	row  [4096]int16
}

// rowsOf is the mapping for trace tr.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402, REQ-DSO-096
func (t *HDTracer) rowsOf(tr *HDTrace, mean float64) hdRows {
	r := hdRows{
		view: wordView{cpl: tr.Cpl, inv: tr.Inv, mean: mean}, z: tr.Zoom, shift: tr.Shift * t.plot.cpd, p: &t.plot,
		format: tr.Rec.Format, direct: hdDirect(tr.Rec),
	}
	if !(r.z > 0) {
		r.z = 1
	}
	if tr.Cpl != dsp.CoupleDC || !r.direct || r.format.Shift != 4 {
		return r
	}
	if b := &t.table; !b.made || b.p != t.plot || b.z != r.z || b.up != r.shift || b.inv != tr.Inv {
		b.made, b.p, b.z, b.up, b.inv = true, t.plot, r.z, r.shift, tr.Inv
		for i := range b.row {
			b.row[i] = r.of(uint16(i) << 4)
		}
	}
	r.table = &t.table.row
	return r
}

// hdDirect reports whether trace tr's words are Q8.8 as they are: a
// converter's whose codes stand left-aligned about 0x8000, or words the lane
// reads as Q8.8 already.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func hdDirect(tr *sample.Trace) bool {
	f := &tr.Format
	return f.Storage != sample.U16 || f.Mid == sample.Mid8<<8 && int(f.Bits)+int(f.Shift)+int(f.Frac) == 16
}

// code is word w on the 8-bit view, coupled and inverted.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402, REQ-DSO-096
func (r *hdRows) code(w uint16) float64 {
	if !r.direct {
		w = r.format.Q88(uint32(w))
	}
	return qCode(r.view.of(w))
}

// at is the row of a code of the 8-bit view, as drawFineTraceID's.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (r *hdRows) at(code float64) int16 {
	return int16(r.p.sy(sample.Mid8 + (code-sample.Mid8)*r.z + r.shift)) //nolint:gosec // a plot row
}

// of is the row of word w.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (r *hdRows) of(w uint16) int16 {
	if r.table != nil && w&15 == 0 {
		return r.table[w>>4]
	}
	return r.far(w)
}

// far is of worked out.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (r *hdRows) far(w uint16) int16 { return r.at(r.code(w)) }

// words are trace tr's samples as the lane reads them: a 16-bit record's own
// (no copy), an 8-bit one's precision words, or its codes widened.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (l *hdLane) words(tr *sample.Trace) []uint16 {
	if tr.Format.Storage == sample.U16 {
		return tr.Codes16[:min(max(tr.Valid, 0), len(tr.Codes16))]
	}
	n := min(max(tr.Valid, 0), max(len(tr.Codes8), len(tr.Precision)))
	if n > 0 && len(tr.Precision) >= n {
		return tr.Precision[:n]
	}
	n = min(n, len(tr.Codes8))
	if cap(l.wide) < n {
		l.wide = make([]uint16, n)
	}
	l.wide = l.wide[:n]
	for i, c := range tr.Codes8[:n] {
		l.wide[i] = uint16(c) << 8
	}
	return l.wide
}

// record finds the rows of a record's samples: each column's extent joined
// to the last column's end, or with few samples the line through them. It
// reports whether there is anything.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402, REQ-DSO-096
func (t *HDTracer) record(l *hdLane, tr *HDTrace, p *HDPlot) bool {
	q := l.words(tr.Rec)
	n := len(q)
	if n == 0 || p.Span <= 0 {
		return false
	}
	span := min(p.Span, n)
	interp := p.Flags.Has(sample.Interp)
	key := hdKey{rec: recordKeyOf(traceID{seq: p.Seq, ch: tr.Rec.Ch}, q), from: p.From, span: span, w: t.w, interp: interp}
	fresh := p.Seq == 0 || key != l.key
	if fresh {
		l.key = key
		l.mean = math.NaN() // worked out when AC asks for it
		l.markHeld(tr.Rec, n, p.From, float64(span), t.w, interp)
	}
	if tr.Cpl == dsp.CoupleAC && math.IsNaN(l.mean) {
		l.mean = hdMean(tr.Rec, q)
	}
	rows := t.rowsOf(tr, l.mean)
	if interp || !(float64(span) > 1.5*float64(t.w)) {
		l.line(q, &rows, p.From, float64(span), interp)
		return true
	}
	if fresh {
		t.idx.find(n, p.From, float64(span))
		hdMinMax16(q, t.idx.lo, t.idx.hi, l.mn, l.mx)
		for x, i := range t.idx.hi {
			l.last[x] = q[i]
		}
	}
	l.dense(&rows)
	return true
}

// hdMean is the mean of trace tr's words q as Q8.8.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402, REQ-DSO-096
func hdMean(tr *sample.Trace, q []uint16) float64 {
	m := meanQ16(q)
	if hdDirect(tr) {
		return m
	}
	return (m-float64(tr.Format.Mid))*256/tr.Format.Unit8() + sample.Mid8*256
}

// find works out the columns' samples: span samples from left on, across a
// record of n. The last ones found are kept: the channels of a frame share
// them.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (d *hdIndex) find(n int, left, span float64) {
	w := len(d.lo)
	if d.n == n && d.w == w && d.left == left && d.span == span {
		return
	}
	d.n, d.w, d.left, d.span = n, w, left, span
	next := floorInt(left)
	for x := range d.lo {
		lo := next // column x starts where x-1 ended
		next = floorInt(left + float64(x+1)*span/float64(w))
		lo = min(max(lo, 0), n-1)
		d.lo[x], d.hi[x] = int32(lo), int32(min(max(next-1, lo), n-1)) //nolint:gosec // a record's length fits int32
	}
}

// dense finds each column's rows from its extremes.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (l *hdLane) dense(rows *hdRows) {
	mn, mx := l.mn, l.mx
	if rows.view.inv {
		mn, mx = mx, mn
	}
	prev := rows.of(mx[0]) // the first column joins nothing
	gap := false
	for x := range l.top {
		if l.gap(x) {
			gap = true
			l.top[x], l.bot[x] = 1, 0 // empty
			continue
		}
		if gap { // nor does the first after a gap
			prev, gap = rows.of(mx[x]), false
		}
		l.top[x], l.bot[x] = min(rows.of(mx[x]), prev), max(rows.of(mn[x]), prev)
		prev = rows.of(l.last[x])
	}
}

// line finds each column's rows from the line through the samples (interp),
// or through the nearest one of each column. A step between two columns is
// shared by them, as stepLinePx draws it.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (l *hdLane) line(q []uint16, rows *hdRows, left, span float64, interp bool) {
	n, w := len(q), float64(len(l.top))
	prev := int16(0)
	for x := range l.top {
		if l.gap(x) {
			l.top[x], l.bot[x] = 1, 0 // empty
			continue
		}
		pos := min(max(left+float64(x)*span/w, 0), float64(n-1))
		i := int(pos)
		v := rows.code(q[i])
		if interp && i+1 < n {
			v += (rows.code(q[i+1]) - v) * (pos - float64(i))
		}
		y := rows.at(v)
		l.top[x], l.bot[x] = y, y
		if x == 0 || l.gap(x-1) { // joins nothing
			prev = y
			continue
		}
		if y > prev {
			mid := prev + (y-prev)>>1
			l.bot[x-1] = max(l.bot[x-1], mid)
			l.top[x] = min(mid+1, y)
		} else if y < prev {
			mid := prev - (prev-y)>>1
			l.top[x-1] = min(l.top[x-1], mid)
			l.bot[x] = max(mid-1, y)
		}
		prev = y
	}
}

// gap says that no capture covered column x: it stays empty, and no line leads
// across it.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (l *hdLane) gap(x int) bool { return l.anyHeld && l.held[x>>6]>>(x&63)&1 != 0 }

// markHeld notes the columns whose samples no capture covered, and those that lie
// off the record's n samples.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (l *hdLane) markHeld(tr *sample.Trace, n int, left, span float64, w int, interp bool) {
	l.anyHeld = false
	var held []bool
	if len(tr.Held) >= n {
		held = tr.Held[:n]
	}
	if held == nil && !offRecord(left, span, n) {
		return
	}
	clear(l.held)
	dense := !interp && span > 1.5*float64(w)
	for x := range w {
		pos := left + float64(x)*span/float64(w)
		at := pos <= -1 || pos >= float64(n) || held != nil && held[max(int(pos), 0)]
		if dense {
			at = columnHeld(held, n, left, int(span), w, x)
		}
		if at {
			l.held[x>>6] |= 1 << (x & 63)
			l.anyHeld = true
		}
	}
}

// hdEnvelopeLen is how many pairs of extremes trace tr's display envelope
// has.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func hdEnvelopeLen(tr *sample.Trace) int {
	return max(min(len(tr.Min16), len(tr.Max16)), min(len(tr.Min8), len(tr.Max8)))
}

// envelope finds the rows between the least minimum and the greatest maximum
// of each column. Peak pairs lie two codes apart, so the plot's window counts
// them by halves; an envelope without codes is the whole screen's. A column
// that would not touch the one before it reaches for it.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t *HDTracer) envelope(l *hdLane, tr *HDTrace, p *HDPlot) {
	n := hdEnvelopeLen(tr.Rec)
	left, span := 0.0, float64(n)
	if codes := max(len(tr.Rec.Codes16), len(tr.Rec.Codes8)); codes >= 2*n {
		left, span = p.From/2, float64(min(p.Span, 2*n))/2
	}
	mn, mx := tr.Rec.Min16, tr.Rec.Max16
	l.anyHeld = false
	l.key = hdKey{} // an envelope is short: looked at each time
	t.idx.find(n, left, span)
	if min(len(mn), len(mx)) == n {
		hdMinMax16(mx, t.idx.lo, t.idx.hi, l.last, l.mx)
		hdMinMax16(mn, t.idx.lo, t.idx.hi, l.mn, l.last)
	} else {
		for x, a := range t.idx.lo {
			lo, hi := tr.Rec.Min8[a], tr.Rec.Max8[a]
			for i := a + 1; i <= t.idx.hi[x]; i++ {
				lo, hi = min(lo, tr.Rec.Min8[i]), max(hi, tr.Rec.Max8[i])
			}
			l.mn[x], l.mx[x] = uint16(lo)<<8, uint16(hi)<<8
		}
	}
	if tr.Cpl == dsp.CoupleAC {
		l.mean = (hdMean(tr.Rec, l.mn) + hdMean(tr.Rec, l.mx)) / 2
	}
	rows := t.rowsOf(tr, l.mean)
	lo, hi := l.mn, l.mx
	if tr.Inv {
		lo, hi = hi, lo
	}
	off := offRecord(left, span, n)
	gap := true // the first column joins nothing
	for x := range l.top {
		if at, step := left+float64(x)*span/float64(t.w), span/float64(t.w); off && (at+step <= 0 || at >= float64(n)) {
			gap = true
			l.top[x], l.bot[x] = 1, 0 // off the record: empty
			continue
		}
		top, bot := rows.of(hi[x]), rows.of(lo[x])
		if !gap {
			top, bot = min(top, l.bot[x-1]+1), max(bot, l.top[x-1]-1)
		}
		l.top[x], l.bot[x], gap = top, bot, false
	}
}

// mark puts each column's two marks into the rows' lists.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (l *hdLane) mark() {
	clear(l.head)
	y0, y1 := int16(math.MaxInt16), int16(-1)
	head, next, bot := l.head, l.next, l.bot[:len(l.top)]
	for x, a := range l.top {
		b := bot[x]
		if b < a {
			continue // a gap
		}
		y0, y1 = min(y0, a), max(y1, b)
		next[2*x], head[a] = head[a], int16(2*x+1)
		next[2*x+1], head[b+1] = head[b+1], int16(2*x+2)
	}
	l.y0, l.y1 = int(y0), int(y1)
	clear(l.prev)
	clear(l.cur)
	clear(l.ahead)
}

// step moves the lane's masks a row down: ahead becomes row y.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (l *hdLane) step(y int) {
	l.prev, l.cur, l.ahead = l.cur, l.ahead, l.prev
	copy(l.ahead, l.cur)
	if y >= len(l.head) {
		return
	}
	for m := l.head[y]; m != 0; m = l.next[m-1] {
		x := (m - 1) >> 1
		l.ahead[x>>6] ^= 1 << (x & 63)
	}
}

// rows draws the first n lanes, going down, and where they leave room the
// afterglow.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t *HDTracer) rows(page *hdPage, n int) {
	y0, y1 := t.glow.y0, t.glow.y1
	for i := range t.lanes[:n] {
		if l := &t.lanes[i]; l.y0 <= l.y1 {
			y0, y1 = min(y0, max(l.y0-1, 0)), max(y1, min(l.y1+1, t.h-1))
		}
	}
	for y := y0; y <= y1; y++ {
		page.row(y)
		t.row(page, y, n)
		if t.glow.on {
			t.glow.fade(page, y, t.fresh, t.cover)
		}
	}
}

// row draws the lanes' pixels of row y, the top one first: what it covers the
// others leave out.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t *HDTracer) row(page *hdPage, y, n int) {
	clear(t.cover)
	clear(t.fresh)
	for i := n - 1; i >= 0; i-- {
		l := &t.lanes[i]
		if l.y0 > l.y1 || y < l.y0-1 || y > l.y1+1 {
			continue
		}
		if y == max(l.y0-1, 0) { // the masks' first row: nothing is above it
			l.step(y)
		}
		l.step(y + 1)
		if y >= l.y0 && y <= l.y1 {
			t.paintLine(page, l, y, i)
		}
		if l.halo != 0 {
			t.paintHalo(page, l)
		}
	}
}

// paintLine draws lane l's own pixels of the row.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t *HDTracer) paintLine(page *hdPage, l *hdLane, y, i int) {
	cover := t.cover[:len(l.cur)]
	for k, m := range l.cur {
		m &^= cover[k]
		if m == 0 {
			continue
		}
		cover[k] |= m
		if t.glow.on {
			t.fresh[k] |= m
			t.glow.put(y, k, m, i)
		}
		page.paint(k, m, l.pix)
	}
}

// paintHalo draws what is left free a pixel above, below and left of the
// line. Not right of it: an edge is two pixels wide with its halo.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (t *HDTracer) paintHalo(page *hdPage, l *hdLane) {
	cur := l.cur
	prev, ahead, cover := l.prev[:len(cur)], l.ahead[:len(cur)], t.cover[:len(cur)]
	for k, c := range cur {
		m := c>>1 | prev[k] | ahead[k]
		if k+1 < len(cur) {
			m |= cur[k+1] << 63
		}
		if m &^= cover[k]; m != 0 {
			cover[k] |= m
			page.paint(k, m, l.halo)
		}
	}
}

// hdPage is the plot's part of a canvas: its pixels where they are words in
// memory, else the canvas's methods.
type hdPage struct {
	pix    []uint32 // from the plot's first pixel
	stride int
	opaque uint32
	line   []uint32 // the row drawn
	sf     Canvas
	x0, y0 int
	y, w   int
}

// hdPageOf is rectangle r of canvas sf.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func hdPageOf(sf Canvas, r image.Rectangle) hdPage {
	p := hdPage{sf: sf, x0: r.Min.X, y0: r.Min.Y, w: min(r.Dx(), MaxW)}
	if m, ok := sf.(*Image32); ok && r.In(image.Rect(0, 0, m.w, m.h)) {
		p.pix, p.stride, p.opaque = m.pix[r.Min.Y*m.s+r.Min.X:], m.s, m.opaque
	}
	return p
}

// row makes y the row drawn.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (p *hdPage) row(y int) {
	p.y = y
	if p.pix != nil {
		p.line = p.pix[y*p.stride : y*p.stride+p.w]
	}
}

// paint draws the pixels of mask word k (bit 0 is column 64k) in colour c.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (p *hdPage) paint(k int, m uint64, c Color) {
	if p.pix != nil {
		hdRuns(p.line[64*k:], m, uint32(c)|p.opaque)
		return
	}
	for ; m != 0; m &= m - 1 {
		p.sf.SetPixel(p.x0+64*k+bits.TrailingZeros64(m), p.y0+p.y, c)
	}
}

// hdRuns writes v where m has bits: the short runs of an edge or a halo bit
// by bit, a longer one at once.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func hdRuns[P uint8 | uint32](px []P, m uint64, v P) {
	if len(px) < 64 { // the row's last columns
		for ; m != 0; m &= m - 1 {
			px[bits.TrailingZeros64(m)] = v
		}
		return
	}
	p := (*[64]P)(px)
	for m != 0 {
		a := bits.TrailingZeros64(m)
		if m>>a&15 != 15 {
			p[a&63] = v
			m &= m - 1
			continue
		}
		n := bits.TrailingZeros64(^(m >> a))
		m &= m + m&-m // without its lowest run
		run := p[a&63:][:n]
		for x := range run {
			run[x] = v
		}
	}
}

// set draws one pixel.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func (p *hdPage) set(x int, c Color) {
	if p.pix == nil {
		p.sf.SetPixel(p.x0+x, p.y0+p.y, c)
		return
	}
	p.line[x] = uint32(c) | p.opaque
}
