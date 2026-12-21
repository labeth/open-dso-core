// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"sync"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The frame's plot (design-system.md, "Graticule, Waveforms, and
// No-Overlap Rules"): the waveform views draw into the graticule's
// rectangle as a window of the screen; the frame draws around it the
// channels' axis numbers (CH1 left, CH2 right), their unit tags, the time
// ruler, the channels' badges at their zero, the trigger's T at its time
// and at its level. Labels give way to the badges, never overlap them.

// drawShellPlot draws the plot: the window's graticule, the trigger's time
// and level lines, the traces and overlays, then the margins.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func drawShellPlot(sf Canvas, f, rec *sample.Frame, hud HUD, g shellGeo, fine, live bool, persist []Layer, acquiring bool) {
	ui := &hud.UI
	wm := winMetrics(g.m, g.gw, g.gh)
	pw := windowOf(sf, g.gx, g.gy, wm)
	p := plotOf(wm, wsview.Layout{})
	p.setCodesPerDiv(codesPerDiv(rec))
	p.fine = fine
	p.dim = shellPending(hud)
	p.thick = true
	traces := !ui.Layout.HideTraces
	yt := traces && hud.ViewMode == 0 && !streamFullScreen(hud)
	bus := ui.WS == wsview.Bus
	full := p
	if traces && decodeStrip(hud) {
		p = p.aboveStrip()
	}
	if under := underOf(pw); !under.Empty() {
		fillRect(pw, under.Min.X, under.Min.Y, under.Dx(), under.Dy(), Transparent)
	}
	if ui.Eye == nil {
		drawShellGrid(pw, full, yt)
	}
	tx := -1
	if yt {
		tx = trigX(p, f, hud)
		if tx >= 0 {
			vline(pw, tx, 0, p.last(), cTrigZero)
		}
		if ly := p.sy(sample.Mid8 + hud.TrigLvlDiv*p.cpd); ly >= 0 && ly <= p.last() {
			for x := 0; x < p.w; x += 10 {
				hline(pw, x, min(x+3, p.w-1), ly, cTrigLevel)
			}
		}
	}
	if traces {
		var pb Layer
		if len(persist) > 0 && persist[0] != nil {
			if l, ok := windowOf(persist[0], g.gx, g.gy, wm).(Layer); ok {
				pb = l
			}
		}
		drawTraces(pw, p, f, hud, pb)
		if acquiring {
			drawAcquiring(pw, p, hud)
		}
	}
	switch {
	case ui.Eye != nil: // the eye takes the canvas's width: 2 px a cell
		em := winMetrics(g.m, g.wsW, g.cvB-g.cvT-4)
		ep := plotOf(em, wsview.Layout{})
		drawEyePlot(windowOf(sf, 0, g.cvT+4, em), ep, ui.Eye)
	case ui.Visual != nil:
		drawVisualPane(pw, full, rec, hud)
	}
	if yt {
		drawShellCursors(sf, pw, p, hud, g)
		if hud.SRActive {
			drawSuperresHUD(pw, p, hud)
		}
		drawMaskHUD(pw, hud)
		drawShellMargins(sf, p, f, hud, g, tx, bus)
	}
	if traces && hud.ViewMode == 2 && rec != nil {
		drawFFTMargins(sf, p, rec, hud, g)
	}
	if shellNav(ui) && rec != nil {
		drawShellNav(sf, rec, hud, g)
	}
}

// drawShellGrid draws the 10×8 graticule: the divisions, the brighter
// centre line, and on it the minor ticks of the 50 intervals (Y-T only).
// TRLC-LINKS: REQ-DSO-021
func drawShellGrid(sf Canvas, p plotArea, ticks bool) {
	for c := range p.m.DivsH + 1 {
		vline(sf, p.gridX(c), 0, p.last(), cGridMaj)
	}
	mid := p.m.DivsV / 2
	for r := range p.m.DivsV + 1 {
		col := cGridMaj
		if r == mid {
			col = cCentre
		}
		hline(sf, 0, p.w-1, p.gridY(r), col)
	}
	if !ticks {
		return
	}
	y := p.gridY(mid)
	n := p.m.DivsH * 5
	for i := 1; i < n; i++ {
		if i%5 != 0 {
			vline(sf, i*(p.w-1)/n, y-2, y+2, cGridMinor)
		}
	}
}

