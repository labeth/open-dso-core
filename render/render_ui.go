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

// drawUI draws the UI over the base render.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func drawUI(sf Canvas, f *sample.Frame, hud HUD, p plotArea) {
	switch ui := &hud.UI; {
	case ui.Scope != nil:
		drawScopeChrome(sf, p, hud)
	case ui.Picker != nil:
		drawPickerPane(sf, p, ui.Picker)
	case ui.Bus != nil:
		drawBusPane(sf, p, ui.Bus)
	case ui.Eye != nil:
		drawEyePlot(sf, p, ui.Eye)
		drawEyePane(sf, p, f, hud, ui.Eye)
	case ui.Visual != nil:
		drawVisualPane(sf, p, f, hud)
	case ui.Spec != nil:
		drawSpecPane(sf, p, f, hud, ui.Spec)
	case ui.Meas != nil:
		drawMeasPane(sf, p, ui.Meas)
	case ui.Cmp != nil:
		drawCmpPane(sf, p, ui.Cmp)
	case ui.Sound != nil:
		drawSoundPane(sf, p, ui.Sound)
	}
}

// ---- the rail ----

// drawPicto draws a workspace's 22x14 pictogram: a wave (SCOPE), packets on a
// strip (BUS), falling spectral lines (SPECTRUM), two cursors and the
// distance between them (MEASURE), a wave inside a dotted mask band
// (COMPARE).
// TRLC-LINKS: REQ-DSO-211
func drawPicto(sf Canvas, ws wsview.WS, x, y int, fg, fg2 Color) {
	wave := func(y0 int, amp float64, col Color, dotted bool) {
		px, py := x, y0
		for i := range 22 {
			xx := x + i
			yy := y0 - int(math.Round(amp*math.Sin(float64(i)/21*2*math.Pi)))
			switch {
			case dotted:
				if i%2 == 0 {
					sf.SetPixel(xx, yy, col)
				}
			case i > 0:
				drawLine(sf, px, py, xx, yy, col)
			}
			px, py = xx, yy
		}
	}
	switch ws {
	case wsview.Scope:
		wave(y+7, 6, fg, false)
	case wsview.Bus:
		for k := range 3 {
			strokeRect(sf, x+k*8, y+2, 6, 8, fg)
		}
		fillRect(sf, x+9, y+3, 4, 6, fg)
		hline(sf, x, x+21, y+12, fg2)
	case wsview.Spectrum:
		for k, h := range []int{14, 11, 8, 6, 4, 3} {
			fillRect(sf, x+k*4, y+14-h, 2, h, fg)
		}
	case wsview.Measure:
		vline(sf, x+1, y, y+13, fg2)
		vline(sf, x+20, y, y+13, fg2)
		hline(sf, x+5, x+16, y+7, fg)
		for d := range 3 { // arrow heads
			vline(sf, x+3+d, y+7-d, y+7+d, fg)
			vline(sf, x+18-d, y+7-d, y+7+d, fg)
		}
	case wsview.Compare:
		wave(y+2, 3, fg2, true)
		wave(y+12, 3, fg2, true)
		wave(y+7, 3, fg, false)
	}
}

// clampI clamps v into [lo, hi].
// TRLC-LINKS: REQ-DSO-211
func clampI(v, lo, hi int) int { return min(max(v, lo), hi) }

// ---- the F-key text column (a menu is open) ----

// ---- the pane frame ----

// drawPaneFrame clears the pane (rows 12 .. plotTop-1) and draws its header:
// the amber title, the caption, a right-aligned hint; and the axis rule
// above the plot.
// TRLC-LINKS: REQ-DSO-211
func drawPaneFrame(sf Canvas, p plotArea, pn *wsview.Pane) {
	fillRect(sf, 0, 12, p.w, p.y0-12, colBG)
	fillRect(sf, 0, 12, p.w, 12, colMenuBg)
	DrawText(sf, 4, 14, pn.Title, colTrig, 1)
	x := 4 + TextWidth(pn.Title, 1) + 10
	room := p.w - 8 - x
	if pn.Right != "" {
		DrawTextRight(sf, p.w-4, 14, pn.Right, colDim, 1)
		room -= TextWidth(pn.Right, 1) + 12
	}
	if pn.Caption != "" && room/6 > 4 {
		DrawText(sf, x, 14, cutText(pn.Caption, room/6), colorOf(pn.CapCol), 1)
	}
	hline(sf, 0, p.w-1, p.y0-1, colAxis)
	drawToolLine(sf, p, pn)
}

