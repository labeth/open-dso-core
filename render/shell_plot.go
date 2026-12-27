// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"strconv"
	"sync"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The frame's plot (design-system.md, "Graticule, Waveforms, and
// No-Overlap Rules"): the waveform views draw into the graticule's
// rectangle as a window of the screen; the frame draws around it the
// channels' axis numbers (CH1 left, CH2 right), their unit tags, the time
// ruler, the channels' badges at their zero, the trigger's T at its time
// and at its level. Labels give way to the badges, never overlap them.

// drawShellPlot draws the plot: the window's graticule, the trigger's time
// and level lines, the traces and overlays, then the margins. over gets what is
// written over it, which the cursors' lines give way to (cursorLines).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func drawShellPlot(sf Canvas, f, rec *sample.Frame, hud HUD, g shellGeo, fine bool, persist []Layer, acquiring bool, over *overText) {
	ui := &hud.UI
	wm := winMetrics(g.m, g.gw, g.gh)
	pw := windowOf(sf, g.gx, g.gy, wm)
	p := fullPlotOf(wm)
	p.setCodesPerDiv(codesPerDiv(rec))
	p.fine = fine
	p.dim = shellPending(hud)
	p.thick = true
	traces := !ui.Layout.HideTraces
	if under := underOf(pw); !under.Empty() {
		fillRect(pw, under.Min.X, under.Min.Y, under.Dx(), under.Dy(), Transparent)
	}
	if drawShellOwnPlot(sf, pw, p, hud, g) {
		return
	}
	yt := traces && hud.ViewMode == 0
	bus := ui.WS == wsview.Bus
	full := p
	if traces && decodeStrip(hud) {
		p = p.aboveStrip()
	}
	if yt && bus {
		drawPacketTint(pw, full, f, hud)
	}
	fLo, fHi, fok := 0.0, 0.0, false
	if traces && hud.ViewMode == 2 && f != nil && !srReview(hud) { // a reviewed stack draws its own spectrum
		fLo, fHi, fok = fftRange(f, hud)
	}
	if fok && fHi > fLo {
		drawFreqGrid(pw, full, fLo, fHi)
	} else {
		drawShellGrid(pw, p, yt) // the traces' scale: the decode strip is under it, a lane of its own
	}
	tx, away := -1, 0
	if yt {
		away = trigAway(f, hud)
		tx = trigX(p, f, hud)
		if tx >= 0 {
			vline(pw, tx, 0, p.last()-shRulerIn, cTrigZero)
		}
		if ly := levelRow(p, asDrawn(hud)); ly >= 0 && ly <= p.last() {
			for x := 0; x < p.w; x += 10 {
				hline(pw, x, min(x+3, p.w-1), ly, cTrigLevel)
			}
		}
	}
	if traces {
		drawShellTraces(pw, p, f, hud, g, persist, fok && fHi > fLo)
		if acquiring {
			drawShellAcquiring(pw, hud)
		}
	}
	if ui.Visual != nil {
		drawShellVisual(pw, full, rec, hud)
	}
	if yt {
		over.w, over.last = p.w, p.last()
		drawShellCursors(sf, pw, p, hud, g, tx, away, over)
		if hud.SRActive {
			drawSRGate(pw, p, hud)
		}
		drawPlotStatus(sf, hud, g, over)
		drawShellMargins(sf, p, f, asDrawn(hud), g, tx, away, bus, over)
	}
	if traces && hud.ViewMode == 1 {
		xa, ya := hud.chanPair(hud.XYCh)
		UIText(sf, g.gx+4, g.gy+2, "Y · "+chanLongName(ya), chanColor(ya), fAxis)
		UITextRight(sf, g.gx+g.gw-4, g.gy+g.gh-15, "X · "+chanLongName(xa), chanColor(xa), fAxis)
	}
	if fok && fHi > fLo {
		drawFFTMargins(sf, pw, p, f, hud, g)
	}
	if g.navT > 0 && shellNav(ui) && rec != nil {
		drawShellNav(sf, rec, hud, g)
	}
}

// drawShellOwnPlot draws a view that lays the plot out its own way: the eye,
// the stream, Bode, the spectrogram and SOUND. It reports false in the others.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func drawShellOwnPlot(sf, pw Canvas, p plotArea, hud HUD, g shellGeo) bool {
	ui := &hud.UI
	switch traces := !ui.Layout.HideTraces; {
	case ui.Eye != nil: // the eye takes the canvas's width: 2 px a cell
		drawShellEyePlot(windowOf(sf, 0, g.cvT, winMetrics(g.m, g.wsW, g.cvB-g.cvT)), ui.Eye)
	case traces && streamFullScreen(hud):
		drawShellStream(sf, hud, g)
	case traces && hud.ViewMode == 3:
		drawShellBode(sf, pw, hud, g)
	case traces && hud.ViewMode == 4:
		drawShellSpectrogram(sf, pw, hud.Spect, ui.Spec, g)
	case traces && hud.ViewMode == 5 && ui.Sound != nil:
		if ui.Sound.Absent != "" { // nothing to plot: the pane says why
			break
		}
		drawShellGrid(pw, p, false)
		drawShellSoundPlot(pw, ui.Sound)
	default:
		return false
	}
	return true
}

// drawShellTraces draws the plot's traces, over the persistence layer, or the
// spectrum (fft), then the references; the marker and the references of the
// full-screen drawing are left out, the frame draws its own.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func drawShellTraces(pw Canvas, p plotArea, f *sample.Frame, hud HUD, g shellGeo, persist []Layer, fft bool) {
	var pb Layer
	if len(persist) > 0 && persist[0] != nil {
		if l, ok := windowOf(persist[0], g.gx, g.gy, metricsOf(pw)).(Layer); ok {
			pb = l
		}
	}
	spec, refs := hud.UI.Spec, hud.RefShow
	hud.UI.Spec = nil       // the frame draws its own marker
	hud.RefShow = [2]bool{} // and its own references
	strip := hud.StreamOn && !streamFullScreen(hud) && hud.Stream.State != streamwire.Idle
	hud.StreamOn = hud.StreamOn && !strip // and its own strip of a stopped stream
	defer func() {
		if strip {
			drawShellStreamStrip(pw, p, &hud.StreamPage)
		}
	}()
	if fft {
		drawShellFFT(pw, p, f, hud)
	} else {
		drawTraces(pw, p, f, hud, pb)
	}
	hud.UI.Spec, hud.RefShow = spec, refs
	if hud.ViewMode == 0 && hud.UI.WS != wsview.Bus && f != nil && (!f.Flags.Has(sample.Envelope) || f.Min8Len() <= 0) {
		drawShellRefs(pw, p, f, hud)
	}
}

