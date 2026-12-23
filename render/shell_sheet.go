// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"slices"
	"strings"
	"sync"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The frame's settings sheet and review (design-system.md: `.lTabs` of
// 29 px over a `1.1fr 1fr` sheet pairing 34 px rows, the picked one with a
// 3 px mint bar, with a 149 px preview and a help box; the rail becomes a
// 92 px column of the picked row's choices on F1–F5). Within a sheet
// Adjust moves rows, S/DIV changes tabs and the labelled F-keys pick
// (REQ-DSO-212, REQ-DSO-213); a review puts Cancel on F1 and its action on
// F5 (REQ-DSO-306).

// tabTitles are the sheet tabs' names as the frame writes them.
var tabTitles = map[string]string{
	"TRIG": "Trig", "TIME": "Time", "ACQ": "Acquire", "VIEW": "View", "SOUND": "Sound", "MEAS": "Measure",
	"CURS": "Cursors", "MATH/REF": "Compare", "BUS": "Bus", "FILE": "File", "SYS": "Sys",
}

// tabTitle is a sheet tab's name as the frame writes it ("ACQ": "Acquire").
// TRLC-LINKS: REQ-DSO-212
func tabTitle(name string) string {
	if t, ok := tabTitles[name]; ok {
		return t
	}
	return name
}

// sheetCols are the sheet's two columns: the rows' and the preview's.
// TRLC-LINKS: REQ-DSO-212
func sheetCols(g shellGeo) (lx, lr, rx, rr int) {
	inner := g.wsW - 36
	lw := inner * 11 / 21
	return 12, 12 + lw, 24 + lw, g.wsW - 12
}

// drawShellCard draws the open review, else the open sheet, on a ground of its
// own from the head to the screen's bottom, the keys' column aside.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-306
func drawShellCard(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	drawShellFoot(sf, f, hud, g, false) // first: each ground touches the one before (tape.covers)
	fillRect(sf, 0, shHeadH, g.m.W, g.footT-shHeadH, cPlot)
	if hud.UI.Confirm != nil {
		drawShellConfirm(sf, f, hud, g)
	} else {
		drawShellSheet(sf, f, hud, g)
	}
}

// drawShellSheet draws the open sheet: tabs, rows, preview and help, and the
// sheet's key hints.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-309
func drawShellSheet(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	sh := hud.UI.Sheet
	if hud.Match.Open { // the editor takes the sheet's place, its keys the column
		drawShellMatch(sf, hud, g)
		return
	}
	drawShellTabs(sf, sh.Tabs, g)
	lx, lr, rx, rr := sheetCols(g)
	if len(sh.Guide) > 0 { // the help's lines need the room, its rows are short
		lr, rx = 252, 264
	}
	top := shHeadH + shTabsH + 12
	bottom := g.toolT - 6
	statusH := 0
	var status [3]string // up to three lines, a long one on several
	var statusCol [3]Color
	statusN := 0
	for i, s := range sh.Status {
		if statusN == len(status) {
			break
		}
		left := max(len(status)-statusN-(len(sh.Status)-i-1), 1) // a line for each of the others
		k := wrapPx(shText(s.Text), lr-lx-2*shTextIn, fSans, status[statusN:statusN+left])
		for range k {
			statusCol[statusN] = inkOf(s.Col)
			statusN++
		}
	}
	if statusN > 0 {
		statusH = 8 + 17*statusN
	}
	// rows: the focused one kept in view, a fact row under it too
	focus, n := 0, len(sh.Rows)
	for i := range sh.Rows {
		if sh.Rows[i].Focus {
			focus = i
		}
	}
	last := focus
	for last+1 < n && sh.Rows[last+1].Info {
		last++
	}
	room := max((bottom-statusH-top)/shSheetH, 1)
	if n > room { // the "more" lines' row
		room = max((bottom-statusH-top-14)/shSheetH, 1)
	}
	first := 0
	if last >= room {
		first = min(last-room+1, focus)
	}
	y := top
	for i := first; i < n && i < first+room; i++ {
		r := &sh.Rows[i]
		if r.Kind == wsview.Header {
			UIText(sf, lx+shTextIn, textY(fSansB, y, shSheetH), fitText(shText(sheetHead(r.Header)), lr-lx-2*shTextIn, fSansB), cTitle, fSansB)
			hline(sf, lx, lr, y+shSheetH-1, cEdge)
			y += shSheetH
			continue
		}
		drawSheetRow(sf, r, lx, lr, y)
		y += shSheetH
	}
	if first > 0 {
		UITextRight(sf, lr, top-14, "more above", cDim, fAxis)
	}
	if n > first+room {
		UITextRight(sf, lr, y, "more below", cDim, fAxis)
	}
	sy := bottom - statusH + 8
	for i, s := range status[:statusN] {
		UIText(sf, lx+shTextIn, sy+17*i, s, statusCol[i], fSans)
	}
	if sh.Sub != nil { // the byte picker takes the preview's side: the row stays in view
		drawShellSheetPick(sf, sh.Sub, rx, rr, top, bottom)
		drawSheetHints(sf, g, sh, hud)
		return
	}
	// the preview and the help
	if len(sh.Guide) > 0 {
		drawGuide(sf, sh.Guide, rx, rr, top, bottom)
	} else {
		title := "Signal preview"
		py := drawPreview(sf, f, hud, sh, rx, rr, top, title, previewH(&sh.Side, rx, rr, top, bottom))
		label := sh.Side.Title
		if label == "" {
			label = sh.Side.Label
		}
		drawHelpBox(sf, rx, rr, py, bottom, label, sh.Side)
	}
	drawSheetHints(sf, g, sh, hud)
}

