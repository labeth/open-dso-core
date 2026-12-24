// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The Measure workspace below its trace: the table of measurements with their
// statistics, and on the trace what the chosen one is measured between.

// The table's columns: where a name begins, and where each figure ends.
const (
	hdMeasName    = 44
	hdMeasNow     = 334
	hdMeasFirst   = 456 // Mean; the others follow
	hdMeasKnob    = 170 // the mark of the knob; after a long name it stands farther right
	hdMeasKnobFar = 196
	hdMeasRange   = 838 // the line from the least to the greatest
	hdMeasRangeW  = 166
)

// hdMeasCols are the statistics' names and right edges.
var hdMeasCols = [4]struct {
	name string
	x    int
}{{"Mean", hdMeasFirst}, {"Minimum", 578}, {"Maximum", 700}, {"Deviation", 816}}

// hdListDigits is how many figures the table gives at the most.
const hdListDigits = 5

// measurements draws the table.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-414
func (d *HD) measurements() {
	m := &d.v.Measure
	first := touchui.ListFirst(&d.fr, d.v)
	d.listGround(len(m.Rows), first-1)
	d.measureHead()
	if first == 0 {
		l := d.fr.List
		y := l.Min.Y + touchui.ListHeadH + 34
		d.text(l.Min.X+hdListEdge, y, l.Dx()-2*hdListEdge, hdSans12B, d.c(hdFg), "Nothing is measured")
		d.text(l.Min.X+hdListEdge, y+26, l.Dx()-2*hdListEdge, hdSans12, d.c(hdDim), "Add chooses what to measure.")
	}
	named := false // the first range says what its ends are
	for n := max(first, 1); n <= len(m.Rows); n++ {
		chosen, mark := n == m.Chosen, Color(0)
		if chosen {
			mark = d.c(hdAccent)
		}
		if touchui.ListRowBox(&d.fr, d.v, n).Empty() {
			break
		}
		if r, ground := d.listRow(n, chosen, mark); !r.Empty() {
			d.measureRow(&m.Rows[n-1], r, ground)
			if y := (r.Min.Y + r.Max.Y) / 2; !chosen && r.Max.X > hdMeasRange+hdMeasRangeW && d.rangeLine(&m.Rows[n-1], y) && !named {
				named = true
				d.text(hdMeasRange, y+18, 60, hdSans10, d.c(hdDim), "Min")
				d.right(hdMeasRange+hdMeasRangeW, y+18, 60, hdSans10, d.c(hdDim), "Max")
			}
		}
	}
	for i := range m.Actions {
		ink := d.c(hdFg)
		r := touchui.ListKey(&d.fr, d.v, i)
		if i == 0 {
			if first == 0 || r.Dy() < 40 { // Remove stands in the chosen row
				continue
			}
			ink = d.pal.errCtrl
		} else if !r.Empty() {
			r.Min.Y, r.Max.Y = r.Min.Y+4, r.Max.Y-4
		}
		if i == 0 && m.Actions[i].Off == "" { // it takes something away: no key that invites
			d.boxed(r, d.c(hdEmpty))
			d.mid((r.Min.X+r.Max.X)/2, d.middle(hdSans10, (r.Min.Y+r.Max.Y)/2), r.Dx()-8, hdSans10, ink, m.Actions[i].Label)
			continue
		}
		d.listKey(r, &m.Actions[i], ink)
	}
}

// measureHead draws the header: which row, how many captures, the columns.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-414
func (d *HD) measureHead() {
	m, l := &d.v.Measure, d.fr.List
	x, y, dim := l.Min.X+hdListEdge, l.Min.Y+touchui.ListHeadH/2, d.c(hdDim)
	if m.Chosen > 0 {
		s := strconv.AppendInt(append(d.buf[:0], "Row "...), int64(m.Chosen), 10)
		s = strconv.AppendInt(append(s, " of "...), int64(len(m.Rows)), 10)
		d.text(x, d.middle(hdSans10B, y-9), 200, hdSans10B, d.c(hdFg), bstr(s))
	}
	s := append(strconv.AppendUint(d.buf[:0], m.Captures, 10), " captures"...)
	if m.Captures == 1 {
		s = append(d.buf[:0], "1 capture"...)
	}
	d.text(x, d.middle(hdSans10, y+9), 200, hdSans10, dim, bstr(s))
	if len(m.Rows) == 0 {
		return
	}
	y = d.middle(hdSans10, y)
	d.right(hdMeasNow, y, 80, hdSans10, dim, "Now")
	for i := range hdMeasCols {
		d.right(hdMeasCols[i].x, y, 110, hdSans10, dim, hdMeasCols[i].name)
	}
}

