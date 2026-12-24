// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The Bus workspace below its trace: the lane with the packets' bytes, and the
// list. Trace, lane and row show one chosen packet: on the trace and in the
// lane what lies beside it steps back.

// The lane, from its upper edge: the cells and the line under them, and the
// brackets about the chosen packet.
const (
	hdLaneX     = 20 // where the lane begins, beside its badge
	hdCellTop   = 8
	hdCellFoot  = 40
	hdBracketY  = 2
	hdBracketH  = 43
	hdBracketW  = 10
	hdCellLeast = 7 // a packet whose cells are narrower is one box
)

// chosenPacket is the chosen row of the list, nil without one.
// TRLC-LINKS: REQ-DSO-413
func (d *HD) chosenPacket() *touchui.BusRow {
	b := &d.v.Bus
	if d.v.State.Workspace != touchui.Bus || b.Chosen < 1 || b.Chosen > len(b.Rows) {
		return nil
	}
	return &b.Rows[b.Chosen-1]
}

// hdOnRecord reports whether a packet or a cell has a place in the record.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func hdOnRecord(part [2]float64) bool {
	return part[1] > part[0] && !math.IsInf(part[0], 0) && !math.IsInf(part[1], 0)
}

// besidePacket lets the traces step back where the chosen packet is not. They
// stay as they are where it is not in the record that is drawn, or not on the
// plot.
// TRLC-LINKS: REQ-DSO-413
func (d *HD) besidePacket(r image.Rectangle) {
	p := d.chosenPacket()
	if p == nil || !hdOnRecord(p.Part) || d.hardware() || d.fr.Lane.Empty() {
		return
	}
	w := d.window()
	a, b := d.fr.TimeX(p.Part[0], w), d.fr.TimeX(p.Part[1], w)
	if b <= r.Min.X || a >= r.Max.X {
		return
	}
	const back = 6 // of 15
	d.fade(image.Rect(r.Min.X, r.Min.Y, a, r.Max.Y), d.c(hdDock), back)
	d.fade(image.Rect(max(b, a+1), r.Min.Y, r.Max.X, r.Max.Y), d.c(hdDock), back)
}

// ---- the lane ----

// hdNoBytes is what a lane without a packet says: that there is none, or that
// those there are have no error and only errors are shown.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-413
func hdNoBytes(b *touchui.BusList) string {
	if b.ErrorsOnly && b.Total > 0 {
		if b.Total == 1 {
			return "Errors only: none in the 1 packet"
		}
		return "Errors only: none in " + itoa(b.Total) + " packets"
	}
	return "Decoded bytes appear here"
}

// lane draws the packets in sight under their trace, byte by byte.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-413
func (d *HD) lane() {
	l, b := d.fr.Lane, &d.v.Bus
	d.rect(l, d.c(hdDrawerBg))
	mid := l.Min.Y + (hdCellTop+hdCellFoot)/2
	if len(b.Rows) == 0 {
		d.text(l.Min.X+24, d.middle(hdSans12, mid), l.Dx()-30, hdSans12, d.c(hdDim), hdNoBytes(b))
		return
	}
	d.picked = [2]int{math.MaxInt, math.MaxInt}
	if p := d.chosenPacket(); p != nil && hdOnRecord(p.Part) {
		w := d.window()
		d.picked = [2]int{d.fr.TimeX(p.Part[0], w) - 4, d.fr.TimeX(p.Part[1], w) + 4}
	}
	for i := range b.Rows {
		if i+1 != b.Chosen {
			d.packet(&b.Rows[i], false)
		}
	}
	if p := d.chosenPacket(); p != nil {
		d.packet(p, true)
	}
	d.laneEnds()
	d.rect(image.Rect(l.Min.X, l.Min.Y, l.Min.X+hdLaneX, l.Max.Y), d.c(hdDrawerBg))
	d.chip(l.Min.X-1, mid, "B", d.c(hdBusInk), d.c(hdBadgeInk))
}

