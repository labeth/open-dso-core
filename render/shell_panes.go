// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The workspaces' data panes (design-system.md `.ldat`): a table on the
// left and a column of facts on the right, above the plot. BUS lists its
// packets, SPECTRUM its peaks, MEASURE its statistics or all values,
// COMPARE its rows. The eye's figures, the stream, the byte picker and
// SOUND keep their older drawings, placed in the pane.

// The pane's facts column.
const shFactsW = 225

// tableCol is one column of a pane's table: its right edge (or left edge
// for the first) and whether it is right-aligned.
type tableCol struct {
	x     int
	right bool
}

// drawShellPane draws the view's data pane.
// TRLC-LINKS: REQ-DSO-211
func drawShellPane(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	if g.paneB <= g.paneT {
		return
	}
	ui := &hud.UI
	fillRect(sf, 0, g.paneT, g.wsW, g.paneB-g.paneT-1, cPaneBg)
	hline(sf, 0, g.wsW-1, g.paneB-1, cPaneLine)
	switch {
	case ui.Picker != nil, ui.Eye != nil, ui.Sound != nil, ui.Bus != nil && ui.Bus.Layer == "" && streamPane(ui.Bus):
		drawLegacyPane(sf, f, hud, g)
	case ui.Bus != nil:
		drawShellBus(sf, ui.Bus, g)
	case ui.Spec != nil:
		drawShellSpec(sf, f, hud, ui.Spec, g)
	case ui.Meas != nil:
		drawShellMeas(sf, ui.Meas, g)
	case ui.Cmp != nil:
		drawShellCmp(sf, ui.Cmp, g)
	}
}

// streamPane: the BUS pane is the stream's (its lines are a transcript).
// TRLC-LINKS: REQ-DSO-211
func streamPane(b *wsview.BusPane) bool { return strings.HasPrefix(b.Title, "STREAM") }

// drawLegacyPane draws a pane's older drawing in the pane: the older
// drawers lay a pane out from row 12 of the screen, so they draw on a
// window whose row 26 is the pane's first.
// TRLC-LINKS: REQ-DSO-211
func drawLegacyPane(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	y0 := g.paneT - 26
	lm := winMetrics(g.m, g.wsW, g.m.H-y0)
	lw := windowOf(sf, 0, y0, lm)
	p := plotOf(lm, wsview.Layout{})
	p.y0 = g.paneB - y0
	p.top, p.h = p.y0, lm.H-p.y0
	ui := &hud.UI
	switch { // the tool row is the frame's: the older pane's own is left out
	case ui.Picker != nil:
		drawPickerPane(lw, p, ui.Picker)
	case ui.Eye != nil:
		e := *ui.Eye
		e.Tool, e.Again = nil, ""
		drawEyePane(lw, p, f, hud, &e)
	case ui.Sound != nil:
		s := *ui.Sound
		s.Tool, s.Again = nil, ""
		drawSoundPane(lw, p, &s)
	case ui.Bus != nil:
		b := *ui.Bus
		b.Tool, b.Again = nil, ""
		drawBusPane(lw, p, &b)
	}
	fillRect(sf, 0, g.paneB-1, g.wsW, 1, cPaneLine)
}

// paneTable draws a table's header row and returns the first data row's
// top: headers dim, at the columns' positions.
// TRLC-LINKS: REQ-DSO-211
func paneTable(sf Canvas, g shellGeo, cols []tableCol, head []string, xr int) int {
	y := g.paneT + 4
	ty := textY(fSans, y, shRowH)
	for i, h := range head {
		if i >= len(cols) {
			break
		}
		if cols[i].right {
			UITextRight(sf, cols[i].x, ty, h, cDim, fSans)
		} else {
			UIText(sf, cols[i].x, ty, h, cDim, fSans)
		}
	}
	hline(sf, 6, xr, y+shRowH-1, cEdge)
	return y + shRowH
}