// shTextIn is a sheet's text inside its rows and boxes: one edge a column.
const shTextIn = 10

// previewH is the preview's height: what the help under it leaves, its
// smallest at least.
// TRLC-LINKS: REQ-DSO-212
func previewH(sd *wsview.Side, rx, rr, top, bottom int) int {
	n := len(reflow(sd.Lines, rr-rx-2*shTextIn))
	if sd.Value != "" {
		n++
	}
	return min(max(bottom-top-28-14-24-10-17*n, 149), 220)
}

// sheetHead is a section header in sentence case: "PULSE  (used when …)"
// is "Pulse (used when …)".
// TRLC-LINKS: REQ-DSO-212
func sheetHead(s string) string {
	name, rest, ok := strings.Cut(s, "  ")
	if !ok {
		return shHeading(s)
	}
	head := shHeading(name)
	shTexts.Lock()
	defer shTexts.Unlock()
	if t, ok := shTexts.heads[s]; ok {
		return t
	}
	t := head + " " + strings.TrimSpace(rest)
	shTexts.heads[strings.Clone(s)] = t // shHeading bounds the kept ones
	return t
}

// drawGuide draws the Help page on show, every line whole: in the small face,
// a line too long for the column goes on under itself.
// TRLC-LINKS: REQ-DSO-212
func drawGuide(sf Canvas, guide []wsview.Span, rx, rr, y, bottom int) {
	const pitch, step = 14, 14
	var lines [4]string
	for _, s := range guide {
		t := shText(s.Text)
		body := strings.TrimLeft(t, " ")
		x := rx
		if body != t { // a line that goes on keeps a step in
			x += step
		}
		for i, l := range lines[:wrapPx(body, rr-rx-step, fAxis, lines[:])] {
			if y+pitch > bottom+4 {
				return
			}
			if i == 1 {
				x = rx + step
			}
			UIText(sf, x, y, l, inkOf(s.Col), fAxis)
			y += pitch
		}
	}
}

// drawShellSheetPick draws the sheet's byte picker beside the rows: the
// bytes in rows of cells around the current one, and how to pick.
// TRLC-LINKS: REQ-DSO-214
func drawShellSheetPick(sf Canvas, s *wsview.Sub, rx, rr, top, bottom int) {
	UIText(sf, rx+shTextIn, top+2, "Pick from the screen", cTitle, fChoice)
	drawShellTokens(sf, rx, rr, top+32, s.Toks, s.Cur, s.Count)
	y := top + 66
	var lines [4]string
	for _, l := range s.Lines {
		for _, t := range lines[:wrapPx(shText(l.Text), rr-rx-shTextIn, fSans, lines[:])] {
			if y+16 > bottom {
				return
			}
			UIText(sf, rx+shTextIn, y, t, inkOf(l.Col), fSans)
			y += 17
		}
		y += 4
	}
}

