// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What an open drawer holds: its title, and under it the rows of
// touchui.Drawer, each on the place that touchui.TargetsOf gives a finger for
// it. A kind of control has one look: the chosen one of a choice has the chosen
// colour and a cut corner; a switch has a slide and the word On or Off; an
// action is filled and has a foot; one that takes something away is an outline
// with words in the error colour. What cannot be used now keeps its place, its
// size and its shape, greyed, and beside its name stands what it needs: once for
// all rows that need the same.
//
// No name of a choice is cut. One that is too wide for its button is broken
// between two words, never between a number and its unit, and if that is not
// enough the whole row's names are set in the condensed typeface.

// The drawer's columns, from its left edge, and what stands in a row, from the
// row's top.
const (
	hdDrawerIn  = touchui.DrawerIn // the margins left and right
	hdDrawerGap = touchui.ButtonGap
	hdLabelY    = 7 // the middle of a label
	hdCornerK   = 8
	hdFocusW    = 3 // the bar beside what Adjust stands on
)

// hdDrawerRow is one row as it is being drawn.
type hdDrawerRow struct {
	ct     *touchui.Control
	b      image.Rectangle // the places of its targets
	x0, x1 int             // the margins
	y      int             // b's top
	off    bool
	inside bool  // and has no room for that beside its name: it stands where the value or the buttons would
	say    bool  // it says what it needs: no row above it has said so
	fg     Color // of what can be used, or not
	dim    Color
}

// drawer draws the open drawer's contents on its ground.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408, REQ-DSO-416
func (d *HD) drawer() {
	r, w := d.fr.Drawer, &d.v.Drawer
	if r.Empty() || w.ID == "" {
		return
	}
	d.drawerTitle(r)
	if w.ID == touchui.TargetUndo {
		d.undoSteps(r)
		return
	}
	var room [touchui.MostControls]image.Rectangle
	for i, b := range touchui.ControlRects(r, w.Rows, room[:0]) {
		say := true
		for k := range i {
			say = say && w.Rows[k].Off != w.Rows[i].Off
		}
		d.control(&w.Rows[i], b, say)
	}
}

// drawerTitle draws the way out, whose drawer it is, and its name.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) drawerTitle(r image.Rectangle) {
	w := &d.v.Drawer
	y, fg := r.Min.Y+24, d.c(hdFg)
	if w.Sub {
		d.chevron(r.Min.X+26, y, 8, hdLeft, fg)
	} else {
		d.icon("close", r.Min.X+17, y-7, fg)
	}
	vline(d.sf, r.Min.X+52, r.Min.Y+10, r.Min.Y+38, d.c(hdHair))
	x := r.Min.X + 62
	if w.Colour == "trigger" { // as in the head: T, and the channel that it watches
		x = d.chip(x, y, "T", d.c(hdTrig), d.c(hdBadgeInk)) + 4
	}
	if w.Badge != "" && len(w.Badge) <= 3 {
		fill, ink := hdToken(d.v.Skin, w.Colour), d.c(hdBadgeInk)
		if ch, ok := hdChannelDigit(w.Badge); ok { // a channel's number has the channel's colour, whoever owns the drawer
			fill, ink = d.chc(hdCh, ch), d.chc(hdChInk, ch)
		}
		x = d.chip(x, y, w.Badge, fill, ink) + 8
	} else if w.Colour == "trigger" {
		x += 4
	}
	if a, b, two := strings.Cut(w.Title, " "); two && d.width(hdSans12B, w.Title) > r.Max.X-4-x { // whole, on two lines
		d.text(x, d.middle(hdSans12B, y-8), r.Max.X-4-x, hdSans12B, fg, a)
		d.text(x, d.middle(hdSans12B, y+9), r.Max.X-4-x, hdSans12B, fg, b)
	} else {
		d.text(x, d.middle(hdSans12B, y), r.Max.X-4-x, hdSans12B, fg, w.Title)
	}
	d.rule(r, r.Min.Y+touchui.DrawerTitleH-1)
}

// rule is a thin line across the drawer.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) rule(r image.Rectangle, y int) {
	hline(d.sf, r.Min.X+hdDrawerIn, r.Max.X-hdDrawerIn-1, y, d.c(hdHair))
}

// hdChannelDigit is the channel with number s.
// TRLC-LINKS: REQ-DSO-403
func hdChannelDigit(s string) (ch int, ok bool) {
	if len(s) != 1 || s[0] < '1' || s[0] > '4' {
		return 0, false
	}
	return int(s[0] - '1'), true
}

// control draws one row.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408, REQ-DSO-410
func (d *HD) control(ct *touchui.Control, b image.Rectangle, say bool) {
	w := hdDrawerRow{
		ct: ct, b: b, x0: b.Min.X + hdDrawerIn, x1: b.Max.X - hdDrawerIn, y: b.Min.Y,
		off: ct.Off != "", say: say && ct.Off != "", fg: d.c(hdFg), dim: d.c(hdDim),
	}
	if w.off {
		w.fg = d.c(hdOffInk)
	}
	if ct.Half { // two stand as far apart as from the edges
		mid := d.fr.Drawer.Min.X + d.fr.Drawer.Dx()/2
		if b.Min.X < mid {
			w.x1 = b.Max.X - hdDrawerGap/2
		} else {
			w.x0 = b.Min.X + hdDrawerGap/2
		}
	}
	if strings.HasPrefix(ct.Row, HDKeypadRow) && ct.Kind != touchui.Heading {
		d.keypadRow(&w)
		return
	}
	d.focused(&w)
	if ct.Half && (hdRowIcons[ct.Row] != "" || w.off && ct.Value.ID == "") {
		d.tool(&w)
		return
	}
	switch ct.Kind {
	case touchui.Heading:
		d.heading(&w)
	case touchui.Stepper:
		d.stepper(&w)
	case touchui.Choice:
		d.choice(&w)
	case touchui.Switch:
		if ct.Value.ID != "" {
			d.readingSwitch(&w)
			return
		}
		d.slide(&w)
	case touchui.Action, touchui.Remove:
		d.action(&w)
	case touchui.Link:
		d.link(&w)
	case touchui.Gauge:
		d.gauge(&w)
	case touchui.Text:
		d.words3(&w, ct.Label, (w.x0+w.x1)/2-(w.x1-w.x0)/2, w.y+touchui.DrawerRowH/2, w.dim)
	case touchui.More:
		d.more(&w)
	}
}