// drawShellAcquiring says in the plot that no record of this timebase has
// come, and what the trigger waits for.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-206
func drawShellAcquiring(sf Canvas, hud HUD) {
	m := metricsOf(sf)
	lines := acquiringLines(hud)
	y := m.H/2 - 9*len(lines)
	for i, l := range lines {
		l = shText(l)
		f, c := fSans, cDim
		if i == 0 {
			f, c, l = fChoice, cFg, shHeading(l)
		}
		l = fitText(l, m.W-40, f)
		w := UIWidth(l, f) + 20
		fillRect(sf, (m.W-w)/2, y, w, 20, cPlot)
		UITextMid(sf, m.W/2, textY(f, y, 20), l, c, f)
		y += 20
	}
}

// drawPacketTint fills the selected packet's interval behind the trace
// (design-system.md: the picked packet's span is lit in the plot).
// TRLC-LINKS: REQ-DSO-214
func drawPacketTint(sf Canvas, p plotArea, f *sample.Frame, hud HUD) {
	b := hud.UI.Bus
	if b == nil || f == nil || hud.Zoom < 2 { // unzoomed the lit pills name it
		return
	}
	win, xc, posFrac := traceWindow(f, hud, frameValid(f))
	if win <= 0 {
		return
	}
	left := xc - float64(win)*posFrac
	for i := range b.Marks {
		if m := &b.Marks[i]; m.Sel {
			x0 := max(int((float64(m.I0)-left)*float64(p.w)/float64(win)), 0)
			x1 := min(int((float64(m.I1)-left)*float64(p.w)/float64(win)), p.w)
			if x1 > x0 {
				fillRect(sf, x0, 0, x1-x0, p.last()+1, cTint)
			}
			return
		}
	}
}

// cTint is the selected packet's interval.
var cTint Color

// shGridX is division line c's column: the column a trace's edge at that
// division falls in, so an edge on a division covers the line.
// TRLC-LINKS: REQ-DSO-021
func shGridX(p plotArea, c int) int { return min(c*p.w/p.m.DivsH, p.w-1) }

// shRulerIn is the height of the time ruler inside the plot's bottom.
const shRulerIn = 14

// drawShellGrid draws the 10×8 graticule: the divisions, the brighter
// centre line, and on it the minor ticks of the 50 intervals (Y-T only).
// TRLC-LINKS: REQ-DSO-021
func drawShellGrid(sf Canvas, p plotArea, ticks bool) {
	mid := p.m.DivsV / 2
	end := p.last()
	if ticks { // the lines end over the ruler: none runs through a number
		end -= shRulerIn
	}
	if sty.grid != gridLines {
		styleGrid(sf, p, end)
	} else {
		for c := range p.m.DivsH + 1 {
			b := end
			if c == 0 || c == p.m.DivsH {
				b = p.last()
			}
			vline(sf, shGridX(p, c), 0, b, cGridMaj)
		}
	}
	for r := range p.m.DivsV + 1 {
		col := cGridMaj
		if r == mid {
			col = cCentre
		} else if sty.grid != gridLines {
			continue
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
			vline(sf, i*p.w/n, y-2, y+2, cGridMinor)
		}
	}
}

// The Y-T plot's margins: bare, and a channel badge's width.
const (
	shMarMin = 3
	shBadgeW = 13
)

// shellTight: the view is the Y-T plot, whose margins are as wide as their
// axis numbers and whose ruler and trigger badges sit inside the graticule.
// TRLC-LINKS: REQ-DSO-211
func shellTight(hud HUD) bool {
	ui := &hud.UI
	return ui.Sheet == nil && ui.Confirm == nil && ui.Eye == nil && !ui.Layout.HideTraces &&
		hud.ViewMode == 0 && !streamFullScreen(hud)
}

// axisScale is how channel c's axis numbers read on a plot of 2·mid
// divisions: their unit, its scale and the decimals a step needs; with an
// offset, as many as keep a number within a twentieth of a division, whatever
// the offset, so turning it does not widen the margins.
// TRLC-LINKS: REQ-DSO-021
func axisScale(c Channel, mid int) (unit string, scale float64, dec int) {
	step := c.VdivV * hal.ProbeFactor(c.Probe)
	unit, scale = "V", 1.0
	if math.Abs(step)*float64(mid) < 0.9995 {
		unit, scale = "mV", 1000
	}
	for dec < 3 {
		v := step * scale * pow10(dec)
		if math.Abs(v-math.Round(v)) < 1e-6*math.Max(1, v) && (math.Abs(c.OffV) <= 0.01*c.VdivV || v >= 10*(1-1e-6)) {
			break
		}
		dec++
	}
	return unit, scale, dec
}

// axisNumber appends channel c's volts at division line r.
// TRLC-LINKS: REQ-DSO-021
func axisNumber(b []byte, c Channel, r, mid int, scale float64, dec int) []byte {
	return appendNum(b, (float64(mid-r)*c.VdivV-c.OffV)*hal.ProbeFactor(c.Probe)*scale, dec)
}

// asDrawn is hud with each channel's offset, and the trigger's level, where
// the traces are drawn: a grounded channel's trace is at the centre whatever
// its offset, an inverted one's is mirrored about it. The zero badges, the
// axis numbers and the level's marker follow the trace.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-321
func asDrawn(hud HUD) HUD {
	for ch := range hud.Ch {
		c := &hud.Ch[ch]
		if c.Cpl == dsp.CoupleGND {
			c.OffV = 0
		}
		if c.Inv {
			c.OffV = -c.OffV
			if hud.TrigSrc == ch {
				hud.TrigLvlDiv = -hud.TrigLvlDiv
			}
		}
	}
	return hud
}

