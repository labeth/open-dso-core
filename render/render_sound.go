// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// SPECTRUM's SOUND view (ADR-SOUND): the tuner (the note large, a cents
// needle, a strobe band that drifts the way the pitch is off and the last
// ten seconds of pitch), two level meters, the readout page and the
// pitch-locked cycle in the plot below.

// Columns of the SOUND pane.
const ()

// scaleCol scales a colour's brightness by k (0..1).
// TRLC-LINKS: REQ-DSO-273
func scaleCol(f hal.PixelFormat, c Color, k float64) Color {
	if skin.light { // toward the ground, which is not black
		return blend(cPlot, c, uint32(k*15))
	}
	r, g, b := atPrecision(f, c).channels()
	return rgb(uint8(float64(r)*k), uint8(float64(g)*k), uint8(float64(b)*k))
}

// chanCol is a channel's trace colour.
// TRLC-LINKS: REQ-DSO-273
func chanCol(ch int) Color {
	if ch == 1 {
		return colC2
	}
	return colC1
}

// drawSoundTrace draws the pitch-locked cycles in the plot: the newest in
// the channel's colour over the older ones dimmed, and its figures.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-273
func drawSoundTrace(sf Canvas, p plotArea, s *wsview.SoundPane) {
	if s == nil {
		return
	}
	if s.State != "" {
		DrawText(sf, 8, p.y0+6, cutText(s.State, (p.w-16)/6), colWarn, 1)
	}
	if s.Take != nil {
		drawSoundTake(sf, p, s.Take)
		return
	}
	if len(s.Traces) == 0 || !(s.TraceHi > s.TraceLo) {
		msg := "Cycle trace: " + s.TraceWhy
		if s.TraceWhy == "" {
			msg = "Cycle trace: waiting"
		}
		DrawText(sf, (p.w-TextWidth(msg, 1))/2, p.y0+p.h/2, msg, colDim, 1)
		return
	}
	yOf := func(v float32) int {
		f := (float64(v) - s.TraceLo) / (s.TraceHi - s.TraceLo)
		return p.y0 + p.h - 1 - int(f*float64(p.h-1))
	}
	if s.TraceLo < 0 && s.TraceHi > 0 { // the zero line
		hline(sf, 0, p.w-1, yOf(0), colAxis)
	}
	n := len(s.Traces)
	for k, tr := range s.Traces {
		col := chanCol(s.Ch)
		if k < n-1 {
			col = scaleCol(sf.Format(), col, 0.18+0.3*float64(k)/float64(n))
		}
		// x = i*(w-1)/(len-1), stepped: a quotient and remainder carried
		// from sample to sample instead of a division each.
		px, py := -1, -1
		num, den := p.w-1, max(1, len(tr)-1)
		x, rem := 0, 0
		for _, v := range tr {
			y := yOf(v)
			if px >= 0 {
				drawLine(sf, px, py, x, y, col)
			}
			px, py = x, y
			x += num / den
			if rem += num % den; rem >= den {
				rem -= den
				x++
			}
		}
	}
	for i, l := range s.TraceTop {
		t := cutText(l.Text, (p.w-80)/6)
		fillRect(sf, 6, p.y0+4+i*11, TextWidth(t, 1)+4, 11, colBG)
		DrawText(sf, 8, p.y0+6+i*11, t, colorOf(l.Col), 1)
	}
	DrawTextRight(sf, p.w-6, p.y0+6, si3(s.TraceHi)+"V", colDim, 1)
	DrawTextRight(sf, p.w-6, p.y0+p.h-12, si3(s.TraceLo)+"V", colDim, 1)
}

// drawSoundTake draws a take's window in the plot: each channel in its own
// lane (C1 above, C2 below) as a band of its lowest and highest volts a
// column, the trigger as a dashed line with its marker on top, a bar of
// where the window sits in the take, and the title and the knobs' jobs.
// TRLC-LINKS: REQ-DSO-275, REQ-DSO-273
func drawSoundTake(sf Canvas, p plotArea, t *wsview.SoundTake) {
	top, h := p.y0+16, p.h-30
	lane := h / 2
	for ch := range 2 {
		lo, hi := t.Lo[ch], t.Hi[ch]
		n := len(lo)
		vlo, vhi := t.VLo[ch], t.VHi[ch]
		if n == 0 || !(vhi > vlo) {
			continue
		}
		y0 := top + ch*lane
		yOf := func(v float32) int {
			f := (float64(v) - vlo) / (vhi - vlo)
			return y0 + lane - 2 - int(math.Max(0, math.Min(1, f))*float64(lane-3))
		}
		if vlo < 0 && vhi > 0 {
			hline(sf, 0, p.w-1, yOf(0), colAxis)
		}
		if ch == 1 {
			hline(sf, 0, p.w-1, y0, colGrid)
		}
		col := chanCol(ch)
		for x := range p.w {
			i := min(n-1, x*n/p.w)
			vline(sf, x, yOf(hi[i]), yOf(lo[i]), col)
		}
		DrawTextRight(sf, p.w-6, y0+2, si3(vhi)+"V", colDim, 1)
		DrawTextRight(sf, p.w-6, y0+lane-11, si3(vlo)+"V", colDim, 1)
	}
	if t.TrigX >= 0 {
		x := int(t.TrigX * float64(p.w-1))
		for y := top; y < top+h; y += 4 {
			vline(sf, x, y, min(y+1, top+h-1), colTrig)
		}
		for k := range 5 { // the marker: a small triangle on top
			hline(sf, x-4+k, x+4-k, top+k, colTrig)
		}
	}
	// Where the window sits in the take.
	by := p.y0 + p.h - 10
	fillRect(sf, 4, by, p.w-8, 5, colBoxBg)
	a, b := 4+int(t.From*float64(p.w-8)), 4+int(t.To*float64(p.w-8))
	fillRect(sf, a, by, max(2, b-a), 5, colDim)
	DrawText(sf, 6, p.y0+3, cutText(t.Title, (p.w-12)/6), colInfo, 1)
	hint := cutText(t.Hint, (p.w-80)/6)
	fillRect(sf, 4, by-12, TextWidth(hint, 1)+4, 11, colBG)
	DrawText(sf, 6, by-11, hint, colDim, 1)
}

// si3 writes v to three significant digits.
// TRLC-LINKS: REQ-DSO-273
func si3(v float64) string { return g3(v) }
