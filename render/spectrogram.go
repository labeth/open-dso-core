// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Spectrogram ("FFT over time"): a scrolling waterfall of Hann-windowed
// magnitude spectra — X = frequency, Y = time (newest at top), colour = dB.
// One new row + a one-row scroll per frame (docs/spectrogram-plan.md). The LCD
// loop owns it and feeds fresh frames; Render blits its image so Render stays
// pure (screenshot-safe).

// The waterfall's place in the plot (margins for the dB key, the status
// line and the frequency axis), and its heatmap's resolution: the plot it
// fills on the 800×480 panel, scaled to any other plot.
const (
	sgX0     = 56 // left of the heatmap (room for dB axis on the left key)
	sgY0     = 22 // top
	sgRight  = 18 // right margin
	sgBottom = 26 // bottom margin (room for the frequency axis)
	sgCols   = 800 - sgRight - sgX0
	sgRows   = 480 - sgBottom - sgY0
)

// Spectrogram is the scrolling image plus the last effective Nyquist (for the
// frequency axis). Not safe for concurrent Push; the LCD loop is the only
// writer.
// TRLC-LINKS: REQ-DSO-068
type Spectrogram struct {
	// PerCode is volts at the probe tip a code of the frames pushed (0: not
	// known), Now the clock their rows are timed by (nil: time.Now). The pushing
	// side alone reads and sets them.
	PerCode float64
	Now     func() time.Time

	img     []Color    // sgRows rows of sgCols, a ring (imgRow)
	mu565   sync.Mutex // all but the above and rowBuf: a screen grab blits beside the display, which pushes rows
	lvl     []uint8    // each pixel's level (sgLevel), for a scale that changes
	peak    []float32  // each image row's largest level, dB
	at      []time.Time
	gap     []bool        // an image row whose next older one was captured long before it
	pace    time.Duration // the usual time between captures
	topDB   float64       // the level at the top of the colours, a multiple of ten
	volts   bool          // the levels are dBV, else dB under the converter's full scale
	img565  []uint16      // img in RGB565, a row converted when an RGB565 canvas first shows it
	ok565   []bool        // the rows of img565 that hold their img row
	top     int           // the image row the newest row is on (imgRow)
	effNyq  float64       // Hz at the right edge of the heatmap
	rows    int           // rows painted so far (for the "warming up" hint)
	floorDB float64       // colour-map floor (dB below topDB)

	rowBuf framecalc.RowBuf // room for a push's spectra
}

// NewSpectrogram allocates the waterfall image.
// TRLC-LINKS: REQ-DSO-068
func NewSpectrogram() *Spectrogram {
	return &Spectrogram{
		img: make([]Color, sgCols*sgRows), img565: make([]uint16, sgCols*sgRows), ok565: make([]bool, sgRows), lvl: make([]uint8, sgCols*sgRows),
		peak: make([]float32, sgRows), at: make([]time.Time, sgRows), gap: make([]bool, sgRows), topDB: math.Inf(-1), floorDB: sgFloorDB,
	}
}

// sgFloorDB is how far under their top the colours reach.
const sgFloorDB = -70

// inferno-like ramp segments: monotone in brightness so higher dB reads hotter.
var (
	heatBase = [6][3]float64{
		{0, 0, 0}, {40, 0, 90}, {130, 20, 90}, {200, 50, 20}, {240, 150, 10}, {250, 220, 80},
	}
	heatDelta = [6][3]float64{
		{40, 0, 90}, {90, 20, 0}, {70, 30, -70}, {40, 100, -10}, {10, 70, 70}, {5, 35, 175},
	}
)

// heat maps t∈[0,1] to a perceptual black→blue→cyan→green→yellow→red→white
// ramp (RGB565). Monotone in brightness so higher dB always reads "hotter".
// TRLC-LINKS: REQ-DSO-068
func heat(t float64) Color {
	// Total in t: a NaN (from a degenerate 0·Inf in the paint math) must not
	// reach int(NaN) → a garbage stops[] index. NaN and the low tail → black.
	if math.IsNaN(t) || t <= 0 {
		return rgb(0, 0, 0)
	}
	if t >= 1 {
		return rgb(255, 255, 255)
	}
	// six segments across the ramp
	const seg = 6.0
	s := t * seg
	// defensive: keep the index in range whatever float slips through
	i := min(max(int(s), 0), 5)
	f := s - float64(i)
	b, d := &heatBase[i], &heatDelta[i]
	return rgb(uint8(b[0]+d[0]*f), uint8(b[1]+d[1]*f), uint8(b[2]+d[2]*f))
}