// drawSheetRow draws one row: its label, and its value right-aligned; the
// focused row picked, an edit lit amber, a row not in use dim.
// TRLC-LINKS: REQ-DSO-212
func drawSheetRow(sf Canvas, r *wsview.Row, lx, lr, y int) {
	lc, vc := cFg, cFg
	if !r.Rel {
		lc, vc = cDisabledFg, cDisabledFg
	}
	block := r.Focus && sty.sel == selBlock
	chipBg, chipFg := cAccent, cAccentInk
	if block {
		chipBg, chipFg = cAccentInk, cAccent
	}
	if r.Focus {
		vc = drawSel(sf, lx, y, lr-lx, shSheetH-1, cSelBg, cSelEdge, true)
		switch {
		case block:
			lc = vc
			if !r.Rel {
				lc = blend(cAccent, vc, 11)
				vc = lc
			}
		case !r.Rel:
			lc, vc = cDim, cDim
		}
	} else {
		hline(sf, lx, lr-1, y+shSheetH-1, cEdge)
	}
	if r.Edit { // the value is being changed: it is boxed
		vc = chipFg
	}
	ty := textY(fSans, y, shSheetH-1)
	x := UIText(sf, lx+10, ty, shText(r.Label), lc, fSans)
	val := rowValue(r)
	if r.Kind != wsview.Bytes { // a match's bytes are data
		val = shText(val)
	}
	if r.Kind == wsview.Enum && r.Meas != [4]string{} {
		val = measValue(r, val)
	}
	if val != "" {
		face := fMonoB
		vx := lr - 10
		if UIWidth(val, face) > vx-x-16 { // its first clause rather than a cut word
			if short, _, ok := strings.Cut(val, ", "); ok {
				val = short
			}
		}
		val = fitText(val, vx-x-16, face)
		if r.Edit {
			w := UIWidth(val, face)
			fillRect(sf, vx-w-5, y+5, w+10, shSheetH-13, chipBg)
		}
		UITextRight(sf, vx, ty, val, vc, face)
		markDigit(sf, r, val, vx, y, vc)
	}
	if r.Kind == wsview.Number && r.Focus && r.Gauge >= 0 { // the value's place in its range
		gx0, gx1, rail, gc := lx+10, lr-10, cPickEdge, cAccent
		if block {
			rail, gc = blend(cAccent, cAccentInk, 5), vc
		}
		hline(sf, gx0, gx1, y+shSheetH-5, rail)
		hline(sf, gx0, gx0+int(float64(gx1-gx0)*min(max(r.Gauge, 0), 1)), y+shSheetH-5, gc)
	}
}

// markDigit underlines the digit of row r's value that Adjust turns; val is
// the value as it is drawn, ending at vx in the row at y.
// TRLC-LINKS: REQ-DSO-212
func markDigit(sf Canvas, r *wsview.Row, val string, vx, y int, c Color) {
	d := r.Digit
	if d <= 0 || d > len(r.Value) {
		return
	}
	if head := shText(r.Value[:d-1]); strings.HasPrefix(val, head) {
		x := vx - UIWidth(val, fMonoB) + UIWidth(head, fMonoB)
		fillRect(sf, x, y+shSheetH-10, UIWidth(r.Value[d-1:d], fMonoB), 2, c)
	}
}

// rowValue is what a row shows on its right: the picked option, the value,
// the action's status.
// TRLC-LINKS: REQ-DSO-212
func rowValue(r *wsview.Row) string {
	switch r.Kind {
	case wsview.Enum:
		for _, o := range r.Opts {
			if o.Sel {
				return o.Text
			}
		}
		return "—"
	case wsview.Number, wsview.Bytes, wsview.Slot:
		return r.Value
	case wsview.Action:
		if r.Status != "" {
			return r.Status
		}
		if len(r.Acts) == 1 {
			return r.Acts[0].Text
		}
	case wsview.Header:
	}
	return ""
}