// drawToolLine is "Adjust: packet  push: pick bytes ...   F2 again: Eye
// diagram": the knob names in text, their jobs dim, the key-again view in
// amber at the right end.
// TRLC-LINKS: REQ-DSO-213
func drawToolLine(sf Canvas, p plotArea, pn *wsview.Pane) {
	y := p.y0 - 12
	x := 4
	for _, s := range pn.Tool {
		DrawText(sf, x, y, s.Key+":", colInfo, 1)
		x += TextWidth(s.Key+":", 1)
		DrawText(sf, x+4, y, s.Job, colDim, 1)
		x += 4 + TextWidth(s.Job, 1) + 16
	}
	if pn.Again != "" {
		DrawTextRight(sf, p.w-4, y, pn.Again, colTrig, 1)
	}
}

// cutText shortens s to n characters with "..".
// TRLC-LINKS: REQ-DSO-211
func cutText(s string, n int) string {
	if n < 3 || len(s) <= n {
		return s
	}
	return s[:n-2] + ".."
}

// ---- SCOPE ----

// drawScopeChrome draws SCOPE's Adjust tag over the bottom row of readouts.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func drawScopeChrome(sf Canvas, p plotArea, hud HUD) {
	sp := hud.UI.Scope
	if sp == nil || sp.AdjustTag == "" {
		return
	}
	col := colDim
	if sp.Hot {
		col = colTrig
	}
	y := p.m.H - 21
	if hud.DecProto != 0 { // above the decode strip's label
		y = p.m.H - 47
	}
	fillRect(sf, 158, y-2, TextWidth(sp.AdjustTag, 1)+4, 11, colBG)
	DrawText(sf, 160, y, sp.AdjustTag, col, 1)
}

// ---- BUS ----

// The packet list's fixed columns: the number, a hex box of 16 cells (an 18
// px pitch, a gap after the 8th), a string box with the same bytes as text,
// the byte count and the match.
const (
	hexX     = 30
	hexIn    = 35
	cellW    = 18
	perRow   = 16
	midGap   = 6
	listY    = 37
	listN    = 8
	busToolY = 124
)

// TRLC-LINKS: REQ-DSO-211, REQ-DSO-213
func cellX(k int) int {
	if k >= 8 {
		return hexIn + k*cellW + midGap
	}
	return hexIn + k*cellW
}

var (
	strX   = cellX(perRow-1) + 12 + 6
	strIn  = strX + 6
	strEnd = strIn + perRow*6 + 5
	bytesR = strEnd + 34
	addrX  = strEnd + 46
	matchX = addrX + 66 // ADDR holds a CAN extended ID: "1FFFFFFF W"
)