// Push takes the frame's record as spectrogram rows, scrolls the image down
// by their count and paints them, the newest on top. Ch selects the source
// channel. The rows have the span of the FFT view's spectrum
// (framecalc.Spectrum, cached per frame), so the waterfall covers the span
// the SPECTRUM caption and the web's FFT and waterfall show (a 2048-point
// stride of its own drew 0 to 20.8 MHz under a caption of 0 to 83.3 MHz); a
// record of several 2048-point stretches gives a row each
// (framecalc.SpectrumRows), so the waterfall fills that many times faster
// than a row a capture. Rows of another span would sit at the wrong
// frequencies of the one axis: the waterfall starts anew. A colour is one level
// in the whole picture: a tone switched off leaves the rows after it dark.
// effNyq is the frame's Nyquist, for a frame without a sample interval.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) Push(f *sample.Frame, ch int, effNyq float64) {
	f = view8(f)
	if f == nil || f.Codes8Len() == 0 {
		return
	}
	sampleS := f.SampleS
	if !(sampleS > 0) && effNyq > 0 {
		sampleS = 0.5 / effNyq
	}
	rows := framecalc.SpectrumRows(f, ch, sampleS, &sg.rowBuf)
	n := 0
	for _, sp := range rows {
		if len(sp.Mags) >= 2 && sp.Peak > 0 {
			rows[n] = sp
			n++
		}
	}
	if n == 0 {
		return
	}
	sg.mu565.Lock() // a screen grab gets the waterfall before the push or after it
	defer sg.mu565.Unlock()
	span, volts := rows[n-1].SpanHz, sg.PerCode > 0
	if sg.rows > 0 && (math.Abs(span-sg.effNyq) > 1e-6*sg.effNyq || volts != sg.volts) { // the rows there are on other axes
		sg.clear()
	}
	sg.effNyq, sg.volts = span, volts
	gain := 1.0 / 128 // a sine as large as the converter's range is 0 dB
	if volts {
		gain = sg.PerCode / math.Sqrt2
	}
	now := time.Now
	if sg.Now != nil {
		now = sg.Now
	}
	n = min(n, sgRows)
	sg.scroll(n)
	sg.rows = min(sg.rows+n, sgRows)
	for i := range n { // the newest (last) stretch on the top row
		sp := &rows[i]
		sg.keepRow(n-1-i, sp.Mags, sp.Peak, gain*4/float64(max(sp.N, 1))) // a sine of amplitude A codes reads A*N/4
	}
	sg.stamp(n, now())
	if sg.rescale() {
		n = sg.rows
	}
	sg.paint(n)
}

// scroll moves the heatmap down n rows, the oldest dropping off the bottom:
// the image's rows are a ring (imgRow), so the newest rows take the oldest
// ones' place and nothing moves. Copying the whole heatmap down a push read
// and wrote 600 KB of memory the core cannot cache.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) scroll(n int) {
	n = min(n, sgRows)
	sg.top = (sg.top - n + sgRows) % sgRows
}

// imgRow is the image row that holds waterfall row r (0 the newest, at the
// top of the heatmap, to sgRows-1 the oldest).
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) imgRow(r int) int {
	r += sg.top
	if r >= sgRows {
		r -= sgRows
	}
	return r
}

// The levels kept: one byte a pixel, in steps of sgStepDB from sgLeastDB, 0 for
// what the colours never show. They span more than an 8-bit record on any
// volts scale.
const (
	sgLeastDB = -120.0
	sgStepDB  = 0.75
)

// sgLevel is level db as a pixel keeps it.
// TRLC-LINKS: REQ-DSO-068
func sgLevel(db float64) uint8 {
	return uint8(min(max((db-sgLeastDB)/sgStepDB+1.5, 1), 255))
}