// focused marks a control that Adjust stands on and that has no number: a bar at
// its left, and the knob's mark beside its name (label). A number has the mark
// alone, as every number that a knob turns.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (d *HD) focused(w *hdDrawerRow) {
	if w.ct.Knob != touchui.Adjust || w.ct.Kind == touchui.Stepper {
		return
	}
	b := w.b
	if w.ct.Kind != touchui.More && w.ct.Kind != touchui.Link && w.ct.Buttons() == 0 {
		b, _ = touchui.KeyAt(w.b, w.ct)
	}
	x := w.x0 - hdFocusW - 1
	fillRect(d.sf, x, b.Min.Y+3, hdFocusW, b.Dy()-6, d.c(hdAccent))
	hdSeen("focus", x, b.Min.Y+3, hdFocusW, b.Dy()-6)
}

// heading draws the name of the controls below it.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) heading(w *hdDrawerRow) {
	d.oneLine(w.x0, w.y+touchui.DrawerHeadH/2+1, w.x1-w.x0, hdSans10, w.dim, w.ct.Label)
}

// tool draws a tile: a tool's picture over its name. A corner says that it
// opens a drawer, a slide that it is a switch.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func (d *HD) tool(w *hdDrawerRow) {
	ct := w.ct
	b, _ := touchui.KeyAt(w.b, ct)
	ink, x, y := w.fg, (w.x0+w.x1)/2, b.Min.Y+17
	if ct.Kind == touchui.Action {
		ink = d.face(w, b, ink)
	} else {
		d.boxed(b, d.c(hdHair))
		hdSeen("button", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	}
	switch { // else the picture alone
	case w.off:
	case ct.Kind == touchui.Link:
		if ct.On > 0 { // what it opens is on
			d.text(b.Min.X+6, b.Min.Y+15, 24, hdSans10B, d.c(hdAccent), "On")
			hdSeen("on", b.Min.X+6, b.Min.Y+5, 18, 12)
		}
		d.chevron(b.Max.X-9, b.Min.Y+11, 4, hdRight, ink)
		hdSeen("opens", b.Max.X-13, b.Min.Y+5, 9, 12)
	case ct.Kind == touchui.Switch:
		x -= 18
		d.toggle(w, x+22, y)
	}
	room := b.Dx() - 6
	at := (w.x0 + w.x1) / 2
	if w.off { // what it needs takes the picture's place
		l := d.wordLook([]string{ct.Label}, room, 1)
		l.write(at, b.Min.Y+11, room, ink, ct.Label)
		l = d.wordLook([]string{ct.Off}, room, 2)
		l.face = hdSans10
		l.write(at, b.Min.Y+36, room, w.dim, ct.Off)
		return
	}
	d.icon(hdRowIcons[ct.Row], x-hdIconW/2, y-7, ink)
	l := d.wordLook([]string{ct.Label}, room, 1)
	l.write(at, b.Min.Y+40, room, ink, ct.Label)
}

// toggle draws a switch's slide from column x on.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) toggle(w *hdDrawerRow, x, y int) {
	switch {
	case w.off:
		d.boxed(image.Rect(x, y-7, x+28, y+7), w.fg)
		fillRect(d.sf, x+3+14*min(max(w.ct.On, 0), 1), y-4, 8, 8, w.fg)
	case w.ct.On != 0:
		fillRect(d.sf, x, y-7, 28, 14, d.c(hdChosen))
		fillRect(d.sf, x+16, y-5, 10, 10, d.c(hdChosenInk))
	default:
		d.boxed(image.Rect(x, y-7, x+28, y+7), w.dim)
		fillRect(d.sf, x+3, y-4, 8, 8, w.dim)
	}
	hdSeen("slide", x, y-7, 28, 14)
}

// ---- words ----

// hdLines is a text in lines, parts of it.
type hdLines struct {
	l [3]string
	n int
}

// hdLinePitch is from one line of a text to the next.
const hdLinePitch = 16

// lines breaks s into most lines at the most, each no wider than room. It
// breaks after a space or a slash, never between a number and what follows it:
// that is its unit. ok is false when a line is too wide even so.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func (p *hdPen) lines(f hdFace, s string, room, most int) (out hdLines, ok bool) {
	fits := func(t string) bool {
		n, w := 0, 0
		for _, r := range t {
			w += int(p.font(f).glyph(r).adv)
			n++
		}
		return w-closer(n, w) <= room
	}
	ok = true
	for s != "" {
		end, all := 0, len(s)
		if out.n < min(most, len(out.l))-1 && !fits(s) {
			all = 0
			for i := hdBreak(s, 0); i > 0; i = hdBreak(s, i) {
				if end > 0 && !fits(strings.TrimRight(s[:i], " ")) {
					break
				}
				end = i
				if i == len(s) {
					break
				}
			}
		}
		end = max(end, all)
		t := strings.TrimRight(s[:end], " ")
		ok = ok && fits(t)
		out.l[out.n] = t
		out.n++
		s = s[end:]
	}
	return out, ok
}

