// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"slices"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The head: tabs, run state, trigger, time, memory or a notice, Undo. In Focus
// and in a saved picture it holds the channels too.

// The head's two lines of text.
const (
	hdLine1 = 21
	hdLine2 = 41
)

// The tabs, in the order of touchui.Workspace.
var (
	hdTabWords = [...]string{"Scope", "Bus", "FFT", "Measure", "Mask"}
	hdTabIcons = [...]string{"scope", "bus", "fft", "measure", "mask"}
)

// head draws the head of every state but Focus and a saved picture.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404, REQ-DSO-408, REQ-DSO-410
func (d *HD) head() {
	for i := range hdTabWords {
		d.tab(i)
	}
	h := &d.fr.HeadCells
	for i := touchui.HeadRun; i <= touchui.HeadUndo; i++ {
		d.hairline(h[i].Min.X, h[i])
	}
	d.runCell(h[touchui.HeadRun])
	d.triggerCell(h[touchui.HeadTrigger])
	d.timeCell(h[touchui.HeadTime])
	if d.v.Notice.ID == "" { // it stands there
		d.memoryCell(h[touchui.HeadMemory])
	}
	d.undoKey(h[touchui.HeadUndo])
}

// tab draws workspace i's tab. The one that is open is chosen; an arrow in it
// says that its drawer is closed and a tap brings it back.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) tab(i int) {
	r, ink := d.fr.HeadCells[i], d.c(hdDim)
	if touchui.Workspace(i) == d.v.State.Workspace { //nolint:gosec // one of five
		d.cutBox(r.Min.X, r.Min.Y, r.Dx(), r.Dy()-1, 9, d.c(hdChosen))
		ink = d.c(hdChosenInk)
		if !d.v.State.Drawer {
			d.triangle(r.Max.X-10, 17, 4, hdLeft, ink)
		}
	}
	d.icon(hdTabIcons[i], r.Min.X+(r.Dx()-hdIconW)/2, 7, ink)
	d.mid(r.Min.X+r.Dx()/2, hdLine2, r.Dx()-4, hdSans10, ink, hdTabWords[i])
}

// hdRunWords are the run states' words.
var hdRunWords = [...]string{touchui.Stopped: "Stopped", touchui.Running: "Running", touchui.Waiting: "Waiting", touchui.Busy: "Busy"}

// runLook is the run cell's ground and its inks, of the word and of what is less.
// A scope that measures looks as everything else does. One that has stopped, and
// one that waits, is seen from across the room: the cell is filled.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) runLook() (fill, ink, dim Color) {
	switch d.runState() {
	case touchui.Stopped:
		return d.c(hdFg), d.c(hdHead), d.c(hdHead)
	case touchui.Waiting:
		return d.pal.wait[0], d.pal.wait[1], d.pal.wait[1]
	case touchui.Running, touchui.Busy:
	}
	return d.c(hdHead), d.c(hdFg), d.c(hdDim)
}

// runGround fills the run cell r.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) runGround(r image.Rectangle) {
	if s := d.runState(); s == touchui.Stopped || s == touchui.Waiting {
		fill, _, _ := d.runLook()
		r.Min.X, r.Max.Y = r.Min.X+1, r.Max.Y-1
		d.rect(r, fill)
		hdSeen("run.fill", r.Min.X, r.Min.Y, r.Dx(), r.Dy())
	}
}

// runCell says in a mark and in words what the acquisition does.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) runCell(r image.Rectangle) {
	x, w := r.Min.X, r.Dx()
	_, ink, dim := d.runLook()
	d.runGround(r)
	d.runMark(x+20, 16)
	d.text(x+36, hdLine1, w-38, hdSans12B, ink, d.runWord())
	d.text(x+10, hdLine2, w-12, hdSans10, dim, d.v.Run.Note)
	if m := &d.v.Mask; d.v.Run.State == touchui.Busy && m.Phase == touchui.MaskBuilding && m.Of > 0 { // how far it is
		fillRect(d.sf, x+1, r.Max.Y-4, w-1, 3, d.c(hdCtrl))
		fillRect(d.sf, x+1, r.Max.Y-4, (w-1)*min(max(m.Built, 0), m.Of)/m.Of, 3, d.c(hdFg))
	}
}