// floor is the colour map's lowest level under its top.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) floor() float64 {
	if f := sg.floorDB; f < 0 && !math.IsInf(f, 0) { // NaN or >=0 would make the slope Inf/NaN
		return f
	}
	return sgFloorDB
}

// keepRow keeps the half spectrum mags (peak its largest) as the levels of
// waterfall row r (0 the newest): column x is a frequency bin. gain is what a
// magnitude is times to be a level's amplitude. The caller holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) keepRow(r int, mags []float64, peak, gain float64) {
	r = sg.imgRow(r)
	row := sg.lvl[r*sgCols : (r+1)*sgCols]
	half := len(mags)
	sg.peak[r] = float32(20 * framecalc.Log10(peak*gain+1e-30))
	// Most bins lie under the floor, drawn black whatever the scale: its top is
	// never under a row's own peak. Those skip the logarithm.
	cut := 0.95 * peak * math.Pow(10, sg.floor()/20)
	at := steps(half, sgCols)
	for x := range sgCols {
		k0 := at.v
		at.next()
		m := binMax(mags, k0, min(at.v-1, half-1)) // a pixel shows the largest of its bins
		if !(m >= cut) {
			row[x] = 0
			continue
		}
		row[x] = sgLevel(20 * framecalc.Log10(m*gain+1e-30))
	}
}

// rescale moves the colours' top to the ten above the strongest row there is,
// and reports whether it did. It stays while that is less than twelve below
// it, so that a level about a ten does not repaint the picture up and down.
// The caller holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) rescale() bool {
	most := math.Inf(-1)
	for r := range sg.rows {
		most = max(most, float64(sg.peak[sg.imgRow(r)]))
	}
	if math.IsInf(most, 0) || math.IsNaN(most) || most <= sg.topDB && most > sg.topDB-12 {
		return false
	}
	top := 10 * math.Ceil(most/10-1e-6)
	moved := top != sg.topDB
	sg.topDB = top
	return moved
}

// paint colours the newest n rows from their levels. The caller holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) paint(n int) {
	var inks [256]Color
	floor := sg.floor()
	for v := range inks {
		if inks[v] = rgb(0, 0, 0); v > 0 {
			inks[v] = heat(1 - (sgLeastDB+sgStepDB*float64(v-1)-sg.topDB)/floor)
		}
	}
	for r := range n {
		r = sg.imgRow(r)
		sg.ok565[r] = false
		row := sg.img[r*sgCols : (r+1)*sgCols]
		for x, v := range sg.lvl[r*sgCols : (r+1)*sgCols] {
			row[x] = inks[v]
		}
	}
}

// stamp times the newest n rows, of one capture, and marks where the capture
// before it was long ago: over a second, and eight times the usual. The caller
// holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) stamp(n int, now time.Time) {
	since, gap := time.Duration(0), false
	if sg.rows > n {
		since = now.Sub(sg.at[sg.imgRow(n)])
		gap = since > time.Second && since > 8*sg.pace
		// a pause is no pace: learnt from it, the next ones would be usual
		if sg.pace += (min(since, 2*sg.pace) - sg.pace) / 4; sg.rows == 2*n {
			sg.pace = since
		}
	}
	for r := range n {
		k := sg.imgRow(r)
		sg.at[k], sg.gap[k] = now, gap && r == n-1
	}
}

// Clear blanks the waterfall.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) Clear() {
	sg.mu565.Lock()
	defer sg.mu565.Unlock()
	sg.clear()
}

// clear is Clear for a caller that holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) clear() {
	clear(sg.img)
	clear(sg.ok565)
	clear(sg.lvl)
	clear(sg.gap)
	sg.rows, sg.top, sg.pace, sg.topDB = 0, 0, 0, math.Inf(-1)
}

// sgLegend is what the margins say of a waterfall drawn.
type sgLegend struct {
	effNyq        float64 // Hz at its right edge
	topDB, spanDB float64 // the level of the hottest colour, and down to black
	volts         bool    // dBV, else dB under the converter's full scale
	age           time.Duration
}