// drawShellMargins draws the plot's margins: the axis numbers and unit tags
// of the first two channels, the time ruler and the badges.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func drawShellMargins(sf Canvas, p plotArea, f *sample.Frame, hud HUD, g shellGeo, tx int, bus bool) {
	mid := float64(p.m.DivsV) / 2
	divOf := func(y int) float64 { return mid - float64(y)*float64(p.m.DivsV)/float64(p.last()) } // divisions above centre
	ly := p.sy(sample.Mid8 + hud.TrigLvlDiv*p.cpd)
	lvl := divOf(ly)
	// the channels' zeros: badges on the left, in the plot's rows
	var zero [MaxChans]int
	var zeroOK [MaxChans]bool
	for ch := range min(hud.numChans(), MaxChans) {
		c := hud.Ch[ch]
		if !hud.shown(ch) || c.VdivV <= 0 {
			continue
		}
		zero[ch] = min(max(p.sy(sample.Mid8+c.OffV*p.cpd/c.VdivV), 0), p.last())
		zeroOK[ch] = true
	}
	if !bus {
		for side := range 2 {
			ch := side
			if ch >= hud.numChans() || !zeroOK[ch] {
				continue
			}
			drawAxisNumbers(sf, p, hud, g, ch, side == 1, zero, zeroOK, lvl, divOf)
		}
	}
	drawRuler(sf, p, f, hud, g)
	for ch := hud.numChans() - 1; ch >= 0; ch-- {
		if !zeroOK[ch] || bus && ch != hud.DecChA {
			continue
		}
		y := g.gy + zero[ch]
		fillRect(sf, 2, y-8, shMarL-5, 16, chanColor(ch))
		UITextMid(sf, 2+(shMarL-5)/2, textY(fSansB, y-8, 16), chanDigits[ch], cBadgeInk, fSansB)
	}
	// the trigger: T at its time above the plot, T at its level right
	if tx >= 0 {
		x := g.gx + tx
		fillRect(sf, x-9, g.cvT+1, 18, shMarT-3, cTrig)
		UITextMid(sf, x, textY(fSansB, g.cvT+1, shMarT-3), "T", cBadgeInk, fSansB)
	}
	if ly >= 0 && ly <= p.last() {
		y := g.gy + ly
		x := g.gx + g.gw + 1
		fillRect(sf, x, y-8, shMarR-5, 16, cTrig)
		UITextMid(sf, x+(shMarR-5)/2, textY(fSansB, y-8, 16), "T", cBadgeInk, fSansB)
	}
}

var chanDigits = [MaxChans]string{"1", "2", "3", "4"}

// drawAxisNumbers draws channel ch's volts at each division line, left of
// the plot (CH1) or right of it (CH2), and its unit tag above. A number
// gives way to a badge on its side: a channel's zero on the left, the
// trigger level on the right; odd ones are left out on a short plot.
// TRLC-LINKS: REQ-DSO-021
func drawAxisNumbers(sf Canvas, p plotArea, hud HUD, g shellGeo, ch int, right bool, zero [MaxChans]int, zeroOK [MaxChans]bool, lvl float64, divOf func(int) float64) {
	c := hud.Ch[ch]
	probe := max(c.Probe, 1)
	step := c.VdivV * probe
	mid := p.m.DivsV / 2
	unit, scale := "V", 1.0
	if math.Abs(step)*float64(mid) < 0.9995 {
		unit, scale = "mV", 1000
	}
	dec := 0
	for dec < 3 {
		v := step * scale * math.Pow(10, float64(dec))
		if math.Abs(v-math.Round(v)) < 1e-6*math.Max(1, v) {
			break
		}
		dec++
	}
	col := cAxisC1
	if right {
		col = cAxisC2
	}
	var buf [24]byte
	tag := append(append(append(buf[:0], chanDigits[ch]...), " · "...), unit...)
	tagY := g.cvT + 2
	if right {
		UITextRight(sf, g.wsW-4, tagY, bstr(tag), chanColor(ch), fAxis)
	} else {
		UIText(sf, 4, tagY, bstr(tag), chanColor(ch), fAxis)
	}
	short := p.h <= 150
	for r := range p.m.DivsV + 1 {
		if short && r%2 == 1 {
			continue
		}
		y := p.gridY(r)
		d := divOf(y)
		if right {
			if math.Abs(d-lvl) <= 0.33 {
				continue
			}
		} else {
			skip := false
			for k := range MaxChans {
				if zeroOK[k] && math.Abs(divOf(zero[k])-d) < 0.5 {
					skip = true
				}
			}
			if skip {
				continue
			}
		}
		v := (float64(mid-r)*c.VdivV - c.OffV) * probe * scale
		b := appendNum(buf[:0], v, dec)
		ty := g.gy + y - 8
		if right {
			UIText(sf, g.gx+g.gw+4, ty, bstr(b), col, fAxis)
		} else {
			UITextRight(sf, g.gx-5, ty, bstr(b), col, fAxis)
		}
	}
}