// across is where a part of the record is in the lane, cut at its ends; of
// another packet than the chosen one, what is beside that one's brackets.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (d *HD) across(part [2]float64, chosen bool) (x0, x1 int, ok bool) {
	if !hdOnRecord(part) {
		return 0, 0, false
	}
	w := d.window()
	x0, x1 = d.fr.TimeX(part[0], w), d.fr.TimeX(part[1], w)
	if x1 <= d.fr.Plot.Min.X || x0 >= d.fr.Plot.Max.X {
		return 0, 0, false
	}
	x0 = max(x0, d.fr.Plot.Min.X)
	x1 = max(min(x1, d.fr.Plot.Max.X), x0+1)
	switch {
	case chosen:
	case x0 < d.picked[0]:
		x1 = min(x1, d.picked[0])
	default:
		x0 = max(x0, d.picked[1])
	}
	return x0, x1, x1 > x0
}

// packet draws a packet in the lane: its cells, or one box where they are too
// narrow to be told apart.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413, REQ-DSO-416
func (d *HD) packet(p *touchui.BusRow, chosen bool) {
	x0, x1, ok := d.across(p.Part, chosen)
	if !ok {
		return
	}
	l := d.fr.Lane
	cells := d.v.Bus.Cells[min(max(p.Cell, 0), len(d.v.Bus.Cells)):]
	cells = cells[:min(max(p.Next-p.Cell, 0), len(cells))]
	if chosen {
		d.rect(image.Rect(x0, l.Min.Y, x1, l.Max.Y), d.c(hdDrawerBg))
	}
	if x1-x0 < hdCellLeast*len(cells) || len(cells) == 0 {
		line := d.c(hdDim)
		if chosen {
			line = d.c(hdFg)
		}
		if p.Error != "" {
			line = d.c(hdErr)
		}
		d.cellBox(x0, x1, line)
		d.cellText(x0, x1, x1-x0, p.Address, hdNum12, d.cellInk(chosen, p.Error != ""))
	} else {
		for i := range cells {
			d.cell(&cells[i], chosen)
		}
	}
	if chosen {
		w := d.window()
		d.bracket(d.fr.TimeX(p.Part[0], w)-3, 1)
		d.bracket(d.fr.TimeX(p.Part[1], w)+3, -1)
	}
}

// cellInk is the colour of a cell's text.
// TRLC-LINKS: REQ-DSO-413
func (d *HD) cellInk(chosen, bad bool) Color {
	switch {
	case bad:
		return d.pal.errCtrl
	case chosen:
		return d.c(hdFg)
	}
	return d.c(hdDim)
}

// cellBox is a cell's ground with the line under it, a pixel free before the
// next one.
// TRLC-LINKS: REQ-DSO-413
func (d *HD) cellBox(x0, x1 int, line Color) {
	y := d.fr.Lane.Min.Y
	if x1-x0 > 3 {
		x1--
	}
	d.rect(image.Rect(x0, y+hdCellTop, x1, y+hdCellFoot-2), d.c(hdCtrl))
	d.rect(image.Rect(x0, y+hdCellFoot-2, x1, y+hdCellFoot), line)
}

// cellText writes s in the middle of a cell, in face f or a smaller one, or
// not at all: a byte is never cut. whole is the width that the cell has where the
// plot's edge does not cut it: it decides the face, so that a byte at the edge is
// as large as its neighbours or is not there.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (d *HD) cellText(x0, x1, whole int, s string, f hdFace, ink Color) {
	const free = 5
	room := max(whole, x1-x0) - free
	for _, g := range [...]hdFace{f, hdNum12, hdNum10} {
		if g > f {
			continue
		}
		if g >= hdWords && !d.figures(g, s) { // the figures' faces have no other letters than units need
			g = hdSans12B
		}
		if d.width(g, s) <= room {
			if room = x1 - x0 - free; d.width(g, s) > room {
				return
			}
			d.mid((x0+x1)/2, d.middle(g, d.fr.Lane.Min.Y+(hdCellTop+hdCellFoot)/2-1), room, g, ink, s)
			return
		}
	}
}

// figures reports whether face f has every rune of s.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (p *hdPen) figures(f hdFace, s string) bool {
	ft := p.font(f)
	for _, r := range s {
		if r != '?' && ft.glyph(r).r != r {
			return false
		}
	}
	return true
}

