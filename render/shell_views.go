// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The analysis views inside the instrument frame, in its faces and palette:
// the BUS eye, byte picker and stream transcript, the match editor,
// SPECTRUM's spectrogram, Bode plot and SOUND.

// ---- BUS: the picker, the eye, the transcript ----

// drawShellTokens draws picker bytes between x and xr around the current
// one: it filled, the others of the n picked (what F5 triggers on)
// underlined, a bar before each message.
// TRLC-LINKS: REQ-DSO-214
func drawShellTokens(sf Canvas, x, xr, y int, toks []wsview.PickTok, cur, n int) {
	const cell = 32 // a byte's cell: "ERR" and its gap
	per := max((xr-x-24)/cell, 1)
	i0 := clampI(cur-3, 0, max(0, len(toks)-per))
	if i0 > 0 {
		UIText(sf, x, textY(fSans, y, 22), "…", cDim, fSans)
	}
	x += 14
	for i := i0; i < min(len(toks), i0+per); i++ {
		t := toks[i]
		if t.Start && i > i0 {
			vline(sf, x-1, y+1, y+20, cPickEdge)
		}
		c := cFg
		if t.Text == "ERR" {
			c = cDangerFg
		}
		switch {
		case i == cur:
			fillRect(sf, x+1, y, cell-3, 22, cAccent)
			c = cAccentInk
		case i > cur && i < cur+n:
			fillRect(sf, x+4, y+19, cell-9, 2, cPickEdge)
		}
		UITextMid(sf, x+cell/2, textY(fMonoB, y, 22), t.Text, c, fMonoB)
		x += cell
	}
	if i0+per < len(toks) {
		UIText(sf, x+2, textY(fSans, y, 22), "…", cDim, fSans)
	}
}

// drawShellPicker draws BUS's byte picker in the pane: the decoded bytes,
// how to pick, and the match as it stands.
// TRLC-LINKS: REQ-DSO-214
func drawShellPicker(sf Canvas, pk *wsview.Picker, g shellGeo) {
	now := shText(pk.Now)
	w := min(UIWidth(now, fSansB), g.wsW/3)
	UITextRight(sf, g.wsW-14, textY(fSansB, g.paneT+8, 22), fitText(now, w, fSansB), cTrig, fSansB)
	drawShellTokens(sf, 0, g.wsW-14-w-12, g.paneT+8, pk.Toks, pk.Cur, pk.Count)
	if len(pk.Lines) > 0 { // what the marks mean; the keys and knobs are named beside and under
		UIText(sf, 14, g.paneT+38, fitText(shText(pk.Lines[0].Text), g.wsW-28, fSans), cDim, fSans)
	}
}

// eyeNames are the eye's figures as the frame writes them.
var eyeNames = map[string]string{
	"BIT RATE": "Bit rate", "UI": "UI", "CROSSING": "Crossing", "FOLDED": "Folded",
	"EYE HEIGHT": "Height", "EYE WIDTH": "Width", "RISE": "Rise", "FALL": "Fall",
	"SAMPLES/UI": "Samples/UI", "dt": "Sample step",
	"TIE RMS": "TIE rms", "TIE PK-PK": "TIE pk-pk", "RJ / DJ": "RJ / DJ", "PER / C2C": "Period / C2C",
}

// eyeName is a figure's name in the frame.
// TRLC-LINKS: REQ-DSO-215
func eyeName(s string) string {
	if n, ok := eyeNames[s]; ok {
		return n
	}
	return s
}

// drawShellEye draws the eye's figures in three columns, the opening at
// the cursors and what bounds the reading.
// TRLC-LINKS: REQ-DSO-215
func drawShellEye(sf Canvas, e *wsview.EyePane, g shellGeo) {
	y0 := g.paneT + 4
	if e.Why != "" {
		var lines [4]string
		for i, l := range lines[:wrapPx(shText(e.Why), g.wsW-28, fSans, lines[:])] {
			UIText(sf, 14, y0+4+18*i, l, cDim, fSans)
		}
		return
	}
	cw := (g.wsW - 12) / 3
	for ci := range e.Figures {
		x := 12 + ci*cw
		if ci > 0 {
			vline(sf, x-12, g.paneT+8, y0+4*shRowH-4, cPaneLine)
		}
		for i := range e.Figures[ci] {
			kv := &e.Figures[ci][i]
			v := kv[1]
			if v == "---" {
				v = "—"
			}
			drawFact(sf, x, x+cw-24, y0+i*shRowH, eyeName(kv[0]), shText(v), cFg)
		}
	}
	y := y0 + 4*shRowH + 2
	hline(sf, 6, g.wsW-8, y-1, cEdge)
	UIText(sf, 12, textY(fSansB, y, shRowH), fitText(shText(eyeCursor(e.Cursor)), g.wsW-24, fSansB), cTitle, fSansB)
	y += 17
	switch {
	case e.Warn != "":
		UIText(sf, 12, textY(fSans, y, shRowH), fitText(shText(e.Warn), g.wsW-24, fSans), cWarnText, fSans)
	case e.Note != "":
		UIText(sf, 12, textY(fSans, y, shRowH), fitText(shText(e.Note), g.wsW-24, fSans), cDim, fSans)
	}
}

// eyeCursor is the cursors' line in sentence case.
// TRLC-LINKS: REQ-DSO-215
func eyeCursor(s string) string {
	if a, b, ok := strings.Cut(s, "     THRESHOLD "); ok {
		if a, ok = strings.CutPrefix(a, "SAMPLE PT "); ok {
			return "Sample point " + a + "   ·   Threshold " + b
		}
	}
	return s
}