// axisSide is the side of the plot channel ch's zero badge and numbers
// take: the odd channels left (CH1, CH3), the even right.
// TRLC-LINKS: REQ-DSO-021
func axisSide(ch int) int { return ch & 1 }

// axisMargins are the Y-T plot's side margins: each as wide as the numbers
// of the channel it carries, at least a zero badge where one shows.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func axisMargins(hud HUD, m *Metrics) (l, r int) {
	bus := hud.UI.WS == wsview.Bus
	hud = asDrawn(hud)
	mar := [2]int{shMarMin, shMarMin}
	var buf [24]byte
	for ch := range hud.numChans() {
		c := hud.Ch[ch]
		if !hud.shown(ch) || c.VdivV <= 0 {
			continue
		}
		side := axisSide(ch)
		mar[side] = max(mar[side], shBadgeW+2)
		if bus || ch > 1 {
			continue
		}
		mid := m.DivsV / 2
		unit, scale, dec := axisScale(c, mid)
		for r := range m.DivsV + 1 {
			v := (float64(mid-r)*c.VdivV - c.OffV) * hal.ProbeFactor(c.Probe) * scale // with its trailing zeros: the margin holds at a whole offset
			b := strconv.AppendFloat(buf[:0], uimodel.ZeroAt(v, dec), 'f', dec, 64)
			if r <= 2 { // the top number has the unit, or, zero badges in its place, one under it
				b = append(append(b, ' '), unit...)
			}
			w := UIWidth(bstr(b), fAxis)
			if v < 0 { // drawn with a minus
				w += UIWidth("−", fAxis) - UIWidth("-", fAxis)
			}
			mar[side] = max(mar[side], w+6)
		}
	}
	return mar[0], mar[1]
}

// plotMarks are the boxes on the page of the badges inside the plot, which
// its texts give way to: the trigger's time (0) and level (1) and, in the
// focus view, the channels' zeros. An empty box is no badge.
type plotMarks [2 + MaxChans]image.Rectangle

// shFocusH is the focus view's text line, which the badges stay under.
const shFocusH = 20

// invBias is how many codes an inverted trace's centre is drawn off the plot's:
// it is drawn at 255-code, one lower.
// TRLC-LINKS: REQ-DSO-021
func invBias(hud HUD, ch int) float64 {
	if ch >= 0 && ch < MaxChans && hud.Ch[ch].Inv {
		return -1
	}
	return 0
}

// levelRow is the trigger level's row, off the plot where the level is.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-321
func levelRow(p plotArea, hud HUD) int {
	return p.rowOf(sample.Mid8 + hud.TrigLvlDiv*p.cpd + invBias(hud, hud.TrigSrc))
}

// trigMarks are the trigger's badges: its time at the plot's top, at column
// tx (-1: off the screen, on the side away says, or none), its level at row ly
// on its source's side; one off the screen waits at the plot's edge, longer by
// the arrow that says where it is (offArrow). The level's is under the time's
// where both meet in a corner.
// TRLC-LINKS: REQ-DSO-321
func trigMarks(p plotArea, hud HUD, g shellGeo, tx, away, ly int) (m plotMarks) {
	if tx >= 0 || away != 0 {
		x, y, w := min(max(g.gx+tx-6, g.gx), g.gx+g.gw-13), g.gy, 13
		if tx < 0 {
			if x, w = g.gx, 13+offArrowD; away > 0 {
				x = g.gx + g.gw - w
			}
		}
		if g.focus {
			y = shFocusH
		}
		m[0] = image.Rect(x, y, x+w, y+13)
	}
	h := 14
	if ly < 0 || ly > p.last() {
		h += offArrowD
	}
	y := min(max(g.gy+ly-7, g.gy), g.gy+p.last()+1-h) // one off the screen waits at its edge, without the line
	left := hud.TrigSrc >= 0 && hud.TrigSrc < hud.numChans() && axisSide(hud.TrigSrc) == 0
	x := g.gx + g.gw - 13
	if left {
		x = g.gx
	}
	if g.focus { // beside the zero badges
		if y = max(y, shFocusH); left {
			x += shBadgeW + 1
		} else {
			x -= shBadgeW + 1
		}
	}
	m[1] = image.Rect(x, y, x+13, y+h)
	if m[1].Overlaps(m[0]) {
		m[1] = m[1].Add(image.Pt(0, m[0].Max.Y-y))
	}
	return m
}

// clearX moves the box of a text w wide at (x, y) past the marks it would
// touch, to the right (dir 1) or the left (-1), and gives its column.
// TRLC-LINKS: REQ-DSO-321
func (m *plotMarks) clearX(x, y, w, dir int) int {
	for range m {
		at := image.Rect(x-3, y+2, x+w+3, y+14) // the figures' rows of a text cell
		for _, b := range m {
			if b.Overlaps(at) && dir > 0 {
				x = b.Max.X + 4
			} else if b.Overlaps(at) {
				x = b.Min.X - 4 - w
			}
		}
	}
	return x
}

