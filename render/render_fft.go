// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// fftBand is the visible bin band [kLo,kHi] of a half spectrum: the whole
// band, or a zoomed slice (the horizontal zoom reused as a frequency zoom,
// panned by ZoomOff).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070
func fftBand(half, zoom int, zoomOff float64) (kLo, kHi int) {
	kLo, kHi = 1, half-1
	if zoom > 1 {
		bandSpan := max((half-1)/zoom, 4)
		center := (half-1)/2 + int(zoomOff*float64(half-1))
		kLo = max(center-bandSpan/2, 1)
		kHi = kLo + bandSpan
		if kHi > half-1 {
			kHi = half - 1
			if kLo = kHi - bandSpan; kLo < 1 {
				kLo = 1
			}
		}
	}
	return kLo, kHi
}

// drawFFT renders the Hann-windowed magnitude spectrum (dB, peak-normalised)
// of each shown channel across the plot (parity with the web FFT mode), the
// FFT source on top; the spectra come from the shared per-frame cache, so the
// SPECTRUM peak table and this plot transform a frame once. n is capped so
// the per-frame cost stays well under the render budget.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070, REQ-DSO-216
func drawFFT(sf Canvas, p plotArea, f *sample.Frame, hud HUD) {
	n := hud.numChans()
	src := (hud.FFTSrc%n + n) % n
	var orderBuf [MaxChans]int
	order := orderBuf[:0] // the others from the last, the source last, on top
	for ch := n - 1; ch >= 0; ch-- {
		if ch != src {
			order = append(order, ch)
		}
	}
	order = append(order, src)
	type label struct {
		s string
		c Color
	}
	var labelBuf [MaxChans + 1]label
	labels := labelBuf[:0]
	var effNyq float64
	var kLo, kHi, half int
	for _, ch := range order {
		if !hud.shown(ch) {
			continue
		}
		sp, ok := framecalc.SpectrumHeld(f, ch, hud.SampleS)
		if !ok {
			continue
		}
		half = len(sp.Mags) // the bins up to the span (a filter can end it before N/2)
		effNyq = sp.SpanHz
		kLo, kHi = fftBand(half, hud.Zoom, hud.ZoomOff)
		col, name := chanColor(ch), "FFT "+chanName(ch)+" peak "
		fpk := drawSpectrum(sf, p, sp.Mags, sp.Peak, col, effNyq, kLo, kHi)
		labels = append(labels, label{name + fmtFreq(fpk), col})
	}
	if half == 0 {
		return
	}
	for i, j := 0, len(labels)-1; i < j; i, j = i+1, j-1 {
		labels[i], labels[j] = labels[j], labels[i]
	}
	fLo := float64(kLo) / float64(half) * effNyq
	fHi := float64(kHi) / float64(half) * effNyq
	if sp := hud.UI.Spec; sp != nil && !sp.Bode {
		drawSpecMarker(sf, p, sp, fLo, fHi)
	}
	if hud.UI.Layout.HideViewCaptions {
		return
	}
	// The labels go on a backing, so no spectrum runs through them (tall
	// low-frequency peaks garble the labels and the span otherwise).
	labels = append(labels, label{fmtFreq(fLo) + ".." + fmtFreq(fHi), colDim})
	row := p.y0 + 10
	for _, l := range labels {
		fillRect(sf, 8, row-2, TextWidth(l.s, 1)+4, 11, colBG)
		DrawText(sf, 10, row, l.s, l.c, 1)
		row += 12
	}
}

// drawSpecMarker draws SPECTRUM's marker in the FFT plot: a dotted amber
// line at its frequency, a triangle at its level and a label; the delta
// reference as a dim line.
// TRLC-LINKS: REQ-DSO-216
func drawSpecMarker(sf Canvas, p plotArea, m *wsview.SpecPane, fLo, fHi float64) {
	if m == nil || !m.HasMark || fHi <= fLo {
		return
	}
	xOf := func(hz float64) int { return int((hz - fLo) / (fHi - fLo) * float64(p.w-1)) }
	if m.HasRef {
		if x := xOf(m.RefHz); x >= 0 && x < p.w {
			vdash(sf, x, p.y0+2, p.m.H-3, colDim)
		}
	}
	x := xOf(m.MarkHz)
	if x < 0 || x >= p.w {
		return
	}
	vdash(sf, x, p.y0+2, p.m.H-3, colTrig)
	rel := math.Max(-80, math.Min(0, m.MarkRel))
	y := max(p.top+int(-rel/80*float64(p.bot-p.top)), p.y0+16) // the top peak's triangle stays in the plot
	for dy := range 5 {                                        // a triangle pointing down onto the level
		hline(sf, x-(4-dy), x+(4-dy), y-7+dy, colTrig)
	}
	lw := TextWidth(m.MarkText, 1) + 4
	lx := min(max(x+4, 2), p.w-lw-2)
	fillRect(sf, lx, p.y0+4, lw, 10, colBG)
	DrawText(sf, lx+2, p.y0+5, m.MarkText, colTrig, 1)
}