// drawBusPane draws the packet list: a hex dump with a separate string box.
// TRLC-LINKS: REQ-DSO-214
func drawBusPane(sf Canvas, p plotArea, b *wsview.BusPane) {
	drawPaneFrame(sf, p, &b.Pane)
	if b.Off {
		for i, s := range b.Msg {
			if i == 0 {
				DrawText(sf, 16, 34, s.Text, colorOf(s.Col), 2)
				continue
			}
			DrawText(sf, 16, 60+(i-1)*14, cutText(s.Text, (p.w-24)/6), colorOf(s.Col), 1)
		}
		return
	}
	if b.Error != "" {
		DrawText(sf, 16, 40, cutText(b.Error, (p.w-24)/6), colStale, 1)
		hint := b.Hint
		if hint == "" {
			hint = busErrorHint(b.Error)
		}
		DrawText(sf, 16, 54, cutText(hint, (p.w-24)/6), colDim, 1)
		return
	}
	DrawTextRight(sf, 24, 26, "#", colDim, 1)
	if b.Layer != "" {
		DrawText(sf, hexIn, 26, "TRANSACTION ("+b.Layer+")", colDim, 1)
	} else {
		DrawText(sf, hexIn, 26, "HEX", colDim, 1)
		DrawText(sf, strIn, 26, "STRING", colDim, 1)
	}
	DrawTextRight(sf, bytesR, 26, "BYTES", colDim, 1)
	DrawText(sf, addrX, 26, "ADDR", colDim, 1)
	DrawText(sf, matchX, 26, "MATCH", colDim, 1)
	strokeRect(sf, hexX, listY-3, strX-hexX+1, listN*10+4, colAxis)
	strokeRect(sf, strX, listY-3, strEnd-strX, listN*10+4, colAxis)
	if b.Empty != "" {
		DrawText(sf, hexIn, listY, b.Empty, colDim, 1)
	}
	for r, ln := range b.Lines {
		y := listY + r*10
		if ln.Sel {
			fillRect(sf, 0, y-1, hexX, 10, colGrid)
			fillRect(sf, hexX+1, y-1, strX-hexX-1, 10, colGrid)
			fillRect(sf, strX+1, y-1, strEnd-strX-2, 10, colGrid)
			fillRect(sf, strEnd, y-1, p.w-strEnd, 10, colGrid)
		}
		if ln.Num > 0 {
			numCol := colInfo
			if ln.Sel {
				DrawText(sf, 2, y, ">", colTrig, 1)
				numCol = colTrig
			}
			DrawTextRight(sf, 24, y, itoa(ln.Num), numCol, 1)
			DrawTextRight(sf, bytesR, y, itoa(ln.Bytes), colDim, 1)
			DrawText(sf, addrX, y, cutText(ln.Addr, (matchX-addrX)/6-1), colInfo, 1)
			drawBusLineMatch(sf, matchX, y, p.w-12, ln.Fault, ln.Match, ln.Cut)
		} else {
			DrawTextRight(sf, 24, y, "+", colDim, 1)
		}
		if ln.Note != "" { // the layer's reading across the hex and string boxes
			col := colInfo
			if ln.NoteErr {
				col = colStale
			}
			DrawText(sf, hexIn, y, cutText(ln.Note, (strEnd-hexIn-4)/6), col, 1)
			continue
		}
		for c, h := range ln.Hex {
			col := colInfo
			if (c < len(ln.Err) && ln.Err[c]) || ln.Fault != "" {
				col = colStale
			}
			DrawText(sf, cellX(c), y, h, col, 1)
			if c < len(ln.Str) {
				DrawText(sf, strIn+c*6, y, ln.Str[c:c+1], col, 1)
			}
		}
		if ln.More {
			DrawText(sf, cellX(perRow-1), y, "..", colDim, 1)
			DrawText(sf, strIn+(perRow-1)*6, y, ">", colDim, 1)
		}
	}
	if b.Up {
		DrawText(sf, p.w-10, listY, "^", colDim, 1)
	}
	if b.Dn {
		DrawText(sf, p.w-10, listY+(listN-1)*10, "v", colDim, 1)
	}
}

// drawBusLineMatch writes a packet line's MATCH column from x up to right:
// its fault first, in red as the web marks it, then the match (or the cut).
// TRLC-LINKS: REQ-DSO-214
func drawBusLineMatch(sf Canvas, x, y, right int, fault, match, cut string) {
	if fault != "" {
		DrawText(sf, x, y, fault, colStale, 1)
		x += (len(fault) + 1) * 6
	}
	if match != "" {
		DrawText(sf, x, y, cutText(match, (right-x)/6), colTrig, 1)
	} else if cut != "" {
		DrawText(sf, x, y, cutText(cut, (right-x)/6), colDim, 1)
	}
}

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

