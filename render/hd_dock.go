// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"strings"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The dock: a cell for each channel, the result beside them, Tools. Which
// layout a cell has is Frame.Wide's; the place and the size of everything in
// it follow from the cell and from which measurement stands there, never from
// a value.

// The dock's rows and columns, from a cell's upper left corner.
const (
	hdDockRow1   = 28                // the upper text line's baseline: scale, first reading
	hdDockRow2   = 62                // the lower one's
	hdDockEdge   = 6                 // the channel's colour at the left
	hdDockNumber = 22                // the middle of the channel's number, both ways
	hdDockScale  = 40                // where scale, coupling and probe begin
	hdDockSplit  = touchui.DockSplit // between settings and readings
)

// dock draws the row at the screen's foot.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func (d *HD) dock() {
	r := d.fr.Dock
	hline(d.sf, r.Min.X, r.Max.X-1, r.Min.Y, d.c(hdHair))
	for ch := range hdNumbers {
		switch c := d.fr.Cells[ch]; {
		case !d.v.State.On[ch]:
			d.offCell(ch, c)
		case d.fr.Wide:
			d.wideCell(ch, c)
		default:
			d.narrowCell(ch, c)
		}
		d.hairline(d.fr.Cells[ch].Max.X-1, r)
	}
	if c := d.fr.Cells[touchui.CellExtra]; !c.Empty() {
		d.extraCell(c)
		d.hairline(c.Max.X-1, r)
	}
	d.toolsKey(d.fr.Cells[touchui.CellTools])
}

// isOpen reports whether that drawer is open.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) isOpen(id string) bool { return d.v.State.Drawer && d.v.Drawer.ID == id }

// offCell is a channel that is off: it stays in its place and says how it
// comes back.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func (d *HD) offCell(ch int, r image.Rectangle) {
	x, y := r.Min.X, r.Min.Y
	fillRect(d.sf, x, y+1, hdDockEdge, r.Dy()-1, d.offEdge(ch))
	d.mid(x+hdDockNumber, d.middle(hdSans14B, y+hdDockNumber), 27, hdSans14B, d.chc(hdChOff, ch), hdNumbers[ch])
	if r.Dx() < 200 {
		d.mid((x+hdDockEdge+r.Max.X)/2, y+57, r.Dx()-hdDockEdge-4, hdSans10, d.c(hdOffInk), "Off")
		return
	}
	d.text(x+42, d.middle(hdSans12, y+hdDockNumber), r.Dx()-46, hdSans12, d.c(hdOffInk), "Off")
	d.text(x+42, y+57, r.Dx()-46, hdSans10, d.c(hdDim), "Tap to switch on")
}

// channelHead draws what both layouts begin with: the edge, the number and the
// scale. The selected channel's number stands on its colour in a box with a cut
// corner. It returns the ground of the cell's left part.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func (d *HD) channelHead(ch int, settings image.Rectangle) Color {
	x, y := settings.Min.X, settings.Min.Y
	ground := d.c(hdDock)
	fillRect(d.sf, x, y+1, hdDockEdge, d.fr.Dock.Dy()-1, d.chc(hdCh, ch))
	if d.isOpen(touchui.TargetsDock[ch]) {
		ground = d.c(hdCtrl)
		d.rect(image.Rect(x+hdDockEdge, y+1, settings.Max.X, settings.Max.Y), ground)
	}
	ink := d.chc(hdChText, ch)
	if ch == d.v.Selected {
		d.cutBox(x+9, y+9, 27, 27, 6, d.chc(hdCh, ch))
		ink = d.chc(hdChInk, ch)
	}
	d.mid(x+hdDockNumber, d.middle(hdSans14B, y+hdDockNumber), 27, hdSans14B, ink, hdNumbers[ch])
	if d.v.Channels[ch].Invert {
		d.inverted(x+hdDockNumber, y+11, ink)
	}
	if s := &d.v.Channels[ch].Scale; s.ID != "" {
		l := d.look(hdNum14, d.c(hdFg))
		const room = hdDockSplit - hdDockScale - 3
		d.value(x+hdDockScale, y+hdDockRow1, room, &l, d.setting(s, room, &l))
	}
	return ground
}

