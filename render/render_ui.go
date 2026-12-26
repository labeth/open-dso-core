// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"strings"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The workspaces' task panes above the touch layout's plot
// (ADR-TASK-WORKSPACES): flat 1 px lines and fills, the 5x7 font and the
// palette only.

// ---- the rail ----

// clampI clamps v into [lo, hi].
// TRLC-LINKS: REQ-DSO-211
func clampI(v, lo, hi int) int { return min(max(v, lo), hi) }

// ---- the F-key text column (a menu is open) ----

// ---- the pane frame ----

// cutText shortens s to n characters with "..".
// TRLC-LINKS: REQ-DSO-211
func cutText(s string, n int) string {
	if n < 3 || len(s) <= n {
		return s
	}
	return s[:n-2] + ".."
}

// ---- SCOPE ----

// ---- BUS ----

// The packet list's fixed columns: the number, a hex box of 16 cells (an 18
// px pitch, a gap after the 8th), a string box with the same bytes as text,
// the byte count and the match.
const ()

// itoa formats a small integer.
// TRLC-LINKS: REQ-DSO-214
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// ---- the eye ----

// eyeShades are four density shades of a channel colour over the screen
// colour, dim to full (flat fills only).
// TRLC-LINKS: REQ-DSO-214
func eyeShades(f hal.PixelFormat, ch int) [4]Color {
	c := colC1
	if ch == 1 {
		c = colC2
	}
	mix := func(k float64) Color {
		r1, g1, b1 := atPrecision(f, colBG).channels()
		r2, g2, b2 := atPrecision(f, c).channels()
		l := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*k) }
		return rgb(l(r1, r2), l(g1, g2), l(b1, b2))
	}
	return [4]Color{mix(0.3), mix(0.52), mix(0.76), c}
}

// eyeCells draws the eye's density as 2x2 cells from (x0, y1) in four
// shades sh, the counts' thresholds i1..i3: straight into a w×h page of
// pixels px (n the shades in its format), else through sf.
// TRLC-LINKS: REQ-DSO-215
func eyeCells[P pixel](sf Canvas, px []P, s, w, h int, e *wsview.EyePane, x0, y1, eh int, sh [4]Color, n [4]P, i1, i2, i3 uint64) {
	for r := range e.Rows {
		y := y1 + eyeRowY(r, e.Rows, eh)
		if y+1 >= h-12 {
			break
		}
		if y1+eyeRowY(r+1, e.Rows, eh) == y {
			continue // squeezed: the row shares its pixels with the next
		}
		for c, v := range e.Grid[r*e.Cols : (r+1)*e.Cols] {
			if v == 0 {
				continue
			}
			cnt := uint64(v)
			k := 0
			switch {
			case cnt >= i3:
				k = 3
			case cnt >= i2:
				k = 2
			case cnt >= i1:
				k = 1
			}
			x := x0 + 2*c
			if px != nil && x >= 0 && x+1 < w && y >= 0 { // the 2x2 cell straight into the pixels
				o := y*s + x
				px[o], px[o+1] = n[k], n[k]
				o += s
				px[o], px[o+1] = n[k], n[k]
				continue
			}
			fillRect(sf, x, y, 2, 2, sh[k])
		}
	}
}

// dashRect draws a dashed rectangle (3 on, 2 off).
// TRLC-LINKS: REQ-DSO-215
func dashRect(sf Canvas, x, y, w, h int, c Color) {
	for i := range w {
		if i%5 < 3 {
			sf.SetPixel(x+i, y, c)
			sf.SetPixel(x+i, y+h-1, c)
		}
	}
	for i := range h {
		if i%5 < 3 {
			sf.SetPixel(x, y+i, c)
			sf.SetPixel(x+w-1, y+i, c)
		}
	}
}

// ---- SPECTRUM ----

// ---- MEASURE ----

// ---- COMPARE ----

// ---- the mini scope (sheet thumbnail, pane time traces) ----

// drawMiniScope draws a small live view of the frame in a rectangle: its
// graticule, the shown channels as column extremes, the trigger pointer.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func drawMiniScope(sf Canvas, f *sample.Frame, hud HUD, x0, y0, w, h int) {
	fillRect(sf, x0, y0, w, h, colBG)
	sm := metricsOf(sf)
	for c := range sm.DivsH + 1 {
		col := colGrid
		if c == sm.DivsH/2 {
			col = colAxis
		}
		vline(sf, x0+c*(w-1)/sm.DivsH, y0, y0+h-1, col)
	}
	for r := range sm.DivsV + 1 {
		col := colGrid
		if r == sm.DivsV/2 {
			col = colAxis
		}
		hline(sf, x0, x0+w-1, y0+r*(h-1)/sm.DivsV, col)
	}
	span := float64(sm.DivsV) * codesPerDiv(f) // the codes the box's height shows
	yOf := func(v uint8) int {
		y := y0 + h - 1 - int((float64(v)-(sample.Mid8-span/2))/span*float64(h-1)+0.5)
		return min(max(y, y0), y0+h-1)
	}
	if f != nil && f.Codes8Len() > 0 && (!f.Flags.Has(sample.Envelope) || f.Min8Len() != 0) {
		for ch := hud.numChans() - 1; ch >= 0; ch-- { // C1 on top
			if hud.shown(ch) {
				miniScopeChan(sf, f, hud, ch, x0, w, yOf)
			}
		}
	}
	if frac, ok := trigFrac(f, hud); ok {
		tx := x0 + int(frac*float64(w-1))
		for dy := range 4 {
			hline(sf, tx-(3-dy), tx+(3-dy), y0+1+dy, colTrig)
		}
	}
	strokeRect(sf, x0, y0, w, h, colAxis)
}