// drawTokens draws picker tokens at scale 2 in a window around cur: the
// current one filled amber, the others picked underlined, a bar before each
// message start.
// TRLC-LINKS: REQ-DSO-214
func drawTokens(sf Canvas, x, y, xmax int, toks []wsview.PickTok, cur, picked int) {
	const per = 11
	n := len(toks)
	i0 := clampI(cur-3, 0, max(0, n-per))
	if i0 > 0 {
		DrawText(sf, x-12, y+4, "<", colDim, 1)
	}
	for i := i0; i < min(n, i0+per); i++ {
		t := toks[i]
		w := TextWidth(t.Text, 2)
		if x+w > xmax {
			break
		}
		if t.Start && i > i0 {
			vline(sf, x-7, y-4, y+19, colAxis)
		}
		col := colInfo
		if t.Text == "ERR" { // a framing error, as the packet list writes it
			col = colStale
		}
		switch {
		case i == cur:
			fillRect(sf, x-3, y-3, w+6, 22, colTrig)
			col = colBG
		case i > cur && i < cur+picked:
			hline(sf, x-1, x+w, y+18, colDim)
		}
		DrawText(sf, x, y, t.Text, col, 2)
		x += w + 14
	}
	if i0+per < n {
		DrawText(sf, min(x, xmax-6), y+4, ">", colDim, 1)
	}
}