// inverted draws the bar over the number of a channel that is inverted, about
// column x.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) inverted(x, y int, ink Color) {
	fillRect(d.sf, x-6, y, 12, 2, ink)
	hdSeen("invert", x-6, y, 12, 2)
}

// opens draws the small arrow of the selected channel's cell: a second tap
// opens its drawer.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) opens(ch, x, y int) {
	if ch == d.v.Selected && !d.isOpen(touchui.TargetsDock[ch]) {
		d.chevron(x, y, 4, hdRight, d.c(hdDim))
	}
}

// wideCell is a channel's cell with two readings: its settings at the left,
// what is measured at the right.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408, REQ-DSO-410
func (d *HD) wideCell(ch int, r image.Rectangle) {
	k, x, y := &d.v.Channels[ch], r.Min.X, r.Min.Y
	split := x + hdDockSplit
	ground := d.channelHead(ch, image.Rect(x, y, split, r.Max.Y))
	if ch == d.v.Selected {
		d.knobOf(k.Scale.ID, x+hdDockNumber, y+52, ground)
	}
	d.opens(ch, split-5, y+9)
	if word := k.Alarm(); word != "" {
		d.oneLine(x+hdDockScale, y+54, hdDockSplit-hdDockScale-3, hdSans12B, d.c(hdErrText), word)
	} else {
		at := d.coupling(x+hdDockScale, y+54, k.Coupling, d.c(hdDim))
		b, room := append(d.buf[:0], k.Probe...), split-3-at-4
		if k.Limit != "" {
			if b = append(append(b, ' '), k.Limit...); d.width(hdSans10, bstr(b)) > room { // the drawer has it
				b = b[:len(k.Probe)]
			}
		}
		d.text(at+4, y+59, room, hdSans10, d.c(hdDim), bstr(b))
	}
	if d.isOpen(touchui.TargetsReadings[ch]) {
		d.rect(image.Rect(split+1, y+1, r.Max.X-1, r.Max.Y), d.c(hdCtrl))
	}
	vline(d.sf, split, y+12, r.Max.Y-13, d.c(hdHair))
	right, room := r.Max.X-5, r.Dx()-hdDockSplit-7
	d.firstReading(&k.Readings[0], k.Alarm(), right, y, room)
	d.secondReading(&k.Readings[1], right, y+hdDockRow2, room)
}

// firstReading draws a channel's first reading, and below it a word where one
// is needed: why there is no value, or what is measured when the unit alone
// does not tell. The cell's alarm, which is that reason, is not said twice.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) firstReading(v *touchui.Value, alarm string, right, y, room int) {
	if v.ID == "" {
		return
	}
	l := d.look(hdNum18, d.inkOf(v))
	d.valueRight(right, y+hdDockRow1, room, &l, d.reading(v, room, &l))
	word := hdShortName(v.ID)
	if v.Why != "" {
		word = hdShortWhy(v.Why)
	}
	if alarm != "" && strings.EqualFold(word, alarm) {
		return
	}
	if w := d.width(hdSans10, word); w > 0 && w-closer(len(word), w) <= room {
		d.right(right, y+44, room, hdSans10, d.c(hdDim), word)
	}
}

// secondReading draws a channel's second reading with its name behind it. A
// long name leaves room for smaller figures only, whatever the value is.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) secondReading(v *touchui.Value, right, y, room int) {
	if v.ID == "" {
		return
	}
	const gap = 5
	name, num := hdShortName(v.ID), hdNum14
	n := d.width(hdSans10, name)
	if name != "" {
		n += gap
	}
	if n > hdNameRoom {
		num = hdNum12
	}
	l := d.look(num, d.inkOf(v))
	d.valueRight(right-n, y, room-n, &l, d.reading(v, room-n, &l))
	d.right(right, y, n, hdSans10, d.c(hdDim), name)
}