// hdBreak is the next place after from where a line may end, 0 none.
// TRLC-LINKS: REQ-DSO-401
func hdBreak(s string, from int) int {
	word := from
	for i := from; i < len(s); i++ {
		switch s[i] {
		case ' ':
			if !hdIsNumber(s[word:i]) {
				return i + 1
			}
			word = i + 1
		case '/':
			next, _, _ := strings.Cut(s[i+1:], " ")
			if i-word > 3 && len(next) > 3 { // two names in one, not "V/oct" or "AD7910/20"
				return i + 1
			}
		case '+':
			if i > word && i+1 < len(s) && s[i+1] > '9' { // "Hex+String"
				return i + 1
			}
		}
	}
	if from == len(s) {
		return 0
	}
	return len(s)
}

// hdIsNumber reports whether a word is a number, whose unit follows it.
// TRLC-LINKS: REQ-DSO-403
func hdIsNumber(w string) bool {
	digits := false
	for _, r := range w {
		switch {
		case r >= '0' && r <= '9':
			digits = true
		case r != '.' && r != '+' && r != '-' && r != '−' && r != '±':
			return false
		}
	}
	return digits || w == "±"
}

// hdWordLook is how the names of one row are set: a face, and how many lines.
type hdWordLook struct {
	pen  hdPen
	face hdFace
	most int
	ok   bool // every name fits
	bare bool // no room for the pictures beside the names
}

// hdCondensed is the typeface for names that have no room in the user's.
const hdCondensed = 3

// wordLook chooses one look for all the names of a row, room pixels wide and
// most lines high: the user's typeface as long as every name fits.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401, REQ-DSO-410
func (d *HD) wordLook(names []string, room, most int) hdWordLook {
	l := hdWordLook{pen: d.hdPen, face: hdSans10B, most: 1, ok: true}
	fit := func() bool {
		for _, s := range names {
			if _, ok := l.pen.lines(l.face, s, room, l.most); !ok {
				return false
			}
		}
		return true
	}
	for _, l.most = range [2]int{1, most} {
		for _, l.face = range [2]hdFace{hdSans10B, hdSans10} {
			if fit() {
				return l
			}
		}
	}
	l.pen.words = &hdWordFaces[hdCondensed]
	for _, l.most = range [2]int{1, most} {
		if fit() {
			return l
		}
	}
	l.most, l.ok = most, false
	return l
}

// write draws s about (x, y).
// TRLC-LINKS: REQ-DSO-401
func (l *hdWordLook) write(x, y, room int, c Color, s string) {
	t, _ := l.pen.lines(l.face, s, room, l.most)
	y -= (t.n - 1) * hdLinePitch / 2
	for i := range t.n {
		l.pen.mid(x, l.pen.middle(l.face, y+i*hdLinePitch), room, l.face, c, t.l[i])
	}
}

// words3 draws a text of up to three lines from column x on, about row y.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) words3(w *hdDrawerRow, s string, x, y int, c Color) {
	if s == "" {
		return
	}
	const pitch = 18
	t, ok := d.lines(hdSans10, s, w.x1-x, 3)
	p := d.hdPen
	if !ok {
		p.words = &hdWordFaces[hdCondensed]
		t, _ = p.lines(hdSans10, s, w.x1-x, 3)
	}
	y -= (t.n - 1) * pitch / 2
	for i := range t.n {
		p.text(x, p.middle(hdSans10, y+i*pitch), w.x1-x, hdSans10, c, t.l[i])
	}
}

// oneLine draws s from column x on in room pixels about row y, in the condensed
// typeface where the user's has no room for it.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401
func (d *HD) oneLine(x, y, room int, f hdFace, c Color, s string) {
	p := d.hdPen
	fits := func() bool {
		_, ok := p.lines(f, s, room, 1)
		return ok
	}
	if !fits() {
		p.words = &hdWordFaces[hdCondensed]
		if f == hdSans12B && !fits() {
			f = hdSans10B
		}
	}
	at := x
	for _, first := range s { // a J reaches back under what is before it
		at -= min(int(p.font(f).glyph(first).x), 0)
		break
	}
	p.write(at, p.middle(f, y), x, room, f, c, s)
}

// label draws a row's name at its left, after the mark of Adjust when that knob
// stands on the row. A greyed row has at the right what it needs; without the room
// for that the row has it inside.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408, REQ-DSO-412
func (d *HD) label(w *hdDrawerRow) {
	x, y := w.x0, w.y+hdLabelY
	if w.ct.Knob == touchui.Adjust && !w.off {
		d.knob(x+hdKnobR, y+1, hdTurnA, d.c(hdFg), d.c(hdDrawerBg))
		x += 2*hdKnobR + 6
	}
	if !w.say {
		d.oneLine(x, y, w.x1-x, hdSans10, w.dim, w.ct.Label)
		return
	}
	const gap = 8
	p, why, name := d.hdPen, hdShortNeed(w.ct.Off), w.ct.Label
	fits := func() bool { return p.width(hdSans10, name)+gap+p.width(hdSans10, why) <= w.x1-x }
	if !fits() { // in the row itself there is room for it in the same letters
		w.inside = true
		d.oneLine(x, y, w.x1-x, hdSans10, w.dim, name)
		return
	}
	n := p.width(hdSans10, why)
	p.text(x, p.middle(hdSans10, y), w.x1-x-n-gap, hdSans10, w.dim, name)
	p.right(w.x1, p.middle(hdSans10, y), n, hdSans10, w.dim, why)
}