// runWord is what the run cell says.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) runWord() string {
	if d.v.Run.Word != "" {
		return d.v.Run.Word
	}
	return hdRunWords[d.runState()]
}

// runState is the run state, one of the four.
// TRLC-LINKS: REQ-DSO-403
func (d *HD) runState() touchui.RunState { return min(d.v.Run.State, touchui.Busy) }

// runMark is the run state's mark about (x, y), in the colour of its word.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) runMark(x, y int) {
	_, ink, _ := d.runLook()
	switch d.runState() {
	case touchui.Running:
		d.triangle(x+1, y, 9, hdRight, ink)
	case touchui.Stopped:
		fillRect(d.sf, x-7, y-7, 14, 14, ink)
	case touchui.Waiting:
		for i := range 3 {
			fillRect(d.sf, x-8+7*i, y-2, 4, 4, ink)
		}
	case touchui.Busy:
		for i, at := range [8][2]int{{8, 0}, {6, 6}, {0, 8}, {-6, 6}, {-8, 0}, {-6, -6}, {0, -8}, {6, -6}} {
			fillRect(d.sf, x-1+at[0], y-1+at[1], 3, 3, blend(d.c(hdHead), d.c(hdFg), uint32(3+i*12/7)))
		}
	}
	hdSeen("run", x-9, y-9, 19, 19)
}

// look is how a value is written with its figures in face num and colour ink.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func (d *HD) look(num hdFace, ink Color) hdValueLook {
	return hdValueLook{num: num, unit: hdSans10, ink: ink, dim: d.c(hdDim)}
}

// triggerSource draws T, the source and the type's symbol, w pixels from one
// to the next; it returns the column after them.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) triggerSource(x, gap int) int {
	t := &d.v.Trigger
	x = d.chip(x, 16, "T", d.c(hdTrig), d.c(hdBadgeInk)) + gap
	src := min(max(t.Source, 0), 3)
	x = d.chip(x, 16, hdNumbers[src], d.chc(hdCh, src), d.chc(hdChInk, src)) + gap - 1
	d.icon(t.Icon, x, 7, d.c(hdFg))
	return x + hdIconW
}

// hdNumbers are the channels' numbers.
var hdNumbers = [4]string{"1", "2", "3", "4"}

// triggerCell draws the trigger that is set.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408
func (d *HD) triggerCell(r image.Rectangle) {
	t := &d.v.Trigger
	x := d.triggerSource(r.Min.X+10, 4) + 7
	most := r.Max.X - 2
	if t.Level.ID != "" {
		l := d.look(hdNum14, d.inkOf(&t.Level))
		d.value(x, hdLine1, most-x, &l, d.setting(&t.Level, most-x, &l))
		if d.knobOf(t.Level.ID, r.Max.X-11, 34, d.c(hdHead)) {
			most = r.Max.X - 23
		}
	}
	b := append(d.buf[:0], t.Type...)
	if t.Mode != "" {
		b = append(append(b, ", "...), t.Mode...)
	}
	d.text(r.Min.X+10, hdLine2, most-r.Min.X-10, hdSans10, d.c(hdDim), bstr(b))
}

// timeDiv is the time/div of the plot: that of the window about a packet, or
// the one that is set.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404, REQ-DSO-413
func (d *HD) timeDiv() *touchui.Value {
	if t := &d.v.Time; d.v.State.Workspace == touchui.Bus && t.Zoomed.ID != "" {
		return &t.Zoomed
	}
	return &d.v.Time.Div
}

// hdKnobFree is what is free between the arrows of a knob's mark and a text.
const hdKnobFree = 5