// hdNameRoom is what a name behind the second reading may take before its
// figures are the smaller ones: "pp" fits.
const hdNameRoom = 26

// narrowCell is a channel's cell with one reading: four channels and a result
// share the dock.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408, REQ-DSO-410
func (d *HD) narrowCell(ch int, r image.Rectangle) {
	k, x, y := &d.v.Channels[ch], r.Min.X, r.Min.Y
	ground := d.channelHead(ch, image.Rect(x, y, r.Max.X-1, y+38))
	if ch == d.v.Selected { // where it is in a wide cell
		d.knobOf(k.Scale.ID, x+hdDockNumber, y+52, ground)
	}
	d.opens(ch, r.Max.X-9, y+9)
	const right, name = 7, 48
	first := &k.Readings[0]
	room := r.Dx() - right - hdDockScale - name
	switch {
	case k.Alarm() != "":
		d.oneLine(x+hdDockScale, y+hdDockRow2-6, name, hdSans10B, d.c(hdErrText), k.Alarm())
	case first.ID != "":
		d.oneLine(x+hdDockScale, y+hdDockRow2-6, name, hdSans10, d.c(hdDim), hdShortName(first.ID))
	}
	if first.ID != "" {
		f := hdNum18 // as many figures as the wide cell has, in smaller ones if need be: the cell decides, not the value
		for f > hdNum14 && d.width(f, "−8.888")+hdUnitGap+d.width(hdSans10, "MHz") > room {
			f--
		}
		l := d.look(f, d.inkOf(first))
		d.valueRight(r.Max.X-right, y+hdDockRow2, room, &l, d.reading(first, room, &l))
	}
}

// coupling draws a coupling's sign from (x, y): a line over dashes for DC, a
// wave for AC, the earth's three lines for GND. It returns the column after it.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) coupling(x, y int, word string, c Color) int {
	const w = 16
	switch word {
	case "AC":
		for i, up := range [w]int{0, 1, 3, 3, 4, 3, 2, 1, -1, -2, -3, -4, -3, -3, -1, 0} {
			fillRect(d.sf, x+i, y-1-up, 1, 2, c)
		}
	case "GND":
		fillRect(d.sf, x+7, y-6, 2, 5, c)
		for i := range 3 {
			fillRect(d.sf, x+3*i, y-1+3*i, w-6*i, 2, c)
		}
	case "DC":
		fillRect(d.sf, x, y-4, w, 2, c)
		for i := range 3 {
			fillRect(d.sf, x+6*i, y+2, 4, 2, c)
		}
	default: // one the design has no sign for
		return d.text(x, y+5, 32, hdSans10, c, word)
	}
	hdSeen("coupling", x, y-6, w, 13)
	return x + w
}

// toolsKey draws Tools, in its corner in every state.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) toolsKey(r image.Rectangle) {
	ink := d.c(hdFg)
	if d.isOpen(touchui.TargetTools) {
		d.cutBox(r.Min.X, r.Min.Y+1, r.Dx(), r.Dy()-1, 9, d.c(hdChosen))
		ink = d.c(hdChosenInk)
	}
	d.icon("tools", r.Min.X+37, r.Min.Y+14, ink)
	d.mid((r.Min.X+r.Max.X)/2, r.Min.Y+58, r.Dx()-6, hdSans12B, ink, "Tools")
}

// ---- the result beside the channels ----

// hdColumn is how far apart the extra cell's further values stand.
const hdColumn = 118

// hdBusColumn is the same for a bus, whose further values are counts: beside
// its rate both stand next to two channels too.
const hdBusColumn = 96