// cell draws a byte or a bit of a packet. An acknowledged byte has a tick, a
// missing answer a red N.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (d *HD) cell(c *touchui.BusCell, chosen bool) {
	x0, x1, ok := d.across(c.Part, chosen)
	if !ok {
		return
	}
	w := d.window()
	whole := d.fr.TimeX(c.Part[1], w) - d.fr.TimeX(c.Part[0], w) // the cell's own width, on the plot or not
	line, ink, mid := d.c(hdDim), d.cellInk(chosen, false), (x0+x1)/2
	switch c.Kind {
	case touchui.CellData, touchui.CellAddress:
		if chosen {
			line = d.c(hdFg)
		}
		d.cellBox(x0, x1, line)
		d.cellText(x0, x1, whole, c.Text, hdNum18, ink)
	case touchui.CellDirection:
		d.cellBox(x0, x1, line)
		if y := d.fr.Lane.Min.Y + (hdCellTop+hdCellFoot)/2 - 1; d.width(hdSans10, c.Text) <= x1-x0-2 {
			d.mid(mid, d.middle(hdSans10, y), x1-x0-2, hdSans10, d.c(hdDim), c.Text)
		}
	case touchui.CellAck:
		d.cellBox(x0, x1, line)
		if y := d.fr.Lane.Min.Y + (hdCellTop+hdCellFoot)/2; x1-x0 >= 13 {
			hdSeen("tick", mid-5, y-5, 11, 10)
			d.stroke(mid-5, y, mid-2, y+3, ink)
			d.stroke(mid-2, y+3, mid+4, y-4, ink)
		}
	case touchui.CellNoAnswer:
		d.cellBox(x0, x1, d.c(hdErr))
		d.cellText(x0, x1, whole, "N", hdNum18, d.pal.errCtrl)
	case touchui.CellBad:
		d.cellBox(x0, x1, d.c(hdErr))
		d.cellText(x0, x1, whole, c.Text, hdNum18, d.pal.errCtrl)
	}
}

// bracket draws one bracket of the chosen packet at column x, its arms towards
// side; none where the packet goes on beyond the plot.
// TRLC-LINKS: REQ-DSO-413
func (d *HD) bracket(x, side int) {
	p := d.fr.Plot
	if x < p.Min.X-3 || x > p.Max.X+3 {
		return
	}
	y, c := d.fr.Lane.Min.Y+hdBracketY, d.c(hdAccent)
	fillRect(d.sf, x-1, y, 3, hdBracketH, c)
	at := x - 1
	if side < 0 {
		at = x + 2 - hdBracketW
	}
	fillRect(d.sf, at, y, hdBracketW, 3, c)
	fillRect(d.sf, at, y+hdBracketH-3, hdBracketW, 3, c)
	hdSeen("bracket", x-1, y, 3, hdBracketH)
}

// laneEnds says where packets go on that the view does not hold: before its
// first and after its last one.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (d *HD) laneEnds() {
	b, p := &d.v.Bus, d.fr.Plot
	if b.ErrorsOnly {
		return // the list says what is hidden
	}
	const room = 16
	y := d.middle(hdSans12B, d.fr.Lane.Min.Y+(hdCellTop+hdCellFoot)/2)
	w := d.window()
	if r := &b.Rows[0]; r.Num > 1 && hdOnRecord(r.Part) {
		if x := d.fr.TimeX(r.Part[0], w); x-room-6 > p.Min.X && x < p.Max.X {
			d.text(x-room-6, y, room, hdSans12B, d.c(hdDim), "…")
		}
	}
	if r := &b.Rows[len(b.Rows)-1]; r.Num < b.Total && hdOnRecord(r.Part) {
		if x := d.fr.TimeX(r.Part[1], w); x+room+6 < p.Max.X && x > p.Min.X {
			d.text(x+6, y, room, hdSans12B, d.c(hdDim), "…")
		}
	}
}

// ---- the list ----

// The columns of the packets' list. What a bus does not have leaves its column
// to the next.
const (
	hdColTime    = 156 // the time's right edge
	hdColAddress = 172
	hdColRW      = 246
	hdColData    = 306
	hdColMeaning = 560
	hdNumRoom    = 28 // of a packet's number beside the mark of its knob
)

// hdPacketCols are the columns of the packets in the list.
type hdPacketCols struct{ address, rw, data, meaning int } // 0: there is none