// measValue is a MEAS row's value: its choice and the channels' readings.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-217
func measValue(r *wsview.Row, val string) string {
	parts := []string{val}
	for ch, m := range r.Meas {
		if m == "" {
			continue
		}
		parts = append(parts, chanLongName(ch)+" "+shText(m))
	}
	return strings.Join(parts, "  ")
}

// drawShellTabs draws the tab strip, the active tab filled and lit.
// TRLC-LINKS: REQ-DSO-212
func drawShellTabs(sf Canvas, tabs []wsview.Tab, g shellGeo) {
	t := shHeadH
	fillRect(sf, 0, t, g.wsW, shTabsH-1, cHead)
	hline(sf, 0, g.wsW-1, t+shTabsH-1, cHeadLine)
	if len(tabs) == 0 {
		return
	}
	total := 0
	for _, tb := range tabs {
		total += UIWidth(tabTitle(tb.Name), fAxis)
	}
	gap := max((g.wsW-8-total)/len(tabs), 6)
	x := 4 + gap/2
	ty := textY(fAxis, t, shTabsH-1)
	for _, tb := range tabs {
		name := tabTitle(tb.Name)
		w := UIWidth(name, fAxis)
		if tb.Active {
			c := cAccent
			switch sty.sel {
			case selBar:
				fillRect(sf, x-5, t+shTabsH-7, w+10, 2, cAccent)
				c = cFg
			case selBlock:
				fillRect(sf, x-5, t+4, w+10, shTabsH-9, cAccent)
				c = cAccentInk
			case selSoft:
				fillRect(sf, x-5, t+4, w+10, shTabsH-9, cSelBg)
				roundOff(sf, x-5, t+4, w+10, shTabsH-9)
				c = cPickFg
			case selFrame:
				fillRect(sf, x-5, t+4, w+10, shTabsH-9, cTabOn)
				strokeRect(sf, x-5, t+4, w+10, shTabsH-9, cPickEdge)
			}
			drawTab(sf, x, w, ty, name, c)
		} else {
			drawTab(sf, x, w, ty, name, cTabFg)
		}
		x += w + gap
	}
}

// drawTab writes a tab's name in the middle of the w columns the layout gives
// it from x.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-324
func drawTab(sf Canvas, x, w, y int, name string, c Color) {
	if own == nil {
		UIText(sf, x, y, name, c, fAxis)
		return
	}
	if uiTextSeen != nil {
		uiTextSeen(sf, x, y, strings.Clone(name), c, fAxis) // a copy, as in UIText
	}
	t := fitOwn(name, fAxis, w)
	drawOwn(sf, x+(w-t.w)/2, y, name, c, fAxis, t)
}

// drawPreview draws the preview's title and the h px high mini view of the
// signal; it returns the row under it.
// TRLC-LINKS: REQ-DSO-212
func drawPreview(sf Canvas, f *sample.Frame, hud HUD, sh *wsview.Sheet, rx, rr, top int, title string, h int) int {
	UIText(sf, rx+shTextIn, top+2, title, cTitle, fChoice)
	y0 := top + 28
	if r := image.Rect(rx, y0, rr, y0+h); !leave(sf, r) {
		drawPreviewView(sf, f, hud, sh, r)
	}
	return y0 + h + 14
}