// drawShellEyePlot draws the eye across the canvas, two pixels a cell: two
// UI around the bit centre, the density in four shades, the opening and
// the two cursors.
// TRLC-LINKS: REQ-DSO-215
func drawShellEyePlot(sf Canvas, e *wsview.EyePane) {
	m := metricsOf(sf)
	cols := e.Cols
	if cols <= 0 {
		cols = 384
	}
	x0 := (m.W - 2*cols) / 2
	const y1 = 2
	eh := m.H - y1 - 18
	for k := range 5 {
		c := cGridMaj
		if k == 2 {
			c = cCentre
		}
		vline(sf, min(x0+k*cols/2, x0+2*cols-1), y1, y1+eh-1, c)
	}
	for r := range 9 {
		c := cGridMaj
		if r == 4 {
			c = cCentre
		}
		hline(sf, x0, x0+2*cols-1, y1+r*(eh-1)/8, c)
	}
	ty := y1 + eh + 1
	for k, t := range [5]string{"−1", "−0.5", "0", "0.5", "1 UI"} {
		x := x0 + k*cols/2
		switch k {
		case 0:
			UIText(sf, max(x, 0)+2, ty, t, cRuler, fAxis)
		case 4:
			UITextRight(sf, min(x, m.W)-2, ty, t, cRuler, fAxis)
		default:
			UITextMid(sf, x, ty, t, cRuler, fAxis)
		}
	}
	if e.Why != "" || e.Rows <= 0 || e.Cols <= 0 || len(e.Grid) < e.Cols*e.Rows {
		msg := "Folding the bit stream…"
		if e.Why != "" {
			msg = "No eye yet"
		}
		drawPlotNote(sf, m, eh/2, msg)
		return
	}
	drawEyeCells(sf, e, x0, y1, eh)
	if e.HasBox {
		xa, xb := x0+2*e.Box[0], x0+2*e.Box[2]
		ya, yb := y1+eyeRowY(e.Box[1], e.Rows, eh), y1+eyeRowY(e.Box[3], e.Rows, eh)
		if xb > xa && yb > ya {
			dashRect(sf, xa, ya, xb-xa+1, yb-ya+1, cRuler)
			if w := UIWidth("Opening", fAxis); xb-xa > w+16 && yb-ya > 24 {
				UIText(sf, xa+6, ya+3, "Opening", cRuler, fAxis)
			}
		}
	}
	xs, yt := x0+2*e.SampleCol, y1+eyeRowY(e.ThreshRow, e.Rows, eh)
	for y := y1; y < y1+eh; y += 8 {
		vline(sf, xs, y, min(y+3, y1+eh-1), cCurLine)
	}
	for x := x0; x < x0+2*cols; x += 8 {
		hline(sf, x, min(x+3, x0+2*cols-1), yt, cCurLine)
	}
	eyeBadge(sf, min(xs+3, x0+2*cols-18), y1+3, "S")
	if yt >= y1 && yt < y1+eh {
		eyeBadge(sf, x0+3, min(max(yt-19, y1+1), y1+eh-18), "T")
	}
}

// eyeBadge draws a cursor's 17 px badge.
// TRLC-LINKS: REQ-DSO-215
func eyeBadge(sf Canvas, x, y int, s string) {
	fillRect(sf, x, y, 17, 17, cCurBadge)
	UITextMid(sf, x+9, textY(fSansB, y, 17), s, cCurInk, fSansB)
}

// drawPlotNote draws a plot's one-line message centred on row y, on a
// backing so no grid line runs through it.
// TRLC-LINKS: REQ-DSO-021
func drawPlotNote(sf Canvas, m *Metrics, y int, msg string) {
	msg = fitText(msg, m.W-40, fSans)
	w := UIWidth(msg, fSans) + 24
	fillRect(sf, (m.W-w)/2, y-12, w, 24, cPlot)
	UITextMid(sf, m.W/2, textY(fSans, y-12, 24), msg, cDim, fSans)
}

// ShellStreamRows is how many transcript lines the frame's plot shows.
const ShellStreamRows = 24

// drawShellStream draws the stream's transcript over the canvas: its
// column header, the page of lines (the trigger's lit) and where the page
// sits, with what moves it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func drawShellStream(sf Canvas, hud HUD, g shellGeo) {
	v, pg := hud.Stream, &hud.StreamPage
	fillRect(sf, 0, g.cvT, g.wsW, g.cvB-g.cvT, cPlot)
	y := g.cvT + 3
	UIText(sf, 9, y, fitText(pg.Header, g.wsW-18, fMono), cDim, fMono)
	hline(sf, 6, g.wsW-8, y+17, cEdge)
	y += 20
	if len(pg.Lines) == 0 && v.State != streamwire.Failed {
		msg := "No bytes yet"
		if v.Note != "" && v.State == streamwire.Streaming {
			msg = v.Note
		}
		UIText(sf, 9, y+2, fitText(msg, g.wsW-18, fSans), cDim, fSans)
	}
	const lineH = 14
	for i, l := range pg.Lines {
		if y+lineH > g.cvB-18 {
			break
		}
		c := cFg
		if pg.Top+i == pg.TriggerLine {
			fillRect(sf, 6, y, g.wsW-14, lineH, cPickBg)
			c = cPickFg
		}
		UIText(sf, 9, y-1, fitText(l, g.wsW-18, fMono), c, fMono)
		y += lineH
	}
	if pg.Total == 0 {
		return
	}
	var buf [160]byte
	b := append(buf[:0], "Lines "...)
	b = appendInt(b, pg.Top+1)
	b = append(b, "–"...)
	b = appendInt(b, pg.Top+min(len(pg.Lines), ShellStreamRows))
	b = append(b, " of "...)
	b = appendInt(b, pg.Total)
	if pg.Gone > 0 {
		b = appendInt(append(b, " held, "...), pg.Gone)
		b = append(b, " older are gone"...)
	}
	switch last := pg.Top + len(pg.Lines); {
	case v.State == streamwire.Streaming && last < pg.Total: // scrolled back: held there
		b = append(b, " · push Adjust to follow the newest"...)
	case v.State != streamwire.Streaming && v.State != streamwire.Failed:
		b = append(b, " · Adjust, pushed, scrolls · Zoom shows the wave · Run/Stop streams again"...)
	}
	UIText(sf, 9, g.cvB-17, fitText(bstr(b), g.wsW-18, fSans), cDim, fSans)
}

// drawShellStreamStrip draws the transcript's lines around the stop over the
// record's waveform, the stop's lit, and the knob that opens the list. The
// counts are in the pane.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func drawShellStreamStrip(sf Canvas, p plotArea, pg *streamwire.Page) {
	const lineH, zoom = 14, "Zoom shows the list"
	fillRect(sf, 0, p.y0+14, p.w, 20+lineH*len(pg.Lines)+3, cPlot)
	y := p.y0 + 16
	xr := UITextRight(sf, p.w-8, y, zoom, cDim, fSans)
	UIText(sf, 9, y, fitText(pg.Header, xr-20, fMono), cDim, fMono)
	y += 18
	for i, l := range pg.Lines {
		c := cFg
		if pg.Top+i == pg.TriggerLine {
			fillRect(sf, 6, y, p.w-14, lineH, cPickBg)
			c = cPickFg
		}
		UIText(sf, 9, y-1, fitText(l, p.w-18, fMono), c, fMono)
		y += lineH
	}
}