// packetCols are the columns that the list needs.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func (d *HD) packetCols() (c hdPacketCols) {
	for i := range d.v.Bus.Rows {
		r := &d.v.Bus.Rows[i]
		if r.Address != "" {
			c.address = hdColAddress
		}
		if r.Direction != "" {
			c.rw = hdColRW
		}
		if r.Meaning[0] != "" || r.Meaning[1] != "" && r.Error == "" {
			c.meaning = hdColMeaning
		}
	}
	if c.data = hdColAddress; c.address+c.rw > 0 {
		c.data = hdColData
	}
	if d.v.State.Drawer { // the drawer stands there
		c.meaning = 0
	}
	return c
}

// packets draws the list of packets: header, rows, the chosen one's keys.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-413
func (d *HD) packets() {
	b := &d.v.Bus
	if len(b.Rows) == 0 && b.Total == 0 {
		d.noPacket()
		return
	}
	first := touchui.ListFirst(&d.fr, d.v)
	total, at := b.Total, first-1
	if len(b.Rows) < b.Total && !b.ErrorsOnly && first > 0 {
		at = b.Rows[first-1].Num - 1
	}
	if b.ErrorsOnly {
		total = len(b.Rows) // those about the chosen one
	}
	d.listGround(total, at)
	c := d.packetCols()
	d.packetHead(&c)
	d.hidden(first)
	if first == 0 {
		return
	}
	for n := first; n <= len(b.Rows); n++ {
		chosen, mark := n == b.Chosen, Color(0)
		switch {
		case b.Rows[n-1].Error != "":
			mark = d.c(hdErr)
		case chosen:
			mark = d.c(hdAccent)
		}
		if touchui.ListRowBox(&d.fr, d.v, n).Empty() {
			break
		}
		if r, ground := d.listRow(n, chosen, mark); !r.Empty() {
			d.packetRow(&b.Rows[n-1], r, &c, chosen, ground)
		}
	}
	for i := range b.Actions {
		d.listKey(touchui.ListKey(&d.fr, d.v, i), &b.Actions[i], d.c(hdFg))
	}
}

// packetHead draws the header: the columns' names, which packet is chosen, how
// many have errors, and the switch that shows only those.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-413
func (d *HD) packetHead(c *hdPacketCols) {
	b, l := &d.v.Bus, d.fr.List
	const f = hdSans10
	dim, y := d.c(hdDim), d.middle(f, l.Min.Y+touchui.ListHeadH/2)
	key := touchui.ErrorsKey(&d.fr, d.v)
	right := key.Min.X - hdListEdge
	at := y
	if b.Cut != "" { // it stands below what it is about
		at -= 8
		d.right(right, at+16, d.width(f, b.Cut), f, dim, b.Cut)
	}
	if b.Errors > 0 {
		s := strconv.AppendInt(d.buf[:0], int64(b.Errors), 10)
		s = append(s, " error"...)
		if b.Errors > 1 {
			s = append(s, 's')
		}
		w := d.width(hdSans10B, bstr(s))
		d.right(right, at, w, hdSans10B, d.c(hdErrText), bstr(s))
		right -= w + 22
	}
	if p := d.chosenPacket(); p != nil {
		s := strconv.AppendInt(append(d.buf[:0], "Packet "...), int64(p.Num), 10)
		s = strconv.AppendInt(append(s, " of "...), int64(b.Total), 10)
		w := d.width(f, bstr(s))
		d.right(right, at, w, f, dim, bstr(s))
		right -= w + 12
	} else {
		s := append(strconv.AppendInt(d.buf[:0], int64(b.Total), 10), " packets"...)
		w := d.width(f, bstr(s))
		d.right(right, at, w, f, dim, bstr(s))
		right -= w + 12
	}
	if b.Cut != "" {
		right = min(right, key.Min.X-hdListEdge-d.width(f, b.Cut)-12)
	}
	name := func(x int, s string) {
		if x > 0 && x+d.width(f, s) <= right {
			d.text(x, y, right-x, f, dim, s)
		}
	}
	if len(b.Rows) > 0 {
		name(l.Min.X+hdListEdge, "#")
		d.right(hdColTime, y, 60, f, dim, "Time")
		if c.address > 0 {
			name(c.address, "Address")
		}
		name(c.rw, "R/W")
		name(c.data, "Data")
		name(c.meaning, "Meaning")
	}
	d.errorsKey(key)
}