// drawPreviewView draws the preview's view of the signal in rectangle r.
// TRLC-LINKS: REQ-DSO-212
func drawPreviewView(sf Canvas, f *sample.Frame, hud HUD, sh *wsview.Sheet, r image.Rectangle) {
	rx, y0, w, h := r.Min.X, r.Min.Y, r.Dx(), r.Dy()
	view := 0
	if sh != nil {
		view = sh.ThumbView
	}
	switch {
	case f == nil:
		strokeRect(sf, rx, y0, w, h, cEdge)
		UITextMid(sf, rx+w/2, y0+h/2-8, "No record yet", cDim, fSans)
	case view == 1:
		drawThumbXY(sf, f, hud, rx, y0, w, h)
	case view == 2 && sh != nil:
		drawThumbFFT(sf, f, hud, sh.FFTCh, rx, y0, w, h)
	case view == 3:
		drawThumbBode(sf, hud, rx, y0, w, h)
	default:
		drawShellMini(sf, f, hud, rx, y0, w, h)
		drawPreviewTrig(sf, f, hud, rx, y0, w, h)
	}
}

// drawPreviewTrig draws the trigger's level and place in the preview, what
// most of the sheet's rows change.
// TRLC-LINKS: REQ-DSO-212
func drawPreviewTrig(sf Canvas, f *sample.Frame, hud HUD, x0, y0, w, h int) {
	if f.Codes8Len() == 0 || !hud.shown(hud.TrigSrc) {
		return
	}
	cpd := codesPerDiv(f)
	y := y0 + h - 1 - int((asDrawn(hud).TrigLvlDiv*cpd/(float64(metricsOf(sf).DivsV)*cpd)+0.5)*float64(h-1)+0.5)
	if y < y0 || y >= y0+h {
		return
	}
	for x := x0; x < x0+w; x += 8 {
		hline(sf, x, min(x+3, x0+w-1), y, cTrigLevel)
	}
	by := min(max(y-7, y0), y0+h-15)
	fillRect(sf, x0, by, 12, 15, cTrig)
	UITextMid(sf, x0+6, textY(fSansB, by, 15), "T", cBadgeInk, fSansB)
}

// drawHelpBox draws the picked row's name and its help in the info box
// (design-system.md `.info`): the value, why the row is not in use, its
// range and knob.
// TRLC-LINKS: REQ-DSO-212
func drawHelpBox(sf Canvas, rx, rr, y, bottom int, label string, sd wsview.Side) {
	if label != "" {
		UIText(sf, rx+shTextIn, y, fitText(shText(label), rr-rx-shTextIn, fChoice), cTitle, fChoice)
		y += 24
	}
	sd.Lines = reflow(sd.Lines, rr-rx-2*shTextIn)
	n := 0
	if sd.Value != "" {
		n++
	}
	n += len(sd.Lines)
	if n == 0 {
		return
	}
	h := min(10+17*n, bottom-y)
	if h < 27 {
		return
	}
	fillRect(sf, rx, y, rr-rx, h, cInfoBg)
	fillRect(sf, rx, y, 2, h, cInfoEdge)
	ly := y + 5
	if sd.Value != "" {
		UIText(sf, rx+shTextIn, ly, fitText(shText(sd.Value), rr-rx-2*shTextIn, fMonoB), cFg, fMonoB)
		ly += 17
	}
	for _, l := range sd.Lines {
		if ly+17 > y+h {
			break
		}
		c := cInfoFg
		if l.Col == wsview.Warn || l.Col == wsview.Stop {
			c = inkOf(l.Col)
		}
		UIText(sf, rx+shTextIn, ly, fitText(l.Text, rr-rx-2*shTextIn, fSans), c, fSans)
		ly += 17
	}
}

// drawKeysStrip is drawShellKeys as a strip of the page.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-309
func drawKeysStrip(sf Canvas, k *wsview.Keys, g shellGeo) {
	drawStrip(sf, stRail, image.Rect(g.m.W-shKeysW, shHeadH, g.m.W, g.footT), func(sf Canvas) { drawShellKeys(sf, k, g) })
}