// drawShellMargins draws round the Y-T plot: the first two channels' axis
// numbers, each channel's zero badge on its side, the time ruler along the
// plot's bottom, and inside it the trigger's T at its time and at its level
// (on the side of the channel it watches).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func drawShellMargins(sf Canvas, p plotArea, f *sample.Frame, hud HUD, g shellGeo, tx, away int, bus bool, over *overText) {
	mid := float64(p.m.DivsV) / 2
	divOf := func(y int) float64 { return mid - float64(y)*float64(p.m.DivsV)/float64(p.last()) } // divisions above centre
	ly := levelRow(p, hud)
	var zero [MaxChans]int
	var zeroOK [MaxChans]bool
	var zeroTo [MaxChans]image.Point // where a zero off the screen is
	for ch := range min(hud.numChans(), MaxChans) {
		c := hud.Ch[ch]
		if !hud.shown(ch) || c.VdivV <= 0 {
			continue
		}
		at := p.rowOf(sample.Mid8 + c.OffV*p.cpd/c.VdivV + invBias(hud, ch))
		if zero[ch] = min(max(at, 0), p.last()); at < zero[ch] {
			zeroTo[ch].Y = -1
		} else if at > zero[ch] {
			zeroTo[ch].Y = 1
		}
		zeroOK[ch] = true
	}
	marks := trigMarks(p, hud, g, tx, away, ly)
	sides := openMargins(sf, g)
	for ch := hud.numChans() - 1; ch >= 0; ch-- {
		if !zeroOK[ch] {
			continue
		}
		y := min(max(g.gy+zero[ch], g.cvT+8), g.cvB-8)
		// zeros on one another on one side share the badge, side by side
		at, of := 0, 1
		for k := range hud.numChans() {
			if k != ch && zeroOK[k] && axisSide(k) == axisSide(ch) && max(zero[k]-zero[ch], zero[ch]-zero[k]) < 12 {
				of++
				if k < ch {
					at++
				}
			}
		}
		bw := shBadgeW / of
		bx := g.gx - 1 - shBadgeW + at*bw
		if axisSide(ch) == 1 {
			bx = g.gx + g.gw + 1 + at*bw
		}
		if g.focus { // no margins: inside the plot's ends
			bx += shBadgeW + 1 - 2*axisSide(ch)*(shBadgeW+1)
			if y = max(y, shFocusH+8); image.Rect(bx, y-8, bx+bw, y+8).Overlaps(marks[0]) {
				y = marks[0].Max.Y + 8 // the trigger's time is at that end
			}
		}
		marks[2+ch] = image.Rect(bx, y-8, bx+bw, y+8)
		fillRect(sides[axisSide(ch)], bx, y-8, bw, 16, chanColor(ch))
		offArrow(sides[axisSide(ch)], marks[2+ch], zeroTo[ch], cBadgeInk)
		UITextMid(sides[axisSide(ch)], bx+bw/2, textY(fSansB, y-8, 16), chanDigits[ch], cBadgeInk, fSansB)
	}
	drawRuler(sf, p, f, hud, g, &marks, over)
	if !bus && !g.focus {
		for ch := range min(hud.numChans(), 2) {
			if zeroOK[ch] {
				drawAxisNumbers(sides[axisSide(ch)], p, hud, g, ch, zero, zeroOK, divOf, over)
			}
		}
	}
	for _, c := range sides {
		if t, ok := c.(*tape); ok {
			t.close() // never bad: a few badges and numbers, and nothing read
		}
	}
	for _, b := range marks {
		over.add(b)
	}
	for i, b := range marks[:2] {
		if b.Empty() {
			continue
		}
		fillRect(sf, b.Min.X, b.Min.Y, b.Dx(), b.Dy(), cTrig)
		var to image.Point // where it is, when that is off the screen
		switch {
		case i == 0 && tx < 0:
			to.X = away
		case i == 1 && ly < 0:
			to.Y = -1
		case i == 1 && ly > p.last():
			to.Y = 1
		}
		offArrow(sf, b, to, cBadgeInk)
		switch { // the letter beside the arrow
		case to.X < 0:
			b.Min.X += offArrowD
		case to.Y < 0:
			b.Min.Y += offArrowD
		case to.Y > 0:
			b.Max.Y -= offArrowD
		}
		UITextMid(sf, b.Min.X+6, textY(fSansB, b.Min.Y, b.Dy()), "T", cBadgeInk, fSansB)
	}
}

// offArrowD is how deep the arrow of a badge off the screen is.
const offArrowD = 4

// offArrow draws in badge b, at its edge that way, the arrow that says its
// place is off the screen towards to; none for the zero to.
// TRLC-LINKS: REQ-DSO-321
func offArrow(sf Canvas, b image.Rectangle, to image.Point, c Color) {
	if to == (image.Point{}) {
		return
	}
	mx, my := (b.Min.X+b.Max.X-1)/2, (b.Min.Y+b.Max.Y-1)/2
	for d := range offArrowD - 1 {
		switch {
		case to.X < 0:
			vline(sf, b.Min.X+1+d, my-d, my+d, c)
		case to.X > 0:
			vline(sf, b.Max.X-2-d, my-d, my+d, c)
		case to.Y < 0:
			hline(sf, mx-d, mx+d, b.Min.Y+1+d, c)
		default:
			hline(sf, mx-d, mx+d, b.Max.Y-2-d, c)
		}
	}
}

// openMargins are the canvases of the plot's left and right margin, each a
// strip of the page on the plot's ground; sf itself where there is none.
// TRLC-LINKS: REQ-DSO-021
func openMargins(sf Canvas, g shellGeo) [2]Canvas {
	sides := [2]Canvas{sf, sf}
	if g.focus { // no margins
		return sides
	}
	for i, r := range [2]image.Rectangle{image.Rect(0, g.cvT, g.gx, g.cvB), image.Rect(g.gx+g.gw, g.cvT, g.wsW, g.cvB)} {
		if t := openStrip(sf, stLeft+stripKind(i), r); t != nil {
			fillRect(t, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), cPlot)
			sides[i] = t
		}
	}
	return sides
}

var chanDigits = [MaxChans]string{"1", "2", "3", "4"}

// axisClear is the least between a volts number and a time beside it: nearer,
// "−4 −2.5" reads as one.
const axisClear = 8

// drawAxisNumbers draws channel ch's volts at each division line in the
// margin on its side, the first with its unit. A number
// gives way to a zero badge on its side, the bottom one also to a time of the
// ruler beside it (over); odd ones are left out on a short plot.
// TRLC-LINKS: REQ-DSO-021
func drawAxisNumbers(sf Canvas, p plotArea, hud HUD, g shellGeo, ch int, zero [MaxChans]int, zeroOK [MaxChans]bool, divOf func(int) float64, over *overText) {
	c := hud.Ch[ch]
	mid := p.m.DivsV / 2
	unit, scale, dec := axisScale(c, mid)
	right := axisSide(ch) == 1
	col := cAxisC1
	if right {
		col = cAxisC2
	}
	var buf [24]byte
	short := p.h <= 150
	for r := range p.m.DivsV + 1 {
		if short && r%2 == 1 {
			continue
		}
		y := p.gridY(r)
		d := divOf(y)
		skip := false
		for k := range MaxChans {
			if zeroOK[k] && axisSide(k) == axisSide(ch) && math.Abs(divOf(zero[k])-d) < 0.5 {
				skip = true
			}
		}
		if skip {
			continue
		}
		b := axisNumber(buf[:0], c, r, mid, scale, dec)
		if unit != "" { // the first number with the room carries it
			n := len(b)
			b = append(append(b, ' '), unit...)
			if w := UIWidth(bstr(b), fAxis); right && g.gx+g.gw+3+w > g.wsW || !right && w > g.gx-3 {
				b = b[:n]
			} else {
				unit = ""
			}
		}
		ty := min(max(g.gy+y-8, g.cvT-2), g.cvB-15)
		w := UIWidth(bstr(b), fAxis)
		x := g.gx - 3 - w
		if right {
			x = g.gx + g.gw + 3
		}
		if r == p.m.DivsV && over.on(image.Rect(x-axisClear, ty+2, x+w+axisClear, ty+14)) {
			continue
		}
		if right {
			UIText(sf, x, ty, bstr(b), col, fAxis)
		} else {
			UITextRight(sf, g.gx-3, ty, bstr(b), col, fAxis)
		}
	}
}