// needBox draws one box in place of n buttons that cannot be used, and in it
// what they need, which has no room beside the row's name.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410, REQ-DSO-412
func (d *HD) needBox(w *hdDrawerRow, n int) {
	b := image.Rectangle{}
	for k := range n {
		b = b.Union(w.option(k))
	}
	d.boxed(b, d.c(hdHair))
	hdSeen("button", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	d.need(w, (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2, b.Dx()-6)
}

// need writes what a row needs about (x, y), in two lines if it has to.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410, REQ-DSO-412
func (d *HD) need(w *hdDrawerRow, x, y, room int) {
	why := hdShortNeed(w.ct.Off)
	l := d.wordLook([]string{why}, room, 2)
	l.face = hdSans10
	l.write(x, y, room, w.dim, why)
}

// hdShortNeed is why a row cannot be used, in words that have room beside its
// name; a tap on it says it whole.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func hdShortNeed(why string) string {
	if t, ok := strings.CutSuffix(why, " or slower"); ok { // "Roll needs 50.0 ms/div or slower"
		_, t, _ = strings.Cut(t, "needs ")
		return "From " + t
	}
	return why
}

// ---- a stepper ----

// hdStepRoom is what a stepper's value has between its two keys.
const hdStepRoom = 108

// stepper draws a number or a name between less and more: a number by its
// digits over a dotted line, which a finger can slide.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408, REQ-DSO-410
func (d *HD) stepper(w *hdDrawerRow) {
	ct := w.ct
	mid, signs, at := (w.x0+w.x1)/2, w.y+31, w.y+39
	names := len(ct.Options) > 1 && !hdIsQuantity(ct.Options[len(ct.Options)-1])
	less, more := w.fg, w.fg
	if len(ct.Options) > 1 && !w.off { // the ends of a list are known, a number's are not
		if ct.On == 1 {
			less = d.c(hdOffInk)
		}
		if ct.On == len(ct.Options) {
			more = d.c(hdOffInk)
		}
	}
	d.stepKeys(w.x0+13, w.x1-13, signs, names, less, more)
	w.inside = w.say // between its keys, whose name stands above them on or off
	d.stepLabel(w, mid)
	switch {
	case w.inside:
		d.need(w, mid, at, hdStepRoom)
	case len(ct.Options) > 0:
		s := hdNoValue
		if ct.On > 0 && ct.On <= len(ct.Options) {
			s = ct.Options[ct.On-1]
		}
		d.stepName(w, mid, at, s)
	case ct.Value.Why != "" && w.off: // its name's line says why
		d.stepName(w, mid, at, hdNoValue)
	case ct.Value.Why != "":
		l := d.wordLook([]string{ct.Value.Why}, hdStepRoom, 2)
		l.write(mid, at, hdStepRoom, w.dim, ct.Value.Why)
	default:
		d.stepNumber(w, mid, at, d.stepText(&ct.Value))
	}
	if ct.Typed && !w.off { // a tap on it opens the keypad, and on no other
		for x := mid - 38; x < mid+38; x += 4 {
			fillRect(d.sf, x, w.y+52, 2, 2, w.dim)
		}
		hdSeen("typed", mid-38, w.y+52, 76, 2)
	}
}

// stepText is the text of a number that was set; a delay after the trigger has
// its sign, as in the head.
// TRLC-LINKS: REQ-DSO-403
func (d *HD) stepText(v *touchui.Value) string {
	b := d.buf[:0]
	if v.ID == "time.trig_pos" && v.V > 0 {
		b = append(b, '+')
	}
	l := d.look(hdNum16, d.c(hdFg))
	return bstr(d.appendFit(b, d.v, v, v.Digits, hdStepRoom, &l))
}

// stepNumber draws a made value about column x.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (d *HD) stepNumber(w *hdDrawerRow, x, y int, s string) {
	l := d.look(hdNum16, w.fg)
	if w.off {
		l.dim = w.fg
	}
	n := min(d.valueWidth(&l, s), hdStepRoom)
	d.value(x-n/2, d.middle(l.num, y), n, &l, s)
}

// stepName draws the step that is set, by its name.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) stepName(w *hdDrawerRow, x, y int, s string) {
	if s != hdNoValue && hdDigitFirst(s) {
		d.stepNumber(w, x, y, s)
		return
	}
	if _, ok := d.lines(hdSans12B, s, hdStepRoom, 1); ok {
		d.mid(x, d.middle(hdSans12B, y), hdStepRoom, hdSans12B, w.fg, s)
		return
	}
	l := d.wordLook([]string{s}, hdStepRoom, 2)
	l.write(x, y, hdStepRoom, w.fg, s)
}

// hdDigitFirst reports whether a name is a number with or without a unit.
// TRLC-LINKS: REQ-DSO-403
func hdDigitFirst(s string) bool {
	return s != "" && s[0] >= '0' && s[0] <= '9'
}

// hdIsQuantity reports whether a list's last name is an amount: its steps are
// less and more, not one and another.
// TRLC-LINKS: REQ-DSO-401
func hdIsQuantity(s string) bool { return hdDigitFirst(s) || strings.HasPrefix(s, "±") }

// stepKeys draws less and more about columns x0 and x1.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) stepKeys(x0, x1, y int, names bool, less, more Color) {
	if names {
		d.chevron(x0, y, 7, hdLeft, less)
		d.chevron(x1, y, 7, hdRight, more)
	} else {
		fillRect(d.sf, x0-7, y-1, 15, 3, less)
		fillRect(d.sf, x1-7, y-1, 15, 3, more)
		fillRect(d.sf, x1-1, y-7, 3, 15, more)
	}
	hdSeen("less", x0-7, y-7, 15, 15)
	hdSeen("more", x1-7, y-7, 15, 15)
}