// drawRuler draws the time ruler under the plot: the time at each division
// from the trigger, 0 in amber, the unit at the right end.
// TRLC-LINKS: REQ-DSO-021
func drawRuler(sf Canvas, p plotArea, f *sample.Frame, hud HUD, g shellGeo) {
	if hud.TdivS <= 0 {
		return
	}
	tdiv := hud.TdivS / float64(max(hud.Zoom, 1))
	frac, _ := trigFrac(f, hud)
	if math.IsNaN(frac) || math.IsInf(frac, 0) {
		frac = 0.5
	}
	n := p.m.DivsH
	span := tdiv * float64(n)
	unit, scale := "s", 1.0
	for _, u := range [...]struct {
		s string
		v float64
	}{{"ns", 1e9}, {"µs", 1e6}, {"ms", 1e3}} {
		if span*u.v < 2000 {
			unit, scale = u.s, u.v
			break
		}
	}
	step := tdiv * scale
	dec := 0
	for dec < 3 {
		v := step * math.Pow(10, float64(dec))
		if math.Abs(v-math.Round(v)) < 1e-6*math.Max(1, v) {
			break
		}
		dec++
	}
	y := g.cvB - shMarB + 2
	var buf [24]byte
	for i := range n + 1 {
		t := (float64(i)/float64(n) - frac) * span * scale
		if math.Abs(t) < step*1e-6 {
			t = 0
		}
		b := appendNum(buf[:0], t, dec)
		col := cRuler
		if t == 0 {
			col = cTrig
		}
		x := g.gx + p.gridX(i)
		switch i {
		case 0:
			UIText(sf, x, y, bstr(b), col, fAxis)
		case n:
			UITextRight(sf, x, y, bstr(b), col, fAxis)
		default:
			UITextMid(sf, x, y, bstr(b), col, fAxis)
		}
	}
	UITextRight(sf, g.wsW-3, y, unit, cRuler, fAxis)
}

// drawShellCursors draws the cursors (design-system.md): dashed lines with
// their A and B badges inside the plot's top; the volts cursors' badges at
// the plot's left end. A cursor beyond the plot keeps the older arrow.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212
func drawShellCursors(sf, pw Canvas, p plotArea, hud HUD, g shellGeo) {
	if !hud.CurOn {
		return
	}
	for k := range 2 {
		lab := cursorNames[k]
		col := cDim
		if hud.CurSel == k {
			col = cTrig
		}
		if hud.CurType == 0 {
			fx := hud.CurX[k]
			if fx < 0 || fx > 1 { // beyond the plot: an arrow at its side
				x, dx := 0, -1
				if fx > 1 {
					x, dx = p.w-1, 1
				}
				y := 34 + 16*k
				edgeArrow(pw, x, y, dx, 0, col)
				UIText(pw, x-dx*14-4, y-9, lab, col, fSansB)
				continue
			}
			x := int(fx * float64(p.w-1))
			for y := 0; y <= p.last(); y += 8 {
				vline(pw, x, y, min(y+3, p.last()), cCurLine)
			}
			bx := g.gx + x + 3
			if hud.CurSel == k {
				fillRect(sf, bx-1, g.gy+2, 19, 19, cTrig)
			}
			fillRect(sf, bx, g.gy+3, 17, 17, cCurBadge)
			UITextMid(sf, bx+9, textY(fSansB, g.gy+3, 17), lab, cCurInk, fSansB)
			continue
		}
		fy := hud.CurY[k]
		if fy < 0 || fy > 1 {
			y, dy := 0, -1
			if fy > 1 {
				y, dy = p.last(), 1
			}
			x := p.w/2 + 60 + 22*k
			edgeArrow(pw, x, y, 0, dy, col)
			UIText(pw, x+8, max(y-14, 0), lab, col, fSansB)
			continue
		}
		y := int(fy * float64(p.last()))
		for x := 0; x < p.w; x += 8 {
			hline(pw, x, min(x+3, p.w-1), y, cCurLine)
		}
		by := g.gy + y - 19
		if y < 20 {
			by = g.gy + y + 3
		}
		if hud.CurSel == k {
			fillRect(sf, g.gx+2, by-1, 19, 19, cTrig)
		}
		fillRect(sf, g.gx+3, by, 17, 17, cCurBadge)
		UITextMid(sf, g.gx+12, textY(fSansB, by, 17), lab, cCurInk, fSansB)
	}
	if hud.UI.Meas != nil { // Measure's pane reads them out
		return
	}
	var buf [96]byte
	b := cursorReadout(buf[:0], hud, p.m)
	w := UIWidth(bstr(b), fSans) + 16
	x := g.gx + (g.gw-w)/2
	fillRect(sf, x, g.gy+24, w, 20, cInfoBg)
	strokeRect(sf, x, g.gy+24, w, 20, cInfoEdge)
	UIText(sf, x+8, textY(fSans, g.gy+24, 20), bstr(b), cFg, fSans)
}