// timeCell draws time/div and, always with its word, the delay.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408
func (d *HD) timeCell(r image.Rectangle) {
	t, x := &d.v.Time, r.Min.X+10
	if d.v.State.Zoom && !d.fr.Overview.Empty() { // of what is drawn; the knob's mark is at the factor
		d.perDiv(x, hdLine1, r.Max.X-2-x, hdNum14, &t.Zoomed)
		d.text(x, hdLine2, r.Max.X-2-x, hdSans10, d.c(hdDim), bstr(d.zoomWords(d.buf[:0])))
		return
	}
	div := d.timeDiv()
	d.perDiv(x, hdLine1, r.Max.X-2-x, hdNum14, div)
	room := r.Max.X - 2 - x
	if d.knobOf(div.ID, r.Max.X-hdKnobReach-4, 36, d.c(hdHead)) {
		room = r.Max.X - 2*hdKnobReach - 4 - hdKnobFree - x
	}
	if t.Delay.ID == "" {
		return
	}
	b := append(d.buf[:0], "Delay "...)
	if t.Delay.V > 0 {
		b = append(b, '+')
	}
	d.text(x, hdLine2, room, hdSans10, d.c(hdDim), bstr(appendHDValue(b, &t.Delay, t.Delay.Digits)))
}

// perDiv draws a scale, "5.00 µs/div", and returns the column after it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func (d *HD) perDiv(x, y, room int, num hdFace, v *touchui.Value) int {
	if v.ID == "" {
		return x
	}
	const per = "/div"
	l := d.look(num, d.c(hdFg))
	w := d.width(hdSans10, per)
	x = d.value(x, y, room-w, &l, d.setting(v, room-w, &l))
	return d.text(x, y, w, hdSans10, d.c(hdDim), per)
}

// knobOf draws the mark of the knob that turns value id about (x, y); it
// reports whether one does.
// TRLC-LINKS: REQ-DSO-408
func (d *HD) knobOf(id string, x, y int, ground Color) bool {
	if id == "" {
		return false
	}
	k := d.v.Knobs.Of(id)
	turn := hdTurnA
	switch k {
	case touchui.Vertical:
		turn = hdTurnV
	case touchui.Horizontal:
		turn = hdTurnH
	case touchui.Adjust:
	case touchui.NoKnob:
		return false
	default:
		return false
	}
	d.knob(x, y, turn, d.c(hdFg), ground)
	return true
}

// ---- memory ----

// The strip's place in its cell.
const (
	hdStripY = 23
	hdStripH = 18
)

// memoryCell draws the sample rate, the memory and the record in small.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404
func (d *HD) memoryCell(r image.Rectangle) {
	m := &d.v.Memory
	in := image.Rect(r.Min.X+10, hdStripY, r.Max.X-10, hdStripY+hdStripH)
	half := in.Dx() / 2
	if m.Rate.ID != "" {
		l := d.look(hdNum10, d.inkOf(&m.Rate))
		d.value(in.Min.X, hdLine1-5, half+10, &l, bstr(appendHDTrimmed(d.buf[:0], &m.Rate, min(m.Rate.Digits, 4))))
	}
	if m.Mode != "" {
		d.right(in.Max.X, hdLine1-5, half, hdSans10, d.c(hdChosen), m.Mode)
	} else if m.Depth.ID != "" {
		l := d.look(hdNum10, d.inkOf(&m.Depth))
		d.valueRight(in.Max.X, hdLine1-5, half-14, &l, bstr(appendHDTrimmed(d.buf[:0], &m.Depth, min(m.Depth.Digits, 4))))
	}
	d.strip(in)
}

// appendHDTrimmed is appendHDValue without the zeros at the end of its
// decimals: a rate and a memory are told in round numbers.
// TRLC-LINKS: REQ-DSO-403
func appendHDTrimmed(b []byte, v *touchui.Value, digits int) []byte {
	at := len(b)
	b = appendHDValue(b, v, digits)
	point, end := -1, len(b)
	for i := at; i < len(b); i++ {
		if b[i] == '.' {
			point = i
		}
		if b[i] == ' ' {
			end = i
			break
		}
	}
	if point < 0 {
		return b
	}
	cut := end
	for cut > point && (b[cut-1] == '0' || b[cut-1] == '.') {
		cut--
		if b[cut] == '.' {
			break
		}
	}
	return slices.Delete(b, cut, end)
}