// paneRow draws one table row's cells; a picked row is filled and its text
// lit (design-system.md `.picked`).
// TRLC-LINKS: REQ-DSO-211
func paneRow(sf Canvas, y, xl, xr int, cols []tableCol, cells []string, cellCol []Color, picked bool, face Face) {
	if picked {
		fillRect(sf, xl, y, xr-xl+1, shRowH-1, cPickBg)
		hline(sf, xl, xr, y, cPickEdge)
		hline(sf, xl, xr, y+shRowH-2, cPickEdge)
	}
	ty := textY(face, y, shRowH-1)
	for i, s := range cells {
		if i >= len(cols) || s == "" {
			continue
		}
		c := cFg
		if i < len(cellCol) && cellCol[i] != 0 {
			c = cellCol[i]
		}
		if picked && i > 0 {
			c = cPickFg
		}
		f := face
		if i == 0 {
			f = fSans
		}
		if cols[i].right {
			UITextRight(sf, cols[i].x, ty, s, c, f)
		} else {
			UIText(sf, cols[i].x, ty, s, c, f)
		}
	}
	if !picked {
		hline(sf, xl, xr, y+shRowH-1, cPaneLine)
	}
}

// factsX is where the facts column starts, its divider left of it.
// TRLC-LINKS: REQ-DSO-211
func factsX(sf Canvas, g shellGeo) int {
	x := g.wsW - shFactsW
	vline(sf, x, g.paneT+8, g.paneB-10, cPaneLine)
	return x + 10
}

// drawFact draws one fact: its name dim left, its value right.
// TRLC-LINKS: REQ-DSO-211
func drawFact(sf Canvas, x, xr, y int, name, value string, vc Color) {
	ty := textY(fSans, y, shRowH)
	UIText(sf, x, ty, name, cDim, fSans)
	UITextRight(sf, xr, ty, fitText(value, xr-x-UIWidth(name, fSans)-8, fMonoB), vc, fMonoB)
}

// ---- BUS ----

// drawShellBus draws the packet list: number, address, the bytes in hex,
// as text, and the packet's status; the facts column the selected packet.
// TRLC-LINKS: REQ-DSO-214
func drawShellBus(sf Canvas, b *wsview.BusPane, g shellGeo) {
	fx := factsX(sf, g)
	xr := fx - 18
	if b.Off || b.Error != "" {
		drawPaneMessage(sf, g, b)
		return
	}
	cols := []tableCol{{12, false}, {60, false}, {xr - 220, false}, {xr - 60, false}, {xr, true}}
	head := []string{"Packet", "Hex", "Text", "Status", ""}
	if b.Layer != "" {
		head = []string{"Packet", b.Layer, "", "Status", ""}
	}
	cols[4] = tableCol{xr, true}
	head[4] = "Bytes"
	cols[3] = tableCol{xr - 50, true}
	y := paneTable(sf, g, cols, head, xr)
	if b.Empty != "" && len(b.Lines) == 0 {
		UIText(sf, 12, textY(fSans, y, shRowH), b.Empty, cDim, fSans)
	}
	var sel *wsview.BusLine
	for i := range b.Lines {
		ln := &b.Lines[i]
		if y+shRowH > g.paneB-2 {
			break
		}
		var num, bytes [8]byte
		n := "+"
		if ln.Num > 0 {
			n = bstr(appendNum2(num[:0], ln.Num))
		}
		status := "OK"
		stCol := cRun
		if ln.Fault != "" {
			status, stCol = ln.Fault, cDangerFg
		}
		hex, text := strings.Join(ln.Hex, " "), ln.Str
		if ln.Note != "" {
			hex, text = ln.Note, ""
		}
		if ln.Num == 0 {
			status = ""
		}
		hexW := cols[2].x - cols[1].x - 12
		cells := []string{n, fitText(hex, hexW, fMonoB), fitText(text, cols[3].x-cols[2].x-60, fMonoB), status, ""}
		if ln.Num > 0 {
			cells[4] = bstr(appendInt(bytes[:0], ln.Bytes))
		}
		hexCol := Color(0)
		if ln.NoteErr || ln.Fault != "" {
			hexCol = cDangerFg
		}
		paneRow(sf, y, 6, xr, cols, cells, []Color{0, hexCol, 0, stCol, cDim}, ln.Sel, fMonoB)
		if ln.Sel && sel == nil {
			sel = ln
		}
		y += shRowH
	}
	// the facts: the bus and the selected packet
	fy := g.paneT + 4
	cap := b.Caption
	if cap != "" {
		UIText(sf, fx, textY(fSansB, fy, shRowH), fitText(cap, g.wsW-fx-10, fSansB), cFg, fSansB)
		fy += shRowH + 2
	}
	if sel != nil {
		var buf [16]byte
		drawFact(sf, fx, g.wsW-10, fy, "Packet", bstr(appendNum2(buf[:0], sel.Num)), cFg)
		fy += shRowH
		if sel.Addr != "" {
			drawFact(sf, fx, g.wsW-10, fy, "Address", sel.Addr, cFg)
			fy += shRowH
		}
		drawFact(sf, fx, g.wsW-10, fy, "Bytes", bstr(appendInt(buf[:0], sel.Bytes)), cFg)
		fy += shRowH
		if sel.Match != "" {
			drawFact(sf, fx, g.wsW-10, fy, "Match", sel.Match, cTrig)
		}
	} else if b.Snapshot {
		UIText(sf, fx, textY(fSans, fy, shRowH), "Kept for the zoom", cDim, fSans)
	}
}