// extraCell draws the one result: badge and title, the first value large, and
// what more there is in columns from the right. In a small cell the second
// value stands beside the title, if it can say there what it is.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408, REQ-DSO-410
func (d *HD) extraCell(r image.Rectangle) {
	e := &d.v.Extra
	x, right := r.Min.X+12, r.Max.X-10
	if e.ID == "cursors" {
		d.cursorsCell(x, right, r.Min.Y)
		return
	}
	at := x
	if e.Badge != "" {
		ink := d.c(hdBadgeInk)
		if ch, ok := hdChannelToken(e.Colour); ok {
			ink = d.chc(hdChInk, ch)
		}
		at = d.chip(at, r.Min.Y+hdDockNumber, e.Badge, hdToken(d.v.Skin, e.Colour), ink) + 7
	}
	if e.Word != "" {
		d.verdict(r, at)
		return
	}
	const first = 124 // what the large value takes at the most
	free := right - x - first
	column, more := hdColumn, 0
	if e.ID == "bus" {
		column = hdBusColumn
	}
	for i := 1; i < len(e.Values); i++ {
		if e.Values[i].Value.ID != "" && (more+1)*column <= free {
			more++
		}
	}
	top, below := right, right // where title and first value end
	if more > 0 {
		d.columns(right, r.Min.Y, e.Values[1:1+more], column, hdNum14)
		top, below = right-more*column, right-more*column
	} else if e.Values[1].Value.ID != "" {
		top = d.beside(at, right, r.Min.Y)
	}
	if e.Badge == "" || top == right || at+d.width(hdSans12B, e.Title) <= top { // else the badge names it: no title is cut for a value
		d.extraTitle(at, r.Min.Y, top)
	}
	d.extraFirst(x, r.Min.Y+hdDockRow2, below)
}

// cursorsCell draws the cursors' cell: where A and B stand, each with its letter,
// and below them how far B is from A: in volts with the channel whose volts they
// are, in time with 1/Δ, which has a line of its own where the cell is narrow.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func (d *HD) cursorsCell(x, right, y int) {
	v := d.v.Extra.Values
	const letter = 13 // a letter's column
	const rate = "1/Δ"
	half := (right - x) / 2
	rows := [3]int{y + hdDockNumber + 6, y + hdDockRow2, 0}
	label := d.width(hdSans10, rate) + 6
	beside := label + d.numberRoom(hdNum12)
	if v[1].Value.ID != "" && right-x < beside+d.width(hdSans12B, "Δ")+4+d.numberRoom(hdNum14)+8 {
		rows = [3]int{y + 20, y + 42, y + 63}
	}
	place := d.faceFor(half-letter-2, hdNum12)
	for k := range 2 {
		at := x + k*half
		d.text(at, rows[0], letter, hdSans12B, d.c(hdFg), v[2+k].Label)
		l := d.look(place, d.inkOf(&v[2+k].Value))
		room := half - letter - 2
		d.value(at+letter, rows[0], room, &l, d.setting(&v[2+k].Value, room, &l))
	}
	at := d.text(x, rows[1], right-x, hdSans12B, d.c(hdFg), "Δ") + 4
	end := right
	if ch, ok := hdChannelToken(d.v.Extra.Colour); ok { // whose volts
		end -= 26
		d.chip(end+4, rows[1]-7, hdNumbers[ch], d.chc(hdCh, ch), d.chc(hdChInk, ch))
	}
	if v[1].Value.ID != "" {
		l := d.look(hdNum12, d.inkOf(&v[1].Value))
		if rows[2] != 0 {
			d.text(x, rows[2], label, hdSans10, d.c(hdDim), rate)
			d.value(x+label, rows[2], right-x-label, &l, d.setting(&v[1].Value, right-x-label, &l))
		} else {
			room := beside - label
			d.valueRight(right, rows[1], room, &l, d.setting(&v[1].Value, room, &l))
			d.right(right-room, rows[1], label, hdSans10, d.c(hdDim), rate)
			end -= beside + 4
		}
	}
	most := hdNum18
	if rows[2] != 0 {
		most = hdNum14
	}
	l := d.look(d.faceFor(end-at, most), d.inkOf(&v[0].Value))
	d.value(at, rows[1], end-at, &l, d.setting(&v[0].Value, end-at, &l))
}