// drawPickerPane draws the BUS pane turned into the amber-framed byte picker.
// TRLC-LINKS: REQ-DSO-214
func drawPickerPane(sf Canvas, p plotArea, pk *wsview.Picker) {
	pn := wsview.Pane{Title: "PICK BYTES", Caption: pk.Caption, Right: "Menu On/Off: back"}
	fillRect(sf, 0, 12, p.w, p.y0-12, colBG)
	fillRect(sf, 0, 12, p.w, 12, colMenuBg)
	DrawText(sf, 4, 14, pn.Title, colTrig, 1)
	DrawText(sf, 4+TextWidth(pn.Title, 1)+10, 14, pn.Caption, colInfo, 1)
	DrawTextRight(sf, p.w-4, 14, pn.Right, colDim, 1)
	strokeRect(sf, 0, 24, p.w, p.y0-25, colTrig)
	drawTokens(sf, 16, 36, p.w-12, pk.Toks, pk.Cur, pk.Count)
	for i, l := range pk.Lines {
		DrawText(sf, 16, 66+i*12, cutText(l.Text, (p.w-24)/6), colorOf(l.Col), 1)
	}
	DrawText(sf, 16, 104, pk.Now, colTrig, 1)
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

// drawEyePlot draws the eye in the plot: two UI around the bit centre, the
// fold's density in four shades, the opening and the two cursors.
// TRLC-LINKS: REQ-DSO-215
func drawEyePlot(sf Canvas, p plotArea, e *wsview.EyePane) {
	cols := e.Cols
	if cols <= 0 {
		cols = 384
	}
	quarter := cols / 2 // 0.5 UI in pixels (2 px per cell)
	x0 := (p.w - 2*cols) / 2
	y1, eh := p.y0, p.m.H-p.y0-12
	for k := range 5 {
		col := colGrid
		if k == 2 {
			col = colAxis
		}
		vline(sf, x0+k*quarter, y1, y1+eh-1, col)
	}
	for r := range 9 {
		col := colGrid
		if r == 4 {
			col = colAxis
		}
		hline(sf, x0, x0+2*cols, y1+r*(eh-1)/8, col)
	}
	for k, t := range []string{"-1 UI", "-0.5", "0", "+0.5", "+1 UI"} {
		xc := x0 + k*quarter
		switch k {
		case 0:
			DrawText(sf, xc+2, p.m.H-10, t, colDim, 1)
		case 4:
			DrawTextRight(sf, xc-1, p.m.H-10, t, colDim, 1)
		default:
			DrawText(sf, xc-TextWidth(t, 1)/2, p.m.H-10, t, colDim, 1)
		}
	}
	if e.Why != "" || len(e.Grid) < e.Cols*e.Rows || e.Rows == 0 {
		why := e.Why
		if why == "" {
			why = "Folding the bit stream..."
		}
		w := TextWidth(why, 1) + 12
		fillRect(sf, x0+cols-w/2, y1+eh/2-8, w, 16, colBG)
		DrawText(sf, x0+cols-TextWidth(why, 1)/2, y1+eh/2-4, why, colDim, 1)
		return
	}
	drawEyeCells(sf, e, x0, y1, eh)
	if e.HasBox {
		xa, xb := x0+2*e.Box[0], x0+2*e.Box[2]
		ya, yb := y1+eyeRowY(e.Box[1], e.Rows, eh), y1+eyeRowY(e.Box[3], e.Rows, eh)
		if xb > xa && yb > ya {
			dashRect(sf, xa, ya, xb-xa+1, yb-ya+1, colTrig)
			fillRect(sf, xa+3, ya+3, TextWidth("EYE OPENING", 1)+4, 10, colBG)
			DrawText(sf, xa+5, ya+4, "EYE OPENING", colTrig, 1)
		}
	}
	xs := x0 + 2*e.SampleCol
	yt := y1 + eyeRowY(e.ThreshRow, e.Rows, eh)
	vdash(sf, xs, y1, y1+eh-1, colCursor)
	hdash(sf, x0, x0+2*cols, yt, colCursor)
	DrawText(sf, xs+3, y1+3, "S", colCursor, 1)
	if yt >= y1 && yt < y1+eh-10 {
		DrawText(sf, x0+3, yt+2, "T", colCursor, 1)
	}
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

// drawEyePane draws the eye's figures beside a live time trace.
// TRLC-LINKS: REQ-DSO-215
func drawEyePane(sf Canvas, p plotArea, f *sample.Frame, hud HUD, e *wsview.EyePane) {
	drawPaneFrame(sf, p, &e.Pane)
	drawMiniScope(sf, f, hud, 4, 27, 230, 96)
	DrawText(sf, 8, 29, e.TimeLabel, colDim, 1)
	if e.Why != "" {
		DrawText(sf, 250, 30, cutText(e.Why, (p.w-256)/6), colDim, 1)
		return
	}
	for ci, colm := range e.Figures {
		x := 250 + ci*170
		for i, kv := range colm {
			DrawText(sf, x, 27+i*10, kv[0], colDim, 1)
			DrawTextRight(sf, x+160, 27+i*10, kv[1], colInfo, 1)
		}
	}
	DrawText(sf, 250, 72, cutText(e.Cursor, (p.w-256)/6), colTrig, 1)
	if e.Warn != "" {
		DrawText(sf, 250, 88, cutText(e.Warn, (p.w-256)/6), colWarn, 1)
	} else if e.Note != "" {
		DrawText(sf, 250, 88, cutText(e.Note, (p.w-256)/6), colDim, 1)
	}
}

// ---- SPECTRUM ----

// drawSpecPane draws the peak table beside a small time trace.
// TRLC-LINKS: REQ-DSO-216
func drawSpecPane(sf Canvas, p plotArea, f *sample.Frame, hud HUD, s *wsview.SpecPane) {
	drawPaneFrame(sf, p, &s.Pane)
	drawMiniScope(sf, f, hud, 4, 27, 230, p.y0-44)
	DrawText(sf, 8, 29, s.TimeLabel, colDim, 1)
	const X = 250
	DrawText(sf, X, 27, "#", colDim, 1)
	hx := []int{X + 24, X + 98, X + 170, X + 236}
	if s.Bode {
		hx = []int{X + 24, X + 104, X + 170, X + 236}
	}
	for i, h := range s.Head {
		DrawText(sf, hx[i], 27, h, colDim, 1)
	}
	freqCol := colC1
	if s.Ch == 1 {
		freqCol = colC2
	}
	if s.Empty != "" {
		DrawText(sf, X, 40, s.Empty, colDim, 1)
	}
	for i, r := range s.Rows {
		y := 37 + i*10
		if y > p.y0-30 {
			break
		}
		// Numbers right-align on the single digit's column, so a long list's
		// 10.. line up with 1..9; the cursor steps left past a second digit.
		num := itoa(r.Num)
		numCol := colInfo
		if r.Sel {
			fillRect(sf, X-6, y-1, 296, 10, colGrid)
			DrawText(sf, X-4-2*min(len(num)-1, 1), y, ">", colTrig, 1)
			numCol = colTrig
		}
		DrawTextRight(sf, X+12, y, num, numCol, 1)
		if s.Bode {
			DrawText(sf, hx[0], y, r.Freq, colInfo, 1)
			DrawText(sf, hx[1], y, r.Level, colC1, 1)
			DrawText(sf, hx[2], y, r.Rel, colC2, 1)
			continue
		}
		DrawText(sf, hx[0], y, r.Freq, freqCol, 1)
		DrawText(sf, hx[1], y, r.Level, colInfo, 1)
		DrawText(sf, hx[2], y, r.Rel, colInfo, 1)
		DrawText(sf, hx[3], y, r.Harm, colDim, 1)
	}
	sx := X + 300
	DrawText(sf, sx, 27, map[bool]string{true: "SUMMARY", false: "READOUT"}[s.Bode], colDim, 1)
	for i, l := range s.Readout {
		DrawText(sf, sx, 37+i*10, cutText(l.Text, (p.w-sx-4)/6), colorOf(l.Col), 1)
	}
	if s.Marker != "" {
		DrawText(sf, X, p.y0-25, cutText(s.Marker, (p.w-X-4)/6), colTrig, 1)
	}
}

// ---- MEASURE ----

// drawMeasPane draws the statistics table (or all values) and the cursor
// block.
// TRLC-LINKS: REQ-DSO-217
func drawMeasPane(sf Canvas, p plotArea, m *wsview.MeasPane) {
	drawPaneFrame(sf, p, &m.Pane)
	switch {
	case m.All:
		split := m.AllSplit
		if split <= 0 {
			split = 9
		}
		chans, half := 2, 262
		if m.AllChans > 2 { // four columns a half: the halves take half the pane each
			chans, half = min(m.AllChans, len(m.AllRows[0])-1), 4+p.w/2
		}
		for k, x := range []int{4, half} {
			DrawText(sf, x, 27, "PARAM", colDim, 1)
			for ch := range chans {
				DrawTextRight(sf, x+130+76*ch, 27, chanName(ch), chanColor(ch), 1)
			}
			for r := range 9 {
				i := r
				if k == 1 {
					i = split + r
				} else if r >= split {
					break
				}
				if i >= m.AllN {
					break
				}
				y := 37 + r*10
				DrawText(sf, x, y, m.AllRows[i][0], colInfo, 1)
				for ch := range chans {
					DrawTextRight(sf, x+130+76*ch, y, m.AllRows[i][1+ch], chanColor(ch), 1)
				}
			}
		}
	case m.Empty:
		DrawText(sf, 16, 36, "NOTHING CHOSEN", colInfo, 2)
		DrawText(sf, 16, 62, "The Measure key opens the MEAS sheet: pick each measurement Off / C1 / C2 / Both.", colDim, 1)
		DrawText(sf, 16, 74, "F4 again shows all values of both channels.", colDim, 1)
	default:
		xs := []int{4, 84, 158, 232, 306, 380, 444}
		for i, t := range []string{"ITEM", "NOW", "MEAN", "MIN", "MAX", "SDEV", "N"} {
			if i == 0 {
				DrawText(sf, xs[i], 27, t, colDim, 1)
			} else {
				DrawTextRight(sf, xs[i]+54, 27, t, colDim, 1)
			}
		}
		for r, st := range m.Stats {
			y := 37 + r*10
			DrawText(sf, xs[0], y, st.Name, colorOf(st.Col), 1)
			for i, v := range []string{st.Now, st.Mean, st.Min, st.Max, st.Sdev} {
				DrawTextRight(sf, xs[i+1]+54, y, v, colInfo, 1)
			}
			DrawTextRight(sf, xs[6]+54, y, st.N, colDim, 1)
		}
		if m.More != "" {
			DrawText(sf, xs[0], 37+8*10, m.More, colDim, 1)
		}
	}
	const cx = 540
	vline(sf, cx-8, 26, p.y0-15, colGrid)
	for i, l := range m.Cursor {
		DrawText(sf, cx, 27+i*10, cutText(l.Text, (p.w-cx-4)/6), colorOf(l.Col), 1)
	}
	if m.MaskLine.Text != "" {
		DrawText(sf, cx, 97, m.MaskLine.Text, colorOf(m.MaskLine.Col), 1)
	}
}

// ---- COMPARE ----

// drawCmpPane draws the MASTER, REF A, REF B, MASK and MATH rows.
// TRLC-LINKS: REQ-DSO-218
func drawCmpPane(sf Canvas, p plotArea, c *wsview.CmpPane) {
	drawPaneFrame(sf, p, &c.Pane)
	for i, r := range c.Rows {
		y := 27 + i*13
		nameCol := colInfo
		if r.Sel {
			fillRect(sf, 0, y-3, p.w, 13, colGrid)
			DrawText(sf, 3, y, ">", colTrig, 1)
			nameCol = colTrig
		}
		DrawText(sf, 12, y, r.Name, nameCol, 1)
		DrawText(sf, 60, y, cutText(r.Info, 27), colorOf(r.InfoCol), 1)
		if r.Bar {
			const bx, bw = 226, 200
			strokeRect(sf, bx, y, bw, 8, colTrig)
			if r.BarOf > 0 {
				fillRect(sf, bx+1, y+1, (bw-2)*min(r.BarN, r.BarOf)/r.BarOf, 6, colTrig)
			}
			DrawText(sf, bx+bw+10, y, cutText(r.BarNote, (p.w-bx-bw-14)/6), colorOf(r.BarNoteCol), 1)
		} else if r.Extra != "" {
			DrawText(sf, 226, y, cutText(r.Extra, 62), colorOf(r.ExtraCol), 1)
		}
		if r.Sel && r.Action != "" {
			w := TextWidth(r.Action, 1) + 8
			fillRect(sf, p.w-4-w, y-2, w, 11, colGrid)
			DrawTextRight(sf, p.w-6, y, r.Action, colTrig, 1)
		}
	}
}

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
// columns x0..x0+w-1, yOf placing a code: an envelope's bands, else each
// column's extremes joined to the previous column.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-212
func miniScopeChan(sf Canvas, f *sample.Frame, hud HUD, ch, x0, w int, yOf func(uint8) int) {
	col := chanColor(ch)
	if f.Flags.Has(sample.Envelope) {
		mn, mx := f.Min8(ch), f.Max8(ch)
		for x := range w {
			c := x * f.Min8Len() / w
			if c < len(mn) && c < len(mx) {
				vline(sf, x0+x, yOf(mx[c]), yOf(mn[c]), col)
			}
		}
		return
	}
	valid := frameValid(f)
	if len(f.Codes8(ch)) < valid {
		return
	}
	sig := f.Codes8(ch)[:valid]
	win, xc, posFrac := traceWindow(f, hud, valid)
	left := xc - float64(win)*posFrac
	prev := -1
	for x := range w {
		lo := clampI(int(left+float64(x)*float64(win)/float64(w)), 0, valid-1)
		hi := clampI(int(left+float64(x+1)*float64(win)/float64(w))-1, lo, valid-1)
		mn, mx := dsp.MinMax8(sig[lo : hi+1])
		yt, yb := yOf(mx), yOf(mn)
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
	for i := 0; i < valid; i += step {
		x := x0 + 1 + int(float64(c1[i])*float64(w-3)/255)
		y := y0 + h - 2 - int(float64(c2[i])*float64(h-3)/255)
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
	spec, ok := framecalc.SpectrumHeld(f, ch, hud.SampleS)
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