// measureRow writes a measurement in its row. Why it has no value stands under
// its name.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408, REQ-DSO-410, REQ-DSO-414
func (d *HD) measureRow(m *touchui.MeasureRow, r image.Rectangle, ground Color) {
	mid := (r.Min.Y + r.Max.Y) / 2
	badge, ink := "M", d.c(hdBadgeInk)
	if ch, ok := hdChannelToken(m.Colour); ok {
		badge, ink = hdNumbers[ch], d.chc(hdChInk, ch)
	}
	d.chip(r.Min.X+hdListEdge, mid, badge, hdToken(d.v.Skin, m.Colour), ink)
	knobAt, f := hdMeasKnob, hdSans12
	room := func() int { return knobAt - hdKnobR - 4 - hdMeasName }
	if d.width(f, m.Name) > room() { // "Pulse width, high"
		if knobAt = hdMeasKnobFar; d.width(f, m.Name) > room() {
			f = hdSans10
		}
	}
	y := mid
	if m.Now.Why != "" {
		y -= 9
		d.text(hdMeasName, d.middle(hdSans10, mid+10), hdMeasNow-hdMeasName-40, hdSans10, d.c(hdDim), m.Now.Why)
	}
	d.text(hdMeasName, d.middle(f, y), room(), f, d.c(hdFg), m.Name)
	d.knobOf(m.ID, knobAt, y, ground)
	l := d.look(hdNum16, d.inkOf(&m.Now))
	const now = hdMeasNow - hdMeasKnobFar - hdKnobR - 6
	unit, whole := hdRowUnit(m)
	d.valueRight(hdMeasNow, d.middle(hdNum16, mid), now, &l, d.figureAs(&m.Now, now, &l, unit, whole))
	for i, v := range [4]*touchui.Value{&m.Mean, &m.Minimum, &m.Maximum, &m.Spread} {
		if v.ID == "" {
			continue
		}
		l := d.look(hdNum12, d.inkOf(v))
		const room = 112
		s := ""
		if v == &m.Spread { // often far less than the rest
			s = d.figure(v, room, &l)
		} else {
			s = d.figureAs(v, room, &l, unit, whole)
		}
		d.valueRight(hdMeasCols[i].x, d.middle(hdNum12, mid), room, &l, s)
	}
}

// hdRowUnit is the power of ten of the unit that all of a row are told in, by the
// greatest of them, and how many figures that one has before the point, less one;
// hdOwnUnit: each in its own.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func hdRowUnit(m *touchui.MeasureRow) (unit, whole int) {
	most := 0.
	for _, v := range [4]*touchui.Value{&m.Now, &m.Mean, &m.Minimum, &m.Maximum} {
		if v.ID != "" && v.Why == "" && !math.IsNaN(v.V) && !math.IsInf(v.V, 0) {
			most = max(most, math.Abs(v.V))
		}
	}
	if most == 0 || hdPlain(m.Now.Unit) || strings.HasSuffix(m.Now.Unit, "²") {
		return hdOwnUnit, 0
	}
	made := hdMake(most, hdListDigits)
	unit = min(max(3*floorDiv(made.exp, 3), -3*hdOne), 3*(len(hdPrefixes)-1-hdOne))
	return unit, max(made.exp-unit, 0)
}

// hdOwnUnit is no power of ten.
const hdOwnUnit = math.MinInt

// figureAs is figure in units of 10^unit, so that 999.97 Hz stands beside
// 1.0000 kHz as 1.0000 kHz.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410, REQ-DSO-414
func (d *HD) figureAs(v *touchui.Value, room int, l *hdValueLook, unit, whole int) string {
	if unit == hdOwnUnit || v.Why != "" || math.IsNaN(v.V) || math.IsInf(v.V, 0) {
		return d.figure(v, room, l)
	}
	n := d.digitsOf(v, room, l, hdListDigits)
	x := math.Abs(v.V) / pow10(unit)
	for ; ; n-- {
		b := d.buf[:0]
		if v.V < 0 {
			b = append(b, "−"...)
		}
		b = strconv.AppendFloat(b, x, 'f', max(n-1-whole, 0), 64)
		if v.V < 0 && strings.Trim(bstr(b[len("−"):]), "0.") == "" { // nothing is left of it
			b = strconv.AppendFloat(d.buf[:0], 0, 'f', max(n-1-whole, 0), 64)
		}
		if b = appendHDUnit(b, unit/3+hdOne, v.Unit); n <= 1 || d.valueWidth(l, bstr(b)) <= room {
			return bstr(b)
		}
	}
}

