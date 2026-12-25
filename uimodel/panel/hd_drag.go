// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What fingers drag, pan and pinch. Each gesture has a value where it began and
// a rule that makes a new one of the way since. The value is set as the finger
// moves, but never more often than the scope can take it: what came meanwhile
// waits for Tick, and the last place always counts. The end makes one step.
//
// A knob or a key in the middle of a drag: what was dragged so far is a step,
// the knob makes its own, and the drag goes on from the value there is then.

// hdDrag is the gesture that is under way.
type hdDrag struct {
	id     string // what is dragged; "" nothing
	name   string // its step's name
	row    *row   // its value
	two    gesture.Two
	begin  func(d *hdDrag) // reads the value it starts from
	set    func(d *hdDrag) error
	start  image.Point // where from counts
	at     image.Point
	spread float64 // of a pinch, and spread0 where from counts
	first  float64
	from   float64 // the value at start
	edge   float64 // the edge a cursor was last put on
	aside  float64 // a second one: a window's fixed edge
	ch     int
	moved  bool // at is newer than what was set
	free   time.Time
	nav    bool // it changes no setting

	words         hdWords
	before, after *hdSettings
	n             int               // rows or detents already gone
	no            uint64            // which drag it is
	ground        [maxChans]float64 // where the grounds were when it began
}

// to notes where the fingers are now.
// TRLC-LINKS: REQ-DSO-405
func (d *hdDrag) to(e *gesture.Event) {
	if d.id == "" || e.Target != d.id {
		return
	}
	if d.at != e.At || d.spread != e.Spread {
		d.at, d.spread, d.moved = e.At, e.Spread, true
	}
}

// dx and dy are the way since the start, dy up.
// TRLC-LINKS: REQ-DSO-405
func (d *hdDrag) dx() float64 { return float64(d.at.X - d.start.X) }

// TRLC-LINKS: REQ-DSO-405
func (d *hdDrag) dy() float64 { return float64(d.start.Y - d.at.Y) }

// by is how far a pinch has gone since the start.
// TRLC-LINKS: REQ-DSO-405
func (d *hdDrag) by() float64 { return d.spread / d.first }

// hdRest is the least time between the end of one setting and the next: a slow
// scope must not be given each place of a finger.
const hdRest = 10 * time.Millisecond

// hdDragged is what is dragged, for the goroutine that draws.
type hdDragged struct {
	grip, row, colour string  // the grip and the value's row; "": none
	no                uint64  // another drag has another number
	ch                int     // the channel whose trace moves, from 1; 0: none
	from              float64 // where its ground was
}

// dragSeen is what the picture shows of the drag under way. What two fingers do
// has no place on the plot; the head shows it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-405
func (h *HD) dragSeen() hdDragged {
	d := &h.drag
	if d.id == "" || d.nav || d.row == nil || d.two != gesture.NotTwo {
		return hdDragged{}
	}
	s := hdDragged{grip: d.id, row: d.row.id, colour: "trigger", no: d.no}
	switch {
	case d.ch >= 0:
		s.grip, s.colour, s.ch, s.from = touchui.TargetsGround[d.ch], hdChanTokens[d.ch], d.ch+1, d.ground[d.ch]
	case d.id == hdCursorMarks[0] || d.id == hdCursorMarks[1]:
		s.colour = hdCursorInk
	case d.id != touchui.GripLevel && d.id != touchui.GripPosition: // a value of the drawer, or the zoom's window
		return hdDragged{}
	}
	return s
}

// dragNow sets the value of the last place, if the scope is ready for it.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-417
func (h *HD) dragNow(now time.Time) {
	if d := &h.drag; d.id != "" && d.moved && !now.Before(d.free) {
		h.dragSet()
	}
}