// appendNum2 appends n with at least two digits: "01".
// TRLC-LINKS: REQ-DSO-214
func appendNum2(b []byte, n int) []byte {
	if n >= 0 && n < 10 {
		b = append(b, '0')
	}
	return appendInt(b, n)
}

// drawPaneMessage draws BUS's explanation when nothing is decoded, or the
// decode's error and what to do about it.
// TRLC-LINKS: REQ-DSO-214
func drawPaneMessage(sf Canvas, g shellGeo, b *wsview.BusPane) {
	x, w := 14, g.wsW-shFactsW-30
	y := g.paneT + 8
	if b.Error != "" {
		UIText(sf, x, y, fitText(b.Error, w, fSansB), cDangerFg, fSansB)
		hint := b.Hint
		if hint == "" {
			hint = busErrorHint(b.Error)
		}
		var lines [4]string
		for i, l := range lines[:wrapPx(hint, w, fSans, lines[:])] {
			UIText(sf, x, y+22+17*i, l, cDim, fSans)
		}
		return
	}
	for i, s := range b.Msg {
		if y > g.paneB-20 {
			break
		}
		face, c := fSans, colorOf(s.Col)
		if i == 0 {
			face, c = fSansB, cFg
		}
		var lines [3]string
		for _, l := range lines[:wrapPx(s.Text, w, face, lines[:])] {
			UIText(sf, x, y, l, c, face)
			y += 17
		}
		if i == 0 {
			y += 4
		}
	}
}

// ---- SPECTRUM ----