// numberRoom is what any value of three figures takes in face f.
// TRLC-LINKS: REQ-DSO-410
func (d *HD) numberRoom(f hdFace) int {
	return d.width(f, "−88.8") + hdUnitGap + d.width(hdSans10, "MHz")
}

// faceFor is the largest face, most at the most, in which any three figures
// have room: the size is the cell's, not the reading's.
// TRLC-LINKS: REQ-DSO-410
func (d *HD) faceFor(room int, most hdFace) hdFace {
	for most > hdNum10 && d.numberRoom(most) > room {
		most--
	}
	return most
}

// extraTitle draws the extra cell's title up to column right, and the mark of
// Adjust when that knob turns its value.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (d *HD) extraTitle(x, y, right int) {
	e := &d.v.Extra
	id := e.Values[0].Value.ID
	knob := id != "" && d.v.Knobs.Of(id) != touchui.NoKnob && right-x > 80
	if knob {
		right -= 2*hdKnobR + 8
	}
	name := e.Title
	if e.ID == "mask" && d.width(hdSans12B, name) > right-x {
		name = "Mask" // its word below says that it is the test
	}
	end := d.text(x, y+hdDockNumber+6, right-x, hdSans12B, d.c(hdFg), name)
	if knob {
		d.knobOf(id, end+14, y+hdDockNumber, d.c(hdDock))
	}
}

// extraFirst draws the extra cell's first value and its label.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) extraFirst(x, y, right int) {
	e := &d.v.Extra.Values[0]
	if e.Value.ID == "" {
		return
	}
	l := d.look(hdNum18, d.inkOf(&e.Value))
	room := min(right-x, 116)
	x = d.value(x, y, room, &l, d.reading(&e.Value, room, &l)) + 6
	label := hdShortLabel(e.Label)
	if w := d.width(hdSans10, label); w > 0 && x+w <= right {
		d.text(x, y, right-x, hdSans10, d.c(hdDim), label)
	}
}

// columns draws values in face num below their labels, w pixels apart, the
// last ending before column right.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) columns(right, y int, values []touchui.Labelled, w int, num hdFace) {
	for i := len(values) - 1; i >= 0; i-- {
		e := &values[i]
		if e.Value.ID == "" {
			right -= w
			continue
		}
		d.right(right, y+hdDockNumber+5, w-8, hdSans10, d.c(hdDim), hdLabelOf(e))
		l := d.look(num, d.inkOf(&e.Value))
		d.valueRight(right, y+hdDockRow2-2, w-8, &l, d.reading(&e.Value, w-8, &l))
		right -= w
	}
}

// hdLabelOf is a further value's label; a level and a frequency without one
// are told by their units, the rest by what they are.
// TRLC-LINKS: REQ-DSO-403
func hdLabelOf(e *touchui.Labelled) string {
	if e.Label == "" && e.Value.Unit == "dBV" {
		return "Level"
	}
	return e.Label
}

// beside draws the second value at the right of the title, which begins at
// column x, if there is room for it: with its label, or without where its unit
// is another than the first one's and so tells what it is. It returns where
// the title has to end.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) beside(x, right, y int) int {
	v := d.v.Extra.Values
	const least, gap = 46, 6 // a title's room, and the space after it
	l := d.look(hdNum12, d.inkOf(&v[1].Value))
	y += hdDockNumber + 6
	const most = 80 // the widest value: figures do not decide what is shown
	label := hdLabelOf(&v[1])
	w := d.width(hdSans10, label)
	switch free := right - x - least - gap; {
	case label != "" && w+gap+most <= free:
	case v[1].Value.Unit != v[0].Value.Unit && most <= free+4:
		w = 0
	default:
		return right
	}
	d.valueRight(right, y, most, &l, d.reading(&v[1].Value, most, &l))
	if w > 0 {
		d.right(right-most-gap, y, w, hdSans10, d.c(hdDim), label)
		return right - most - 2*gap - w
	}
	return right - most
}