// strip draws the record in small with the part that the plot shows framed.
// Only View.Window tells that part (T1).
// TRLC-LINKS: REQ-DSO-404
func (d *HD) strip(r image.Rectangle) {
	d.rect(r, d.c(hdPlotBg))
	a, b := hdStripWindow(r, d.v.Window)
	d.rect(image.Rect(a, r.Min.Y, b, r.Max.Y), blend(d.c(hdPlotBg), d.c(hdAccent), 3))
	on := 0
	for i := range d.v.Memory.Strip {
		if d.v.Memory.Strip[i].On {
			on++
		}
	}
	lane := 0
	for i := range d.v.Memory.Strip {
		if s := &d.v.Memory.Strip[i]; s.On {
			h := (r.Dy() - 1) / on
			d.miniature(image.Rect(r.Min.X, r.Min.Y+1+lane*h, r.Max.X, r.Min.Y+(lane+1)*h), s)
			lane++
		}
	}
	for _, x := range [2]int{a, b - 2} {
		fillRect(d.sf, x, r.Min.Y-1, 2, r.Dy()+2, d.c(hdAccent))
	}
	hdSeen("strip.window", a, r.Min.Y, b-a, r.Dy())
}

// hdStripWindow is where window w of the record stands on strip r: its own
// columns, but never less than can be seen.
// TRLC-LINKS: REQ-DSO-404
func hdStripWindow(r image.Rectangle, w [2]float64) (from, to int) {
	const least = 6
	at := func(p float64) int {
		if math.IsNaN(p) {
			p = 0
		}
		return r.Min.X + int(min(max(p, 0), 1)*float64(r.Dx())+.5)
	}
	from, to = at(w[0]), at(w[1])
	if to-from < least {
		from = min(max((from+to-least)/2, r.Min.X), r.Max.X-least)
		to = from + least
	}
	return from, to
}

// miniature draws one trace of the strip in r, its least and greatest place at
// the edges.
// TRLC-LINKS: REQ-DSO-404
func (d *HD) miniature(r image.Rectangle, s *touchui.Strip) {
	w, h := r.Dx(), r.Dy()
	least, most := math.Inf(1), math.Inf(-1)
	for i := range s.Low {
		least, most = min(least, float64(s.Low[i])), max(most, float64(s.High[i]))
	}
	if !(most >= least) || math.IsInf(least, 0) || math.IsInf(most, 0) {
		return
	}
	if most-least < 1 { // a quiet line stays one: less than a division does not fill the strip
		mid := (least + most) / 2
		least, most = mid-.5, mid+.5
	}
	row := func(v float32) int {
		return r.Min.Y + min(max(int((most-float64(v))/(most-least)*float64(h-1)+.5), 0), h-1)
	}
	ink := d.chc(hdCh, s.Ch)
	body, edge := blend(d.c(hdPlotBg), ink, 9), Color(0)
	if s.Outline {
		body, edge = blend(d.c(hdPlotBg), ink, 3), blend(d.c(hdPlotBg), ink, 10)
	}
	was := [2]int{h + r.Min.Y, r.Min.Y - 1} // the column before: none
	for x := range w {
		a, b := x*touchui.StripCols/w, max((x+1)*touchui.StripCols/w, x*touchui.StripCols/w+1)
		lo, hi := s.Low[a], s.High[a]
		for i := a + 1; i < b; i++ {
			lo, hi = min(lo, s.Low[i]), max(hi, s.High[i])
		}
		y0, y1 := row(hi), row(lo)
		if x > 0 { // an edge between two columns is drawn from one to the other
			y0, y1, was = min(y0, was[1]), max(y1, was[0]), [2]int{y0, y1}
		} else {
			was = [2]int{y0, y1}
		}
		vline(d.sf, r.Min.X+x, y0, y1, body)
		if edge != 0 {
			d.sf.SetPixel(r.Min.X+x, y0, edge)
			d.sf.SetPixel(r.Min.X+x, y1, edge)
		}
	}
}

// ---- Undo and the notice ----

// undoKey draws Undo. It looks empty when nothing can be undone; the mark in
// its corner says that it can be held for the list.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (d *HD) undoKey(r image.Rectangle) {
	ink, hold := d.c(hdFg), d.c(hdFg)
	if len(d.v.Undo.Done) == 0 {
		ink = d.c(hdEmpty)
		if len(d.v.Undo.Undone) == 0 {
			hold = ink
		}
	}
	d.key(r, "undo", "Undo", ink)
	for i := range 6 {
		hline(d.sf, r.Max.X-4-i, r.Max.X-4, r.Max.Y-9+i, hold)
	}
}