// drawShellSpec draws the peak table (or Bode's points) and the facts: the
// time trace the spectrum is of and the marked peak.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-320
func drawShellSpec(sf Canvas, f *sample.Frame, hud HUD, s *wsview.SpecPane, g shellGeo) {
	fx := factsX(sf, g)
	xr := fx - 18
	cols := []tableCol{{12, false}, {xr - 250, true}, {xr - 140, true}, {xr - 30, true}}
	head := []string{"#", s.Head[0], s.Head[1], s.Head[2]}
	y := paneTable(sf, g, cols, head, xr)
	if s.Empty != "" && len(s.Rows) == 0 {
		UIText(sf, 12, textY(fSans, y, shRowH), fitText(s.Empty, xr-20, fSans), cDim, fSans)
	}
	freqCol := chanColor(s.Ch)
	if s.Bode {
		freqCol = 0
	}
	first := 0
	visible := (g.paneB - 2 - y) / shRowH
	for i, r := range s.Rows {
		if r.Sel && i >= visible {
			first = i - visible + 1
		}
	}
	for _, r := range s.Rows[min(first, len(s.Rows)):] {
		if y+shRowH > g.paneB-2 {
			break
		}
		var nb [8]byte
		name := bstr(appendInt(nb[:0], r.Num))
		if r.Harm != "" && !s.Bode {
			name += "  " + r.Harm
		}
		paneRow(sf, y, 6, xr, cols, []string{name, r.Freq, r.Level, r.Rel}, []Color{0, freqCol, 0, cDim}, r.Sel, fMonoB)
		y += shRowH
	}
	// the facts: the time trace and the marker
	mx, my, mw := fx, g.paneT+8, g.wsW-fx-10
	mh := g.paneB - my - 34
	if f != nil && mh > 30 {
		drawMiniScope(sf, f, hud, mx, my, mw, mh)
	}
	if s.Marker != "" {
		ty := textY(fSans, g.paneB-26, shRowH)
		UIText(sf, mx, ty, fitText(s.Marker, mw, fSans), cTrig, fSans)
	} else if len(s.Readout) > 0 {
		ty := textY(fSans, g.paneB-26, shRowH)
		UIText(sf, mx, ty, fitText(s.Readout[0].Text, mw, fSans), colorOf(s.Readout[0].Col), fSans)
	}
}

// ---- MEASURE ----

// drawShellMeas draws the statistics table or all values, and the facts:
// the cursors' readout and the mask line.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312
func drawShellMeas(sf Canvas, m *wsview.MeasPane, g shellGeo) {
	if m.All {
		drawShellAllValues(sf, m, g)
		return
	}
	fx := factsX(sf, g)
	xr := fx - 18
	if m.Empty {
		y := g.paneT + 8
		UIText(sf, 14, y, "Nothing chosen", cFg, fSansB)
		UIText(sf, 14, y+20, "The Measure key opens the Measure sheet: pick each reading Off, CH1, CH2 or Both.", cDim, fSans)
		UIText(sf, 14, y+38, "F4 again shows all values of both channels.", cDim, fSans)
	} else {
		w := xr - 120
		cols := []tableCol{{12, false}, {120 + w*1/6, true}, {120 + w*2/6, true}, {120 + w*3/6, true}, {120 + w*4/6, true}, {120 + w*5/6, true}, {xr, true}}
		y := paneTable(sf, g, cols, []string{"Source", "Now", "Mean", "Min", "Max", "σ", "N"}, xr)
		for _, st := range m.Stats {
			if y+shRowH > g.paneB-2 {
				break
			}
			paneRow(sf, y, 6, xr, cols, []string{st.Name, st.Now, st.Mean, st.Min, st.Max, st.Sdev, st.N},
				[]Color{colorOf(st.Col), 0, 0, 0, 0, 0, cDim}, false, fMonoB)
			y += shRowH
		}
	}
	fy := g.paneT + 4
	for _, l := range m.Cursor {
		if fy+shRowH > g.paneB-2 {
			break
		}
		name, val, ok := strings.Cut(strings.TrimSpace(l.Text), " ")
		c := colorOf(l.Col)
		if ok && !strings.Contains(name, ":") {
			drawFact(sf, fx, g.wsW-10, fy, name, strings.TrimSpace(val), c)
		} else {
			UIText(sf, fx, textY(fSans, fy, shRowH), fitText(l.Text, g.wsW-fx-10, fSans), c, fSans)
		}
		fy += shRowH
	}
	if m.MaskLine.Text != "" && fy+shRowH <= g.paneB-2 {
		UIText(sf, fx, textY(fSans, fy, shRowH), fitText(m.MaskLine.Text, g.wsW-fx-10, fSans), colorOf(m.MaskLine.Col), fSans)
	}
}