// miniScopeChan draws one channel (ch 0 = C1) of the mini scope over
// columns x0..x0+w-1 as its trace is drawn (coupled, magnified, inverted),
// yOf placing a shown code: an envelope's bands, else each column's extremes
// joined to the previous column.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func miniScopeChan(sf Canvas, f *sample.Frame, hud HUD, ch, x0, w int, yOf func(uint8) int) {
	col := chanColor(ch)
	env, valid := f.Flags.Has(sample.Envelope), frameValid(f)
	if !env && len(f.Codes8(ch)) < valid {
		return
	}
	view := codeView{inv: hud.Ch[ch].Inv} // an envelope's bands are drawn uncoupled, as over the plot
	if !env {
		view = coupledView(hud, f.Seq, ch, f.Codes8(ch)[:valid])
		view.inv = hud.Ch[ch].Inv
	}
	lut, z, plain := view.table(), hud.Ch[ch].lens(codesPerDiv(f)), yOf
	yOf = func(v uint8) int { return plain(uint8(min(max(math.Round(z.of(float64(lut[v]))), 0), 255))) }
	if env {
		mn, mx := f.Min8(ch), f.Max8(ch)
		for x := range w {
			c := x * f.Min8Len() / w
			if c < len(mn) && c < len(mx) {
				a, b := yOf(mx[c]), yOf(mn[c])
				vline(sf, x0+x, min(a, b), max(a, b), col)
			}
		}
		return
	}
	sig := f.Codes8(ch)[:valid]
	win, xc, posFrac := traceWindow(f, hud, valid)
	left := xc - float64(win)*posFrac
	prev := -1
	for x := range w {
		if columnHeld(nil, valid, left, win, w, x) {
			prev = -1 // off the record
			continue
		}
		lo := clampI(int(left+float64(x)*float64(win)/float64(w)), 0, valid-1)
		hi := clampI(int(left+float64(x+1)*float64(win)/float64(w))-1, lo, valid-1)
		mn, mx := dsp.MinMax8(sig[lo : hi+1])
		yt, yb := yOf(mx), yOf(mn)
		yt, yb = min(yt, yb), max(yt, yb) // inverted: the highest code is lowest
		if prev >= 0 {
			yt, yb = min(yt, prev), max(yb, prev)
		}
		vline(sf, x0+x, yt, yb, col)
		prev = yOf(sig[hi])
	}
}

// drawThumbXY is the X-Y mini view of the X-Y pair (HUD.XYCh).
// TRLC-LINKS: REQ-DSO-212
func drawThumbXY(sf Canvas, f *sample.Frame, hud HUD, x0, y0, w, h int) {
	if f == nil || f.Flags.Has(sample.Envelope) || f.Codes8Len() == 0 {
		return
	}
	valid := frameValid(f)
	xa, ya := hud.chanPair(hud.XYCh)
	if len(f.Codes8(xa)) < valid || len(f.Codes8(ya)) < valid {
		return
	}
	step := max(1, valid/600)
	px, py := -1, -1
	c1, c2 := f.Codes8(xa), f.Codes8(ya)
	cpd := codesPerDiv(f)
	zx, zy := hud.Ch[xa].small(cpd), hud.Ch[ya].small(cpd)
	tx, ty := coupledView(hud, f.Seq, xa, c1[:valid]).table(), coupledView(hud, f.Seq, ya, c2[:valid]).table()
	at := func(z lens, c uint8) float64 { return min(max(z.of(float64(c)), 0), 255) }
	for i := 0; i < valid; i += step {
		x := x0 + 1 + int(at(zx, tx[c1[i]])*float64(w-3)/255)
		y := y0 + h - 2 - int(at(zy, ty[c2[i]])*float64(h-3)/255)
		if px >= 0 {
			drawLine(sf, px, py, x, y, colMath)
		}
		px, py = x, y
	}
}