// figure makes the text of a value of the table.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410, REQ-DSO-414
func (d *HD) figure(v *touchui.Value, room int, l *hdValueLook) string {
	return bstr(d.appendFit(d.buf[:0], d.v, v, d.digitsOf(v, room, l, hdListDigits), room, l))
}

// rangeLine draws a line from the least value to the greatest with a tick at
// the mean and a square where the value is now. It is made of the row's own
// figures. There is none, and false, before there are statistics.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-414
func (d *HD) rangeLine(m *touchui.MeasureRow, y int) bool {
	lo, wide := m.Minimum.V, m.Maximum.V-m.Minimum.V
	if m.Minimum.ID == "" || m.Minimum.Why != "" || m.Maximum.Why != "" || !(wide >= 0) || math.IsInf(wide, 0) {
		return false
	}
	at := func(v float64) int {
		part := .5
		if wide > 0 {
			part = min(max((v-lo)/wide, 0), 1)
		}
		return hdMeasRange + int(part*(hdMeasRangeW-1)+.5)
	}
	line := d.c(hdStaleInk)
	hline(d.sf, hdMeasRange, hdMeasRange+hdMeasRangeW-1, y, line)
	if m.Mean.Why == "" && !math.IsNaN(m.Mean.V) {
		vline(d.sf, at(m.Mean.V), y-5, y+5, line)
	}
	if m.Now.Why == "" && !math.IsNaN(m.Now.V) {
		fillRect(d.sf, at(m.Now.V)-2, y-2, 6, 6, d.inkOf(&m.Now))
		hdSeen("range.now", at(m.Now.V)-2, y-2, 6, 6)
	}
	return true
}

// ---- on the trace ----

// measured shows on the traces what the chosen measurement is taken between:
// the marks of the view that cannot be dragged.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-411, REQ-DSO-414
func (d *HD) measured(on *hdPen, r image.Rectangle) {
	if d.v.State.Workspace != touchui.Measure || d.fr.List.Empty() {
		return
	}
	levels := 0
	x := r.Min.X + 8
	for i := range d.v.Marks {
		m := &d.v.Marks[i]
		if m.ID != "" {
			continue
		}
		if m.Axis == touchui.LevelAxis {
			x = d.measuredLevel(on, m, r, x, levels)
			levels++
			continue
		}
		d.measuredTime(on, m, r)
	}
}

// measuredLevel draws a level that is measured, dashed over the plot, and its
// name from column x on; it returns the column after it. The second of two has
// its name beside the first one's, so that they never meet.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-411, REQ-DSO-414
func (d *HD) measuredLevel(on *hdPen, m *touchui.Mark, r image.Rectangle, x, n int) int {
	y := d.fr.LevelY(m.From[1])
	if y < r.Min.Y || y >= r.Max.Y {
		return x // off the plot
	}
	d.dashes(r.Min.X, y, r.Max.X, y, d.c(hdFg))
	w := on.width(hdSans10, m.Text)
	up := y-16 >= r.Min.Y && (n == 0 || y+18 > r.Max.Y)
	base := y + 15
	if up {
		base = y - 5
	}
	box := image.Rect(x, base-11, x+w, base+3)
	for d.taken(box) && box.Max.X+40 < r.Max.X {
		box = box.Add(image.Pt(40, 0))
	}
	return on.text(box.Min.X, base, w, hdSans10, d.c(hdFg), m.Text) + 16
}

// The marks of a time that is measured.
const (
	hdSpanLeast = 8 // two places closer than this are shown as one, with an arrow
	hdArrow     = 40
)