// stepLabel draws a stepper's name about column mid, the mark of the knob that
// turns it before it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (d *HD) stepLabel(w *hdDrawerRow, mid int) {
	ct, y := w.ct, w.y+13
	turn, reach := hdTurnA, hdKnobR
	knob := ct.Knob
	if w.off {
		knob = touchui.NoKnob
	}
	switch knob {
	case touchui.Vertical:
		turn = hdTurnV
	case touchui.Horizontal:
		turn, reach = hdTurnH, hdKnobReach
	case touchui.Adjust:
	case touchui.NoKnob:
		reach = 0
	}
	const gap = 5
	down := 2
	if ct.Knob == touchui.Vertical { // its arrows stay above the value
		down = 1
	}
	before := 0
	if reach > 0 {
		before = 2*reach + 1 + gap
	}
	n := min(d.width(hdSans10, ct.Label), w.x1-w.x0-before)
	x := max(mid-(before+n)/2, w.x0)
	if reach > 0 {
		d.knob(x+reach, y+down, turn, d.c(hdFg), d.c(hdDrawerBg))
	}
	d.oneLine(x+before, y, w.x1-x-before, hdSans10, w.dim, ct.Label)
}

// ---- a choice ----

// option is the box of button k, where a finger finds it.
// TRLC-LINKS: REQ-DSO-401
func (w *hdDrawerRow) option(k int) image.Rectangle {
	box, _ := touchui.ButtonAt(w.b, w.ct, k)
	return box
}

// choice draws every option, the chosen one filled with a cut corner.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func (d *HD) choice(w *hdDrawerRow) {
	ct := w.ct
	n := ct.Buttons()
	if n == 0 {
		return
	}
	tall := ct.Label == ""
	if tall {
		w.inside = w.off // a list without a name has no other place for it
	} else {
		d.label(w)
	}
	if w.inside {
		d.needBox(w, n)
		return
	}
	first := w.option(0)
	icons := 0
	for k := range n {
		if hdOptionIcon(ct, k) != "" {
			icons++
		}
	}
	most := 2
	if tall && icons == 0 {
		most = 3
	}
	room := first.Dx() - 4
	if icons > 0 && !tall { // the icon stands beside its word
		room -= hdIconW + 2
	}
	l := d.wordLook(ct.Options[:n], room, most)
	if icons > 0 && !tall && !l.ok { // three slopes: the words, without their pictures
		l = d.wordLook(ct.Options[:n], first.Dx()-4, most)
		l.bare = true
	}
	for k := range n {
		d.oneOption(w, &l, k, w.option(k), tall)
	}
}

// oneOption draws option k in box b.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) oneOption(w *hdDrawerRow, l *hdWordLook, k int, b image.Rectangle, tall bool) {
	ct := w.ct
	chosen := k+1 == ct.On
	ink := w.fg
	ch, isCh := hdOptionChannel(ct, k)
	if isCh && !w.off {
		ink = d.chc(hdChText, ch)
	}
	switch {
	case chosen && w.off:
		d.cutBox(b.Min.X, b.Min.Y, b.Dx(), b.Dy(), hdCornerK, d.c(hdOffInk))
		d.cutBox(b.Min.X+1, b.Min.Y+1, b.Dx()-2, b.Dy()-2, hdCornerK, d.c(hdDrawerBg))
	case chosen:
		d.cutBox(b.Min.X, b.Min.Y, b.Dx(), b.Dy(), hdCornerK, d.c(hdChosen))
		ink = d.c(hdChosenInk)
	case !ct.Has(k):
		d.boxed(b, d.c(hdHair))
		ink = d.c(hdOffInk)
	default:
		d.boxed(b, d.c(hdHair))
	}
	kind := "button"
	if chosen {
		kind = "chosen"
	}
	hdSeen(kind, b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	x, y := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2
	if isCh {
		if chosen && !w.off { // the fill says chosen, the line under it whose
			fillRect(d.sf, b.Min.X, b.Max.Y-8, b.Dx(), 8, d.c(hdDrawerBg)) // on it the channels' colours are made to be seen
			fillRect(d.sf, b.Min.X, b.Max.Y-5, b.Dx(), 5, d.chc(hdCh, ch))
			y -= 4
		}
		d.mid(x, d.middle(hdSans12B, y), b.Dx()-4, hdSans12B, ink, hdNumbers[ch])
		return
	}
	room := b.Dx() - 4
	switch icon := hdOptionIcon(ct, k); {
	case icon != "" && tall:
		d.icon(icon, x-10, b.Min.Y+9, ink)
		y = b.Min.Y + 40
	case icon != "" && !l.bare:
		room -= hdIconW + 2
		s := ct.Options[k]
		n := min(l.pen.width(l.face, s), room)
		from := x - (hdIconW+4+n)/2
		d.icon(icon, from, y-7, ink)
		x = from + hdIconW + 4 + (n+1)/2
	}
	l.write(x, y, room, ink, ct.Options[k])
}

// hdOptionChannel is the channel that option k names: by the sheets' "CH1", or
// by its number in the rows that have nothing but channels.
// TRLC-LINKS: REQ-DSO-403
func hdOptionChannel(ct *touchui.Control, k int) (ch int, ok bool) {
	s := ct.Options[k]
	if t, is := strings.CutPrefix(s, "CH"); is {
		return hdChannelDigit(t)
	}
	if ct.Row == "hd.channel" || ct.Row == "trig.edge" {
		return hdChannelDigit(s)
	}
	return 0, false
}

