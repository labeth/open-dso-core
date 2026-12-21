// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The frame's settings sheet and review (design-system.md: `.lTabs` of
// 29 px over a `1.1fr 1fr` sheet pairing 34 px rows, the picked one with a
// 3 px mint bar, with a 149 px preview and a help box; the rail becomes a
// 92 px column of the picked row's choices on F1–F5). Within a sheet
// Adjust moves rows, Time/Div changes tabs and the labelled F-keys pick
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

// drawShellSheet draws the open sheet: tabs, rows, preview and help, the
// choices on F1–F5 and the sheet's key hints.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-309
func drawShellSheet(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	sh := hud.UI.Sheet
	drawShellTabs(sf, sh.Tabs, g)
	lx, lr, rx, rr := sheetCols(g)
	top := shHeadH + shTabsH + 12
	bottom := g.toolT - 6
	statusH := 0
	if n := len(sh.Status); n > 0 {
		statusH = 8 + 17*min(n, 3)
	}
	// rows: the focused one kept in view
	focus, n := 0, 0
	for i, r := range sh.Rows {
		if r.Focus {
			focus = i
		}
		n++
	}
	room := max((bottom-statusH-top)/shSheetH, 1)
	first := 0
	if focus >= room {
		first = focus - room + 1
	}
	y := top
	focusY := top
	for i := first; i < n && y+shSheetH <= bottom-statusH; i++ {
		r := &sh.Rows[i]
		if r.Kind == wsview.Header {
			UIText(sf, lx+4, textY(fSansB, y, shSheetH), r.Header, cAccent, fSansB)
			hline(sf, lx, lr, y+shSheetH-1, cEdge)
			y += shSheetH
			continue
		}
		if r.Focus {
			focusY = y
		}
		drawSheetRow(sf, r, lx, lr, y)
		y += shSheetH
	}
	if first > 0 {
		UITextRight(sf, lr, top-15, "more above", cDim, fAxis)
	}
	if y+shSheetH <= bottom-statusH && n > first {
		// all shown
	} else if n > first+room {
		UITextRight(sf, lr, bottom-statusH, "more below", cDim, fAxis)
	}
	sy := bottom - statusH + 8
	for i, s := range sh.Status {
		if i >= 3 {
			break
		}
		UIText(sf, lx+4, sy+17*i, fitText(s.Text, lr-lx-8, fSans), colorOf(s.Col), fSans)
	}
	if sh.Sub != nil {
		drawSheetSub(sf, sh.Sub, focusY+shSheetH)
	}
	// the preview and the help
	if len(sh.Guide) > 0 {
		gy := top
		for _, s := range sh.Guide {
			if gy+17 > bottom {
				break
			}
			UIText(sf, rx, gy, fitText(s.Text, rr-rx, fSans), colorOf(s.Col), fSans)
			gy += 17
		}
	} else {
		title := "Signal preview"
		py := drawPreview(sf, f, hud, sh, rx, rr, top, title)
		label := sh.Side.Title
		if label == "" {
			label = sh.Side.Label
		}
		drawHelpBox(sf, rx, rr, py, bottom, label, sh.Side)
	}
	drawShellKeys(sf, hud.UI.Keys, g)
	drawSheetHints(sf, g, sh)
}

// drawSheetRow draws one row: its label, and its value right-aligned; the
// focused row picked, an edit lit amber, a row not in use dim.
// TRLC-LINKS: REQ-DSO-212
func drawSheetRow(sf Canvas, r *wsview.Row, lx, lr, y int) {
	lc, vc := cFg, cFg
	if !r.Rel {
		lc, vc = cDisabledFg, cDisabledFg
	}
	if r.Focus {
		fillRect(sf, lx, y, lr-lx, shSheetH-1, cSelBg)
		hline(sf, lx, lr-1, y, cSelEdge)
		hline(sf, lx, lr-1, y+shSheetH-2, cSelEdge)
		fillRect(sf, lx, y, 3, shSheetH-1, cAccent)
		vc = cPickFg
		if !r.Rel {
			lc, vc = cDim, cDim
		}
	} else {
		hline(sf, lx, lr-1, y+shSheetH-1, cEdge)
	}
	if r.Edit {
		vc = cTrig
	}
	ty := textY(fSans, y, shSheetH-1)
	x := UIText(sf, lx+10, ty, r.Label, lc, fSans)
	val := rowValue(r)
	if r.Kind == wsview.Enum && r.Meas != [4]string{} {
		val = measValue(r, val)
	}
	if val != "" {
		face := fMonoB
		vx := lr - 10
		UITextRight(sf, vx, ty, fitText(val, vx-x-16, face), vc, face)
	}
	if r.Kind == wsview.Number && r.Focus && r.Gauge >= 0 { // the value's place in its range
		gx0, gx1 := lx+10, lr-10
		hline(sf, gx0, gx1, y+shSheetH-5, cPickEdge)
		hline(sf, gx0, gx0+int(float64(gx1-gx0)*min(max(r.Gauge, 0), 1)), y+shSheetH-5, cAccent)
	}
	if r.Kind == wsview.Slot && r.Used {
		hline(sf, lx+10, lx+10+UIWidth(r.Label, fSans), y+shSheetH-6, tok("slot-mark"))
		hline(sf, lx+10, lx+10+UIWidth(r.Label, fSans), y+shSheetH-5, tok("slot-mark"))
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
	out := val
	for ch, m := range r.Meas {
		if m == "" {
			continue
		}
		out += "  " + chanLongName(ch) + " " + m
	}
	return out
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
			fillRect(sf, x-5, t+4, w+10, shTabsH-9, cTabOn)
			strokeRect(sf, x-5, t+4, w+10, shTabsH-9, cPickEdge)
			UIText(sf, x, ty, name, cAccent, fAxis)
		} else {
			UIText(sf, x, ty, name, cTabFg, fAxis)
		}
		x += w + gap
	}
}

