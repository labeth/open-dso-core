// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// laneH is the decode lane's blocks' height.
const laneH = 20

// laneByteW is the narrowest a byte's block is drawn with its text: with any
// narrower in view the lane shows one block a packet.
const laneByteW = 16

// lane is the decode lane of one picture.
type lane struct {
	sf     Canvas
	w, top int
	left   float64 // the sample at the plot's left end
	perCol float64 // samples a column
	spans  []decode.Span
	encl   []bool
	marks  []wsview.PacketMark
	sel    int // the selected packet's mark (-1 none)
}

// x is sample s's column.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) x(s int) int { return int((float64(s) - l.left) / l.perCol) }

// drawShellDecode is the decode lane under the trace (design-system.md): each
// decoded unit a block across its span with its text, the selected packet's
// lit, a fault in the danger colour, the matches ticked above. Where a byte
// has no room for its text the lane shows the packets instead, each with its
// list number and as many of its bytes as fit.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func drawShellDecode(sf Canvas, p plotArea, f *sample.Frame, hud HUD, win int, xc, posFrac float64) {
	if hud.DecProto == 0 || f == nil {
		return
	}
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	res := decodeWindow(f, hud, xc-float64(win)*posFrac, win)
	top := p.m.decodeStripTop() + 8
	if !res.OK {
		name := protoNames[hud.DecProto%len(protoNames)]
		UIText(sf, 8, textY(fSans, top, laneH), fitText(name+": "+res.Error, p.w-16, fSans), cDangerFg, fSans)
		return
	}
	l := lane{sf: sf, w: p.w, top: top, left: xc - float64(win)*posFrac, perCol: float64(win) / float64(p.w), spans: res.Spans, encl: enclosingSpans(res.Spans), sel: -1}
	if b := hud.UI.Bus; b != nil {
		l.marks = b.Marks
		for i := range l.marks {
			if l.marks[i].Sel {
				l.sel = i
			}
		}
	}
	if l.dense() {
		l.drawPackets()
	} else {
		l.drawUnits()
	}
	for i := range l.marks {
		if m := &l.marks[i]; m.Match {
			if x := l.x(m.I0); x >= 0 && x < p.w {
				fillTri(sf, max(x, 3), top-6, 3, cTrig)
			}
		}
	}
}

// drawn reports whether span i is a unit in view, and its columns.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) drawn(i int) (x0, x1 int, ok bool) {
	s := &l.spans[i]
	if l.encl[i] || s.Kind == "gap" {
		return 0, 0, false
	}
	x0, x1 = l.x(s.I0), l.x(s.I1)
	return x0, x1, x1 >= 0 && x0 < l.w
}

// dense: a byte wholly in view has no room for its text.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) dense() bool {
	for i := range l.spans {
		if l.spans[i].Kind != "data" {
			continue
		}
		if x0, x1, ok := l.drawn(i); ok && x0 >= 0 && x1 < l.w && x1-x0 < laneByteW {
			return true
		}
	}
	return false
}

// drawUnits draws a block for each unit in view.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) drawUnits() {
	var faults decode.Faults
	for i := range l.spans {
		s := &l.spans[i]
		fault := faults.Of(s)
		x0, x1, ok := l.drawn(i)
		if !ok {
			continue
		}
		x0, x1 = max(x0+1, 0), min(x1-1, l.w-1)
		x1 = max(x1, x0+1)
		sel := l.sel >= 0 && s.I0 >= l.marks[l.sel].I0 && s.I1 <= l.marks[l.sel].I1
		fg, inks := cPillFg, &pillInks
		if sel {
			fg, inks = cPillSelFg, &pillSelInks
		}
		switch {
		case fault:
			fg = inks[0]
		case s.Kind == "start" || s.Kind == "stop" || s.Kind == "ack":
			fg = inks[1]
		case s.Kind == "addr" || s.Kind == "rw":
			fg = inks[2]
		}
		l.block(x0, x1, sel, fault)
		if s.Text != "" && UIWidth(s.Text, fMono)+4 <= x1-x0+1 {
			UITextMid(l.sf, (x0+x1+1)/2, textY(fMono, l.top, laneH), s.Text, fg, fMono)
		}
	}
}

// block fills columns x0..x1 of the lane with an edge that tells it from the
// plot; one too narrow for an edge is the edge's colour.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-322
func (l *lane) block(x0, x1 int, sel, fault bool) {
	bg, edge := cPill, cPillEdge
	if sel {
		bg, edge = cPillSel, cPillSelEdge
	}
	if fault {
		edge = cDangerFg
	}
	if x1-x0 < 4 {
		fillRect(l.sf, x0, l.top, x1-x0+1, laneH, edge)
		return
	}
	fillRect(l.sf, x0, l.top, x1-x0+1, laneH, bg)
	strokeRect(l.sf, x0, l.top, x1-x0+1, laneH, edge)
}

// packetRun is one packet's stretch of the lane while its units are gone
// through: its samples, its mark (-1 none) and its text so far.
type packetRun struct {
	i0, i1, mark int
	bad, full    bool
	units        int       // written
	text         [112]byte // in the picture's own memory
	n            int       // its bytes
}

// str is the text so far, until the next change of it.
// TRLC-LINKS: REQ-DSO-214
func (r *packetRun) str() string { return bstr(r.text[:r.n]) }

// add appends t to the text, as far as it has room.
// TRLC-LINKS: REQ-DSO-214
func (r *packetRun) add(t string) { r.n += copy(r.text[r.n:], t) }