// hdOptionIcons are the pictures of the trigger's types and sides, by the row
// and the word.
var hdOptionIcons = map[string]map[string]string{
	"trig.edge": {"Rising": "edge.rise", "Falling": "edge.fall", "Either": "edge.both", "High": "pulse.rise", "Low": "pulse.fall"},
	"trig.type": {
		"Edge": "edge.rise", "Pulse width": "pulse", "Pulse": "pulse", "Slope": "slope", "Video": "video", "Window": "window", "Interval": "interval",
		"Dropout": "dropout", "Runt": "runt", "Pattern": "pattern", "Qualified": "qualified", "Nth edge": "nth_edge", "Delay": "delay",
		"Setup/hold": "setup_hold", "I²C": "bus", "SPI": "bus", "UART": "bus", "CAN": "bus", "LIN": "bus", "Bus bytes": "bus",
	},
}

// hdOptionIcon is the picture of option k, "" none.
// TRLC-LINKS: REQ-DSO-401
func hdOptionIcon(ct *touchui.Control, k int) string { return hdOptionIcons[ct.Row][ct.Options[k]] }

// ---- a switch ----

// slide draws a switch: its name, and below it a slide with its state in a
// word. It never looks like a choice.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) slide(w *hdDrawerRow) {
	ct := w.ct
	x, y := w.x0+8, w.y+39
	b, _ := touchui.KeyAt(w.b, ct)
	d.boxed(b, d.c(hdHair))
	hdSeen("button", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	d.oneLine(x, w.y+19, w.x1-4-x, hdSans10, w.dim, ct.Label)
	word := "Off"
	if ct.On != 0 {
		word = "On"
	}
	d.toggle(w, x, y)
	if w.say { // in the word's place: the slide shows the state
		d.oneLine(x+35, y, w.x1-4-x-35, hdSans10, w.dim, hdShortNeed(ct.Off))
		return
	}
	d.text(x+35, d.middle(hdSans10B, y), 40, hdSans10B, w.fg, word)
}

// readingSwitch draws a measurement that can be switched on, with its value
// now. One that is on is raised and has an edge; its place in the dock, 1 or 2,
// stands in its corner.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func (d *HD) readingSwitch(w *hdDrawerRow) {
	ct := w.ct
	b, _ := touchui.KeyAt(w.b, ct)
	place, end := "", w.x1-6
	if ch, ok := hdChannelOf(ct.Value.ID); ok { // the cell shows two, chosen or not
		for i := range d.v.Channels[ch].Readings {
			if d.v.Channels[ch].Readings[i].ID == ct.Value.ID {
				place = hdNumbers[i]
			}
		}
	}
	if ct.On != 0 {
		d.cutBox(b.Min.X, b.Min.Y, b.Dx(), b.Dy(), hdCornerK, d.c(hdChosen))
		d.cutBox(b.Min.X+2, b.Min.Y+2, b.Dx()-4, b.Dy()-4, hdCornerK-1, d.c(hdCtrl))
		hdSeen("chosen", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	} else {
		d.boxed(b, d.c(hdHair))
		hdSeen("button", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	}
	in := 8
	if ct.Half {
		in = 5
	}
	if place != "" {
		const pw = 14
		fillRect(d.sf, b.Max.X-pw, b.Min.Y, pw, 20, d.c(hdChosen))
		d.mid(b.Max.X-pw/2, d.middle(hdSans10B, b.Min.Y+10), pw, hdSans10B, d.c(hdChosenInk), place)
		end -= pw - 4
	}
	x := w.x0 + in
	d.oneLine(x, w.y+18, end-x, hdSans10, w.dim, ct.Label)
	v := &ct.Value
	if ct.Half {
		room := w.x1 - 3 - x
		if v.Why != "" { // a dash would take the reason's room
			why := hdShortWhy(v.Why)
			l := d.wordLook([]string{why}, room, 2)
			l.face = hdSans10
			l.write(x+room/2, w.y+42, room, w.dim, why)
			return
		}
		l := d.look(hdNum12, d.inkOf(v))
		d.value(x, d.middle(hdNum12, w.y+42), room, &l, d.reading(v, room, &l))
		return
	}
	l := d.look(hdNum14, d.inkOf(v))
	const room = 100
	if v.Why == "" {
		d.value(x, d.middle(hdNum14, w.y+42), room, &l, d.reading(v, room, &l))
		return
	}
	at := d.value(x, d.middle(hdNum14, w.y+42), room, &l, d.reading(v, room, &l)) + 8
	d.oneLine(at, w.y+43, w.x1-6-at, hdSans10, w.dim, hdShortWhy(v.Why))
}

// ---- actions and links ----

// hdRowIcons are the pictures of the tools, by the row.
var hdRowIcons = map[string]string{
	"time.zoom": "zoom", "hd.open.cursors": "cursors", "hd.open.display": "display", "hd.focus": "focus", "hd.open.math": "math",
	"hd.open.reference": "reference", "hd.open.xy": "xy", "sys.autoset": "auto", "sys.print": "picture", "hd.open.setups": "setups",
	"hd.lock": "lock", "hd.open.system": "system",
}

// action draws a row that does something: one button, or one for each option.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) action(w *hdDrawerRow) {
	ct := w.ct
	n := ct.Buttons()
	if n == 0 {
		d.oneAction(w)
		return
	}
	if d.label(w); w.inside {
		d.needBox(w, n)
		return
	}
	l := d.wordLook(ct.Options[:n], w.option(0).Dx()-4, 2)
	for k := range n {
		b := w.option(k)
		s, ink := ct.Options[k], w.fg
		if !ct.Has(k) {
			d.boxed(b, d.c(hdHair))
			hdSeen("button", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
			ink = d.c(hdOffInk)
		} else {
			ink = d.face(w, b, ink)
		}
		l.write((b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2, b.Dx()-4, ink, s)
	}
}

// face draws a button's ground: an action is filled and has a foot, a removing
// one is an outline, and one that cannot be used now too. It returns the colour
// of its words.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) face(w *hdDrawerRow, b image.Rectangle, ink Color) Color {
	hdSeen("button", b.Min.X, b.Min.Y, b.Dx(), b.Dy())
	switch {
	case w.off:
		d.boxed(b, d.c(hdHair))
	case w.ct.Kind == touchui.Remove:
		d.boxed(b, d.c(hdHair))
		return d.c(hdErrText)
	default:
		d.rect(b, d.c(hdAction))
		hline(d.sf, b.Min.X, b.Max.X-1, b.Max.Y-1, d.c(hdEmpty))
	}
	return ink
}

// oneAction draws a row that is one button.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) oneAction(w *hdDrawerRow) {
	ct := w.ct
	b, _ := touchui.KeyAt(w.b, ct)
	ink := d.face(w, b, w.fg)
	y, x, room := (b.Min.Y+b.Max.Y)/2, (b.Min.X+b.Max.X)/2, b.Dx()-8
	if w.say {
		y = b.Min.Y + 15
		need := ct.Off
		p := d.wordLook([]string{need}, room, 1)
		p.face = hdSans10
		p.write(x, b.Min.Y+35, room, w.dim, need)
	}
	most := 2
	if w.say {
		most = 1
	}
	l := d.wordLook([]string{ct.Label}, room, most)
	l.write(x, y, room, ink, ct.Label)
}