// errorsKey is the switch "Errors only".
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func (d *HD) errorsKey(r image.Rectangle) {
	r.Min.Y, r.Max.Y = r.Min.Y+3, r.Max.Y-3
	d.boxed(r, d.c(hdHair))
	x, y := r.Min.X+8, r.Min.Y
	d.text(x, y+15, r.Dx()-12, hdSans10, d.c(hdDim), "Errors only")
	const w, h = 28, 14
	knob, word := x+3, "Off"
	box := image.Rect(x, y+22, x+w, y+22+h)
	if d.v.Bus.ErrorsOnly {
		d.rect(box, d.c(hdChosen))
		knob, word = x+w-14, "On"
		fillRect(d.sf, knob, box.Min.Y+3, 11, h-6, d.c(hdChosenInk))
	} else {
		d.boxed(box, d.c(hdDim))
		fillRect(d.sf, knob, box.Min.Y+3, 11, h-6, d.c(hdDim))
	}
	d.text(x+w+7, d.middle(hdSans10B, box.Min.Y+h/2), r.Max.X-x-w-9, hdSans10B, d.c(hdFg), word)
}

// hidden says how many packets "Errors only" hides: above the rows where the
// list begins there, else in place of the rows.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (d *HD) hidden(first int) {
	b, l := &d.v.Bus, d.fr.List
	n := b.Total - b.Errors
	if !b.ErrorsOnly || n <= 0 {
		return
	}
	y := l.Min.Y + touchui.ListHeadH + touchui.ListRowH(touchui.Bus, false)/2
	if first > 0 && touchui.ListRowBox(&d.fr, d.v, first).Min.Y < y+12 {
		return // more errors than have room: the switch says what is listed
	}
	x := l.Min.X + hdListEdge
	if first == 0 {
		d.text(x, d.middle(hdSans12B, y), l.Dx()-2*hdListEdge, hdSans12B, d.c(hdFg), b.Empty)
		y += 26
	}
	s := append(strconv.AppendInt(d.buf[:0], int64(n), 10), " packets without errors are hidden"...)
	if n == 1 {
		s = append(d.buf[:0], "1 packet without errors is hidden"...)
	}
	d.text(x, d.middle(hdSans12, y), l.Dx()-2*hdListEdge, hdSans12, d.c(hdDim), bstr(s))
}

// packetRow writes a packet in its row.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408, REQ-DSO-413
func (d *HD) packetRow(p *touchui.BusRow, r image.Rectangle, c *hdPacketCols, chosen bool, ground Color) {
	mid, dim := (r.Min.Y+r.Max.Y)/2, d.c(hdDim)
	ink := d.inkOf(&p.At)
	d.packetNumber(p, r, ground)
	t := &p.At
	l := d.look(hdNum12, ink)
	s := d.buf[:0]
	if t.V > 0 && t.Why == "" {
		s = append(s, '+')
	}
	d.valueRight(hdColTime, d.middle(hdNum12, mid), 92, &l, bstr(appendHDValue(s, t, max(t.Digits, 1))))
	bad := p.Error != ""
	if bad {
		ink = d.pal.errCtrl
	}
	if c.address > 0 {
		end := hdColData
		if p.Direction != "" {
			end = hdColRW
		}
		d.bytes(c.address, mid, end-c.address-4, hdNum18, ink, p.Address)
		d.text(hdColRW, d.middle(hdSans10, mid), hdColData-hdColRW-4, hdSans10, dim, p.Direction)
	}
	right := r.Max.X - hdListEdge // where data and meaning end
	if chosen {
		for i := range d.v.Bus.Actions {
			if k := touchui.ListKey(&d.fr, d.v, i); !k.Empty() {
				right = min(right, k.Min.X-10)
			}
		}
	}
	note, data := p.Meaning[1], right
	if c.meaning > 0 && (p.Meaning[0] != "" || !bad) && right-c.meaning >= 60 {
		data = c.meaning - 12
		d.twoLines(c.meaning, mid, right-c.meaning, p.Meaning[0], note)
		note = ""
	}
	if !bad {
		d.bytes(c.data, mid, data-c.data, hdNum18, ink, p.Data)
		return
	}
	d.text(c.data, d.middle(hdSans12B, mid-9), data-c.data, hdSans12B, ink, p.Error)
	switch y := mid + 10; {
	case p.Data != "":
		d.bytes(c.data, y, data-c.data, hdNum12, d.inkOf(&p.At), p.Data)
	default:
		d.words(c.data, d.middle(hdSans10, y), data-c.data, hdSans10, dim, note)
	}
}