// measuredTime draws the two places a time is measured between, with the row's
// name and value: an edge has its 10 and 90 %, a width and a period the line
// from one to the other.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-411, REQ-DSO-414
func (d *HD) measuredTime(on *hdPen, m *touchui.Mark, r image.Rectangle) {
	w := d.window()
	x0, x1 := d.fr.TimeX(m.From[0], w), d.fr.TimeX(m.To[0], w)
	if x1 < r.Min.X || x0 >= r.Max.X {
		return // off the plot
	}
	inside := func(y int) int { return min(max(y, r.Min.Y), r.Max.Y-1) }
	y0, y1 := inside(d.fr.LevelY(m.From[1])), inside(d.fr.LevelY(m.To[1]))
	c := d.c(hdFg)
	edge := y1-y0 > 2 || y0-y1 > 2
	y := (y0 + y1) / 2
	var bars [2]image.Rectangle
	switch {
	case edge:
		for i, p := range [2]image.Point{{X: x0, Y: y0}, {X: x1, Y: y1}} {
			if p.X >= r.Min.X && p.X < r.Max.X {
				bars[i] = image.Rect(p.X-12, p.Y-1, p.X+12, p.Y+1).Intersect(r.Inset(1))
			}
		}
	case x1-x0 >= hdSpanLeast:
		on.bar(image.Rect(max(x0, r.Min.X+1), y-1, min(x1, r.Max.X-1), y+1), c)
		for i, x := range [2]int{x0, x1} {
			if x > r.Min.X && x < r.Max.X-1 {
				bars[i] = image.Rect(x-1, y-7, x+1, y+7).Intersect(r.Inset(1))
			}
		}
	}
	for _, b := range bars {
		on.bar(b, c)
	}
	named := d.measuredName(on, m, r, x0, x1, y, edge)
	if !edge || max(y0-y1, y1-y0) < 16 {
		return
	}
	for i, b := range bars {
		if b.Empty() {
			continue
		}
		part := "10 %"
		if (y1 < y0) == (i == 1) { // the upper of the two
			part = "90 %"
		}
		w, mid := on.width(hdSans10, part), b.Min.Y+b.Dy()/2
		at := image.Rect(b.Max.X+5, mid-7, b.Max.X+5+w, mid+7)
		if at.In(r) && at.Max.X < r.Max.X-60 && !at.Overlaps(named) && !at.Overlaps(bars[1-i].Inset(-2)) && !d.taken(at) {
			on.text(at.Min.X, on.middle(hdSans10, mid), w, hdSans10, d.c(hdDim), part)
		}
	}
}

// bar is a bar with the line around it that keeps it apart from a trace.
// TRLC-LINKS: REQ-DSO-411, REQ-DSO-414
func (p *hdPen) bar(r image.Rectangle, c Color) {
	if r.Empty() {
		return
	}
	hdSeen("measured", r.Min.X-1, r.Min.Y-1, r.Dx()+2, r.Dy()+2)
	fillRect(p.sf, r.Min.X-1, r.Min.Y-1, r.Dx()+2, r.Dy()+2, p.around)
	fillRect(p.sf, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), c)
}

// measuredName writes what is measured and its value left of the place, with an
// arrow to it, or right of it where there is no room; over the line between two
// places that are far enough apart. It returns where it stands, with its arrow.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-411, REQ-DSO-414
func (d *HD) measuredName(on *hdPen, m *touchui.Mark, r image.Rectangle, x0, x1, y int, edge bool) image.Rectangle {
	l := d.look(hdNum12, d.inkOf(&m.Value))
	v := d.figure(&m.Value, 112, &l)
	name := on.width(hdSans10, m.Text)
	w := name + 6 + on.valueWidth(&l, v)
	write := func(x, base int) {
		on.text(x, base, name, hdSans10, d.c(hdDim), m.Text)
		on.value(x+name+6, base, w-name-6, &l, v)
	}
	y = min(max(y, r.Min.Y+8), r.Max.Y-9)
	free := func(x, y int) bool {
		b := image.Rect(x, y-8, x+w, y+8)
		return b.Min.X >= r.Min.X+2 && b.Max.X <= r.Max.X-44 && b.Min.Y >= r.Min.Y && b.Max.Y <= r.Max.Y && !d.taken(b)
	}
	if a, b := max(x0, r.Min.X), min(x1, r.Max.X); !edge && b-a >= w+12 {
		for _, at := range [2]int{y - 14, y + 14} {
			if free((a+b-w)/2, at) {
				write((a+b-w)/2, on.middle(hdNum12, at))
				return image.Rect((a+b-w)/2, at-8, (a+b+w)/2+1, at+8)
			}
		}
	}
	const gap = hdArrow + 6
	switch {
	case free(x0-gap-w, y):
		write(x0-gap-w, on.middle(hdNum12, y))
		on.bar(image.Rect(x0-hdArrow, y-1, x0-10, y+1), d.c(hdFg))
		hdSeen("measured", x0-10, y-5, 8, 11)
		on.triangle(x0-8, y, 5, hdRight, d.c(hdFg))
		return image.Rect(x0-gap-w, y-8, x0-2, y+8)
	case free(x1+gap, y):
		write(x1+gap, on.middle(hdNum12, y))
		on.bar(image.Rect(x1+10, y-1, x1+hdArrow, y+1), d.c(hdFg))
		hdSeen("measured", x1+2, y-5, 9, 11)
		on.triangle(x1+8, y, 5, hdLeft, d.c(hdFg))
		return image.Rect(x1+2, y-8, x1+gap+w, y+8)
	}
	return image.Rectangle{}
}