// drawShellKeys draws the 92 px column of F1–F5 choices beside the keys:
// each key's name, its choice, the current one lit; an empty key named in
// the empty slot's grey.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-309
func drawShellKeys(sf Canvas, k *wsview.Keys, g shellGeo) {
	x0 := g.m.W - shKeysW
	fillRect(sf, x0, shHeadH, shKeysW, g.footT-shHeadH, cRailBg)
	vline(sf, x0, shHeadH, g.footT-1, cRailLine)
	rows := railKeyRows(g.m)
	xm := x0 + shKeysW/2
	for i := range 5 {
		if i < 4 {
			hline(sf, x0+1, g.m.W-1, rows[i+1]-1, cEdge)
		}
		cy := g.m.SoftkeyY[i]
		var it wsview.Key
		if k != nil {
			it = k.Items[i]
		}
		if it.Label == "" && it.Value == "" {
			UITextMid(sf, xm, cy-8, fKeyNames[i], cSlotEmpty, fSans) // no choice: nothing to read
			continue
		}
		kc, lc := cDim, cFg
		if it.Sel {
			kc = cAccent
		}
		if it.Dim {
			lc = cDisabledFg
		}
		UITextMid(sf, xm, cy-22, fKeyNames[i], kc, fSans)
		label := shText(it.Label)
		if it.Value == "" && UIWidth(label, fChoice) > shKeysW-8 { // on two lines rather than cut
			var lines [2]string
			for k, l := range lines[:wrapPx(label, shKeysW-8, fChoice, lines[:])] {
				UITextMid(sf, xm, cy-5+17*k, l, lc, fChoice)
			}
			continue
		}
		UITextMid(sf, xm, cy-5, fitText(label, shKeysW-8, fChoice), lc, fChoice)
		if it.Value != "" {
			v, face := shText(it.Value), fSans
			if UIWidth(v, face) > shKeysW-8 {
				face = fAxis
			}
			UITextMid(sf, xm, cy+12, fitText(v, shKeysW-4, face), cDim, face)
		}
	}
}

// drawSheetHints draws the sheet's tool row: how the knobs and keys work
// here (an edit's or a sub-mode's own hint in its place).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213
func drawSheetHints(sf Canvas, g shellGeo, sh *wsview.Sheet, hud HUD) {
	if noted(hud) { // the note takes the row for its time
		return
	}
	t := g.footT
	y := textY(fSans, t+1, shToolH-1)
	cy := t + shToolH/2
	parts, menu := sheetHintsFor(sh)
	xr := UITextRight(sf, g.wsW-9, y, menu, cToolFg, fSans) - 16
	if sh != nil && sh.Hint.Col == wsview.Amber {
		UIText(sf, 9, y, fitText(shText(sh.Hint.Text), xr-9, fSans), cFg, fSans)
		return
	}
	x := 9
	for i, h := range parts {
		if i > 0 {
			x += 9
			divider(sf, x, cy)
			x += 10
		}
		x = UIText(sf, x, y, h, cToolFg, fSans)
	}
}

// sheetHintsFor are the tool row's hints for the sheet as it stands, and
// what Menu does: the knobs' jobs differ while bytes are picked from the
// screen, and a row of actions has nothing for Position to change.
// TRLC-LINKS: REQ-DSO-212
func sheetHintsFor(sh *wsview.Sheet) (parts []string, menu string) {
	if sh == nil {
		return sheetHintParts[:], "Menu · close"
	}
	if sh.Sub != nil {
		return sheetPickHints[:], "Menu · back"
	}
	for i := range sh.Rows {
		if r := &sh.Rows[i]; r.Focus && (r.Kind == wsview.Action || r.Kind == wsview.Slot || r.Kind == wsview.Bytes) {
			return sheetActHints[:], "Menu · close"
		}
	}
	return sheetHintParts[:], "Menu · close"
}

// SheetHints are the tool row's hints for sheet sh as it stands.
// TRLC-LINKS: REQ-DSO-212
func SheetHints(sh *wsview.Sheet) []string {
	parts, _ := sheetHintsFor(sh)
	return parts
}

var (
	sheetPickHints = [...]string{"Adjust or Position · first byte", "Push Adjust · trigger on them", "S/DIV · tab (discards)"}
	sheetActHints  = [...]string{"Adjust · choose row", "S/DIV · tab", "F1–F5 · run"}
)

var sheetHintParts = [...]string{"Adjust · row ⤓ edit", "Position · change ⤓ centre trigger", "S/DIV · tab", "F1–F5 · choose"}

