// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"slices"
	"strings"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The workspaces' data panes (design-system.md `.ldat`): a table on the
// left and a column of facts on the right, above the plot. BUS lists its
// packets, SPECTRUM its peaks, MEASURE its statistics or all values,
// COMPARE its rows; the eye's figures, the stream's state, the byte picker
// and SOUND are in shell_views.go.

// The pane's facts column.
const shFactsW = 225

// tableCol is one column of a pane's table: its right edge (or left edge
// for the first) and whether it is right-aligned.
type tableCol struct {
	x     int
	right bool
}

// drawPaneStrip is drawShellPane, a table as a strip of the page: SPECTRUM's
// pane and SOUND's plot the record.
// TRLC-LINKS: REQ-DSO-211
func drawPaneStrip(sf Canvas, f *sample.Frame, hud HUD, g shellGeo) {
	if hud.UI.Spec != nil || hud.UI.Sound != nil {
		drawShellPane(sf, f, hud, g)
		return
	}
	drawStrip(sf, stPane, image.Rect(0, g.paneT, g.wsW, g.paneB), func(sf Canvas) { drawShellPane(sf, f, hud, g) })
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
	case ui.Picker != nil:
		drawShellPicker(sf, ui.Picker, g)
	case ui.Eye != nil:
		drawShellEye(sf, ui.Eye, g)
	case ui.Sound != nil:
		drawShellSound(sf, ui.Sound, g)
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
func streamPane(b *wsview.BusPane) bool { return b.Stream }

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
		if h == "" {
			continue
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
func paneRow(sf Canvas, y, xl, xr int, cols []tableCol, cells []string, cellCol []Color, picked bool, face Face) (ink Color) {
	ink = cFg
	if picked {
		ink = drawSel(sf, xl, y, xr-xl+1, shRowH-1, cPickBg, cPickEdge, false)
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
		if picked && (i > 0 || sty.sel == selBlock) {
			c = ink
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
	return ink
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

// drawFacts draws named facts down the facts column, and returns the row
// under them.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-319
func drawFacts(sf Canvas, facts []wsview.Fact, x int, g shellGeo) int {
	y := g.paneT + 4
	for i := range facts {
		if y+shRowH > g.paneB-2 {
			break
		}
		fc := &facts[i]
		c := cFg
		if fc.Col != wsview.Text {
			c = inkOf(fc.Col)
		}
		drawFact(sf, x, g.wsW-10, y, fc.Name, fc.Value, c)
		y += shRowH
	}
	return y
}

// ---- BUS ----

// drawShellBus draws the packet list: number, the start from the trigger,
// the bytes in hex and as text, and the packet's status; the facts column
// the bus and the selected packet.
// TRLC-LINKS: REQ-DSO-214
func drawShellBus(sf Canvas, b *wsview.BusPane, g shellGeo) {
	if b.Off || b.Error != "" {
		drawPaneMessage(sf, g, b)
		return
	}
	fx := factsX(sf, g)
	xr := fx - 18
	cols := [5]tableCol{{12, false}, {150, true}, {166, false}, {xr - 122, false}, {xr, true}}
	head := [5]string{"Packet", "Start", "Hex", "Text", "Status"}
	if b.Layer != "" { // a layer's note takes the bytes' place
		head[2], head[3] = b.Layer, ""
		cols[3].x = xr - 58
	}
	y := paneTable(sf, g, cols[:], head[:], xr)
	if g.noSub && b.Caption != "" && len(b.Lines) > 0 { // the count (with none the caption names the bus, as the facts do), in the header row's free middle
		x0 := cols[2].x + UIWidth(head[2], fSans) + 16
		ty := textY(fSans, g.paneT+4, shRowH)
		col := cDim
		if b.CapCol == wsview.Warn {
			col = cWarnText
		}
		UITextRight(sf, cols[3].x-12, ty, fitParts(shText(b.Caption), cols[3].x-12-x0, fSans), col, fSans)
	}
	if b.Empty != "" && len(b.Lines) == 0 {
		UIText(sf, 12, textY(fSans, y, shRowH), fitText(shText(b.Empty), xr-14, fSans), cDim, fSans)
	}
	match := ""
	for i := range b.Lines {
		ln := &b.Lines[i]
		if y+shRowH > g.paneB-2 {
			break
		}
		var num [8]byte
		n := "+"
		status, stCol := packetStatus(ln)
		if ln.Num > 0 {
			n = bstr(appendNum2(num[:0], ln.Num))
		}
		var hb [96]byte
		hex, text := "", ln.Str
		if ln.Note != "" {
			hex, text = ln.Note, ""
		} else {
			h := hb[:0]
			for k, t := range ln.Hex {
				if k > 0 {
					h = append(h, ' ')
				}
				h = append(h, t...)
			}
			if ln.More {
				h = append(h, " …"...)
			}
			hex = bstr(h)
		}
		if b.Layer != "" { // the text has no column
			text = ""
		}
		cells := [5]string{n, ln.Start, fitText(hex, cols[3].x-cols[2].x-10, fMonoB), fitText(text, xr-60-cols[3].x, fMonoB), status}
		hexCol := Color(0)
		if ln.NoteErr || ln.Fault != "" {
			hexCol = cDangerFg
		}
		cc := [5]Color{0, 0, hexCol, 0, stCol}
		apart, fault := ln.Note == "" && slices.Contains(ln.Err, true), stCol == cDangerFg && status != ""
		if apart {
			cells[2] = ""
		}
		if fault {
			cells[4] = ""
		}
		ink := paneRow(sf, y, 6, xr, cols[:], cells[:], cc[:], ln.Sel, fMonoB)
		if apart {
			drawBytes(sf, ln, cols[2].x, y, cols[3].x-10, ink)
		}
		if fault {
			dangerText(sf, xr-UIWidth(status, fMonoB), y, status, fMonoB)
		}
		if ln.Sel && ln.Match != "" && match == "" {
			match = ln.Match
		}
		y += shRowH
	}
	if b.Up { // more packets than rows: a mark at that end, in the gap before the facts
		for k := range 4 {
			hline(sf, xr+5-k, xr+5+k, g.paneT+30+k, cToolFg)
		}
	}
	if b.Dn {
		for k := range 4 {
			hline(sf, xr+5-k, xr+5+k, g.paneB-14-k, cToolFg)
		}
	}
	fy := drawFacts(sf, b.Facts, fx, g)
	switch {
	case fy+shRowH > g.paneB-2:
	case match != "":
		drawFact(sf, fx, g.wsW-10, fy, "Match", match, cTrig)
	case b.Snapshot:
		UIText(sf, fx, textY(fSans, fy, shRowH), "Kept for the zoom", cDim, fSans)
	}
}

// packetStatus is what stands under Status in line ln and its colour: "" for
// one that goes on with a packet.
// TRLC-LINKS: REQ-DSO-214
func packetStatus(ln *wsview.BusLine) (string, Color) {
	switch {
	case ln.Num <= 0:
		return "", cRun
	case ln.Fault != "":
		return ln.Fault, cDangerFg
	case ln.Bad || slices.Contains(ln.Err, true): // whatever the rest of it reads
		return "Error", cDangerFg
	case ln.Doubt != "":
		return ln.Doubt, cWarnText
	}
	return "OK", cRun
}

// drawBytes writes line ln's bytes in colour c one by one from x to xr, those
// that were decoded with an error as faults.
// TRLC-LINKS: REQ-DSO-214
func drawBytes(sf Canvas, ln *wsview.BusLine, x, y, xr int, c Color) {
	space, more := UIWidth(" ", fMonoB), UIWidth(" …", fMonoB)
	for k, t := range ln.Hex {
		last := k == len(ln.Hex)-1 && !ln.More
		if w := UIWidth(t, fMonoB); last && x+w > xr || !last && x+w+more > xr {
			UIText(sf, x-space, textY(fMonoB, y, shRowH-1), " …", c, fMonoB)
			return
		}
		if k < len(ln.Err) && ln.Err[k] {
			dangerText(sf, x, y, t, fMonoB)
		} else {
			UIText(sf, x, textY(fMonoB, y, shRowH-1), t, c, fMonoB)
		}
		x += UIWidth(t, fMonoB) + space
	}
	if ln.More {
		UIText(sf, x-space, textY(fMonoB, y, shRowH-1), " …", c, fMonoB)
	}
}

// dangerText writes a fault in the table row at (x, y), on a ground of its
// own: it reads as one on a picked row too.
// TRLC-LINKS: REQ-DSO-214
func dangerText(sf Canvas, x, y int, s string, face Face) {
	fillRect(sf, x-2, y+1, UIWidth(s, face)+3, shRowH-3, cDangerBg)
	UIText(sf, x, textY(face, y, shRowH-1), s, cDangerFg, face)
}

// appendNum2 appends n with at least two digits: "01".
// TRLC-LINKS: REQ-DSO-214
func appendNum2(b []byte, n int) []byte {
	if n >= 0 && n < 10 {
		b = append(b, '0')
	}
	return appendInt(b, n)
}

// streamCounts reports that b's lines are a running or ended stream's: its
// state, its counts and how to work it.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-211
func streamCounts(b *wsview.BusPane) bool {
	return b.Stream && b.Error == "" && len(b.Msg) > 1 && strings.Contains(b.Msg[1].Text, " errors ")
}

// drawStreamLine draws the stream's state and counts on one line, a count of
// faults in the fault's colour, or what went wrong in the counts' place. The
// keys' jobs are in the foot.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func drawStreamLine(sf Canvas, g shellGeo, b *wsview.BusPane) {
	y, xr := textY(fSansB, g.paneT, streamPaneH-1), g.wsW-14
	x := UIText(sf, 14, y, shHeading(b.Msg[0].Text), cFg, fSansB) + 18
	for _, s := range b.Msg[2:] {
		if s.Col == wsview.Stop || s.Col == wsview.Amber {
			c := cFg
			if s.Col == wsview.Stop {
				c = cDangerFg
			}
			UIText(sf, x, y, fitText(shText(s.Text), xr-x, fSans), c, fSans)
			return
		}
	}
	for part := range strings.SplitSeq(b.Msg[1].Text, "  ") {
		c := cFg
		if n, ok := strings.CutPrefix(part, "errors "); ok && n != "0" {
			c = cDangerFg
		} else if n, ok := strings.CutPrefix(part, "lost "); ok && n != "0" {
			c = cDangerFg
		}
		t := shText(part)
		if x+UIWidth(t, fSans) > xr {
			return
		}
		x = UIText(sf, x, y, t, c, fSans) + 18
	}
}

// streamPaneH is the stream's pane: one line.
const streamPaneH = 26

// drawPaneMessage draws BUS's explanation when nothing is decoded or the
// stream's state, or the decode's error and what to do about it.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-313
func drawPaneMessage(sf Canvas, g shellGeo, b *wsview.BusPane) {
	x, w := 14, g.wsW-28
	y := g.paneT + 8
	if streamCounts(b) {
		drawStreamLine(sf, g, b)
		return
	}
	if b.Error != "" {
		UIText(sf, x, y, fitText(shText(b.Error), w, fSansB), cDangerFg, fSansB)
		hint := b.Hint
		if hint == "" {
			hint = busErrorHint(b.Error)
		}
		var lines [4]string
		for i, l := range lines[:wrapPx(shText(hint), w, fSans, lines[:])] {
			UIText(sf, x, y+24+18*i, l, cDim, fSans)
		}
		return
	}
	for i, s := range b.Msg {
		face, c, text := fSans, inkOf(s.Col), shText(s.Text)
		if i == 0 {
			face, c, text = fSansB, cFg, shHeading(text)
		}
		var lines [3]string
		for _, l := range lines[:wrapPx(text, w, face, lines[:])] {
			if y+16 > g.paneB {
				return
			}
			UIText(sf, x, y, l, c, face)
			y += 18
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
	cols := [4]tableCol{{12, false}, {xr - 274, true}, {xr - 130, true}, {xr - 6, true}}
	head := [4]string{s.Head[3], s.Head[0], s.Head[1], s.Head[2]}
	if !s.Bode { // whose peaks they are: the plot shows every channel's
		head[0] = ""
		tx := UIText(sf, cols[0].x, textY(fSans, g.paneT+4, shRowH), chanLongName(s.Ch), chanColor(s.Ch), fSansB)
		UIText(sf, tx+6, textY(fSans, g.paneT+4, shRowH), s.Head[3], cDim, fSans)
	}
	y := paneTable(sf, g, cols[:], head[:], xr)
	if s.Empty != "" && len(s.Rows) == 0 {
		var lines [3]string
		for i, l := range lines[:wrapPx(shText(s.Empty), xr-20, fSans, lines[:])] {
			UIText(sf, 12, textY(fSans, y+18*i, shRowH), l, cDim, fSans)
		}
	}
	freqCol := chanColor(s.Ch)
	if s.Bode {
		freqCol = 0
	}
	first := 0
	visible := (g.paneB - 2 - y) / shRowH
	for i := range s.Rows {
		if s.Rows[i].Sel && i >= visible {
			first = i - visible + 1
		}
	}
	for i := min(first, len(s.Rows)); i < len(s.Rows) && y+shRowH <= g.paneB-2; i++ {
		r := &s.Rows[i]
		var nb [8]byte
		name := r.Harm
		if name == "" || s.Bode {
			name = bstr(appendInt(nb[:0], r.Num))
		}
		cells := [4]string{name, shText(r.Freq), shText(r.Level), shText(r.Rel)}
		cc := [4]Color{0, freqCol, 0, cDim}
		paneRow(sf, y, 6, xr, cols[:], cells[:], cc[:], r.Sel, fMonoB)
		y += shRowH
	}
	// the facts: the time trace and the marker
	mx, my, mw := fx, g.paneT+8, g.wsW-fx-10
	if g.noSub { // the caption: the source, its span, the bin width and the floor; or what the capture waits for
		text, col := shText(s.Caption), cDim
		if s.CapCol != wsview.Text {
			col = inkOf(s.CapCol)
		}
		if note := shellStatusNote(hud); note != "" {
			text, col = note, cFg
		}
		var lines [2]string
		for _, l := range lines[:wrapPx(text, mw, fSans, lines[:])] {
			l = strings.TrimSuffix(strings.TrimPrefix(l, "· "), " ·") // a line ends at a fact, not at its divider
			UIText(sf, mx, textY(fSans, my-4, shRowH), fitText(l, mw, fSans), col, fSans)
			my += shRowH
		}
	}
	mh := g.paneB - my - 36
	if f != nil && mh >= 48 && hud.ViewMode != 0 { // over a Y-T plot it would be the plot again
		hud.Zoom, hud.ZoomOff = 1, 0 // the zoom is the spectrum's: the whole time trace
		drawShellMini(sf, f, hud, mx, my, mw, mh)
	}
	ty := textY(fSans, g.paneB-26, shRowH)
	switch {
	case s.Marker != "" && (s.HasRef || !specPicked(s)): // the picked row says it else
		UIText(sf, mx, ty, fitText(s.Marker, mw, fSans), cTitle, fSans)
	case len(s.Readout) > 0 && !specPicked(s):
		UIText(sf, mx, ty, fitText(shText(s.Readout[0].Text), mw, fSans), inkOf(s.Readout[0].Col), fSans)
	}
}

// specPicked reports that the peak table shows the marked peak.
// TRLC-LINKS: REQ-DSO-216
func specPicked(s *wsview.SpecPane) bool {
	return slices.ContainsFunc(s.Rows, func(r wsview.SpecRow) bool { return r.Sel })
}

// ---- MEASURE ----

// drawShellMeas draws the statistics table or all values, and the facts:
// the cursors' readout and the mask line.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312, REQ-DSO-319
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
		UIText(sf, 14, y+22, "The Measure key opens the Measure sheet: choose the readings.", cDim, fSans)
		UIText(sf, 14, y+40, "F4 again shows all values of both channels.", cDim, fSans)
	} else {
		// N 28 px at the right end; the five values share the rest
		const nameW, nW = 84, 34
		w := xr - nameW - nW - 4
		cols := [7]tableCol{{12, false}}
		for i := 1; i <= 5; i++ {
			cols[i] = tableCol{nameW + w*i/5, true}
		}
		cols[6] = tableCol{xr - 4, true}
		first := "Source"
		if m.More != "" { // which of the readouts chosen these are
			first = fitText(shText(m.More), nameW-12, fSans)
		}
		head := [7]string{first, "Now", "Mean", "Min", "Max", "σ", "N"}
		y := paneTable(sf, g, cols[:], head[:], xr)
		for i := range m.Stats {
			st := &m.Stats[i]
			if y+shRowH > g.paneB-2 {
				break
			}
			cells := [7]string{st.Name, st.Now, st.Mean, st.Min, st.Max, st.Sdev, st.N}
			cc := [7]Color{inkOf(st.Col), 0, 0, 0, 0, 0, cDim}
			paneRow(sf, y, 6, xr, cols[:], cells[:], cc[:], false, fMonoB)
			y += shRowH
		}
	}
	fy := drawFacts(sf, m.Facts, fx, g)
	if m.MaskLine.Text != "" && fy+shRowH <= g.paneB-2 {
		UIText(sf, fx, textY(fSans, fy, shRowH), fitText(shText(m.MaskLine.Text), g.wsW-fx-10, fSans), inkOf(m.MaskLine.Col), fSans)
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
		var cols [5]tableCol
		cols[0] = tableCol{x0 + 6, false}
		head := [5]string{"Metric"}
		for ch := range chans {
			cols[1+ch] = tableCol{x0 + 90 + cw*(ch+1), true}
		}
		y := paneTable(sf, g, cols[:1+chans], head[:1+chans], x1)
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
			cells := [5]string{shText(m.AllRows[i][0])}
			cc := [5]Color{}
			for ch := range chans {
				v := m.AllRows[i][1+ch]
				if v == "" || v == "---" {
					v = "—"
				}
				cells[1+ch], cc[1+ch] = v, chanColor(ch)
			}
			paneRow(sf, y, x0, x1, cols[:1+chans], cells[:1+chans], cc[:1+chans], false, fMonoB)
			y += shRowH
		}
	}
}

// ---- COMPARE ----

// cmpName is a COMPARE row's name in sentence case.
// TRLC-LINKS: REQ-DSO-218
func cmpName(s string) string {
	switch s {
	case "MASTER":
		return "Master"
	case "MASK":
		return "Mask"
	case "MATH":
		return "Math"
	}
	return s
}

// cmpAction is a row's push as the "Push Adjust" column names it.
// TRLC-LINKS: REQ-DSO-218
func cmpAction(s string) string { return shText(strings.TrimPrefix(s, "push: ")) }

// drawShellCmp draws COMPARE's rows: each slot's state and its detail, the
// selected row's action at its right end.
// TRLC-LINKS: REQ-DSO-218
func drawShellCmp(sf Canvas, c *wsview.CmpPane, g shellGeo) {
	xr := g.wsW - 10
	const xs, xd = 84, 300 // the state's and the detail's columns
	cols := [4]tableCol{{12, false}, {xs, false}, {xd, false}, {xr - 4, true}}
	head := [4]string{"Input", "State", "Detail", "Push Adjust"}
	y := paneTable(sf, g, cols[:], head[:], xr)
	for i := range c.Rows {
		r := &c.Rows[i]
		if r.Name == "" {
			continue
		}
		if y+shRowH > g.paneB-2 {
			break
		}
		action := ""
		if r.Sel {
			action = cmpAction(r.Action)
		}
		aw := UIWidth(action, fSans)
		extra := shText(r.Extra)
		if r.Bar {
			extra = ""
		}
		cells := [4]string{cmpName(r.Name), fitText(shText(r.Info), xd-xs-10, fSans), fitText(extra, xr-xd-aw-20, fSans), action}
		cc := [4]Color{0, inkOf(r.InfoCol), inkOf(r.ExtraCol), cAccent}
		paneRow(sf, y, 6, xr, cols[:], cells[:], cc[:], r.Sel, fSans)
		if r.Bar {
			bx, bw := xd, 120
			by := y + 6
			strokeRect(sf, bx, by, bw, 8, cDim)
			if r.BarOf > 0 {
				fillRect(sf, bx+1, by+1, (bw-2)*min(r.BarN, r.BarOf)/r.BarOf, 6, cFg)
			}
			UIText(sf, bx+bw+10, textY(fSans, y, shRowH-1), fitText(shText(r.BarNote), xr-bx-bw-26-aw, fSans), inkOf(r.BarNoteCol), fSans)
		}
		y += shRowH
	}
}