// dragSet sets the value of the last place and shows it.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-417
func (h *HD) dragSet() {
	d := &h.drag
	d.moved = false
	if d.nav {
		_ = d.set(d) // it moves what is shown, which cannot fail
		return
	}
	if auto, search := h.c.hdSweep(); auto || search {
		h.dragStop() // begun meanwhile: the settings are not this finger's now
		h.refuse(choose(auto, "Auto setup is running", "Looking for the bus"), "Lift the finger and drag again")
		return
	}
	err := d.set(d)
	d.after, d.free = h.settings(), h.c.now().Add(hdRest)
	if err != nil {
		h.refuse(d.name, err.Error())
		return
	}
	from, to := d.words.beside(h.words(&hdChange{row: d.row}))
	if from == to && (d.two == gesture.SpreadX || d.two == gesture.SpreadY) && math.Abs(math.Log(d.by())) > hdPinchStep {
		h.ends(&hdChange{name: d.name, row: d.row}, to)
		return
	}
	h.say(HDChange, d.name, hdFromTo(from, to))
}

// hdPinchStep is a pinch, as the logarithm of its factor, that is more than half
// of any step of 1, 2, 5: one that changes nothing is at the range's end.
const hdPinchStep = .55

// dragEnd sets the last place, whatever the scope's pace, and makes the step.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-407
func (h *HD) dragEnd() {
	if h.drag.id == "" {
		return
	}
	if h.drag.moved {
		h.dragSet()
	}
	h.dragStop()
	h.c.afterInput()
}

// dragStop makes the step of what was dragged so far, and forgets the drag.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) dragStop() {
	h.dragStep()
	h.drag = hdDrag{}
}

// dragStep makes the step of what was dragged so far.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func (h *HD) dragStep() {
	d := &h.drag
	if d.id == "" || d.nav || d.after == nil || hdSame(d.before, d.after) {
		return
	}
	from, to := d.words.beside(h.words(&hdChange{row: d.row}))
	h.add(d.name, from, to, false, &hdStep{before: d.before, after: d.after})
}

// breakDrag makes the step of a drag under way before a key or a knob acts.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-408
func (h *HD) breakDrag() {
	if h.drag.id == "" {
		return
	}
	if h.drag.moved && !h.sweeps() {
		h.dragSet()
	}
	h.dragStep()
}

// rebase lets a drag go on from the values there are after a key or a knob. One
// whose thing is gone from the screen is over.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-408
func (h *HD) rebase() {
	d := &h.drag
	if d.id == "" {
		return
	}
	if v := h.look(); v.State.Workspace != h.scr.state.Workspace || v.State.Zoom != h.scr.state.Zoom || h.sweeps() || !h.stillThere(v) {
		h.drag = hdDrag{}
		return
	}
	h.fresh(d)
	d.start, d.first, d.moved, d.n = d.at, d.spread, false, 0
	d.begin(d)
}

// stillThere reports whether what is dragged is still in the picture v.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) stillThere(v *touchui.View) bool {
	d := &h.drag
	switch {
	case d.two != gesture.NotTwo && d.two != gesture.SpreadY, d.id == touchui.TargetList:
		return true
	case d.row != nil && d.ch >= 0:
		return v.State.On[d.ch]
	case d.id == hdCursorMarks[0] || d.id == hdCursorMarks[1]:
		return h.cursorsOn() && len(v.Marks) > 0 && v.Marks[0].Axis == choose(d.aside == 1, touchui.LevelAxis, touchui.TimeAxis)
	}
	if verb, _, _, ok := hdPart(d.id); ok {
		return v.Drawer.ID == h.scr.drawer && v.Drawer.Page == h.scr.page && verb != ""
	}
	return true
}

// fresh takes what a drag needs of the scope as it is now: the settings to come
// back to, the scales and grounds that the screen will have.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) fresh(d *hdDrag) {
	d.after = nil
	if d.nav {
		return
	}
	d.before, d.words = h.settings(), h.words(&hdChange{row: d.row})
	v := h.look()
	s := &h.scr
	for ch := range v.Channels {
		c := &v.Channels[ch]
		s.scale[ch], s.ground[ch], s.invert[ch] = c.Scale.V, c.Ground, c.Invert
	}
}

// dragStart begins the drag of a grip, of the selected trace, or of a list.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-406
func (h *HD) dragStart(e *gesture.Event) {
	h.dragStop() // a drag whose end never came
	d := hdDrag{id: e.Target, start: e.Start, at: e.At, spread: 1, first: 1, moved: true, ch: -1}
	if !h.dragRule(&d) {
		return
	}
	h.take(d)
}