// packetNumber writes a packet's number, and the mark of the knob that goes
// through the list: beside it, or below a number that is long.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408, REQ-DSO-413
func (d *HD) packetNumber(p *touchui.BusRow, r image.Rectangle, ground Color) {
	s := d.buf[:0]
	if p.Num < 10 {
		s = append(s, '0')
	}
	s = strconv.AppendInt(s, int64(p.Num), 10)
	x, y, f := r.Min.X+hdListEdge, (r.Min.Y+r.Max.Y)/2, hdNum12
	w := d.width(f, bstr(s))
	if w > hdNumRoom && d.v.Knobs.Of(p.At.ID) != touchui.NoKnob {
		d.knobOf(p.At.ID, x+hdKnobR, y+14, ground)
		y -= 12
	} else {
		d.knobOf(p.At.ID, 52, y, ground)
	}
	if w > 52 {
		f = hdNum10
	}
	d.text(x, d.middle(f, y), 58, f, d.c(hdDim), bstr(s))
}

// twoLines writes a name over what is said of it, or the one of them there is.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func (d *HD) twoLines(x, y, room int, name, says string) {
	switch {
	case name == "":
		d.words(x, d.middle(hdSans10, y), room, hdSans10, d.c(hdFg), says)
	case says == "":
		d.words(x, d.middle(hdSans10, y), room, hdSans10, d.c(hdDim), name)
	default:
		d.words(x, d.middle(hdSans10, y-9), room, hdSans10, d.c(hdDim), name)
		d.words(x, d.middle(hdSans10, y+9), room, hdSans10, d.c(hdFg), says)
	}
}

// bytes writes a packet's bytes about row y, in face f or a smaller one where
// they fit so, else as many whole ones as there is room for.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-413
func (d *HD) bytes(x, y, room int, f hdFace, ink Color, s string) {
	if s == "" {
		return
	}
	small := min(f, hdNum14)
	if !d.figures(f, s) { // letters, as they were sent
		f, small = hdSans12B, hdSans10B
	}
	if d.width(f, s) > room {
		f = small
	}
	d.words(x, d.middle(f, y), room, f, ink, s)
}

// noPacket is the list before its first packet: what is missing and what helps.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-413
func (d *HD) noPacket() {
	b, l := &d.v.Bus, d.fr.List
	x, y := l.Min.X+40, l.Min.Y+59
	room := l.Max.X - x - hdListEdge
	title, one, two := b.Empty, "Auto-detect listens to the channels that are on", "and finds protocol, lines, speed and threshold."
	if b.Protocol != "" {
		title = bstr(append(append(d.buf[:0], b.Protocol...), " is set up, no packet yet"...))
		one, two = b.Empty, ""
		if strings.HasPrefix(b.Empty, "No") { // else it says what to set
			two = "If none comes, check the lines."
		}
	}
	d.text(x, y, room, hdSans14B, d.c(hdFg), title)
	key := touchui.ListKey(&d.fr, d.v, 0)
	if key.Empty() || key.Min.Y > y+62 { // in a low list the key is what helps
		d.text(x, y+30, room, hdSans12, d.c(hdDim), one)
		d.text(x, y+54, room, hdSans12, d.c(hdDim), two)
	}
	if key.Empty() || len(b.Actions) == 0 {
		return
	}
	d.listKey(key, &b.Actions[0], d.c(hdFg))
	beside := b.Actions[0].Off
	if beside == "" && b.Protocol == "" && d.isOpen("bus") {
		beside = "or choose a protocol at the right"
	}
	d.text(key.Max.X+20, d.middle(hdSans12, (key.Min.Y+key.Max.Y)/2), l.Max.X-key.Max.X-34, hdSans12, d.c(hdDim), beside)
}