// drawShellMatch draws the match editor between the head and the tool row,
// left of the choices: the pattern with its cursor, its text, the key grid
// with the highlighted key and what the keys mean.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func drawShellMatch(sf Canvas, hud HUD, g shellGeo) {
	m := &hud.Match
	W, top := g.wsW, shHeadH
	fillRect(sf, 0, top, W, g.toolT-top, cPlot)
	fillRect(sf, 0, top, W, shSubH-1, cSub)
	hline(sf, 0, W-1, top+shSubH-1, cPaneLine)
	ty := textY(fSansB, top, shSubH-1)
	x := UIText(sf, 9, ty, "Serial match", cTitle, fSansB) + 14
	x = UIText(sf, x, ty, shText(m.Proto), cFg, fSansB) + 14
	UIText(sf, x, ty, fitText("Keys · "+m.Set, W-x-110, fSans), cDim, fSans)
	var buf [80]byte
	b := append(appendInt(buf[:0], len(m.Toks)), " of 32 units"...)
	UITextRight(sf, W-9, ty, bstr(b), cFg, fSans)

	// the pattern: scrolled so the cursor stays in view
	const cell = 32
	py := top + shSubH + 8
	fillRect(sf, 9, py, W-18, 28, cPaneBg)
	strokeRect(sf, 9, py, W-18, 28, cPickEdge)
	per := (W - 18 - 40) / cell
	start := max(0, m.Cur-per)
	x = 17
	if start > 0 {
		UIText(sf, 12, textY(fSans, py, 28), "…", cDim, fSans)
		x += 8
	}
	if len(m.Toks) == 0 {
		UIText(sf, x+8, textY(fSans, py, 28), "Any data", cDim, fSans)
	}
	for i := start; i < len(m.Toks) && i < start+per; i++ {
		c := cFg
		if m.Toks[i] == "ERR" {
			c = cDangerFg
		}
		cx := x + (i-start)*cell
		UITextMid(sf, cx+cell/2, textY(fMonoB, py, 28), m.Toks[i], c, fMonoB)
		if m.Typing && i == m.Cur-1 {
			fillRect(sf, cx+6, py+22, cell-12, 2, cAccent)
		}
	}
	fillRect(sf, x+(m.Cur-start)*cell-1, py+4, 2, 20, cAccent)

	// the exact units as text
	if len(m.Toks) > 0 {
		b := append(buf[:0], "Text  "...)
		for _, t := range m.Toks[max(0, len(m.Toks)-60):] {
			v, ok := hexPair(t)
			if !ok || v < 0x20 || v >= 0x7f {
				v = '.'
			}
			b = append(b, v)
		}
		UIText(sf, 12, py+33, bstr(b), cDim, fMono)
	}

	rows, cols := len(m.Keys), 0
	for _, r := range m.Keys {
		cols = max(cols, len(r))
	}
	gy0, gy1, gend := py+56, g.toolT-46, py+56
	if rows > 0 && cols > 0 {
		cw, ch := (W-18)/cols, min(100, (gy1-gy0)/rows)
		gend += rows * ch
		for r, row := range m.Keys {
			for c, key := range row {
				kx, ky := 9+c*cw, gy0+r*ch
				if key == " " {
					key = "Space"
				}
				face := fMonoB
				if UIWidth(key, face) > cw-4 {
					face = fAxis
				}
				bg, fg, edge := cPaneBg, cFg, cEdge
				if r == m.Row && c == m.Col {
					bg, fg, edge = cAccent, cAccentInk, cAccent
				}
				fillRect(sf, kx+2, ky+2, cw-4, ch-4, bg)
				strokeRect(sf, kx+2, ky+2, cw-4, ch-4, edge)
				UITextMid(sf, kx+cw/2, textY(face, ky, ch), key, fg, face)
			}
		}
	}
	UIText(sf, 12, gend+8, "Two hex digits a byte · ? any digit · ?? any byte · ERR a decode error", cDim, fSans)
	if m.Msg != "" {
		UIText(sf, 12, gend+26, fitText(shText(m.Msg), W-24, fSansB), cWarnText, fSansB)
	}
	if noted(hud) { // the note takes the hints' row for its time
		return
	}
	segs := [...]wsview.Seg{{Key: keyAdjustName, Job: "Key"}, {Key: keyPushName, Job: "type it"}, {Key: "Position", Job: "Cursor"}, {Key: keyPushName, Job: "clear"}}
	t := g.footT
	fillRect(sf, 0, t+1, W, shToolH-1, cSub)
	hline(sf, 0, W-1, t, cToolLine)
	yt := textY(fSans, t+1, shToolH-1)
	xr := UITextRight(sf, W-9, yt, "Menu · discard", cToolFg, fSans) - 16
	drawToolSegs(sf, 9, xr, yt, t+shToolH/2, segs[:], HUD{})
}

const (
	keyAdjustName = "Adjust"
	keyPushName   = "push"
)

// ---- SPECTRUM: the marker, the spectrogram, Bode ----

// drawShellMarker draws SPECTRUM's marker at column x of the plot: a line
// over the trace, its frequency in a pill; the delta reference (xr, -1
// none) as a dim line.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-320
func drawShellMarker(sf Canvas, w, h, x, xr int, text string) {
	if xr >= 0 && xr < w {
		for y := 0; y < h; y += 8 {
			vline(sf, xr, y, min(y+3, h-1), cDim)
		}
	}
	if x < 0 || x >= w {
		return
	}
	vline(sf, x, 0, h-1, cFFTCursor)
	if text == "" {
		return
	}
	pw := UIWidth(text, fMonoB) + 20
	px := x + 6 // beside the peak, not over it
	if px+pw > w-2 {
		px = max(x-6-pw, 2)
	}
	fillRect(sf, px, 18, pw, 19, cFFTMarkBg)
	UITextMid(sf, px+pw/2, textY(fMonoB, 18, 19), text, cFFTCursor, fMonoB)
}

// sgKeyW is the width of the bar that shows the waterfall's colours.
const sgKeyW = 5