// shownSpan is the time the Y-T plot shows across its divs divisions. Magnified,
// it is whole samples of f, 8 at least, so not always the zoom's exact share.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-310, REQ-DSO-331
func shownSpan(f *sample.Frame, hud HUD, divs int) float64 {
	span := hud.TdivS * float64(divs)
	if f == nil || f.Codes8Len() == 0 {
		return span / float64(max(hud.Zoom, 1))
	}
	if hud.Zoom <= 1 && !stretched(f, hud) {
		return span
	}
	all := hud
	all.Zoom = 1
	win, _, _ := traceWindow(f, hud, frameValid(f))
	_, full, _ := screenOf(f, all, frameValid(f)).Window()
	return span * float64(win) / max(full, 1e-9)
}

// shownTdiv is the time a division of the picture is: of the Y-T plot what is
// drawn, zoom included; behind a sheet or in another view the setting. A
// window of whole samples within a fiftieth of the zoom's share reads as the
// share.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-310, REQ-DSO-331
func shownTdiv(f *sample.Frame, hud HUD, m *Metrics) float64 {
	if !shellTight(hud) {
		return hud.TdivS
	}
	share := hud.TdivS / float64(max(hud.Zoom, 1))
	if drawn := shownSpan(f, hud, m.DivsH) / float64(m.DivsH); math.Abs(drawn-share) > share/50 {
		return drawn
	}
	return share
}

// drawRuler draws the time ruler inside the plot along its bottom: the time
// at each division from the trigger, 0 in amber, the unit with the last.
// TRLC-LINKS: REQ-DSO-021
func drawRuler(sf Canvas, p plotArea, f *sample.Frame, hud HUD, g shellGeo, marks *plotMarks, over *overText) {
	if hud.TdivS <= 0 {
		return
	}
	frac, _ := trigFrac(f, hud)
	if math.IsNaN(frac) || math.IsInf(frac, 0) {
		frac = 0.5
	}
	n := p.m.DivsH
	span := shownSpan(f, hud, n)
	far := span * max(1, math.Abs(frac), math.Abs(1-frac)) // panned away, the numbers are longer than the span
	unit, scale := "s", 1.0
	for _, u := range [...]struct {
		s string
		v float64
	}{{"ps", 1e12}, {"ns", 1e9}, {"µs", 1e6}, {"ms", 1e3}} {
		if far*u.v < 2000 {
			unit, scale = u.s, u.v
			break
		}
	}
	// round times counted from the trigger, whatever lines they fall between
	step := rulerStep(span * scale / float64(n))
	dec := 0
	for dec < 6 && math.Abs(step*pow10(dec)-math.Round(step*pow10(dec))) > 1e-6 {
		dec++
	}
	left := -frac * span * scale // the time at the plot's left end
	k0, k1 := math.Ceil(left/step-1e-6), math.Floor((left+span*scale)/step+1e-6)
	y := g.gy + p.last() - 14 // inside the plot, along its bottom
	var buf [24]byte
	// label places tick k's number: centred on it, inside the plot, beside a
	// badge at the plot's ends
	label := func(k float64, last bool) (b []byte, x, w, tick int) {
		b = appendNum(buf[:0], k*step, dec)
		if last {
			b = append(append(b, ' '), unit...)
		}
		w = UIWidth(bstr(b), fAxis)
		tick = min(int((k*step-left)/(span*scale)*float64(p.w)+1e-6), p.w-1)
		x = min(max(g.gx+tick-w/2, g.gx+3), g.gx+g.gw-4-w)
		return b, x, w, tick
	}
	put := func(b []byte, k float64, x, tick int) {
		col := cRuler
		if k == 0 {
			col = cTrig
		}
		if tx := g.gx + tick; marks.clearX(tx, y, 1, 1) == tx { // where the time is, on a line of the graticule or between two
			vline(sf, tx, y-1, y+1, col)
		}
		uiTextOver(sf, over, x, y, bstr(b), col, fAxis)
	}
	const gap = 6
	// the last number carries the unit and 0 is always there: they come first
	endL, zeroL, zeroR := g.gx+g.gw, 0, 0
	for k := k1; k >= k0; k-- {
		b, x, w, tick := label(k, true)
		if at := marks.clearX(x, y, w, -1); at != x {
			if x = at; k != 0 && x+w < g.gx+tick { // off its place: the next one carries it
				continue
			}
		}
		put(b, k, x, tick)
		endL, k1 = x, k-1
		break
	}
	if k0 <= 0 && k1 >= 0 {
		b, x, w, tick := label(0, false)
		x = marks.clearX(x, y, w, 1)
		if x+w+gap > endL {
			x = endL - gap - w
		}
		put(b, 0, x, tick)
		zeroL, zeroR = x, x+w
	}
	from := 0
	for k := k0; k <= k1; k++ {
		if k == 0 {
			continue
		}
		b, x, w, tick := label(k, false)
		if k == k0 {
			if at := marks.clearX(x, y, w, 1); at <= g.gx+tick {
				x = at
			}
		}
		if x < from || x+w+gap > endL || zeroR > 0 && x < zeroR+gap && x+w+gap > zeroL || marks.clearX(x, y, w, 1) != x {
			continue
		}
		put(b, k, x, tick)
		from = x + w + gap
	}
}