// take begins gesture d.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-417
func (h *HD) take(d hdDrag) {
	if !d.nav && h.sweeping() {
		return
	}
	h.dragNo++
	d.no, d.ground = h.dragNo, h.scr.ground
	h.drag = d
	h.fresh(&h.drag)
	h.drag.begin(&h.drag)
	h.dragNow(h.c.now())
}

// dragRule gives d the rule of its target; false when it has none.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (h *HD) dragRule(d *hdDrag) bool {
	for ch := range maxChans {
		if d.id == touchui.TargetsTrace[ch] || d.id == touchui.TargetsGround[ch] {
			h.u.Selected = ch
			h.positionRule(d, ch)
			return true
		}
	}
	switch d.id {
	case touchui.GripLevel:
		h.levelRule(d)
	case touchui.GripPosition:
		h.delayRule(d, 1)
	case touchui.GripDivider:
		h.dividerRule(d)
	case touchui.GripZoomWindow, touchui.GripZoomFrom, touchui.GripZoomTo:
		h.windowRule(d)
	case hdCursorMarks[0], hdCursorMarks[1]:
		h.cursorRule(d, b2ic(d.id == hdCursorMarks[1]))
	case touchui.GripMarker, touchui.GripSecond:
		h.markerRule(d, d.id == touchui.GripSecond)
	case touchui.TargetList:
		h.listRule(d)
	case hdDrawMath:
		h.refuse("Maths has no position", "It follows its channels")
		return false
	case hdRefIDs[0], hdRefIDs[1]:
		h.refuse("A reference has no position", "It follows its channel")
		return false
	default:
		if h.scr.drawer == hdDrawUndo && strings.Contains(d.id, "done.") {
			h.stepsRule(d)
			return true
		}
		return h.partRule(d)
	}
	return true
}

// stepsRule drags the Undo list: up for the older steps.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407
func (h *HD) stepsRule(d *hdDrag) {
	d.nav = true
	d.begin = func(d *hdDrag) {
		h.look() // which leaves it where the list ends
		d.from = float64(h.u.Scrolled)
	}
	d.set = func(d *hdDrag) error {
		h.u.Scrolled = int(d.from + math.Round(d.dy()/touchui.DrawerRowH))
		return nil
	}
}

// divs is the value of d.from plus the way up in divisions of channel ch.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) divs(d *hdDrag, ch int) float64 {
	f := &h.scr.frame
	up := d.dy() * 8 / float64(max(f.Plot.Dy()-f.Ruler, 1)) * h.scr.scale[ch]
	if h.scr.invert[ch] {
		up = -up
	}
	return d.from + up
}

// shownAt is the display's place, in divisions, that a grip at div has: at the
// plot's edge when it lies off it.
// TRLC-LINKS: REQ-DSO-405
func shownAt(div float64) float64 { return clampF(div, -4, 4) }

// positionRule drags a channel up and down.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) positionRule(d *hdDrag, ch int) {
	d.name, d.row, d.ch = hdRowName(hdOffsetIDs[ch]), rowByID[hdOffsetIDs[ch]], ch
	d.begin = func(d *hdDrag) {
		h.with(func(f *hdFill) { d.from = f.s.offV[ch] * f.s.probe[ch] })
		if g := h.scr.ground[ch]; g != shownAt(g) { // off the plot: from the edge, where the grip stands
			d.from = shownAt(g) * h.scr.scale[ch] * choose(h.scr.invert[ch], -1.0, 1)
		}
	}
	d.set = func(d *hdDrag) error { return h.c.setOffsetTip(ch, h.divs(d, ch)) }
}

// levelRule drags the trigger's level.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) levelRule(d *hdDrag) {
	d.name, d.row = hdRowName(hdRowLevel), rowByID[hdRowLevel]
	src := func() int { return h.c.chOf(h.c.eng.Snapshot().TrigSource) }
	d.begin = func(d *hdDrag) {
		ch := src()
		h.with(func(f *hdFill) { d.from = f.s.trigV })
		d.from = h.scr.onPlot(ch, d.from)
	}
	d.set = func(d *hdDrag) error { return h.c.setTrigLevelV(h.divs(d, src())) }
}