// vdash draws a dotted vertical line (every other pixel).
// TRLC-LINKS: REQ-DSO-021
func vdash(sf Canvas, x, y0, y1 int, c Color) {
	switch m := sf.(type) {
	case *Image565:
		vdashPx(m.pix, m.s, m.w, m.h, x, y0, y1, pack565(c))
	case *Image32:
		vdashPx(m.pix, m.s, m.w, m.h, x, y0, y1, m.native(c))
	default:
		for y := y0; y <= y1; y += 2 {
			sf.SetPixel(x, y, c)
		}
	}
}

// vdashPx draws every other pixel of column x from y0 to y1 inclusive onto a
// w×h pixel page (rows s apart), preserving y0's parity when clipped.
// TRLC-LINKS: REQ-DSO-021
func vdashPx[P pixel](px []P, s, w, h, x, y0, y1 int, c P) {
	if x < 0 || x >= w || y0 > y1 {
		return
	}
	if y0 < 0 {
		y0 &= 1
	}
	if y1 >= h {
		y1 = h - 1
	}
	if y0 > y1 {
		return
	}
	step := 2 * s
	col := px[y0*s+x : y1*s+x+1]
	for o := 0; o < len(col); o += step {
		col[o] = c
	}
}

// hdash draws a dotted horizontal line (every other pixel).
// TRLC-LINKS: REQ-DSO-021
func hdash(sf Canvas, x0, x1, y int, c Color) {
	switch m := sf.(type) {
	case *Image565:
		hdashPx(m.pix, m.s, m.w, m.h, x0, x1, y, pack565(c))
	case *Image32:
		hdashPx(m.pix, m.s, m.w, m.h, x0, x1, y, m.native(c))
	default:
		for x := x0; x <= x1; x += 2 {
			sf.SetPixel(x, y, c)
		}
	}
}

// hdashPx draws every other pixel of row y from x0 to x1 inclusive onto a w×h
// pixel page (rows s apart), preserving x0's parity when clipped.
// TRLC-LINKS: REQ-DSO-021
func hdashPx[P pixel](px []P, s, w, h, x0, x1, y int, c P) {
	if y < 0 || y >= h || x0 > x1 {
		return
	}
	if x0 < 0 {
		x0 &= 1
	}
	if x1 >= w {
		x1 = w - 1
	}
	if x0 > x1 {
		return
	}
	row := px[y*s+x0 : y*s+x1+1]
	for i := 0; i < len(row); i += 2 {
		row[i] = c
	}
}

// fftCoreP is fftCore on plot p.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070
func fftCoreP(sf Canvas, p plotArea, samples []float64, col Color, effNyq float64, kLo, kHi int) float64 {
	mags, peak, _ := framecalc.Mags(samples)
	return drawSpectrum(sf, p, mags, peak, col, effNyq, kLo, kHi)
}