// link draws a row that opens another drawer: its name and what is set there;
// the arrow says that it opens.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) link(w *hdDrawerRow) {
	ct := w.ct
	mid := w.y + touchui.DrawerRowH/2
	d.chevron(w.x1-6, mid, 6, hdRight, w.fg)
	hdSeen("opens", w.x1-10, mid-6, 10, 14)
	room := w.x1 - 16 - w.x0
	s := ""
	if ct.On > 0 && ct.On <= len(ct.Options) {
		s = ct.Options[ct.On-1]
	}
	switch {
	case w.off:
		d.label(w)
		if s == "" {
			s = hdNoValue
		}
		if w.inside {
			d.oneLine(w.x0, w.y+41, room, hdSans10, w.dim, hdShortNeed(ct.Off))
			return
		}
		d.oneLine(w.x0, w.y+41, room, hdSans12B, w.fg, s)
	case s == "":
		d.oneLine(w.x0, mid, room, hdSans12B, w.fg, ct.Label)
	default:
		d.oneLine(w.x0, w.y+18, room, hdSans10, w.dim, ct.Label)
		d.oneLine(w.x0, w.y+41, room, hdSans12B, w.fg, s)
	}
}

// more draws the page row: which way the pages go, and what is there. From the
// third page on it leads back as well, and says which page this is.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (d *HD) more(w *hdDrawerRow) {
	ct := w.ct
	d.rule(w.b, w.y)
	names := ""
	if len(ct.Options) > 0 {
		names = ct.Options[0]
	}
	back, on := touchui.PageKeys(w.b, d.v.Drawer.Pages)
	if !back.Empty() {
		d.pages(w, back, on, names)
		return
	}
	y := w.y + touchui.DrawerRowH/2
	if names != "" {
		y = w.y + 20
	}
	x := w.x0
	if ct.On == 1 { // the first page again: its arrow stands before the word
		d.chevron(x+3, y, 6, hdLeft, w.fg)
		x += 16
	} else {
		d.chevron(w.x1-6, y, 6, hdRight, w.fg)
	}
	d.text(x, d.middle(hdSans10B, y), w.x1-16-x, hdSans10B, w.fg, ct.Label)
	if names != "" {
		d.oneLine(w.x0, w.y+43, w.x1-w.x0, hdSans10, w.dim, names)
	}
}

// pages draws a page row that leads both ways: an arrow to the page before, this
// one's number, and what the next one has.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) pages(w *hdDrawerRow, back, on image.Rectangle, names string) {
	p := &d.v.Drawer
	y := w.y + touchui.DrawerRowH/2
	less, more := w.fg, w.fg
	if p.Page <= 1 {
		less = d.c(hdOffInk)
	}
	if p.Page >= p.Pages {
		more, names = d.c(hdOffInk), ""
	}
	d.chevron(w.x0+13, y, 7, hdLeft, less)
	d.chevron(w.x1-13, y, 7, hdRight, more)
	hdSeen("less", w.x0+6, y-7, 15, 15)
	hdSeen("more", w.x1-20, y-7, 15, 15)
	vline(d.sf, back.Max.X, w.y+12, w.y+touchui.DrawerRowH-13, d.c(hdHair))
	s := strconv.AppendInt(append(d.buf[:0], "Page "...), int64(p.Page), 10)
	s = strconv.AppendInt(append(s, " of "...), int64(p.Pages), 10)
	if names != "" {
		y = w.y + 20
	}
	x, room := on.Min.X+10, w.x1-24-on.Min.X-10
	d.text(x, d.middle(hdSans10B, y), room, hdSans10B, w.fg, bstr(s))
	if names != "" {
		d.oneLine(x, w.y+43, room, hdSans10, w.dim, names)
	}
}

// ---- a gauge ----