// rulerStep is the time ruler's step, near a division of div: 1, 2, 2.5 or 5
// of a decade, the timebase's own steps.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-331
func rulerStep(div float64) float64 {
	p := math.Pow(10, math.Floor(math.Log10(div)+1e-9))
	for _, k := range [...]float64{1, 2, 2.5, 5} {
		if k*p >= div*(1-0.03) {
			return k * p
		}
	}
	return 10 * p
}

// drawShellCursors draws the cursors' badges (design-system.md), whose dashed
// lines come last (cursorLines): the time cursors'
// A and B badges inside the plot's top; the volts cursors' badges at
// the plot's left end. A badge keeps clear of the trigger's, the axes' units,
// the ruler and the other cursor's. A cursor beyond the plot shows as an
// arrow at its edge.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212
func drawShellCursors(sf, pw Canvas, p plotArea, hud HUD, g shellGeo, tx, away int, over *overText) {
	if !hud.CurOn {
		return
	}
	top := g.gy
	if g.focus {
		top = shFocusH
	}
	end := g.gx + g.gw
	bottom := g.gy + p.last() - 13 // over the ruler
	if g.read == readBottom {
		bottom -= shStatusH * (readRows(hud, &g) - 1) // and over the chosen measurements and the status line
	}
	if g.inPlot && g.read == readBottom {
		bottom -= shStatusH // and over Scope's readings
	}
	taken := trigMarks(p, asDrawn(hud), g, tx, away, levelRow(p, asDrawn(hud)))
	switch {
	case g.focus: // the zero badges are inside the plot: beside the ends
		taken[2], taken[3] = image.Rect(0, top, shBadgeW+1, bottom), image.Rect(end-shBadgeW-1, top, end, bottom)
	default: // the units
		taken[2], taken[3] = image.Rect(g.gx+14, g.gy, g.gx+48, g.gy+14), image.Rect(end-48, g.gy, end-14, g.gy+14)
	}
	// place moves a box by (dx, dy) until it is clear, and takes its place
	place := func(k, x, y, w, h, dx, dy int) (int, int) {
		b := image.Rect(x, y, x+w, y+h)
		for range 8 {
			hit := false
			for _, o := range taken {
				hit = hit || o.Overlaps(b)
			}
			if !hit {
				break
			}
			b = b.Add(image.Pt(dx, dy))
		}
		taken[4+k] = b
		over.add(b)
		return b.Min.X, b.Min.Y
	}
	badge := func(k, x, y int) {
		if hud.CurSel == k {
			fillRect(sf, x-2, y-2, 21, 21, cAccent)
		}
		fillRect(sf, x, y, 17, 17, cCurBadge)
		UITextMid(sf, x+9, textY(fSansB, y, 17), cursorNames[k], cCurInk, fSansB)
	}
	timeCursor := func(k int, col Color) { // the badge on its line, or an arrow at the side it is beyond
		fx := hud.CurX[k]
		if fx < 0 || fx > 1 { // beyond the plot: an arrow at its side
			in := 0
			if g.focus { // beside the zero badges
				in = shBadgeW + 1
			}
			x, dx, x0 := in, -1, g.gx+in
			if fx > 1 {
				x, dx, x0 = p.w-1-in, 1, end-24-in
			}
			_, y := place(k, x0, top+26+16*k, 24, 16, 0, 16)
			edgeArrow(pw, x, y+8-g.gy, dx, 0, col)
			UIText(pw, x-dx*14-4, y-1-g.gy, cursorNames[k], col, fSansB)
			return
		}
		x := int(fx * float64(p.w-1))
		bx := g.gx + x + 2
		if bx+20 > end { // at the right end, the chosen one's ring counted: left of its line
			bx = g.gx + x - 20
		}
		if g.focus { // beside the zero badges
			bx = min(max(bx, g.gx+shBadgeW+1), end-shBadgeW-20)
		}
		bx, by := place(k, bx, top+2, 19, 19, 0, 13)
		badge(k, bx+1, by+1)
	}
	for k := range 2 {
		col := cDim
		if hud.CurSel == k {
			col = cAccent
		}
		if hud.CurType == 0 {
			timeCursor(k, col)
			continue
		}
		fy := hud.CurY[k]
		if fy < 0 || fy > 1 {
			y, dy, y0 := top-g.gy, -1, top
			if fy > 1 {
				y, dy, y0 = bottom-1-g.gy, 1, bottom-16
			}
			x, _ := place(k, g.gx+p.w/2+56+22*k, y0, 22, 16, 22, 0)
			edgeArrow(pw, x+4-g.gx, y, 0, dy, col)
			UIText(sf, x+12, y0, cursorNames[k], col, fSansB)
			continue
		}
		y := int(fy * float64(p.last()))
		by := g.gy + y - 19
		if by < top+1 {
			by = max(g.gy+y+3, top+1)
		}
		bx, by := place(k, g.gx+2, min(by, bottom-18)-1, 19, 19, 13, 0)
		badge(k, bx+1, by+1)
	}
}

// overText is what is written over the Y-T plot, the badges in it included:
// the boxes a cursor's line gives way to.
type overText struct {
	w, last int // the plot's columns and its last row; 0 columns: no Y-T plot
	n       int
	boxes   [72]image.Rectangle // on the page
}

// add takes box b in; o may be nil, an empty b is none.
// TRLC-LINKS: REQ-DSO-332
func (o *overText) add(b image.Rectangle) {
	if o != nil && !b.Empty() && o.n < len(o.boxes) {
		o.boxes[o.n] = b
		o.n++
	}
}

// on reports whether b is on one of the boxes.
// TRLC-LINKS: REQ-DSO-332
func (o *overText) on(b image.Rectangle) bool {
	for i := range o.n {
		if o.boxes[i].Overlaps(b) {
			return true
		}
	}
	return false
}