// cursorReadout appends the cursors' readout: their time apart and its
// reciprocal, or each shown channel's volts apart.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212, REQ-DSO-319
func cursorReadout(b []byte, hud HUD, m *Metrics) []byte {
	if hud.CurType == 0 {
		span := hud.TdivS * float64(m.DivsH) / float64(max(hud.Zoom, 1))
		dt := math.Abs(hud.CurX[0]-hud.CurX[1]) * span
		b = append(b, "Δt "...)
		b = appendQ(b, dt, "s", 3, false)
		if dt > 0 {
			b = append(b, "   1/Δt "...)
			b = appendQ(b, 1/dt, "Hz", 4, false)
		}
		return b
	}
	frac := math.Abs(hud.CurY[0] - hud.CurY[1])
	first := true
	for ch := range hud.numChans() {
		if !hud.shown(ch) {
			continue
		}
		if !first {
			b = append(b, "   "...)
		}
		first = false
		b = append(b, "ΔV "...)
		b = append(b, chanLongName(ch)...)
		b = append(b, ' ')
		b = appendQ(b, frac*hud.Ch[ch].VdivV*max(hud.Ch[ch].Probe, 1)*float64(m.DivsV), "V", 3, false)
	}
	return b
}

var cursorNames = [2]string{"A", "B"}

// ---- the navigator ----

// drawShellNav draws the Scope navigator: the whole record at one column a
// slice, the visible interval bracketed (design-system.md: the bracket
// covers the visible interval in the same record).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211, REQ-DSO-310
func drawShellNav(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	t, b := g.navT, g.toolT
	h := b - t
	fillRect(sf, 0, t, g.wsW, h, cPlot)
	valid := frameValid(f)
	if valid < 2 || f.Codes8Len() == 0 {
		return
	}
	win, xc, posFrac := traceWindow(f, hud, valid)
	left := xc - float64(win)*posFrac
	w := g.wsW
	a := int(math.Floor(left / float64(valid) * float64(w)))
	e := int(math.Ceil((left + float64(win)) / float64(valid) * float64(w)))
	a, e = min(max(a, 0), w-2), min(max(e, a+2), w-1)
	fillRect(sf, a, t, e-a+1, h, navInside)
	navCache.Lock()
	defer navCache.Unlock()
	cols := navColumns(f, valid, w)
	top, bot := t+4, b-5
	yOf := func(v uint8) int { return bot - int(v)*(bot-top)/255 }
	for ch := hud.numChans() - 1; ch >= 0; ch-- {
		if !hud.shown(ch) || cols.n == 0 || len(cols.lo[ch]) < w {
			continue
		}
		in, out := chanColor(ch), navDim[ch%len(navDim)]
		lo, hi := cols.lo[ch], cols.hi[ch]
		for x := range w {
			c := out
			if x >= a && x <= e {
				c = in
			}
			vline(sf, x, yOf(hi[x]), yOf(lo[x]), c)
		}
	}
	strokeRect(sf, a, t, e-a+1, h, cNavEdge)
	for _, x := range [2]int{a, e} {
		fillRect(sf, x-2, t+h/2-7, 4, 14, cNavHandle)
	}
}