// drawShellAllValues draws every parameter of each channel in two halves.
// TRLC-LINKS: REQ-DSO-217
func drawShellAllValues(sf Canvas, m *wsview.MeasPane, g shellGeo) {
	split := m.AllSplit
	if split <= 0 {
		split = 9
	}
	chans := 2
	if m.AllChans > 2 {
		chans = min(m.AllChans, len(m.AllRows[0])-1)
	}
	half := g.wsW / 2
	for k := range 2 {
		x0, x1 := 6+k*half, (k+1)*half-8
		cw := (x1 - x0 - 90) / chans
		cols := make([]tableCol, 0, 5)
		cols = append(cols, tableCol{x0 + 6, false})
		head := []string{"Metric", "", "", "", ""}
		for ch := range chans {
			cols = append(cols, tableCol{x0 + 90 + cw*(ch+1), true})
			head[1+ch] = chanLongName(ch)
		}
		gk := g
		y := paneTable(sf, gk, cols, head[:1+chans], x1)
		for ch := range chans { // the channels' headers in their colours
			UITextRight(sf, cols[1+ch].x, textY(fSansB, g.paneT+4, shRowH), chanLongName(ch), chanColor(ch), fSansB)
		}
		if k == 1 {
			vline(sf, x0-6, g.paneT+6, g.paneB-6, cPaneLine)
		}
		for r := range 9 {
			i := r
			if k == 1 {
				i = split + r
			} else if r >= split {
				break
			}
			if i >= m.AllN || y+shRowH > g.paneB-2 {
				break
			}
			cells := make([]string, 0, 5)
			cc := make([]Color, 0, 5)
			cells, cc = append(cells, m.AllRows[i][0]), append(cc, 0)
			for ch := range chans {
				v := m.AllRows[i][1+ch]
				if v == "" || v == "---" {
					v = "—"
				}
				cells, cc = append(cells, v), append(cc, chanColor(ch))
			}
			paneRow(sf, y, x0, x1, cols, cells, cc, false, fMonoB)
			y += shRowH
		}
	}
}

// ---- COMPARE ----

// drawShellCmp draws COMPARE's rows: each slot's state and its detail, the
// selected row's action at its right end.
// TRLC-LINKS: REQ-DSO-218
func drawShellCmp(sf Canvas, c *wsview.CmpPane, g shellGeo) {
	xr := g.wsW - 10
	cols := []tableCol{{12, false}, {120, false}, {380, false}, {xr, true}}
	y := paneTable(sf, g, cols, []string{"Row", "State", "Detail", ""}, xr)
	for _, r := range c.Rows {
		if r.Name == "" {
			continue
		}
		if y+shRowH > g.paneB-2 {
			break
		}
		action := ""
		if r.Sel {
			action = r.Action
		}
		extra := r.Extra
		if r.Bar {
			extra = ""
		}
		paneRow(sf, y, 6, xr, cols, []string{r.Name, fitText(r.Info, 250, fSans), fitText(extra, xr-380-UIWidth(action, fSansB)-16, fSans), action},
			[]Color{0, colorOf(r.InfoCol), colorOf(r.ExtraCol), cAccent}, r.Sel, fSans)
		if r.Bar {
			bx, bw := 380, 200
			by := y + 6
			strokeRect(sf, bx, by, bw, 8, cTrig)
			if r.BarOf > 0 {
				fillRect(sf, bx+1, by+1, (bw-2)*min(r.BarN, r.BarOf)/r.BarOf, 6, cTrig)
			}
			UIText(sf, bx+bw+10, textY(fSans, y, shRowH-1), fitText(r.BarNote, xr-bx-bw-26-UIWidth(action, fSans), fSans), colorOf(r.BarNoteCol), fSans)
		}
		y += shRowH
	}
}