// drawShellSpectrogram draws the heatmap over the graticule (newest row on
// top), its frequency ruler, its levels' colours and its age in the margins,
// and the marker.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-216
func drawShellSpectrogram(sf, pw Canvas, sg *Spectrogram, sp *wsview.SpecPane, g shellGeo) {
	l, ok := blitSpectrogram(pw, sg, g.gw, g.gh)
	if !ok {
		strokeRect(sf, g.gx, g.gy, g.gw, g.gh, cGridMaj)
		drawPlotNote(pw, metricsOf(pw), g.gh/2, "Waiting for a sampled frame")
		return
	}
	strokeRect(sf, g.gx-1, g.gy-1, g.gw+2, g.gh+2, cGridMaj)
	var buf [24]byte
	UITextRight(sf, g.gx-5, g.gy-1, "new", cRuler, fAxis)
	UITextRight(sf, g.gx-5, g.gy+15, l.unit(), cRuler, fAxis)
	l.key(sf, 2, sgKeyW, g.gy+40, g.gy+g.gh-28, 17, func(y int, db float64) {
		UITextRight(sf, g.gx-5, y-8, bstr(appendNum(buf[:0], db, 0)), cRuler, fAxis)
	})
	UITextRight(sf, g.gx-5, g.gy+g.gh-13, bstr(appendLong(buf[:0], l.age)), cRuler, fAxis)
	effNyq := l.effNyq
	if effNyq <= 0 {
		return
	}
	drawFreqRuler(sf, g, 0, effNyq)
	if sp != nil && sp.HasMark {
		xOf := func(hz float64) int { return int(hz / effNyq * float64(g.gw-1)) }
		xr := -1
		if sp.HasRef {
			xr = xOf(sp.RefHz)
		}
		drawShellMarker(pw, g.gw, g.gh, xOf(sp.MarkHz), xr, sp.MarkText)
	}
}

// blitSpectrogram draws the heatmap's image scaled to w×h at sf's origin,
// nearest neighbour. It gives what the margins say of it, taken with it: the
// caller holds no lock, and draws the rest without one. A
// waterfall without rows draws nothing, ok false.
// TRLC-LINKS: REQ-DSO-068
func blitSpectrogram(sf Canvas, sg *Spectrogram, w, h int) (l sgLegend, ok bool) {
	if sg == nil {
		return l, false
	}
	sg.mu565.Lock()
	defer sg.mu565.Unlock()
	if sg.rows == 0 {
		return l, false
	}
	defer sg.gaps(sf, 0, 0, w, h)
	if m, ok := sf.(*Image565); ok && w <= m.w && h <= m.h && w <= MaxW {
		sc := getSpanScratch()
		defer spanScratchPool.Put(sc)
		xmap := sc.top[:w]
		for x := range xmap {
			xmap[x] = int16(x * sgCols / w) //nolint:gosec // a heatmap column
		}
		line := sc.n16[:w]
		for y := range h {
			src := sg.row565(sg.imgRow(y * sgRows / h))
			for x, k := range xmap {
				line[x] = src[k]
			}
			copy(m.pix[y*m.s:y*m.s+w], line)
		}
		return sg.legend(), true
	}
	for y := range h {
		r := sg.imgRow(y*sgRows/h) * sgCols
		for x := range w {
			sf.SetPixel(x, y, sg.img[r+x*sgCols/w])
		}
	}
	return sg.legend(), true
}

// freqStep is a round frequency step (1, 2 or 5 times a power of ten) that
// splits span into at most n parts.
// TRLC-LINKS: REQ-DSO-216
func freqStep(span float64, n int) float64 {
	raw := span / float64(n)
	p := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, k := range [...]float64{1, 2, 5} {
		if k*p >= raw*(1-1e-9) {
			return k * p
		}
	}
	return 10 * p
}

// drawFreqGrid draws the spectrum's graticule: the level lines and a line
// at each of the ruler's frequencies.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-216
func drawFreqGrid(sf Canvas, p plotArea, fLo, fHi float64) {
	for r := range fftDivs + 1 {
		hline(sf, 0, p.w-1, p.y0+r*(p.h-1)/fftDivs, cGridMaj)
	}
	vline(sf, 0, 0, p.last(), cGridMaj)
	vline(sf, p.w-1, 0, p.last(), cGridMaj)
	step := freqStep(fHi-fLo, 10)
	for k := math.Ceil(fLo/step - 1e-9); k*step <= fHi; k++ {
		vline(sf, clampI(int(math.Round((k*step-fLo)/(fHi-fLo)*float64(p.w-1))), 0, p.w-1), 0, p.last(), cGridMaj)
	}
}

// drawFreqRuler draws the frequencies along the plot's bottom at round
// steps, a tick at each, their unit at the right end.
// TRLC-LINKS: REQ-DSO-216
func drawFreqRuler(sf Canvas, g shellGeo, fLo, fHi float64) {
	if !(fHi > fLo) {
		return
	}
	unit, scale := "Hz", 1.0
	switch {
	case fHi >= 1e6:
		unit, scale = "MHz", 1e-6
	case fHi >= 1e3:
		unit, scale = "kHz", 1e-3
	}
	step := freqStep(fHi-fLo, 10)
	dec := clampI(int(math.Ceil(-math.Log10(step*scale)-1e-9)), 0, 6)
	y := g.gy + g.gh + 2
	var buf [24]byte
	end := g.gx + g.gw
	unitX, united := end-UIWidth(unit, fAxis), false
	prev := g.gx - 20
	for k := math.Ceil((fLo-0.005*(fHi-fLo))/step - 1e-9); k*step <= fHi+0.005*(fHi-fLo); k++ { // the last bin ends just short of a round span
		x := g.gx + clampI(int(math.Round((k*step-fLo)/(fHi-fLo)*float64(g.gw-1))), 0, g.gw-1)
		vline(sf, x, g.gy+g.gh, g.gy+g.gh+2, cRuler)
		b := appendNum(buf[:0], k*step*scale, dec)
		w := UIWidth(bstr(b), fAxis)
		lx := min(max(x-w/2, g.gx), g.gx+g.gw-w)
		if lx+w+5 > unitX { // at the unit's place: the number carries it
			b = append(append(b, ' '), unit...)
			w = UIWidth(bstr(b), fAxis)
			if lx = end - w; lx < prev+6 {
				continue
			}
			united = true
		}
		if lx < prev+6 {
			continue
		}
		UIText(sf, lx, y, bstr(b), cRuler, fAxis)
		prev = lx + w
	}
	if !united && unitX >= prev+6 {
		UIText(sf, unitX, y, unit, cRuler, fAxis)
	}
}