// gauge draws a share of a whole: a bar between two ticks. The one of a channel
// has its colour; clipped it says so.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-410
func (d *HD) gauge(w *hdDrawerRow) {
	v := &w.ct.Value
	c, word := d.c(hdFg), ""
	if n, ok := strings.CutPrefix(v.ID, "range."); ok {
		if ch, ok := hdChannelDigit(n); ok {
			c = d.chc(hdCh, ch)
			if v.Why == "" {
				word = d.v.Channels[ch].Alarm()
			}
		}
	}
	y := d.middle(hdSans10, w.y+19)
	at := d.text(w.x0, y, 110, hdSans10, w.dim, w.ct.Label) + 8
	switch {
	case v.Why != "":
		d.right(w.x1, y, w.x1-at, hdSans10, w.dim, v.Why)
	case word != "":
		c = d.c(hdErrText)
		d.right(w.x1, y, w.x1-at, hdSans10B, c, word)
	default:
		l := d.look(hdNum10, d.inkOf(v))
		d.valueRight(w.x1, y, 60, &l, d.reading(v, 60, &l))
	}
	const top, h = 34, 8
	n := w.x1 - w.x0
	fillRect(d.sf, w.x0, w.y+top, n, h, blend(d.c(hdDrawerBg), c, 3))
	if v.Why == "" && v.V > 0 {
		share := min(v.V/100, 1)
		fillRect(d.sf, w.x0, w.y+top, max(int(share*float64(n)+.5), 2), h, c)
	}
	for _, x := range [2]int{w.x0, w.x1 - 2} {
		fillRect(d.sf, x, w.y+top-4, 2, h+8, w.dim)
	}
	hdSeen("gauge", w.x0, w.y+top-4, n, h+8)
}

// ---- the list of steps ----

// undoSteps draws what can be done again above the bar "The settings now", and
// below it what a tap takes back: that step and all after it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (d *HD) undoSteps(r image.Rectangle) {
	l := &d.v.Undo
	all := len(l.Undone) + 1 + len(l.Done)
	scrolls := all > touchui.DrawerRows
	x1 := r.Max.X - hdDrawerIn
	if scrolls {
		x1 -= 4
		d.undoBar(r, l.Top, all)
	}
	for k := range touchui.DrawerRows {
		b := touchui.UndoRect(r, k)
		b.Max.X = x1 + hdDrawerIn
		switch n, ok := l.At(k); {
		case ok && n > 0:
			d.undoStep(b, &l.Done[n-1], false)
		case ok && n < 0:
			d.undoStep(b, &l.Undone[-n-1], true)
		case ok:
			d.settingsNow(b, scrolls)
		}
	}
}

// settingsNow draws the bar between what is undone and what is done.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (d *HD) settingsNow(b image.Rectangle, scrolls bool) {
	l := &d.v.Undo
	x, y, room := b.Min.X+hdDrawerIn, b.Min.Y, b.Dx()-2*hdDrawerIn
	fillRect(d.sf, b.Min.X+hdDrawerEdge, y+3, b.Dx()-hdDrawerEdge, 26, d.c(hdChosen))
	d.text(x, d.middle(hdSans10B, y+16), room, hdSans10B, d.c(hdChosenInk), "The settings now")
	hint := "Tap a step to go back"
	switch {
	case scrolls:
		hint = "Tap a step, or drag"
	case len(l.Done) == 0 && len(l.Undone) == 0:
		hint = "No changes yet"
	case len(l.Done) == 0:
		hint = "Tap a step to redo to it"
	}
	d.oneLine(x, y+45, room, hdSans10, d.c(hdDim), hint)
}

// undoBar shows which part of the list is in sight.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) undoBar(r image.Rectangle, top, all int) {
	from, h := r.Min.Y+touchui.DrawerTitleH+4, touchui.DrawerRows*touchui.DrawerRowH-8
	x := r.Max.X - 6
	at, long := from+top*h/all, max(touchui.DrawerRows*h/all, 12)
	at = min(at, from+h-long)
	fillRect(d.sf, x, from, 4, h, d.c(hdHair))
	fillRect(d.sf, x, at, 4, long, d.c(hdDim))
	hdSeen("scroll", x, at, 4, long)
}

// appendAge appends how long ago a step was made, in one whole unit.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-407
func appendAge(b []byte, s float64) []byte {
	unit := " s"
	switch {
	case s >= 48*3600:
		s, unit = s/(24*3600), " d"
	case s >= 3600:
		s, unit = s/3600, " h"
	case s >= 60:
		s, unit = s/60, " min"
	}
	return append(strconv.AppendInt(b, int64(min(s, 999)), 10), unit...)
}

// undoStep draws one step in its place b: its name and age, and what it
// changed.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (d *HD) undoStep(b image.Rectangle, s *touchui.UndoStep, undone bool) {
	x0, x1, y := b.Min.X+hdDrawerIn, b.Max.X-hdDrawerIn, b.Min.Y
	name, room := d.c(hdFg), x1-x0
	word := "undone"
	if undone {
		name = d.c(hdDim)
	} else if word = ""; s.Age >= 0 {
		word = bstr(appendAge(d.buf[:0], s.Age))
	}
	if word != "" {
		n := d.width(hdSans10, word)
		d.right(x1, d.middle(hdSans10, y+18), n, hdSans10, d.c(hdDim), word)
		room -= n + 6
	}
	d.oneLine(x0, y+18, room, hdSans10B, name, s.Name)
	t := append(d.buf[:0], s.From...)
	if s.From != "" && s.To != "" {
		t = append(t, " to "...)
	}
	d.oneLine(x0, y+41, x1-x0, hdSans10, d.c(hdDim), bstr(append(t, s.To...)))
	hline(d.sf, x0, x1-1, b.Max.Y-1, d.c(hdHair))
}