// drawShellConfirm draws a review before a write: the resource and its
// facts in the rows, the consequence in the help box, Cancel on F1 and the
// action on F5.
// TRLC-LINKS: REQ-DSO-306, REQ-DSO-218, REQ-DSO-307
func drawShellConfirm(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	cf := hud.UI.Confirm
	drawShellTabs(sf, cf.Tabs, g)
	lx, lr, rx, rr := sheetCols(g)
	top := shHeadH + shTabsH + 12
	bottom := g.toolT - 6
	y := top
	for i, r := range cf.Rows {
		if y+shSheetH > bottom {
			break
		}
		row := wsview.Row{Kind: wsview.Number, Label: r.Label, Value: r.Value, Rel: true, Focus: i == 0, Gauge: -1}
		drawSheetRow(sf, &row, lx, lr, y)
		if r.Col != wsview.Text && i > 0 {
			UITextRight(sf, lr-10, textY(fSans, y, shSheetH-1), r.Value, inkOf(r.Col), fMonoB)
		}
		y += shSheetH
	}
	py := drawPreview(sf, f, hud, nil, rx, rr, top, "Signal preview", 149)
	var lines [5]string
	n := wrapPx(cf.Help, rr-rx-2*shTextIn, fSans, lines[:])
	sd := wsview.Side{}
	for _, l := range lines[:n] {
		sd.Lines = append(sd.Lines, wsview.Span{Text: l, Col: wsview.Text})
	}
	drawHelpBox(sf, rx, rr, py, bottom, cf.Title, sd)
	if noted(hud) { // the note takes the hints' row for its time
		return
	}
	t := g.footT
	ty := textY(fSans, t+1, shToolH-1)
	UIText(sf, 9, ty, "F1 · cancel, nothing is written", cToolFg, fSans)
	if cf.Keys[4].Dim {
		UITextRight(sf, g.wsW-9, ty, "Release the key, then press "+fKeyNames[4]+" to "+lower(cf.Keys[4].Label), cWarnText, fSans)
	} else if cf.Keys[4].Label != "" {
		UITextRight(sf, g.wsW-9, ty, fKeyNames[4]+" · "+lower(cf.Keys[4].Label), cToolFg, fSans)
	}
}

// lower is s with its first letter in lower case.
// TRLC-LINKS: REQ-DSO-306
func lower(s string) string {
	if s != "" && s[0] >= 'A' && s[0] <= 'Z' {
		return string(s[0]-'A'+'a') + s[1:]
	}
	return s
}

// reflow joins lines wrapped for the older 6 px font into sentences of one
// colour and wraps them again to w pixels. The last text is kept: a sheet
// shows the same help frame after frame.
// TRLC-LINKS: REQ-DSO-212
func reflow(in []wsview.Span, w int) []wsview.Span {
	reflowed.Lock()
	defer reflowed.Unlock()
	if reflowed.w == w && slices.Equal(reflowed.in, in) {
		return reflowed.out
	}
	out := make([]wsview.Span, 0, len(in)+2)
	var para strings.Builder
	col := wsview.Text
	flush := func() {
		if para.Len() == 0 {
			return
		}
		var lines [8]string
		for _, l := range lines[:wrapPx(shText(para.String()), w, fSans, lines[:])] {
			out = append(out, wsview.Span{Text: l, Col: col})
		}
		para.Reset()
	}
	for _, l := range in {
		t := strings.TrimSpace(l.Text)
		if t == "" {
			flush()
			continue
		}
		if para.Len() > 0 && l.Col != col {
			flush()
		}
		if para.Len() > 0 {
			para.WriteByte(' ')
		}
		col = l.Col
		para.WriteString(t)
		if strings.HasSuffix(t, ".") || strings.HasSuffix(t, ":") || strings.HasSuffix(t, ";") {
			flush()
		}
	}
	flush()
	reflowed.w, reflowed.in, reflowed.out = w, slices.Clone(in), out
	return out
}

// reflowed is reflow's last result: read only.
var reflowed struct {
	sync.Mutex
	w       int
	in, out []wsview.Span
}