// drawPackets draws a block for each packet in view: the workspace's own,
// or without its list the units that follow each other without a pause. Its
// packets are the list's, and as good or faulty as there.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) drawPackets() {
	run := packetRun{mark: -1}
	open, at := false, -1
	var faults decode.Faults
	for i := range l.spans {
		s := &l.spans[i]
		fault := faults.Of(s)
		if l.encl[i] || s.Kind == "gap" {
			continue
		}
		mark := at
		for mark+1 < len(l.marks) && l.marks[mark+1].I0 <= s.I0 {
			mark++
		}
		apart := len(l.marks) == 0 && s.I0-run.i1 > s.I1-s.I0
		if !open || mark != at || apart {
			if open {
				l.drawPacket(&run)
			}
			run = packetRun{i0: s.I0, i1: s.I1, mark: mark}
			l.openPacket(&run, i)
			open, at = true, mark
		}
		run.i1 = max(run.i1, s.I1)
		if fault && (mark < 0 || s.I0 > l.marks[mark].I1) { // in none of the list's packets
			run.bad = true
		}
		l.addUnit(&run, s, fault)
	}
	if open {
		l.drawPacket(&run)
	}
}

// openPacket gives run, the packet that opens with span i, its end and what the
// list's mark says of it.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) openPacket(run *packetRun, i int) {
	if len(l.marks) == 0 {
		run.i1 = l.packetEnd(i)
	}
	if run.mark < 0 {
		return
	}
	m := &l.marks[run.mark]
	if m.Num > 0 {
		run.n = len(appendNum2(run.text[:0], m.Num))
	}
	run.i1, run.bad = max(run.i1, m.I1), m.Bad || m.Err
}

// packetEnd is where the packet that opens with span i ends, of a lane without
// the workspace's list: its units follow each other without a pause.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) packetEnd(i int) int {
	end := l.spans[i].I1
	for k := i + 1; k < len(l.spans); k++ {
		s := &l.spans[k]
		if l.encl[k] || s.Kind == "gap" {
			continue
		}
		if s.I0-end > s.I1-s.I0 {
			break
		}
		end = max(end, s.I1)
	}
	return end
}

// addUnit writes unit s after run's text while the packet's block has room, one
// read wrong as the list writes it.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) addUnit(run *packetRun, s *decode.Span, fault bool) {
	t := s.Text
	switch {
	case fault && s.Kind != "nak":
		t = "ER"
	case s.Kind != "data" && s.Kind != "addr":
		return
	}
	if run.full || t == "" {
		return
	}
	sep := " "
	if run.units == 0 {
		if sep = " · "; run.n == 0 {
			sep = ""
		}
	}
	x0, x1 := max(l.x(run.i0), 0), min(l.x(run.i1), l.w-1)
	room := x1 - x0 - 8 - UIWidth("…", fMono)
	if run.n+len(sep)+len(t)+len("…") > len(run.text) || UIWidth(run.str(), fMono)+UIWidth(sep, fMono)+UIWidth(t, fMono) > room {
		if run.full = true; run.units > 0 {
			run.add("…")
		}
		return
	}
	run.add(sep)
	run.add(t)
	run.units++
}

// drawPacket draws run's block and its text when it fits.
// TRLC-LINKS: REQ-DSO-214
func (l *lane) drawPacket(run *packetRun) {
	x0, x1 := l.x(run.i0), l.x(run.i1)
	if x1 < 0 || x0 >= l.w {
		return
	}
	x0, x1 = max(x0, 0), min(max(x1-1, x0), l.w-1)
	sel := run.mark >= 0 && run.mark == l.sel
	l.block(x0, x1, sel, run.bad)
	fg, inks := cPillFg, &pillInks
	if sel {
		fg, inks = cPillSelFg, &pillSelInks
	}
	if run.bad {
		fg = inks[0]
	}
	if s := run.str(); s != "" && UIWidth(s, fMono) <= x1-x0-5 {
		UITextMid(l.sf, (x0+x1+1)/2, textY(fMono, l.top, laneH), s, fg, fMono)
	}
}

// The lane's colours: the blocks' grounds and edges, the bytes on them, and a
// fault, a framing bit and an address on either.
var (
	cPill, cPillSel, cPillFg, cPillSelFg Color
	cPillEdge, cPillSelEdge              Color
	pillInks, pillSelInks                [3]Color
)

// pillFloor is the contrast an ink on a block keeps, and the selected
// packet's edge on the plot; pillEdgeFloor the other blocks' edges'.
const pillFloor, pillEdgeFloor = 4.5, 3

// pillColours are the decode lane's colours in the skin shown (setSkin).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func pillColours() {
	cPill, cPillSel, cPillFg, cPillSelFg = tok("pill"), tok("pill-sel"), tok("pill-fg"), tok("pill-sel-fg")
	cPillEdge = towards(cPill, cPillFg, cPlot, pillEdgeFloor)
	cPillSelEdge = towards(cPillSel, cPillSelFg, cPlot, pillFloor)
	for i, c := range [3]Color{cDangerFg, cRun, cFg} {
		pillInks[i] = towards(c, cPillFg, cPill, pillFloor)
		pillSelInks[i] = towards(c, cPillSelFg, cPillSel, pillFloor)
	}
}

// towards is c mixed into ink only as far as it takes to stand on ground at
// contrast floor.
// TRLC-LINKS: REQ-DSO-322
func towards(c, ink, ground Color, floor float64) Color {
	d := c
	for k := uint32(1); k <= 15 && contrast(d, ground) < floor; k++ {
		d = blend(c, ink, k)
	}
	return d
}