// drawSpectrum draws a half spectrum's visible band [kLo,kHi] across plot p
// (dB below peak, -80 dB at the bottom), marks the significant peaks, and
// returns the parabola-refined frequency of the band's largest peak.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070
func drawSpectrum(sf Canvas, p plotArea, mags []float64, peak float64, col Color, effNyq float64, kLo, kHi int) float64 {
	half := len(mags)
	if half < 4 {
		return 0
	}
	if peak <= 0 {
		peak = 1e-9
	}
	if kLo < 1 {
		kLo = 1
	}
	if kHi >= half {
		kHi = half - 1
	}
	if kHi <= kLo {
		kHi = kLo + 1
	}
	span := kHi - kLo
	invPeak := 1.0 / peak
	dy := float64(p.bot - p.top)
	// Draw over the VISIBLE band [kLo,kHi] (magnified across the plot). A
	// column holding several bins draws their largest: a narrow tone between
	// two sampled bins would otherwise be drawn tens of dB low or not at all
	// (the web draws the same per-pixel maxima).
	if p.w > 1 {
		switch m := sf.(type) {
		case *Image565:
			drawSpectrumTracePx(m.pix, m.s, m.w, m.h, p, mags, invPeak, dy, kLo, kHi, pack565(col))
		case *Image32:
			drawSpectrumTracePx(m.pix, m.s, m.w, m.h, p, mags, invPeak, dy, kLo, kHi, m.native(col))
		default:
			den := p.w - 1
			q, rem := span/den, span%den
			prevY := -1
			next, acc := kLo, 0
			for x := range p.w {
				k0 := next
				next += q
				acc += rem
				if acc >= den {
					acc -= den
					next++
				}
				y := specY(p, binMax(mags, min(k0, kHi), min(next-1, kHi)), invPeak, dy)
				if prevY >= 0 {
					drawLine(sf, x-1, prevY, x, y, col)
				}
				prevY = y
			}
		}
	}
	peakK := kLo
	for k := max(kLo, 2); k <= kHi; k++ {
		if mags[k] > mags[peakK] {
			peakK = k
		}
	}
	// Mark significant peaks (local maxima > -40 dBc) in the visible band.
	markFloor := peak * 0.01 // 10^(-40/20)
	for k, marks := kLo+1, 0; k < kHi && marks < 8; k++ {
		if mags[k] > mags[k-1] && mags[k] >= mags[k+1] && mags[k] > markFloor {
			mx := (k - kLo) * (p.w - 1) / span
			y := specY(p, mags[k], invPeak, dy)
			vline(sf, mx, y-5, y-2, col)
			marks++
		}
	}
	// 3-point log-parabolic vertex refine of the peak bin (matches peaks.js).
	kref := float64(peakK)
	if peakK > 1 && peakK < half-1 {
		a, b, cc := math.Log(mags[peakK-1]+1e-12), math.Log(mags[peakK]+1e-12), math.Log(mags[peakK+1]+1e-12)
		if den := a - 2*b + cc; den < 0 {
			if d := 0.5 * (a - cc) / den; d > -1 && d < 1 {
				kref = float64(peakK) + d
			}
		}
	}
	return kref / float64(half) * effNyq
}

// specY maps magnitude m (with invPeak = 1/peak and dy = p.bot-p.top) to a
// plot row on the -80..0 dB scale.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070
func specY(p plotArea, m, invPeak, dy float64) int {
	r := m*invPeak + 1e-12
	if r < 0.99e-4 { // below -80.04 dB: the floor, without the logarithm
		return p.bot
	}
	lg := framecalc.Log10(r)
	if lg <= -4.0 { // 20*lg <= -80 dB
		return p.bot
	}
	return p.top + int((-0.25*lg)*dy)
}

// drawSpectrumTracePx plots the spectrum polyline straight into pixel buffer
// px using incremental bin bounds (no integer division) and stepLinePx.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070
func drawSpectrumTracePx[P pixel](px []P, s, mw, mh int, p plotArea, mags []float64, invPeak, dy float64, kLo, kHi int, colP P) {
	span := kHi - kLo
	den := p.w - 1
	q, rem := span/den, span%den
	prevY := -1
	next, acc := kLo, 0
	for x := range p.w {
		k0 := next
		next += q
		acc += rem
		if acc >= den {
			acc -= den
			next++
		}
		y := specY(p, binMax(mags, min(k0, kHi), min(next-1, kHi)), invPeak, dy)
		if prevY >= 0 {
			stepLinePx(px, s, mw, mh, x, prevY, y, colP)
		}
		prevY = y
	}
}

// binMax is the largest of mags[k0..k1] (mags[k0] when the range is empty):
// the level one plot column or waterfall pixel holding those bins shows.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
func binMax(mags []float64, k0, k1 int) float64 {
	m := mags[k0]
	if k1 >= len(mags) {
		k1 = len(mags) - 1
	}
	if k1 > k0 {
		for _, v := range mags[k0+1 : k1+1] {
			if v > m {
				m = v
			}
		}
	}
	return m
}

// fftRange is the frequencies at the FFT plot's left and right edges, as
// drawFFT spans them (the source channel's spectrum, the zoomed band).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-216
func fftRange(f *sample.Frame, hud HUD) (fLo, fHi float64, ok bool) {
	n := hud.numChans()
	src := (hud.FFTSrc%n + n) % n
	for _, ch := range [2]int{src, 0} {
		if !hud.shown(ch) {
			continue
		}
		sp, good := framecalc.SpectrumHeld(f, ch, hud.SampleS)
		if !good || len(sp.Mags) == 0 {
			continue
		}
		half := len(sp.Mags)
		kLo, kHi := fftBand(half, hud.Zoom, hud.ZoomOff)
		return float64(kLo) / float64(half) * sp.SpanHz, float64(kHi) / float64(half) * sp.SpanHz, true
	}
	return 0, 0, false
}