// key draws a key of the head: an icon over its word.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) key(r image.Rectangle, icon, word string, ink Color) {
	x := (r.Min.X + r.Max.X) / 2
	d.icon(icon, x-10, 7, ink)
	d.mid(x, hdLine2, r.Dx()-2, hdSans10, ink, word)
}

// notice draws the notice, in its place in every state but a saved picture. A
// refusal has the colours of one; an arrow says that a tap does something.
// TRLC-LINKS: REQ-DSO-417
func (d *HD) notice() {
	n, r := &d.v.Notice, d.fr.Notice
	if n.ID == "" || r.Empty() {
		return
	}
	ink, fill := d.c(hdFg), d.c(hdCtrl)
	if n.Refusal {
		ink, fill = d.c(hdDangerFg), d.c(hdDangerBg)
	}
	d.rect(image.Rect(r.Min.X+1, r.Min.Y, r.Max.X, r.Max.Y-1), fill)
	fillRect(d.sf, r.Min.X+1, r.Min.Y, 4, r.Dy()-1, ink)
	x, room := r.Min.X+11, r.Dx()-13
	if n.Act != "" {
		d.chevron(r.Max.X-11, (r.Min.Y+r.Max.Y)/2-1, 5, hdRight, ink)
		room -= 18
	}
	if r.Min.Y >= d.fr.Plot.Min.Y { // Focus has it on the plot
		hdSeen("notice", r.Min.X, r.Min.Y, r.Dx(), r.Dy())
	}
	if n.Line2 == "" {
		d.text(x, d.middle(hdSans10B, (r.Min.Y+r.Max.Y)/2), room, hdSans10B, ink, n.Line1)
	} else {
		d.text(x, r.Min.Y+hdLine1, room, hdSans10B, ink, n.Line1)
		d.text(x, r.Min.Y+hdLine2, room, hdSans10, ink, n.Line2)
	}
	rest := touchui.NoticeRest(&d.fr, n)
	if rest.Empty() {
		return
	}
	d.rect(rest, fill)
	hdSeen("notice", rest.Min.X, rest.Min.Y, rest.Dx(), rest.Dy())
	fillRect(d.sf, rest.Min.X, rest.Min.Y, 4, rest.Dy(), ink)
	for i := range rest.Dy() / touchui.NoticeLineH {
		d.text(rest.Min.X+10, d.middle(hdSans10, rest.Min.Y+4+i*touchui.NoticeLineH+touchui.NoticeLineH/2), rest.Dx()-12, hdSans10, ink, n.More[i])
	}
}

// ---- Focus and the saved picture ----

// focusHead is the one row above the plot of Focus and of a saved picture: the
// channels with their first reading, trigger and time, and in Focus the run
// state and the three keys.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408, REQ-DSO-410
func (d *HD) focusHead() {
	stands := image.Rectangle{} // the notice, which covers what is under it
	if d.v.Notice.ID != "" {
		stands = d.fr.Notice
	}
	for ch := range hdNumbers {
		if r := d.fr.Cells[ch]; !r.Overlaps(stands) {
			d.focusChannel(ch, r)
		}
	}
	h := &d.fr.HeadCells
	if !h[touchui.HeadTrigger].Overlaps(stands) {
		d.focusTrigger(h[touchui.HeadTrigger])
	}
	if d.v.State.Print {
		return
	}
	run := h[touchui.HeadRun]
	d.hairline(run.Min.X, run)
	_, ink, _ := d.runLook()
	d.runGround(run)
	d.runMark((run.Min.X+run.Max.X)/2, 15)
	d.mid((run.Min.X+run.Max.X)/2+1, hdLine2, run.Dx()-3, hdSans10, ink, hdRunWords[d.runState()])
	d.hairline(h[touchui.HeadLeave].Min.X, h[touchui.HeadLeave])
	d.key(h[touchui.HeadLeave], "leave", "Leave", d.c(hdFg))
	d.hairline(h[touchui.HeadPicture].Min.X, h[touchui.HeadPicture])
	d.key(h[touchui.HeadPicture], "picture", "Picture", d.c(hdFg))
	d.hairline(h[touchui.HeadUndo].Min.X, h[touchui.HeadUndo])
	d.undoKey(h[touchui.HeadUndo])
}

