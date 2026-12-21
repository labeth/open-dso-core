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
	img      []Color    // sgRows rows of sgCols, a ring (imgRow)
	mu565    sync.Mutex // the RGB565 rows and cached column scale map
	img565   []uint16   // img in RGB565, a row converted when an RGB565 canvas first shows it
	ok565    []bool     // the rows of img565 that hold their img row
	xmapCols int        // width cached in xmap (0 = none)
	xmap     []int      // column mapping when cols != sgCols
	top      int        // the image row the newest row is on (imgRow)
	effNyq   float64    // Hz at the right edge of the heatmap
	rows     int        // rows painted so far (for the "warming up" hint)
	floorDB  float64    // colour-map floor (dB below the row peak)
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
// than a row a capture. effNyq is the frame's Nyquist, for a frame without a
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
	rows := framecalc.SpectrumRows(f, ch, sampleS)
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
	sg.effNyq = rows[n-1].SpanHz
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
// y (sgY0 the newest): column x is a frequency bin, dB a colour.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) paintRow(y int, mags []float64, peak float64) {
	r := sg.imgRow(y - sgY0)
	row := sg.img[r*sgCols : (r+1)*sgCols]
	sg.mu565.Lock()
	sg.ok565[r] = false
	sg.mu565.Unlock()
	half := len(mags)
	floor := sg.floorDB
	if !(floor < 0) { // NaN or >=0 would make invFloor Inf/NaN → poison the paint
		floor = -60
	}
	invFloor := 1.0 / (-floor)
	black := rgb(0, 0, 0)
	// Conservative linear cutoff strictly below floorDB so quiet bins skip
	// division, Log10, and heat while remaining bit-exact.
	mCut := -1.0
	if peak > 0 && !math.IsInf(peak, 0) && !math.IsNaN(peak) && floor > -200 {
		floorLin := 0.95e-3
		if floor != -60 {
			floorLin = 0.95 * math.Pow(10, floor/20)
		}
		if c := (floorLin - 1e-12) * peak; c > 0 {
			mCut = c
		}
	}
	q, rem := half/sgCols, half%sgCols
	k0, acc := 0, 0
	for x := range sgCols {
		next := k0 + q
		acc += rem
		if acc >= sgCols {
			acc -= sgCols
			next++
		}
		k1 := min(next-1, half-1) // a pixel shows the largest of its bins
		m := binMax(mags, k0, k1)
		k0 = next
		if m <= mCut {
			row[x] = black
			continue
		}
		db := 20 * framecalc.Log10(m/peak+1e-12)
		t := 1 + db*invFloor // db=0 → 1, db=floorDB → 0
		row[x] = heat(t)
	}
}

// Clear blanks the waterfall.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) Clear() {
	clear(sg.img)
	sg.mu565.Lock()
	clear(sg.ok565)
	sg.mu565.Unlock()
	sg.rows, sg.top = 0, 0
}

// drawSpectrogramMark blits the waterfall into plot p (scaled from its
// image: the full-screen plot is 1:1) with its axis and colour key, and
// SPECTRUM's marker when one is given.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-068, REQ-DSO-216
func drawSpectrogramMark(sf Canvas, p plotArea, sg *Spectrogram, hideCaptions bool, m *wsview.SpecPane) {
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
		sg.mu565.Lock()
		defer sg.mu565.Unlock()
		// Row by row from the image's pixels: the full-screen plot is a
		// straight copy, a smaller one reuses its cached column map.
		w := m.s
		dst := m.pix
		xmap := sg.xMap(cols)
		// The row buffer from the pool, not the stack: a MaxW-word array
		// puts this frame's slots past the ARM's 4 KB load offsets, and
		// every access then goes through the literal pool.
		sc := getSpanScratch()
		defer spanScratchPool.Put(sc)
		line := &sc.n16
		syQ, syRem := sgRows/rows, sgRows%rows
		sy, syAcc := 0, 0
		for y := range rows {
			srow := sg.row565(sg.imgRow(sy))
			sy += syQ
			syAcc += syRem
			if syAcc >= rows {
				syAcc -= rows
				sy++
			}
			drow := dst[(y0+y)*w+x0 : (y0+y)*w+x0+cols]
			if xmap == nil {
				copy(drow, srow[:cols])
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
		sg.mu565.Lock()
		xmap := sg.xMap(cols)
		syQ, syRem := sgRows/rows, sgRows%rows
		sy, syAcc := 0, 0
		for y := range rows {
			r := sg.imgRow(sy)
			sy += syQ
			syAcc += syRem
			if syAcc >= rows {
				syAcc -= rows
				sy++
			}
			srow := sg.img[r*sgCols : (r+1)*sgCols]
			drow := m.pix[(y0+y)*w+x0 : (y0+y)*w+x0+cols]
			if xmap == nil {
				for x, c := range srow[:cols] {
					drow[x] = m.native(c)
				}
			} else {
				_ = drow[cols-1]
				for x, sx := range xmap[:cols] {
					drow[x] = m.native(srow[sx])
				}
			}
		}
		sg.mu565.Unlock()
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

// xMap returns the nearest-neighbour column index map for cols columns (nil
// when 1:1 with sgCols), cached across frames; caller holds mu565.
// TRLC-LINKS: REQ-DSO-068
func (sg *Spectrogram) xMap(cols int) []int {
	if cols == sgCols {
		return nil
	}
	if sg.xmapCols != cols {
		if cap(sg.xmap) < cols {
			sg.xmap = make([]int, cols)
		} else {
			sg.xmap = sg.xmap[:cols]
		}
		q, rem := sgCols/cols, sgCols%cols
		sx, acc := 0, 0
		for x := range sg.xmap {
			sg.xmap[x] = sx
			sx += q
			acc += rem
			if acc >= cols {
				acc -= cols
				sx++
			}
		}
		sg.xmapCols = cols
	}
	return sg.xmap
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
func scaleRow(out, src []uint16, xmap []int) {
	if len(out) == 0 {
		return
	}
	_ = out[len(out)-1]
	for x, sx := range xmap[:len(out)] {
		out[x] = src[sx]
	}
}