// drawShellBode draws the response over the graticule: gain above, phase
// below, on a logarithmic frequency axis, with the marked point.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-216
func drawShellBode(sf, pw Canvas, hud HUD, g shellGeo) {
	n := min(len(hud.BodeFreq), len(hud.BodeGain), len(hud.BodePhase))
	if n < 1 {
		strokeRect(sf, g.gx, g.gy, g.gw, g.gh, cGridMaj)
		drawPlotNote(pw, metricsOf(pw), g.gh/2, "No points yet: sweep the source · reference "+chanLongName(hud.BodeRef)+", device "+chanLongName(hud.BodeDut))
		return
	}
	f0, f1 := hud.BodeFreq[0], hud.BodeFreq[n-1]
	if f0 <= 0 {
		f0 = 1
	}
	if f1 <= f0 {
		f1 = f0 * 10
	}
	lf0 := math.Log10(f0)
	span := math.Log10(f1) - lf0
	w := g.gw
	xOf := func(f float64) int {
		return clampI(int((math.Log10(max(f, f0))-lf0)/span*float64(w-1)), 0, w-1)
	}
	const gap = 26 // the phase's name has it to itself, clear of both axes' end numbers
	gh := (g.gh - gap) * 56 / 100
	py := gh + gap
	ph := g.gh - py
	gLo, gHi := niceRange(hud.BodeGain[:n], -20, 20, 10)
	pLo, pHi := niceRange(hud.BodePhase[:n], -180, 180, 45)
	gy := func(db float64) int { return int((gHi - db) / (gHi - gLo) * float64(gh-1)) }
	py2 := func(d float64) int { return py + int((pHi-d)/(pHi-pLo)*float64(ph-1)) }
	var buf [24]byte
	ry := g.cvB - shMarB + 2
	prev := 0
	for d := math.Floor(lf0); d <= math.Ceil(lf0+span); d++ {
		for _, m := range [...]float64{1, 2, 5} {
			f := m * math.Pow(10, d)
			if f < f0*0.999 || f > f1*1.001 {
				continue
			}
			x := xOf(f)
			c := cGridMaj
			if m == 1 {
				c = cCentre
			}
			vline(pw, x, 0, gh-1, c)
			vline(pw, x, py, g.gh-1, c)
			b := appendQ(buf[:0], f, "Hz", 3, true)
			tw := UIWidth(bstr(b), fAxis)
			lx := min(max(g.gx+x-tw/2, g.gx), g.wsW-3-tw)
			if lx > prev+8 {
				UIText(sf, lx, ry, bstr(b), cRuler, fAxis)
				prev = lx + tw
			}
		}
	}
	axis := func(lo, hi, step float64, yOf func(float64) int, col Color) {
		for v := math.Ceil(lo/step) * step; v <= hi+1e-6; v += step {
			y := yOf(v)
			c := cGridMaj
			if math.Abs(v) < 1e-6 {
				c = cCentre
			}
			hline(pw, 0, w-1, y, c)
			UITextRight(sf, g.gx-5, g.gy+y-8, bstr(appendNum(buf[:0], v, 1)), col, fAxis)
		}
	}
	axis(gLo, gHi, gridStep(gLo, gHi, []float64{1, 2, 5, 10, 20, 50}), gy, cAxisC1)
	axis(pLo, pHi, gridStep(pLo, pHi, []float64{15, 30, 45, 90, 180}), py2, cAxisC2)
	UIText(sf, g.gx, g.cvT+2, "Gain · dB", chanColor(0), fAxis)
	UIText(sf, g.gx+4, g.gy+gh+(gap-16)/2, "Phase · °", chanColor(1), fAxis)
	ax, ay, ap := 0, 0, 0
	for i := range n {
		x, y, q := xOf(hud.BodeFreq[i]), gy(hud.BodeGain[i]), py2(hud.BodePhase[i])
		if i > 0 {
			drawLine(pw, ax, ay, x, y, chanColor(0))
			if phaseJoins(hud.BodePhase[i-1], hud.BodePhase[i]) {
				drawLine(pw, ax, ap, x, q, chanColor(1))
			}
		}
		fillRect(pw, x-1, y-1, 3, 3, chanColor(0))
		fillRect(pw, x-1, q-1, 3, 3, chanColor(1))
		ax, ay, ap = x, y, q
	}
	if m := hud.UI.Spec; m != nil && m.Bode && m.BodeIdx >= 0 && m.BodeIdx < n {
		xr := -1
		if m.BodeRef >= 0 && m.BodeRef < n {
			xr = xOf(hud.BodeFreq[m.BodeRef])
		}
		drawShellMarker(pw, w, g.gh, xOf(hud.BodeFreq[m.BodeIdx]), xr, m.MarkText)
	}
}

// ---- SPECTRUM: SOUND ----

// drawShellSound draws SOUND's pane: the tuner, the two level meters and
// the readout page; on a scope without the audio stream, why.
// TRLC-LINKS: REQ-DSO-273, REQ-DSO-267, REQ-DSO-266, REQ-DSO-313
func drawShellSound(sf Canvas, s *wsview.SoundPane, g shellGeo) {
	if s.Absent != "" {
		y := g.paneT + 10
		UIText(sf, 14, y, "Sound is unavailable", cFg, fSansB)
		var lines [4]string
		n := wrapPx(s.Absent, g.wsW-28, fSans, lines[:])
		for i, l := range lines[:n] {
			UIText(sf, 14, y+24+18*i, l, cDim, fSans)
		}
		UIText(sf, 14, y+30+18*n, fitText(shText(s.Tip), g.wsW-28, fSans), cDim, fSans)
		return
	}
	top, bottom := g.paneT+6, g.paneB-6
	const tunerX, tunerW, meterX, meterW = 12, 270, 300, 176
	readX := meterX + meterW + 14
	vline(sf, meterX-9, top, bottom, cPaneLine)
	vline(sf, readX-9, top, bottom, cPaneLine)
	drawShellTuner(sf, s, tunerX, tunerW, top, bottom)
	drawShellMeters(sf, s, meterX, meterW, top, bottom)
	xr := g.wsW - 9
	UIText(sf, readX, top, fitText(soundPage(s.Page), xr-readX-40, fSansB), cTitle, fSansB)
	var buf [24]byte
	b := append(appendInt(buf[:0], s.PageNum+1), " of "...)
	UITextRight(sf, xr, top, bstr(appendInt(b, s.Pages)), cDim, fSans)
	if s.Take == nil && len(s.Traces) > 0 { // the cycle trace's figures: over the plot they would hide it
		bottom -= 15*len(s.TraceTop) + 3
		for i, l := range s.TraceTop {
			UIText(sf, readX, bottom+3+15*i, fitText(shText(l.Text), xr-readX, fAxis), inkOf(l.Col), fAxis)
		}
	}
	for i, l := range s.Lines {
		y := top + 20 + i*17
		if y+15 > bottom {
			break
		}
		UIText(sf, readX, y, fitText(shText(l.Text), xr-readX, fSans), inkOf(l.Col), fSans)
	}
}