// onPlot is volts v of channel ch, or those of the plot's edge that v is beyond.
// TRLC-LINKS: REQ-DSO-405
func (s *hdScreen) onPlot(ch int, v float64) float64 {
	if !(s.scale[ch] > 0) {
		return v
	}
	sign := choose(s.invert[ch], -1.0, 1)
	div := s.ground[ch] + sign*v/s.scale[ch]
	if div == shownAt(div) {
		return v
	}
	return sign * (shownAt(div) - s.ground[ch]) * s.scale[ch]
}

// delayRule drags the trigger's place; way is 1 for the grip and for two
// fingers. In a Zoom, and in the FFT, the horizontal position is that of the
// zoom's window: it goes along, so that what is under the finger stays there.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-408
func (h *HD) delayRule(d *hdDrag, way float64) {
	if h.near() { // the window about a packet, which is no setting
		w, dx := h.scr.window[1]-h.scr.window[0], float64(max(h.scr.frame.Plot.Dx(), 1))
		d.nav = true
		d.begin = func(d *hdDrag) { d.from = h.scr.pan }
		d.set = func(d *hdDrag) error { h.u.Near.Pan = d.from - way*d.dx()/dx*w; return nil }
		return
	}
	if h.zoomed() {
		d.name, d.row = h.panName(), rowByID[hdRowZoomPos]
		d.begin = func(d *hdDrag) { d.from, d.aside = h.zoomAt(), h.shownPart() }
		d.set = func(d *hdDrag) error {
			return h.c.setZoomOff(d.from - way*d.dx()/float64(max(h.scr.frame.Plot.Dx(), 1))*d.aside)
		}
		return
	}
	d.name, d.row = hdRowName(hdRowTrigPos), rowByID[hdRowTrigPos]
	d.begin = func(d *hdDrag) {
		f := &h.scr.frame
		from, to := f.Seen()
		h.with(func(x *hdFill) { d.from = x.s.st.TrigPosFrac })
		if d.id == touchui.GripPosition {
			d.from = clampF(d.from, from, to)
		}
	}
	d.set = func(d *hdDrag) error { return h.c.setTrigPos(d.from + way*d.dx()/(10*h.scr.frame.DivPx)) }
}

// zoomAt is the zoom window's place.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) zoomAt() float64 {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	return h.c.zoomOff
}

// shownPart is how much of the record, or of the spectrum, the plot shows.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) shownPart() float64 {
	if h.scr.state.Workspace == touchui.FFT {
		return 1 / float64(h.zoom())
	}
	return h.scr.zoomed[1] - h.scr.zoomed[0]
}

// windowRule drags the zoom's window, or one of its edges.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) windowRule(d *hdDrag) {
	s := &h.scr
	full := s.window[1] - s.window[0]
	part := func(d *hdDrag) float64 { return d.dx() / float64(max(s.frame.Overview.Dx(), 1)) * full }
	if d.id == touchui.GripZoomWindow {
		d.name, d.row = h.panName(), rowByID[hdRowZoomPos]
		d.begin = func(d *hdDrag) { d.from = h.zoomAt() }
		d.set = func(d *hdDrag) error { return h.c.setZoomOff(d.from + part(d)) }
		return
	}
	left := d.id == touchui.GripZoomFrom
	d.name, d.row = "Zoom", rowByID[hdRowZoom]
	d.begin = func(d *hdDrag) { // the window's width, and its other edge from the trigger
		d.from = full / float64(h.zoom())
		d.aside = h.zoomAt() + choose(left, .5, -.5)*d.from
	}
	d.set = func(d *hdDrag) error {
		w := d.from + choose(left, -1.0, 1)*part(d)
		z := hdNearestZoom(full/max(w, full/1000), 2)
		err := h.c.setZoom(z)
		_ = h.c.setZoomOff(d.aside + choose(left, -.5, .5)*full/float64(z)) // cannot fail
		return err
	}
}

// hdNearestZoom is the factor nearest to want, by ratio, of those from least.
// TRLC-LINKS: REQ-DSO-405
func hdNearestZoom(want float64, least int) int {
	best, way := least, math.Inf(1)
	for _, z := range zoomFactors {
		if w := math.Abs(math.Log(want / float64(z))); z >= least && w < way {
			best, way = z, w
		}
	}
	return best
}

