// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"fmt"
	"math"
	"sync"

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
	img     []Color    // sgRows rows of sgCols, a ring (imgRow)
	mu565   sync.Mutex // all but rowBuf: a screen grab blits beside the display, which pushes rows
	img565  []uint16   // img in RGB565, a row converted when an RGB565 canvas first shows it
	ok565   []bool     // the rows of img565 that hold their img row
	top     int        // the image row the newest row is on (imgRow)
	effNyq  float64    // Hz at the right edge of the heatmap
	rows    int        // rows painted so far (for the "warming up" hint)
	floorDB float64    // colour-map floor (dB below the row peak)

	rowBuf framecalc.RowBuf // room for a push's spectra
}

// NewSpectrogram allocates the waterfall image.
// TRLC-LINKS: REQ-DSO-068
func NewSpectrogram() *Spectrogram {
	return &Spectrogram{img: make([]Color, sgCols*sgRows), img565: make([]uint16, sgCols*sgRows), ok565: make([]bool, sgRows), floorDB: -60}
}

// inferno-like ramp segments: monotone in brightness so higher dB reads hotter.
var (
	heatBase = [6][3]float64{
		{0, 0, 0}, {40, 0, 90}, {130, 20, 90}, {200, 50, 20}, {240, 150, 10}, {250, 220, 80},
	}
	heatDelta = [6][3]float64{
		{40, 0, 90}, {90, 20, 0}, {70, 30, -70}, {40, 100, -10}, {10, 70, 70}, {5, 35, 175},
	}
	sgKeyCols = func() (cols [40]Color) {
		for i := range cols {
			cols[i] = heat(float64(i) / 39)
		}
		return cols
	}()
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
// frequencies of the one axis: the waterfall starts anew. effNyq is the frame's Nyquist, for a frame without a
// sample interval.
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
	span := rows[n-1].SpanHz
	if sg.rows > 0 && math.Abs(span-sg.effNyq) > 1e-6*sg.effNyq { // the rows there are on another axis
		sg.clear()
	}
	sg.effNyq = span
	sg.scroll(n)
	for i := range n { // the newest (last) stretch on the top row
		sg.paintRow(sgY0+n-1-i, rows[i].Mags, rows[i].Peak)
	}
	sg.rows = min(sg.rows+n, sgRows)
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

// paintRow paints the half spectrum mags (peak its largest) on heatmap row
// y (sgY0 the newest): column x is a frequency bin, dB a colour. The caller
// holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) paintRow(y int, mags []float64, peak float64) {
	r := sg.imgRow(y - sgY0)
	row := sg.img[r*sgCols : (r+1)*sgCols]
	sg.ok565[r] = false
	half := len(mags)
	floor := sg.floorDB
	if !(floor < 0) { // NaN or >=0 would make invFloor Inf/NaN → poison the paint
		floor = -60
	}
	invFloor := 1.0 / (-floor)
	// Most bins lie under the floor, drawn black: those well under it (5 %)
	// skip the logarithm and the colour map.
	black, cut := rgb(0, 0, 0), 0.95*math.Pow(10, floor/20)
	at := steps(half, sgCols)
	for x := range sgCols {
		k0 := at.v
		at.next()
		r := binMax(mags, k0, min(at.v-1, half-1))/peak + 1e-12 // a pixel shows the largest of its bins
		if r < cut {
			row[x] = black
			continue
		}
		db := 20 * framecalc.Log10(r)
		t := 1 + db*invFloor // db=0 → 1, db=floorDB → 0
		row[x] = heat(t)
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
	sg.rows, sg.top = 0, 0
}

// drawSpectrogramMark blits the waterfall into plot p (scaled from its
// image: the full-screen plot is 1:1) with its axis and colour key, and
// SPECTRUM's marker when one is given.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-068, REQ-DSO-216
func drawSpectrogramMark(sf Canvas, p plotArea, sg *Spectrogram, hideCaptions bool, m *wsview.SpecPane) {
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
	// time arrow (newest at top)
	DrawText(sf, 6, y0, "new", colDim, 1)
	DrawText(sf, 6, y1-10, "old", colDim, 1)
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
	if hideCaptions {
		return
	}
	// dB colour key along the top-right, clear of the status bar
	ky := max(p.y0+6, 13)
	for i, c := range sgKeyCols {
		vline(sf, x1-44+i, ky, ky+7, c)
	}
	DrawText(sf, x1-64, ky, "dB", colDim, 1)
	DrawText(sf, x0+2, ky, fmt.Sprintf("spgm %.0fdB floor", sg.floorDB), colDim, 1)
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