// drawThumbFFT is the FFT mini view (column maxima, -80 dB at the bottom).
// TRLC-LINKS: REQ-DSO-212
func drawThumbFFT(sf Canvas, f *sample.Frame, hud HUD, ch, x0, y0, w, h int) {
	if f == nil || f.Flags.Has(sample.Envelope) || f.Codes8Len() == 0 {
		return
	}
	spec, ok := framecalc.Spectrum(f, ch, hud.SampleS)
	if !ok {
		return
	}
	sp := spec.Mags
	nb := len(sp)
	if nb < 4 {
		return
	}
	cols := w - 3
	col := colC1
	if ch == 1 {
		col = colC2
	}
	pk := math.Max(spec.Peak, 1e-12)
	prevX, prevY := -1, 0
	for c := range cols {
		k0 := 1 + c*(nb-1)/cols
		k1 := max(k0, (c+1)*(nb-1)/cols)
		m := 0.0
		for k := k0; k <= k1 && k < nb; k++ {
			m = math.Max(m, sp[k])
		}
		db := math.Max(-80, 20*math.Log10(m/pk+1e-12))
		x, y := x0+1+c, y0+1+int(-db/80*float64(h-3))
		if prevX >= 0 {
			drawLine(sf, prevX, prevY, x, y, col)
		}
		prevX, prevY = x, y
	}
}

// drawThumbBode is the Bode mini view: gain (C1 colour) and phase (C2).
// TRLC-LINKS: REQ-DSO-212
func drawThumbBode(sf Canvas, hud HUD, x0, y0, w, h int) {
	n := len(hud.BodeFreq)
	if n < 2 || hud.BodeFreq[0] <= 0 {
		return
	}
	lf0, lf1 := math.Log10(hud.BodeFreq[0]), math.Log10(hud.BodeFreq[n-1])
	if lf1 <= lf0 {
		return
	}
	lo, hi := -20.0, 10.0
	for _, g := range hud.BodeGain {
		lo, hi = math.Min(lo, g), math.Max(hi, g)
	}
	xOf := func(i int) int { return x0 + 1 + int((math.Log10(hud.BodeFreq[i])-lf0)/(lf1-lf0)*float64(w-3)) }
	for i := 1; i < n; i++ {
		ya := y0 + 1 + int((hi-hud.BodeGain[i-1])/(hi-lo)*float64(h-3))
		yb := y0 + 1 + int((hi-hud.BodeGain[i])/(hi-lo)*float64(h-3))
		drawLine(sf, xOf(i-1), ya, xOf(i), yb, colC1)
		pa := y0 + 1 + int(math.Min(math.Max(-hud.BodePhase[i-1]/180, 0), 1)*float64(h-3))
		pb := y0 + 1 + int(math.Min(math.Max(-hud.BodePhase[i]/180, 0), 1)*float64(h-3))
		drawLine(sf, xOf(i-1), pa, xOf(i), pb, colC2)
	}
}

// busErrorHint is the advice under a decode error the pane names none for: a
// frame that came whole and failed its checksum or CRC is a corrupt bus or
// wrong settings, not a timebase too slow to read it.
// TRLC-LINKS: REQ-DSO-214
func busErrorHint(err string) string {
	if strings.Contains(err, "checksum") || strings.Contains(err, "CRC") {
		return "Its frames come but fail their check: a corrupt line, or the BUS sheet's settings (Utility)."
	}
	return "Use a faster time/div, or check the protocol on the BUS sheet (Utility)."
}

// drawEyeCells draws the folded eye's cells from (x0, y1), eh pixels high, in
// the canvas's own pixels.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-215
func drawEyeCells(sf Canvas, e *wsview.EyePane, x0, y1, eh int) {
	sh := eyeShades(sf.Format(), e.Ch)
	mx := float64(max(e.Max, 1))
	// The counts are whole: h >= t exactly when h >= ceil(t), so the cells
	// compare as integers, not converted one by one.
	i1, i2, i3 := uint64(math.Ceil(mx*0.015)), uint64(math.Ceil(mx*0.08)), uint64(math.Ceil(mx*0.35))
	switch m := sf.(type) {
	case *Image565:
		var n [4]uint16
		for i, c := range sh {
			n[i] = pack565(c)
		}
		eyeCells(sf, m.pix, m.s, m.w, m.h, e, x0, y1, eh, sh, n, i1, i2, i3)
	case *Image32:
		var n [4]uint32
		for i, c := range sh {
			n[i] = m.native(c)
		}
		eyeCells(sf, m.pix, m.s, m.w, m.h, e, x0, y1, eh, sh, n, i1, i2, i3)
	default:
		sm := metricsOf(sf)
		eyeCells[uint16](sf, nil, 0, sm.W, sm.H, e, x0, y1, eh, sh, [4]uint16{}, i1, i2, i3)
	}
}

// eyeRowY is the eye's row r from the plot's top: 2 px a row, or all the
// rows squeezed into eh pixels when they do not fit (the instrument frame's
// plot is lower than the grid the panel folds).
// TRLC-LINKS: REQ-DSO-215
func eyeRowY(r, rows, eh int) int {
	if 2*rows <= eh || rows <= 0 {
		return 2 * r
	}
	return r * eh / rows
}