// soundPage is a readout page's title in sentence case.
// TRLC-LINKS: REQ-DSO-273
func soundPage(s string) string { return shHeading(s) }

// drawShellTuner draws the note, its frequency and offset, the cents
// needle, the strobe and the last ten seconds of pitch.
// TRLC-LINKS: REQ-DSO-267, REQ-DSO-273
func drawShellTuner(sf Canvas, s *wsview.SoundPane, x0, w, top, bottom int) {
	c := cDim
	if s.HasPitch {
		c = cFg
		if math.Abs(s.Cents) < 2 { // in tune
			c = cRun
		}
	}
	note := s.Note
	if note == "" || strings.Trim(note, "-") == "" {
		note = "—"
	}
	UIText(sf, x0, top-4, note, c, fNote)
	xr := x0 + w
	UITextRight(sf, xr, top, shText(s.Hz), chanColor(s.Ch), fMonoB)
	var buf [24]byte
	if s.HasPitch {
		b := buf[:0]
		cents := uimodel.ZeroAt(s.Cents, 1)
		if cents >= 0 {
			b = append(b, '+')
		} else {
			b = append(b, "−"...)
		}
		b = append(strconv.AppendFloat(b, math.Abs(cents), 'f', 1, 64), " cent"...)
		UITextRight(sf, xr, top+17, bstr(b), c, fMonoB)
	} else {
		UITextRight(sf, xr, top+17, "— cent", cDim, fMonoB)
	}
	UITextRight(sf, xr, top+35, fitText(shText(s.Sub), w-70, fAxis), cDim, fAxis)

	y := top + 64
	cx := func(v float64) int { return x0 + int(float64(w)*(0.5+min(max(v, -50), 50)/100)) }
	fillRect(sf, cx(-2), y-4, cx(2)-cx(-2)+1, 9, blend(cPaneBg, cRun, 6))
	hline(sf, x0, xr, y, cCentre)
	for _, v := range [...]float64{-50, -25, -10, 0, 10, 25, 50} {
		h := 3
		if v == 0 {
			h = 7
		}
		vline(sf, cx(v), y-h, y+h, cCentre)
	}
	if s.HasPitch {
		fillRect(sf, cx(s.Cents)-1, y-9, 3, 19, c)
	}
	UIText(sf, x0, y+8, "−50", cRuler, fAxis)
	UITextMid(sf, cx(0), y+8, "0", cRuler, fAxis)
	UITextRight(sf, xr, y+8, "+50", cRuler, fAxis)
	// the strobe: its bands drift right when sharp, left when flat
	sy := y + 26
	fillRect(sf, x0, sy, w+1, 14, cPlot)
	if s.HasPitch {
		const period = 24
		off := int(s.Strobe * period)
		for x := range w {
			if ((x+off)%period+period)%period < period/2 {
				vline(sf, x0+x, sy+2, sy+11, c)
			}
		}
	}
	// the pitch strip, cents from the nearest note
	py := sy + 20
	ph := bottom - py
	if ph < 30 {
		return
	}
	fillRect(sf, x0, py, w+1, ph, cPlot)
	mid := py + ph/2
	hline(sf, x0, xr, mid, cCentre)
	hline(sf, x0, xr, py+ph/4, cGridMaj)
	hline(sf, x0, xr, py+3*ph/4, cGridMaj)
	n := len(s.Strip)
	px, pl := -1, 0
	for i, v := range s.Strip {
		x := xr - (n-1-i)*(w-1)/80
		if x < x0 || i < len(s.StripOK) && !s.StripOK[i] {
			px = -1
			continue
		}
		yy := mid - int(min(max(float64(v), -50), 50)/50*float64(ph/2-2))
		if px >= 0 {
			drawLine(sf, px, pl, x, yy, chanColor(s.Ch))
		} else {
			sf.SetPixel(x, yy, chanColor(s.Ch))
		}
		px, pl = x, yy
	}
	UIText(sf, x0+4, py+1, "Pitch · 10 s · ±50 cent", cRuler, fAxis)
}

// drawShellMeters draws the two level bars against the reference with
// their figures under them.
// TRLC-LINKS: REQ-DSO-266, REQ-DSO-273
func drawShellMeters(sf Canvas, s *wsview.SoundPane, x0, w, top, bottom int) {
	UITextMid(sf, x0+w/2, top, fitText(shText(s.RefName), w, fAxis), cDim, fAxis)
	const dbTop, dbBot, barW = 6.0, -60.0, 24
	bt, barH := top+20, 76
	yOf := func(db float64) int {
		return bt + int((dbTop-min(max(db, dbBot), dbTop))/(dbTop-dbBot)*float64(barH))
	}
	mid := x0 + w/2
	var buf [8]byte
	for _, db := range [...]float64{0, -20, -40, -60} {
		y := yOf(db)
		hline(sf, mid-20, mid-16, y, cCentre)
		hline(sf, mid+16, mid+20, y, cCentre)
		UITextMid(sf, mid, y-8, bstr(appendNum(buf[:0], db, 0)), cRuler, fAxis)
	}
	half := w/2 - 4
	for ch := range 2 {
		m := &s.Meter[ch]
		col := chanColor(ch)
		bx, lx := mid-24-barW, x0
		if ch == 1 {
			bx, lx = mid+24, x0+w-UIWidth("CH2", fSansB)
		}
		UIText(sf, lx, bt-2, chanLongName(ch), col, fSansB)
		fillRect(sf, bx, bt, barW, barH+1, cPlot)
		if !m.On {
			UIText(sf, lx, bt+16, "Off", cDim, fSans)
			continue
		}
		if m.Clip {
			cl := x0 - 2
			if ch == 1 {
				cl = x0 + w - 28
			}
			fillRect(sf, cl, bt+18, 30, 16, cStopped)
			UITextMid(sf, cl+15, textY(fAxis, bt+18, 16), "Clip", cBadgeInk, fAxis)
		}
		y := yOf(m.DB)
		c := col
		if m.Hot {
			c = cWarnText
		}
		fillRect(sf, bx+2, y, barW-4, bt+barH-y, c)
		hline(sf, bx, bx+barW-1, yOf(m.PeakDB), cFg)
		for i, l := range m.Lines {
			ly := bt + barH + 6 + i*15
			if ly+14 > bottom {
				break
			}
			lc := cFg
			if i == 0 {
				lc = col
			}
			t := fitText(shText(l), half, fAxis)
			if ch == 0 {
				UIText(sf, x0, ly, t, lc, fAxis)
			} else {
				UITextRight(sf, x0+w, ly, t, lc, fAxis)
			}
		}
	}
}