// legend is the waterfall's; its age is how long before the newest row the
// oldest one was captured. The caller holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) legend() sgLegend {
	l := sgLegend{effNyq: sg.effNyq, topDB: sg.topDB, spanDB: -sg.floor(), volts: sg.volts}
	if sg.rows > 0 {
		l.age = sg.at[sg.imgRow(0)].Sub(sg.at[sg.imgRow(sg.rows-1)])
	}
	return l
}

// unit names the levels.
// TRLC-LINKS: REQ-DSO-068
func (l *sgLegend) unit() string {
	if l.volts {
		return "dBV"
	}
	return "dB"
}

// appendLong appends how long d is in one unit: "40 ms", "12 s", "3 min".
// TRLC-LINKS: REQ-DSO-068
func appendLong(b []byte, d time.Duration) []byte {
	if d < time.Second {
		return appendQ(b, max(d.Seconds(), 0), "s", 2, true)
	}
	return appendAge(b, d.Seconds())
}

// key draws the colours' scale: a bar w wide at x from row y0 to y1, the
// hottest colour at its top, and calls label with each level numbered and its
// row, room apart at the least.
// TRLC-LINKS: REQ-DSO-068
func (l *sgLegend) key(sf Canvas, x, w, y0, y1, room int, label func(y int, db float64)) {
	h := y1 - y0
	if h < 2*room || !(l.spanDB > 0) || math.IsInf(l.topDB, 0) {
		return
	}
	for y := range h + 1 {
		hline(sf, x, x+w-1, y0+y, heat(1-float64(y)/float64(h)))
	}
	step := 10.0
	for step*float64(h)/l.spanDB < float64(room) {
		step *= 2
	}
	for down := 0.0; down <= l.spanDB+1e-6; down += step {
		label(y0+int(down/l.spanDB*float64(h)+.5), l.topDB-down)
	}
}

// gaps draws a dotted line across the w columns from x0 where the waterfall's
// next older row was captured long before the one above it, the picture h rows
// high from y0. The caller holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) gaps(sf Canvas, x0, y0, w, h int) {
	for r := range sg.rows {
		y := ((r+1)*h + sgRows - 1) / sgRows // the first row of the older
		if !sg.gap[sg.imgRow(r)] || y >= h {
			continue
		}
		for x := 0; x < w; x += 6 {
			hline(sf, x0+x, x0+min(x+2, w-1), y0+y, cRuler)
		}
	}
}