// cursorRule drags a cursor's flag.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) cursorRule(d *hdDrag, k int) {
	h.c.mu.Lock()
	volts, ch := h.c.curType == 1, h.c.curVCh
	h.c.curSel = k
	h.c.mu.Unlock()
	d.name, d.row, d.aside = hdRowName(cursorRowID(k)), rowByID[cursorRowID(k)], float64(b2ic(volts))
	s := &h.scr
	d.begin = func(d *hdDrag) {
		h.with(func(f *hdFill) { d.from = d.row.val(f.s) })
		if volts {
			d.from = s.onPlot(h.c.chOf(ch), d.from)
			return
		}
		win := choose(s.state.Zoom, s.zoomed, s.window)
		if s.seconds > 0 {
			d.from = clampF(d.from, (win[0]-s.at)*s.seconds, (win[1]-s.at)*s.seconds)
		}
	}
	d.set = func(d *hdDrag) error {
		if volts {
			h.c.setCursorAt(k, h.divs(d, h.c.chOf(ch)))
			return nil
		}
		h.c.setCursorAt(k, h.snapped(d.from+d.dx()*s.pixelS()))
		return nil
	}
}

// dividerRule drags the divider between trace and list. It is no setting.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (h *HD) dividerRule(d *hdDrag) {
	st, ws := h.scr.state, h.scr.state.Workspace
	d.nav, d.n = true, h.u.Split[ws]
	y := h.scr.frame.List.Min.Y
	d.begin = func(d *hdDrag) { d.from = float64(y) }
	d.set = func(d *hdDrag) error {
		st.SplitRow = max(int(d.from-d.dy()), 1)
		f := touchui.LayoutOf(st)
		y = f.List.Min.Y
		h.u.Split[ws] = y
		return nil
	}
}

// listRule drags a list: up for the rows below. The chosen row stays chosen,
// in sight or not; a knob or an arrow brings it back.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (h *HD) listRule(d *hdDrag) {
	s := &h.scr
	ws := s.state.Workspace
	high, fits := touchui.PeakRowH, touchui.PeakRows
	if ws != touchui.FFT {
		high, fits = touchui.ListRowH(ws, false), touchui.ListFits(&s.frame, ws)
	}
	d.nav = true
	first := s.first
	d.begin = func(d *hdDrag) { d.from = float64(first[0]) }
	d.set = func(d *hdDrag) error {
		if first[1] <= fits {
			h.say(HDChange, "The whole list is in sight", "")
			return nil
		}
		h.u.First[ws] = clampInt(int(d.from+math.Round(d.dy()/float64(high))), 1, max(1, first[1]-fits+1))
		return nil
	}
}

// hdDetentPx is a finger's way for one step of a value it slides on.
const hdDetentPx = 12

// partRule drags a part of the drawer: its page, or a value to slide on.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-412
func (h *HD) partRule(d *hdDrag) bool {
	verb, n, _, ok := hdPart(d.id)
	if !ok {
		return false
	}
	if verb == "page" || verb == "pick" { // the names of a list drawer turn its page as well
		d.nav = true
		d.begin = func(*hdDrag) {}
		d.set = func(d *hdDrag) error { // a page a swipe, up for the next
			if d.n == 0 && math.Abs(d.dy()) >= gesture.StartPx {
				d.n = 1
				h.turnPage(choose(d.dy() > 0, 1, -1))
			}
			return nil
		}
		return true
	}
	seen := h.scr.rows[n]
	if h.u.Drawer != h.scr.drawer || seen.kind != touchui.Stepper || rowByID[seen.row] == nil {
		return false
	}
	if seen.off != "" {
		h.refuse(seen.label, seen.off)
		return false
	}
	h.u.Adjust = seen.row
	r := rowByID[seen.row]
	d.name, d.row = hdRowName(r.id), r
	d.begin = func(*hdDrag) {}
	d.set = func(d *hdDrag) error {
		k := int(d.dx()+d.dy()) / hdDetentPx
		if k == d.n {
			return nil
		}
		by := k - d.n
		d.n = k
		if r.id == hdRowTrigPos { // as stepShown
			by = -by
		}
		return h.stepOnce(r, by)
	}
	return true
}