// drawPreview draws the preview's title and the 149 px mini view of the
// signal; it returns the row under it.
// TRLC-LINKS: REQ-DSO-212
func drawPreview(sf Canvas, f *sample.Frame, hud HUD, sh *wsview.Sheet, rx, rr, top int, title string) int {
	UIText(sf, rx, top+2, title, cAccent, fChoice)
	y0, h := top+28, 149
	w := rr - rx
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
		drawMiniScope(sf, f, hud, rx, y0, w, h)
	}
	return y0 + h + 14
}

// drawHelpBox draws the picked row's name and its help in the info box
// (design-system.md `.info`): the value, why the row is not in use, its
// range and knob.
// TRLC-LINKS: REQ-DSO-212
func drawHelpBox(sf Canvas, rx, rr, y, bottom int, label string, sd wsview.Side) {
	if label != "" {
		UIText(sf, rx, y, label, cAccent, fChoice)
		y += 24
	}
	sd.Lines = reflow(sd.Lines, rr-rx-24)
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
		UIText(sf, rx+12, ly, fitText(sd.Value, rr-rx-20, fMonoB), cFg, fMonoB)
		ly += 17
	}
	for _, l := range sd.Lines {
		if ly+17 > y+h {
			break
		}
		c := cInfoFg
		if l.Col == wsview.Warn || l.Col == wsview.Stop || l.Col == wsview.Amber {
			c = colorOf(l.Col)
		}
		UIText(sf, rx+12, ly, fitText(l.Text, rr-rx-20, fSans), c, fSans)
		ly += 17
	}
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
			UITextMid(sf, xm, cy-8, fKeyNames[i], cSlotEmpty, fSans)
			continue
		}
		kc, lc := cDim, cFg
		if it.Sel {
			kc = cAccent
		}
		if it.Dim {
			lc = cSlotEmpty
		}
		UITextMid(sf, xm, cy-22, fKeyNames[i], kc, fSans)
		UITextMid(sf, xm, cy-5, fitText(it.Label, shKeysW-8, fChoice), lc, fChoice)
		if it.Value != "" {
			UITextMid(sf, xm, cy+12, fitText(it.Value, shKeysW-8, fSans), cDim, fSans)
		}
	}
}

// drawSheetHints draws the sheet's tool row: how the knobs and keys work
// here (an edit's or a sub-mode's own hint in its place).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213
func drawSheetHints(sf Canvas, g shellGeo, sh *wsview.Sheet) {
	t := g.toolT
	fillRect(sf, 0, t+1, g.wsW, shToolH-1, cSub)
	hline(sf, 0, g.wsW-1, t, cToolLine)
	y := textY(fSans, t+1, shToolH-1)
	cy := t + shToolH/2
	xr := UITextRight(sf, g.wsW-9, y, "Menu · close", cToolFg, fSans) - 16
	if sh != nil && sh.Hint.Col == wsview.Amber {
		UIText(sf, 9, y, fitText(sh.Hint.Text, xr-9, fSans), cTrig, fSans)
		return
	}
	x := 9
	for i, h := range sheetHintParts {
		if i > 0 {
			x += 9
			divider(sf, x, cy)
			x += 10
		}
		x = UIText(sf, x, y, h, cToolFg, fSans)
	}
}

var sheetHintParts = [...]string{"Adjust · choose row", "Time/Div · tab", "F1–F5 · choose", "Position · change"}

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
			UITextRight(sf, lr-10, textY(fSans, y, shSheetH-1), r.Value, colorOf(r.Col), fMonoB)
		}
		y += shSheetH
	}
	py := drawPreview(sf, f, hud, nil, rx, rr, top, "Signal preview")
	var lines [5]string
	n := wrapPx(cf.Help, rr-rx-24, fSans, lines[:])
	sd := wsview.Side{}
	for _, l := range lines[:n] {
		sd.Lines = append(sd.Lines, wsview.Span{Text: l, Col: wsview.Text})
	}
	drawHelpBox(sf, rx, rr, py, bottom, cf.Title, sd)
	keys := wsview.Keys{Items: cf.Keys}
	drawShellKeys(sf, &keys, g)
	t := g.toolT
	fillRect(sf, 0, t+1, g.wsW, shToolH-1, cSub)
	hline(sf, 0, g.wsW-1, t, cToolLine)
	ty := textY(fSans, t+1, shToolH-1)
	UIText(sf, 9, ty, "F1 · cancel, nothing is written", cToolFg, fSans)
	if cf.Keys[4].Dim {
		UITextRight(sf, g.wsW-9, ty, "Release the key, then press "+fKeyNames[4]+" to "+lower(cf.Keys[4].Label), cTrig, fSans)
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
// colour and wraps them again to w pixels.
// TRLC-LINKS: REQ-DSO-212
func reflow(in []wsview.Span, w int) []wsview.Span {
	out := make([]wsview.Span, 0, len(in)+2)
	var para strings.Builder
	col := wsview.Text
	flush := func() {
		if para.Len() == 0 {
			return
		}
		var lines [8]string
		for _, l := range lines[:wrapPx(para.String(), w, fSans, lines[:])] {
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
	return out
}