// focusTrigger draws the trigger and below it the time/div.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408
func (d *HD) focusTrigger(r image.Rectangle) {
	d.hairline(r.Min.X, r)
	v := &d.v.Trigger
	x := d.triggerSource(r.Min.X+4, 1) + 1
	if v.Level.ID != "" {
		l := d.look(hdNum12, d.inkOf(&v.Level))
		d.value(x, hdLine1, r.Max.X-1-x, &l, d.setting(&v.Level, r.Max.X-1-x, &l))
	}
	room := r.Dx() - 10
	if d.v.State.Print && d.v.Clock != "" { // when it was
		w := d.width(hdSans10, d.v.Clock)
		d.right(r.Max.X-6, hdLine2+2, w, hdSans10, d.c(hdDim), d.v.Clock)
		room -= w + 10
	}
	if !d.v.State.Print && d.knobOf(d.v.Time.Div.ID, r.Max.X-hdKnobReach-4, 38, d.c(hdHead)) {
		room = r.Dx() - 2*hdKnobReach - 4 - hdKnobFree - 8
	}
	d.perDiv(r.Min.X+8, hdLine2+3, room, hdNum12, &d.v.Time.Div)
}

// focusChannel draws channel ch's cell in the head.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408, REQ-DSO-410
func (d *HD) focusChannel(ch int, r image.Rectangle) {
	k, x := &d.v.Channels[ch], r.Min.X
	if !d.v.State.On[ch] {
		fillRect(d.sf, x, r.Min.Y, 5, r.Dy()-1, d.offEdge(ch))
		d.mid(x+19, d.middle(hdSans12B, 15), 24, hdSans12B, d.chc(hdChOff, ch), hdNumbers[ch])
		d.text(x+36, d.middle(hdSans12, 15), r.Dx()-40, hdSans12, d.c(hdOffInk), "Off")
		return
	}
	fillRect(d.sf, x, r.Min.Y, 5, r.Dy()-1, d.chc(hdCh, ch))
	ink := d.chc(hdChText, ch)
	if ch == d.v.Selected && !d.v.State.Print {
		d.cutBox(x+8, 3, 22, 22, 5, d.chc(hdCh, ch))
		ink = d.chc(hdChInk, ch)
		d.knobOf(k.Scale.ID, x+19, 36, d.c(hdHead))
	}
	d.mid(x+19, d.middle(hdSans12B, 15), 22, hdSans12B, ink, hdNumbers[ch])
	if k.Invert {
		d.inverted(x+19, 5, ink)
	}
	at, room := x+36, r.Dx()-38
	first := &k.Readings[0]
	if first.ID != "" {
		l := d.look(hdNum21, d.inkOf(first))
		d.value(at, hdLine1+3, room, &l, d.reading(first, room, &l))
	}
	word, face, c := hdShortName(first.ID), hdSans10, d.c(hdDim)
	if k.Clipped {
		word, face, c = k.Alarm(), hdSans10B, d.c(hdErrText)
	}
	w := d.width(face, word)
	d.focusScale(at, room-w-6, &k.Scale)
	d.right(r.Max.X-2, hdLine2+3, w, face, c, word)
}

// focusScale draws a channel's scale from column x on; without its "/div"
// where a word needs that room.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func (d *HD) focusScale(x, room int, v *touchui.Value) {
	if v.ID == "" {
		return
	}
	l := d.look(hdNum12, d.c(hdFg))
	s := d.setting(v, room, &l)
	per := d.valueWidth(&l, s)+d.width(hdSans10, "/div") <= room
	x = d.value(x, hdLine2+3, room, &l, s)
	if per {
		d.text(x, hdLine2+3, d.width(hdSans10, "/div"), hdSans10, d.c(hdDim), "/div")
	}
}

// offEdge is the edge of a channel that is off.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) offEdge(ch int) Color { return blend(d.c(hdDock), d.chc(hdCh, ch), 6) }