// drawShellSoundPlot draws SOUND's plot: the pitch-locked cycles, the
// newest bright over the older ones dimmed, or a take's window.
// TRLC-LINKS: REQ-DSO-272, REQ-DSO-273, REQ-DSO-275
func drawShellSoundPlot(sf Canvas, s *wsview.SoundPane) {
	m := metricsOf(sf)
	w, h := m.W, m.H
	switch {
	case s.Absent != "":
		return
	case s.Take != nil:
		drawShellTake(sf, s.Take)
		return
	case len(s.Traces) == 0 || !(s.TraceHi > s.TraceLo):
		msg := "Cycle trace: waiting"
		switch {
		case s.State != "":
			msg = shText(s.State)
		case s.TraceWhy != "":
			msg = "Cycle trace: " + s.TraceWhy
		}
		drawPlotNote(sf, m, h/2, msg)
		return
	}
	yOf := func(v float32) int {
		return h - 1 - int((float64(v)-s.TraceLo)/(s.TraceHi-s.TraceLo)*float64(h-1))
	}
	if s.TraceLo < 0 && s.TraceHi > 0 {
		hline(sf, 0, w-1, yOf(0), cCentre)
	}
	n := len(s.Traces)
	for k, tr := range s.Traces {
		c := chanColor(s.Ch)
		if k < n-1 {
			c = blend(cPlot, c, uint32(3+4*k/n)) //nolint:gosec // 3..7
		}
		px, py, den := -1, -1, max(1, len(tr)-1)
		for i, v := range tr {
			x, y := i*(w-soundVoltsW-1)/den, yOf(v)
			if px >= 0 {
				drawLine(sf, px, py, x, y, c)
				if k == n-1 {
					drawLine(sf, px, py+1, x, y+1, c)
				}
			}
			px, py = x, y
		}
	}
	soundVolts(sf, w, 1, s.TraceHi)
	soundVolts(sf, w, h-17, s.TraceLo)
}

// soundVoltsW is the room of the levels right of the traces.
const soundVoltsW = 56

// soundVolts labels a level at the plot's right end.
// TRLC-LINKS: REQ-DSO-273
func soundVolts(sf Canvas, w, y int, v float64) {
	var buf [24]byte
	b := appendQ(buf[:0], v, "V", 3, false)
	tw := UIWidth(bstr(b), fAxis)
	fillRect(sf, w-tw-8, y, tw+6, 15, cPlot)
	UIText(sf, w-tw-5, y, bstr(b), cRuler, fAxis)
}

// drawShellTake draws a take's window: each channel in its lane as a band
// of its extremes, the trigger, and where the window sits in the take.
// TRLC-LINKS: REQ-DSO-275, REQ-DSO-273
func drawShellTake(sf Canvas, t *wsview.SoundTake) {
	m := metricsOf(sf)
	w := m.W
	tw := w - soundVoltsW // the traces, left of their levels
	top, bot := 18, m.H-26
	lane := (bot - top) / 2
	for ch := range 2 {
		lo, hi := t.Lo[ch], t.Hi[ch]
		n := min(len(lo), len(hi))
		vlo, vhi := t.VLo[ch], t.VHi[ch]
		if n == 0 || !(vhi > vlo) {
			continue
		}
		y0 := top + ch*lane
		yOf := func(v float32) int {
			f := min(max((float64(v)-vlo)/(vhi-vlo), 0), 1)
			return y0 + lane - 2 - int(f*float64(lane-3))
		}
		if vlo < 0 && vhi > 0 {
			hline(sf, 0, w-1, yOf(0), cCentre)
		}
		if ch == 1 {
			hline(sf, 0, w-1, y0, cGridMaj)
		}
		for x := range tw {
			i := min(n-1, x*n/tw)
			vline(sf, x, yOf(hi[i]), yOf(lo[i]), chanColor(ch))
		}
		soundVolts(sf, w, y0+1, vhi)
		soundVolts(sf, w, y0+lane-17, vlo)
	}
	if t.TrigX >= 0 {
		x := int(t.TrigX * float64(tw-1))
		for y := top; y < bot; y += 8 {
			vline(sf, x, y, min(y+3, bot-1), cTrig)
		}
	}
	title := fitText(shText(t.Title), w-4, fAxis)
	fillRect(sf, 0, 1, UIWidth(title, fAxis)+6, 15, cPlot)
	UIText(sf, 2, 0, title, cFg, fAxis)
	UIText(sf, 2, m.H-24, fitText(shText(t.Hint), w-4, fAxis), cDim, fAxis)
	fillRect(sf, 0, m.H-7, w, 5, cPaneBg)
	a, b := int(t.From*float64(w)), int(t.To*float64(w))
	fillRect(sf, a, m.H-7, max(2, b-a), 5, cNavHandle)
}

// ---- the sheet's mini views ----

// drawShellMini draws the frame's small live view in a rectangle on the
// plot's black, its graticule and the shown channels (design-system.md:
// the sheet's preview, SPECTRUM's time trace).
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func drawShellMini(sf Canvas, f *sample.Frame, hud HUD, x0, y0, w, h int) {
	fillRect(sf, x0, y0, w, h, cPlot)
	span := float64(metricsOf(sf).DivsV) * codesPerDiv(f)
	yOf := func(v uint8) int {
		y := y0 + h - 1 - int((float64(v)-(sample.Mid8-span/2))/span*float64(h-1)+0.5)
		return min(max(y, y0), y0+h-1)
	}
	if f == nil || f.Codes8Len() == 0 || f.Flags.Has(sample.Envelope) && f.Min8Len() == 0 {
		return
	}
	for ch := hud.numChans() - 1; ch >= 0; ch-- {
		if hud.shown(ch) {
			miniScopeChan(sf, f, hud, ch, x0, w, yOf)
		}
	}
}