// verdict draws a result that is a word, "Passing", with its counts in
// columns: all that fit, else the one that the word is about.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) verdict(r image.Rectangle, at int) {
	e := &d.v.Extra
	x, right := r.Min.X+12, r.Max.X-10
	if e.Note[0] != "" { // no verdict: why stands where the counts would
		d.text(at, r.Min.Y+hdDockNumber+6, right-at, hdSans12B, d.c(hdFg), e.Word)
		ink := d.c(hdErrText)
		if e.Values[0].Value.ID == "" { // there is no test: that is no fault
			ink = d.c(hdDim)
		}
		d.text(x, r.Min.Y+45, right-x, hdSans10B, ink, e.Note[0])
		d.text(x, r.Min.Y+62, right-x, hdSans10, d.c(hdDim), e.Note[1])
		return
	}
	const word, small = 84, 74
	n := 0
	for i := range e.Values {
		if e.Values[i].Value.ID != "" {
			n = i + 1
		}
	}
	free := right - x - word
	if n > 2 && n*hdColumn > free && e.Values[0].Value.V+e.Values[1].Value.V > 0 {
		n = 2 // what was skipped leaves first: both counts stay when captures were tested
	}
	end := right
	switch {
	case n > 0 && n*hdColumn <= free:
		d.columns(right, r.Min.Y, e.Values[:n], hdColumn, hdNum14)
		end = right - n*hdColumn
	case n > 0 && small <= free:
		i := 0 // the failures, or of a test that passes the passes
		if !e.Bad && n > 1 {
			i = 1
		}
		if n > 2 && e.Values[0].Value.V == 0 && e.Values[1].Value.V == 0 {
			i = 2 // all were skipped: that is the news
		}
		d.columns(right, r.Min.Y, e.Values[i:i+1], small, hdNum12)
		end = right - small
	}
	d.extraTitle(at, r.Min.Y, end)
	ink := d.c(hdFg)
	if e.Bad {
		ink = d.c(hdErrText)
	}
	d.text(x, r.Min.Y+hdDockRow2-1, end-x, hdSans14B, ink, e.Word)
}

// hdChannelToken is the channel whose colour token is name.
// TRLC-LINKS: REQ-DSO-403
func hdChannelToken(name string) (ch int, ok bool) {
	if len(name) == 2 && name[0] == 'c' && name[1] >= '1' && name[1] <= '4' {
		return int(name[1] - '1'), true
	}
	return 0, false
}

// ---- names ----

// hdShortNames are the measurements' names behind a value in the dock, where
// the whole name has no room, by the end of a reading's id. A frequency is
// told by its unit.
var hdShortNames = map[string]string{
	"freq": "", "pkpk": "pp", "period": "period", "duty": "duty", "rise": "rise", hdFall: hdFall, "pwid": "high", "nwid": "low",
	hdAmpl: hdAmpl, "max": "max", "min": "min", "top": "top", "base": "base", "mean": "mean", "rms": "rms", "acrms": "AC rms",
	"ovsh": "over", "prsh": "pre",
}

// hdShortName is the name behind the reading with that id. One that is not
// known here shows its id's end: it is never without a name.
// TRLC-LINKS: REQ-DSO-403
func hdShortName(id string) string {
	m := hdMeasure(id)
	if n, ok := hdShortNames[m]; ok {
		return n
	}
	return m
}

// hdShortWhy is why there is no value, in words short enough for a cell of the
// dock.
// TRLC-LINKS: REQ-DSO-403
func hdShortWhy(why string) string {
	switch why {
	case "needs a faster time/div":
		return "time/div too slow"
	case "too few samples":
		return "few samples"
	}
	return why
}

// hdShortLabel is a label of the extra cell behind its value.
// TRLC-LINKS: REQ-DSO-403
func hdShortLabel(label string) string {
	if label == "Peak-peak" {
		return "pp"
	}
	return label
}