// cursorLines draws the cursors' dashed lines, once all that is written over
// the plot is known: a dash on a reading, a number or a badge is left out,
// so the line runs through none.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212, REQ-DSO-332
func cursorLines(sf Canvas, hud HUD, g shellGeo, over *overText) {
	if !hud.CurOn || over.w == 0 {
		return
	}
	const dash, pitch = 4, 8
	for k := range 2 {
		if fx := hud.CurX[k]; hud.CurType == 0 && fx >= 0 && fx <= 1 {
			x := g.gx + int(fx*float64(over.w-1))
			for y := 0; y <= over.last; y += pitch {
				if b := image.Rect(x, g.gy+y, x+1, g.gy+min(y+dash, over.last+1)); !over.on(b) {
					vline(sf, x, b.Min.Y, b.Max.Y-1, cCurLine)
				}
			}
		}
		if fy := hud.CurY[k]; hud.CurType != 0 && fy >= 0 && fy <= 1 {
			y := g.gy + int(fy*float64(over.last))
			for x := 0; x < over.w; x += pitch {
				if b := image.Rect(g.gx+x, y, g.gx+min(x+dash, over.w), y+1); !over.on(b) {
					hline(sf, b.Min.X, b.Max.X-1, y, cCurLine)
				}
			}
		}
	}
}

// shStatusH is the plot's status line's height.
const shStatusH = 18

// drawPlotStatus draws the super-res status (left) and the mask test's and
// zones' (right) on a line over the time ruler, clear of the badges.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-321
func drawPlotStatus(sf Canvas, hud HUD, g shellGeo, over *overText) {
	in := 18
	if g.focus { // the zero and level badges are both inside the ends
		in = 2*shBadgeW + 6
	}
	x0, x1, y := g.gx+in, g.gx+g.gw-in, statusRow(hud, g)
	mask, col := maskLine(hud)
	ty := textY(fSans, y, shStatusH-1)
	if hud.SRActive {
		w := x1 - x0
		if mask != "" {
			w /= 2
		}
		x0 = uiTextOver(sf, over, x0+4, ty, fitText(shText(srLine(hud)), w-8, fSans), colSR, fSans) + 8
	}
	if mask != "" {
		s := fitText(shText(mask), x1-x0-8, fSans)
		uiTextOver(sf, over, x1-UIWidth(s, fSans)-4, ty, s, col, fSans)
	}
}

// curStep is far below the least step of a cursor, a share of the plot: what is
// left of a sum of steps is no distance.
const curStep = 1e-6

// cursorReadout appends the cursors' readout: their time apart and its
// reciprocal, or each shown channel's volts apart.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212, REQ-DSO-319
func cursorReadout(b []byte, f *sample.Frame, hud HUD, m *Metrics) []byte {
	if hud.CurType == 0 {
		span := shownSpan(f, hud, m.DivsH)
		dt := uimodel.Resolved(math.Abs(hud.CurX[0]-hud.CurX[1])*span, span*curStep)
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
		full := hud.Ch[ch].VdivV * hal.ProbeFactor(hud.Ch[ch].Probe) * float64(m.DivsV)
		b = appendQ(b, uimodel.Resolved(frac*full, full*curStep), "V", 3, false)
	}
	return b
}

var cursorNames = [2]string{"A", "B"}

// ---- the navigator ----

// navSpan is the columns of a navigator w wide the plot's window covers.
// TRLC-LINKS: REQ-DSO-310
func navSpan(f *sample.Frame, hud HUD, w int) (a, e int, ok bool) {
	if f == nil {
		return 0, 0, false
	}
	valid := frameValid(f)
	if valid < 2 || f.Codes8Len() == 0 {
		return 0, 0, false
	}
	win, xc, posFrac := traceWindow(f, hud, valid)
	left := xc - float64(win)*posFrac
	a = int(math.Floor(left / float64(valid) * float64(w)))
	e = int(math.Ceil((left + float64(win)) / float64(valid) * float64(w)))
	a, e = min(max(a, 0), w-2), min(max(e, a+2), w-1)
	return a, e, true
}

// navNeeded: the plot shows less than the whole record, so the navigator
// has something to say.
// TRLC-LINKS: REQ-DSO-310, REQ-DSO-321
func navNeeded(f *sample.Frame, hud HUD, w int) bool {
	a, e, ok := navSpan(view8(f), hud, w)
	return ok && (a > 1 || e < w-2)
}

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
	a, e := navBracket(left/float64(valid), (left+float64(win))/float64(valid), w)
	fillRect(sf, a, t, e-a+1, h, navInside)
	navCache.Lock()
	defer navCache.Unlock()
	cols := navColumns(f, valid, w)
	pending := shellPending(hud)
	top, bot := t+4, b-5
	var yOf [256]int16 // a code's row
	cpd := codesPerDiv(f)
	sc := getSpanScratch()
	defer spanScratchPool.Put(sc)
	tops, bots := sc.top[:w], sc.bot[:w]
	for ch := hud.numChans() - 1; ch >= 0; ch-- {
		if !hud.shown(ch) || cols.n == 0 || len(cols.lo[ch]) < w {
			continue
		}
		in, out := chanColor(ch), navDim[ch%len(navDim)]
		if pending { // the record is from before the trigger armed: dimmed with its traces
			in, out = navPend[ch%len(navPend)], navPendOut[ch%len(navPendOut)]
		}
		z := hud.Ch[ch].small(cpd)
		shown := coupledView(hud, f.Seq, ch, f.Codes8(ch)[:valid]).table()
		for v := range yOf {
			yOf[v] = int16(bot - int(min(max(z.of(float64(shown[v])), 0), 255))*(bot-top)/255) //nolint:gosec // a screen's row
		}
		lo, hi := cols.lo[ch][:w], cols.hi[ch][:w]
		high, low := tops, bots
		if hud.Ch[ch].Inv { // the highest code is drawn lowest
			high, low = bots, tops
		}
		pt, pl := hi[0], lo[0]
		for x, h := range hi { // an edge between two columns joins them
			l := lo[x]
			high[x], low[x] = yOf[max(h, pl)], yOf[min(l, pt)]
			pt, pl = h, l
		}
		fillSpansFrom(sf, 0, tops[:a], bots[:a], out)
		fillSpansFrom(sf, a, tops[a:e+1], bots[a:e+1], in)
		fillSpansFrom(sf, e+1, tops[e+1:], bots[e+1:], out)
	}
	strokeRect(sf, a, t, e-a+1, h, cNavEdge)
	for _, x := range [2]int{a, e} {
		fillRect(sf, x-2, t+h/2-7, 4, 14, cNavHandle)
	}
}