// pinchStart begins a gesture of two fingers.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) pinchStart(e *gesture.Event) {
	h.dragStop()
	d := hdDrag{id: e.Target, two: e.Two, start: e.Start, at: e.At, spread: e.Spread, first: 1, moved: true, ch: -1}
	fft := h.scr.state.Workspace == touchui.FFT
	switch e.Two {
	case gesture.PanX:
		if fft && !h.zoomed() {
			h.refuse("The whole span is shown", "Pinch sideways narrows it")
			return
		}
		h.delayRule(&d, 1)
	case gesture.SpreadX:
		h.spreadRule(&d, fft)
	case gesture.SpreadY:
		ch := hdInt(e.Target[len(e.Target)-1:]) - 1
		if ch < 0 || ch >= h.c.nch {
			return
		}
		h.u.Selected = ch
		h.scaleRule(&d, ch)
	case gesture.NotTwo:
		return
	}
	h.take(d)
}

// spreadRule pinches the time/div, in a Zoom and in the FFT the factor.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) spreadRule(d *hdDrag, fft bool) {
	if h.near() {
		first := float64(hdNearFactors[h.scr.near])
		d.nav = true
		d.begin = func(*hdDrag) {}
		d.set = func(d *hdDrag) error {
			k := 0
			for i, f := range hdNearFactors {
				if math.Abs(math.Log(first*d.by()/float64(f))) < math.Abs(math.Log(first*d.by()/float64(hdNearFactors[k]))) {
					k = i
				}
			}
			h.nearTo(k)
			return nil
		}
		return
	}
	if fft || h.zoomed() {
		d.name, d.row = choose(fft, hdSpanName, "Zoom"), rowByID[hdRowZoom]
		under := 0. // where the fingers' middle is on the plot, from its middle
		d.begin = func(d *hdDrag) {
			d.from = float64(h.zoom())
			under = clampF(float64(d.at.X-h.scr.frame.Plot.Min.X)/float64(max(h.scr.frame.Plot.Dx(), 1)), 0, 1) - .5
			w := 1 / d.from
			d.aside = clampF(h.zoomAt(), (w-1)/2, (1-w)/2) + under*w
		}
		d.set = func(d *hdDrag) error {
			z := hdNearestZoom(d.from*d.by(), choose(fft, 1, 2))
			err := h.c.setZoom(z)
			if fft { // what is between the fingers stays there
				_ = h.c.setZoomOff(d.aside - under/float64(z)) // cannot fail
			}
			return err
		}
		return
	}
	d.name, d.row = hdRowName(hdRowTdiv), rowByID[hdRowTdiv]
	d.begin = func(d *hdDrag) { d.from = h.c.eng.Snapshot().TdivSet() }
	d.set = func(d *hdDrag) error { return h.c.setTdivIdx(hdNearest(h.c.tdivs, d.from/d.by())) }
}

// scaleRule pinches a channel's scale.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) scaleRule(d *hdDrag, ch int) {
	r := rowByID[hdVdivIDs[ch]]
	d.name, d.row, d.ch = hdRowName(r.id), r, ch
	d.begin = func(d *hdDrag) { d.from = h.scr.scale[ch] }
	d.set = func(d *hdDrag) error {
		at := 0
		h.with(func(f *hdFill) { at = hdNearest(f.s.tipLadder(ch), d.from/d.by()) })
		return h.c.setVdivPos(ch, at)
	}
}

// hdNearest is the place in l of the value nearest to want, by ratio.
// TRLC-LINKS: REQ-DSO-405
func hdNearest(l []float64, want float64) int {
	best, way := 0, math.Inf(1)
	for i, x := range l {
		if w := math.Abs(math.Log(want / x)); w < way {
			best, way = i, w
		}
	}
	return best
}

// cancel takes back what the gesture on target id did.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) cancel(id string) {
	h.pressed(id)
	d := &h.drag
	if d.id == "" || d.id != id {
		return
	}
	if d.nav {
		if id == touchui.GripDivider {
			h.u.Split[h.workspace()] = d.n
		}
		h.drag = hdDrag{}
		return
	}
	before, after, name := d.before, d.after, d.name
	h.drag = hdDrag{}
	if after != nil && !hdSame(before, after) && !h.sweeps() {
		h.restore(after, before)
		h.say(HDChange, name, "Back where it was")
	}
}