// drawSpectrogramMark blits the waterfall into plot p (scaled from its
// image: the full-screen plot is 1:1) with its axis and colour key, and
// SPECTRUM's marker when one is given.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-068, REQ-DSO-216
func drawSpectrogramMark(sf Canvas, p plotArea, sg *Spectrogram, m *wsview.SpecPane) {
	if sg != nil {
		sg.mu565.Lock()
		defer sg.mu565.Unlock()
	}
	if sg == nil || sg.rows == 0 {
		msg := "SPECTROGRAM - FFT over time; needs a triggered signal"
		DrawText(sf, (p.w-TextWidth(msg, 1))/2, p.y0+p.h/2, msg, colDim, 1)
		return
	}
	x0, x1 := sgX0, p.w-sgRight
	y0, y1 := p.y0+sgY0, p.y0+p.h-sgBottom
	cols, rows := x1-x0, y1-y0
	if cols < 8 || rows < 8 {
		return
	}
	// blit the heatmap region, nearest neighbour when the plot is smaller
	if m, ok := sf.(*Image565); ok && x0 >= 0 && x1 <= m.w && y0 >= 0 && y1 <= m.h {
		// Row by row from the image's pixels: the full-screen plot is a
		// straight copy, a smaller one maps its columns once.
		w := m.s
		dst := m.pix
		// The scratch from the pool, not the stack: a MaxW-word array
		// puts this frame's slots past the ARM's 4 KB load offsets, and
		// every access then goes through the literal pool.
		sc := getSpanScratch()
		defer spanScratchPool.Put(sc)
		line := &sc.n16
		xmap := sgColumns(sc, cols)
		sy := steps(sgRows, rows)
		for y := range rows {
			srow := sg.row565(sg.imgRow(sy.v))
			sy.next()
			drow := dst[(y0+y)*w+x0 : (y0+y)*w+x0+cols]
			if cols == sgCols {
				copy(drow, srow)
				continue
			}
			// The row is put together in a buffer the cache holds and copied
			// out in one: a pixel at a time into the frame missed the cache
			// on every store.
			scaleRow(line[:cols], srow, xmap)
			copy(drow, line[:cols])
		}
	} else if m, ok := sf.(*Image32); ok && x0 >= 0 && x1 <= m.w && y0 >= 0 && y1 <= m.h {
		w := m.s
		sc := getSpanScratch()
		defer spanScratchPool.Put(sc)
		xmap := sgColumns(sc, cols)
		sy := steps(sgRows, rows)
		for y := range rows {
			r := sg.imgRow(sy.v)
			sy.next()
			srow := sg.img[r*sgCols : (r+1)*sgCols]
			drow := m.pix[(y0+y)*w+x0 : (y0+y)*w+x0+cols]
			for x := range drow {
				drow[x] = m.native(srow[xmap[x]])
			}
		}
	} else {
		for y := range rows {
			sr := sg.imgRow(y * sgRows / rows)
			for x := range cols {
				sf.SetPixel(x0+x, y0+y, sg.img[sr*sgCols+x*sgCols/cols])
			}
		}
	}
	// frequency axis (0 .. effNyq) with a few ticks
	if sg.effNyq > 0 {
		for i := range 5 {
			x := x0 + i*cols/4
			f := sg.effNyq * float64(i) / 4
			if i == 4 { // right-aligned: centred, it ran off the screen edge
				DrawTextRight(sf, x, y1+6, fmtFreq(f), colDim, 1)
			} else {
				DrawText(sf, x-12, y1+6, fmtFreq(f), colDim, 1)
			}
			sf.SetPixel(x, y1, colAxis)
		}
	}
	sg.gaps(sf, x0, y0, cols, rows)
	// what a colour is, and the age of the oldest row
	var buf [24]byte
	l := sg.legend()
	DrawText(sf, 6, y0, "new", colDim, 1)
	DrawText(sf, 6, y0+14, l.unit(), colDim, 1)
	l.key(sf, 6, 6, y0+30, y1-20, 12, func(y int, db float64) {
		DrawText(sf, 15, y-4, string(appendInt(buf[:0], int(db))), colDim, 1)
	})
	DrawText(sf, 6, y1-10, string(appendLong(buf[:0], l.age)), colDim, 1)
	if m != nil && m.HasMark && sg.effNyq > 0 {
		xOf := func(hz float64) int { return x0 + int(math.Min(math.Max(hz/sg.effNyq, 0), 1)*float64(cols)) }
		if m.HasRef {
			vdash(sf, xOf(m.RefHz), y0, y1, colDim)
		}
		x := xOf(m.MarkHz)
		vdash(sf, x, y0, y1, colTrig)
		lw := TextWidth(m.MarkText, 1) + 4
		lx := min(max(x+4, 2), p.w-lw-2)
		fillRect(sf, lx, y0+2, lw, 10, colBG)
		DrawText(sf, lx+2, y0+3, m.MarkText, colTrig, 1)
	}
}

// sgColumns is the image column each of cols plot columns shows, in sc.
// TRLC-LINKS: REQ-DSO-068
func sgColumns(sc *spanScratch, cols int) []int16 {
	xmap := sc.top[:cols]
	at := steps(sgCols, cols)
	for x := range xmap {
		xmap[x] = int16(at.v) //nolint:gosec // below sgCols
		at.next()
	}
	return xmap
}

// row565 is heatmap image row r in RGB565, converted once after its paint;
// the caller holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) row565(r int) []uint16 {
	row := sg.img565[r*sgCols : (r+1)*sgCols]
	if !sg.ok565[r] {
		for x, c := range sg.img[r*sgCols : (r+1)*sgCols] {
			row[x] = pack565(c)
		}
		sg.ok565[r] = true
	}
	return row
}

// scaleRow fills out with the pixels of src the columns xmap name. Out of
// line so its slices are registers, not reloaded from the caller's frame.
// TRLC-LINKS: REQ-DSO-068
//
//go:noinline
func scaleRow(out, src []uint16, xmap []int16) {
	for x, sx := range xmap[:len(out)] {
		out[x] = src[sx]
	}
}