// navBracket is the first and last of w columns that the interval from..to,
// in shares of the record, takes: three at least, and inside the navigator
// wherever the interval lies.
// TRLC-LINKS: REQ-DSO-310
func navBracket(from, to float64, w int) (a, e int) {
	a = min(max(int(math.Floor(from*float64(w))), 0), w-3)
	return a, min(max(int(math.Ceil(to*float64(w))), a+2), w-1)
}

// navInside and navDim are the navigator's colours: the bracket's tint, and
// the channels' outside it.
var (
	navInside                   Color
	navDim, navPend, navPendOut [MaxChans]Color
)

// plotColours are the plot's mixed colours in the skin shown (setSkin).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func plotColours() {
	cTint = blend(tok("plot"), tok("pick-edge"), 5)
	navInside = blend(tok("plot"), tok("nav-fill"), 2)
	navDim, navPend, navPendOut = navShades(9), navShades(8), navShades(12)
	shRefCols = [2]Color{tok("ref"), blend(tok("plot"), tok("ref"), 9)}
}

// navShades are the channels' colours k fifteenths into the shade.
// TRLC-LINKS: REQ-DSO-021
func navShades(k uint32) (d [MaxChans]Color) {
	for ch := range d {
		d[ch] = blend(chanColor(ch), tok("nav-shade"), k)
	}
	return d
}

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
		navScan(codes[:valid], lo, hi)
		c.lo[ch], c.hi[ch] = lo, hi
	}
	return c
}

// navScan is the lowest and highest code of each of len(lo) equal stretches
// of codes (not empty), read at navStride samples or more: every sample of a
// short stretch, on the vector unit where there is one.
// TRLC-LINKS: REQ-DSO-021
func navScan(codes, lo, hi []uint8) {
	w := len(lo)
	hi = hi[:w]
	at := steps(len(codes), w)
	if (at.q+1)/navStride <= 1 {
		idx, ok := spanIdxPool.Get().(*spanIdx)
		if !ok {
			idx = new(spanIdx)
		}
		from, to := idx.lo[:w], idx.hi[:w]
		for x := range from {
			i0 := at.v
			at.next()
			from[x], to[x] = int32(i0), int32(max(at.v-1, i0)) //nolint:gosec // a record's length fits int32
		}
		dsp.MinMax8Spans(codes, from, to, lo, hi)
		spanIdxPool.Put(idx)
		return
	}
	for x := range lo {
		i0 := at.v
		at.next()
		s := codes[i0:at.v]
		st := len(s) / navStride
		mn, mx := s[0], s[0]
		for i := st; i < len(s); i += st {
			if v := s[i]; v < mn {
				mn = v
			} else if v > mx {
				mx = v
			}
		}
		lo[x], hi[x] = mn, mx
	}
}

// fftDivs are the spectrum's divisions of 10 dB.
const fftDivs = 9

// fftTopDB is the spectrum's top over its highest peak: the peak's tip shows.
const fftTopDB = 10.0

// markName is the marker's name in the plot: the peak's as the table's picked
// row has it, which says its frequency, else the frequency.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-320
func markName(m *wsview.SpecPane) string {
	for i := range m.Rows {
		if r := &m.Rows[i]; r.Sel && !m.HasRef {
			if r.Harm == "" {
				return "Peak"
			}
			return r.Harm
		}
	}
	return shText(m.MarkText)
}

// drawFFTMargins labels the spectrum's axes in the margins: dB from the top
// peak down the left at 10 dB a division, the frequency along the bottom at
// round steps; and draws the marker.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-216, REQ-DSO-320
func drawFFTMargins(sf, pw Canvas, p plotArea, f *sample.Frame, hud HUD, g shellGeo) {
	var buf [24]byte
	for r := range fftDivs + 1 {
		b := appendNum(buf[:0], fftTopDB-float64(10*r), 0)
		if r == 0 {
			b = append(b, " dB"...)
		}
		UITextRight(sf, g.gx-5, min(g.gy+p.y0+r*(p.h-1)/fftDivs-8, g.gy+g.gh-13), bstr(b), cRuler, fAxis)
	}
	fLo, fHi, ok := fftRange(f, hud)
	if !ok || fHi <= fLo {
		return
	}
	drawFreqRuler(sf, g, fLo, fHi)
	if m := hud.UI.Spec; m != nil && !m.Bode && m.HasMark {
		xOf := func(hz float64) int { return int(math.Floor((hz - fLo) / (fHi - fLo) * float64(p.w-1))) }
		xr := -1
		if m.HasRef {
			xr = xOf(m.RefHz)
		}
		drawShellMarker(pw, p.w, p.last()+1, xOf(m.MarkHz), xr, markName(m))
	}
}

// The references' colours: A violet, B a greyer one.
var shRefCols [2]Color

// The references' dashes, in columns.
const shRefOn, shRefOff = 6, 4

// drawShellRefs draws the saved references dashed over the traces, at the
// live V/div, offset and time/div, so each keeps the volts and the times it was
// saved at (refSpan, refLine); an edge is a whole line, the dashes are along the
// time.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-138
func drawShellRefs(sf Canvas, p plotArea, f *sample.Frame, hud HUD) {
	for i, on := range hud.RefShow {
		if !on {
			continue
		}
		at, per := refSpan(f, hud, i)
		for ch, r := range hud.Ref[i] {
			if len(r) == 0 || ch >= max(hud.numChans(), 1) {
				continue
			}
			line := refLine(hud, i, ch, p.cpd)
			py := -1
			for x := range p.w {
				lo, hi, ok := refCodes(r, at, per, x, p.w)
				if !ok {
					py = -1
					continue
				}
				y, last := p.sy(line.of(hi)), p.sy(line.of(lo))
				if y > last {
					y, last = last, y
				}
				if d := max(y-py, py-y); py >= 0 && d > 3 || last-y > 1 {
					from, to := y, last
					if py >= 0 {
						from, to = min(y, py), max(last, py)
					}
					vline(sf, x, from, to, shRefCols[i])
				} else if x%(shRefOn+shRefOff) < shRefOn {
					vline(sf, x, y, min(y+1, p.last()), shRefCols[i])
				}
				py = y
			}
		}
	}
}