// phaseJoins: a line between the phases a and b of neighbouring points is of the
// curve. Over half a turn apart they stand on both sides of the scale's ends,
// ±180° being one place, and the line would cross the whole picture.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-216
func phaseJoins(a, b float64) bool { return !(math.Abs(b-a) > 180) }

// drawShellFFT draws the shown channels' spectra, the FFT source on top: dB
// under the source's peak, so that a channel stands as far below the other as
// its signal is smaller; without a source, under the largest there is. A column
// with several bins shows their largest, as drawFFT; zoomed until a bin is wider
// than a column, the line runs straight between the bins instead of in steps.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070, REQ-DSO-216
func drawShellFFT(sf Canvas, p plotArea, f *sample.Frame, hud HUD) {
	n := hud.numChans()
	src := (hud.FFTSrc%n + n) % n
	var specs [MaxChans]framecalc.Spec
	var vpc [MaxChans]float64 // volts at the tip of a magnitude of one, but for a factor they share
	ref := 0.0
	cpd := codesPerDiv(f)
	for i := range n { // the source last
		ch := (src + 1 + i) % n
		if !hud.shown(ch) {
			continue
		}
		sp, ok := framecalc.Spectrum(f, ch, hud.SampleS)
		if !ok || len(sp.Mags) < 4 {
			continue
		}
		if vpc[ch], _ = hud.Ch[ch].scale(cpd); !(vpc[ch] > 0) {
			vpc[ch] = 1
		}
		vpc[ch] /= float64(max(sp.N, 1))
		specs[ch] = sp
		if top := sp.Peak * vpc[ch]; ch == src && top > 0 {
			ref = top
		} else {
			ref = max(ref, top)
		}
	}
	for i := range n {
		ch := (src + 1 + i) % n
		half := len(specs[ch].Mags)
		if half == 0 {
			continue
		}
		lo, hi := fftBand(half, hud.Zoom, hud.ZoomOff)
		drawShellSpectrum(sf, p, specs[ch].Mags, max(ref/vpc[ch], 1e-9), chanColor(ch), max(lo, 1), min(hi, half-1))
	}
}

// drawShellSpectrum draws the bins [lo, hi] of a half spectrum across plot p,
// against the magnitude ref at 0 dB.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070
func drawShellSpectrum(sf Canvas, p plotArea, mags []float64, ref float64, col Color, lo, hi int) {
	if hi <= lo {
		return
	}
	const floorDB = fftTopDB - 10*fftDivs
	level := func(m float64) float64 { // dB over the reference, cut at the plot's edges
		if r := m/ref + 1e-12; r >= 1e-4 {
			return min(max(20*framecalc.Log10(r), floorDB), fftTopDB)
		}
		return floorDB
	}
	row := func(db float64) int { return p.top + int((fftTopDB-db)/(10*fftDivs)*float64(p.bot-p.top)+0.5) }
	perCol := float64(hi-lo) / float64(p.w-1)
	prev, k0 := -1, lo
	for x := range p.w {
		at := float64(lo) + float64(x)*perCol
		var y int
		if perCol < 1 {
			k := min(int(at), hi-1)
			a, b := level(mags[k]), level(mags[k+1])
			y = row(a + (b-a)*(at-float64(k)))
		} else {
			k1 := lo + (x+1)*(hi-lo)/(p.w-1)
			y = row(level(binMax(mags, min(k0, hi), min(k1-1, hi))))
			k0 = k1
		}
		if prev >= 0 {
			drawLine(sf, x-1, prev, x, y, col)
		}
		prev = y
	}
}

// drawShellVisual draws BUS's Visual view in the frame: the picture of the
// decode (visDrawBus) under its title, or why there is no picture.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-281
func drawShellVisual(sf Canvas, p plotArea, f *sample.Frame, hud HUD) {
	fillRect(sf, 0, p.y0, p.w, p.h, cPlot)
	say := func(head, text string) {
		UIText(sf, 14, p.y0+12, head, cFg, fSansB)
		UIText(sf, 14, p.y0+34, fitText(text, p.w-28, fSans), cDim, fSans)
	}
	if hud.DecProto == 0 || f == nil {
		say("No bus decoded", "Push Adjust to detect the bus on CH1 and CH2.")
		return
	}
	res := decodeFrame(f, hud)
	if !res.OK {
		say("No picture", protoNames[hud.DecProto%len(protoNames)]+": "+res.Error)
		return
	}
	n := f.Codes8Len()
	dt := f.SampleS
	if !(dt > 0) && n > 0 {
		dt = f.Snapshot.TdivS * 14 / float64(n)
	}
	a := visArea{x0: 0, y0: p.y0 + 28, w: p.w, h: p.h - 30, n: n, dt: dt}
	title, sub := visDrawBus(sf, a, res)
	x := UIText(sf, 14, p.y0+6, title, cFg, fSansB)
	if sub = upperFirstText(sub); sub != "" {
		UITextRight(sf, p.w-14, p.y0+6, fitText(sub, p.w-14-x-16, fSans), cDim, fSans)
	}
}

// upperFirstText is s with its first letter capitalised.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-281
func upperFirstText(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-'a'+'A') + s[1:]
}

// drawShellTerminal writes a UART capture's text in the frame's mono face, a
// byte that is not printable as a dot, the last lines that fit.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-281
func drawShellTerminal(sf Canvas, a visArea, spans []decode.Span) {
	const rowH = 17
	cols := max(10, (a.w-28)/UIWidth("0", fMono))
	lines := [][]byte{nil}
	for _, sp := range spans {
		if sp.Kind != kindData {
			continue
		}
		c, last := byte(sp.Val), len(lines)-1 //nolint:gosec // G115: a UART byte
		switch {
		case c == '\r':
			continue
		case c == '\n':
			lines = append(lines, nil)
			continue
		case c < 32 || c > 126:
			c = '.'
		}
		if len(lines[last]) == cols {
			lines, last = append(lines, nil), last+1
		}
		lines[last] = append(lines[last], c)
	}
	if len(lines) == 1 && len(lines[0]) == 0 {
		UIText(sf, 14, a.y0, "No whole byte decoded in this capture.", cDim, fSans)
		return
	}
	if rows := max(1, a.h/rowH); len(lines) > rows {
		lines = lines[len(lines)-rows:]
	}
	for i, l := range lines {
		UIText(sf, 14, a.y0+i*rowH, string(l), cFg, fMono)
	}
}