// navInside and navDim are the navigator's colours: the bracket's tint, and
// the channels' outside it.
var (
	navInside = blend(tok("plot"), tok("nav-fill"), 2)
	navDim    = func() (d [MaxChans]Color) {
		for ch := range d {
			d[ch] = blend(chanColor(ch), tok("nav-shade"), 9)
		}
		return d
	}()
)

// navCols are a record's overview columns: each column's lowest and highest
// code, per channel.
type navCols struct {
	seq, content uint64
	valid, n     int
	lo, hi       [MaxChans][]uint8
}

// navCache keeps the last record's columns: a stopped or slow record is
// redrawn many times, and a deep one costs a scan.
var navCache struct {
	sync.Mutex
	c navCols
}

// navStride is the most samples a column reads: a deep record's overview
// samples it, the bracket and shape stay right at a column's width.
const navStride = 16

// navColumns is f's overview at w columns, from the cache when it is the
// same record.
// TRLC-LINKS: REQ-DSO-021
func navColumns(f *sample.Frame, valid, w int) *navCols {
	c := &navCache.c
	if f.Seq != 0 && c.seq == f.Seq && c.content == f.ContentID && c.valid == valid && c.n == w {
		return c
	}
	c.seq, c.content, c.valid, c.n = f.Seq, f.ContentID, valid, w
	for ch := range MaxChans {
		codes := f.Codes8(ch)
		if len(codes) < valid {
			c.lo[ch], c.hi[ch] = c.lo[ch][:0], c.hi[ch][:0]
			continue
		}
		if cap(c.lo[ch]) < w {
			c.lo[ch], c.hi[ch] = make([]uint8, w), make([]uint8, w)
		}
		lo, hi := c.lo[ch][:w], c.hi[ch][:w]
		for x := range w {
			i0, i1 := x*valid/w, (x+1)*valid/w
			i1 = max(i1, i0+1)
			st := max(1, (i1-i0)/navStride)
			mn, mx := codes[i0], codes[i0]
			for i := i0; i < i1; i += st {
				v := codes[i]
				mn, mx = min(mn, v), max(mx, v)
			}
			lo[x], hi[x] = mn, mx
		}
		c.lo[ch], c.hi[ch] = lo, hi
	}
	return c
}

// drawFFTMargins labels the spectrum's axes in the margins: dB from the top
// peak down the left at 10 dB a division, the frequency along the bottom.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-216
func drawFFTMargins(sf Canvas, p plotArea, f *sample.Frame, hud HUD, g shellGeo) {
	var buf [24]byte
	UIText(sf, 4, g.cvT+2, "dB", cRuler, fAxis)
	for r := range p.m.DivsV + 1 {
		b := appendNum(buf[:0], float64(-10*r), 0)
		UITextRight(sf, g.gx-5, g.gy+p.gridY(r)-8, bstr(b), cRuler, fAxis)
	}
	fLo, fHi, ok := fftRange(f, hud)
	if !ok || fHi <= fLo {
		return
	}
	unit, scale := "Hz", 1.0
	switch {
	case fHi >= 2e6:
		unit, scale = "MHz", 1e-6
	case fHi >= 2e3:
		unit, scale = "kHz", 1e-3
	}
	n := p.m.DivsH
	step := (fHi - fLo) / float64(n) * scale
	dec := 0
	for dec < 3 {
		v := step * math.Pow(10, float64(dec))
		if math.Abs(v-math.Round(v)) < 1e-3*math.Max(1, v) {
			break
		}
		dec++
	}
	y := g.cvB - shMarB + 2
	for i := range n + 1 {
		b := appendNum(buf[:0], (fLo+(fHi-fLo)*float64(i)/float64(n))*scale, dec)
		x := g.gx + p.gridX(i)
		switch i {
		case 0:
			UIText(sf, x, y, bstr(b), cRuler, fAxis)
		case n:
			UITextRight(sf, x, y, bstr(b), cRuler, fAxis)
		default:
			UITextMid(sf, x, y, bstr(b), cRuler, fAxis)
		}
	}
	UITextRight(sf, g.wsW-3, y, unit, cRuler, fAxis)
}
