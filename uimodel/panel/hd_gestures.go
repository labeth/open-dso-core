// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"image"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// ---- targets ----

// What can be hit, by id. A renderer that lists its own targets
// (HDOptions.Targets) uses the same ones:
//
//	head.0 to head.11       Frame.HeadCells; head.3n and dock cells are Buttons
//	dock.0 to dock.5        Frame.Cells; a channel's right half is dock.N.read
//	cut                     the mark "2 div hidden"
//	bar.less more off       Zoom's bar
//	errors                  "Errors only" in the packets' header
//	act.1 act.2 ...         Measure.Actions, Bus.Actions
//	close                   the cross or the arrow of a drawer
//	less:N more:N           a Stepper's keys; N is its place in Drawer.Rows, from 1
//	value:N                 its underlined value, a Grip
//	pick:N.M                button M of a Choice, or of an Action with options
//	row:N                   a row that is one button: Switch, Action, Remove, Link
//	page:N                  the page row, a Grip
//	done.N undone.N         a step of the Undo drawer, 1 beside the bar
//	list                    the packets or measurements, a Grip
//	trace.1 to trace.4      SelectedTrace or Trace
//	plot                    Plot
//
// and the grips by their own (touchui.GripsOf).
const (
	hdTargetPlot  = "plot"
	hdTargetList  = "list"
	hdTargetCut   = "cut"
	hdTargetClose = "close"
	hdTargetErrs  = "errors"
	hdTargetLess  = "bar.less"
	hdTargetMore  = "bar.more"
	hdTargetOff   = "bar.off"
)

// hdMostSteps is how many steps the Undo drawer shows beside the bar.
const hdMostSteps = hdDrawerRows - 1

// hdPicks is how many buttons a control may have.
const hdPicks = hdListLen

// hdIDs are the numbered ids, made once.
var hdIDs = struct {
	head                         [touchui.HeadCount]string
	dock                         [touchui.CellCount]string
	read, trace                  [maxChans]string
	less, more, value, row, page [hdDrawerRows]string
	pick                         [hdDrawerRows][hdPicks]string
	act                          [4]string
	done, undone                 [hdMostSteps]string
}{}

// init makes the ids.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func init() {
	number := func(l []string, before, after string, from int) {
		for i := range l {
			l[i] = before + itoa(i+from) + after
		}
	}
	d := &hdIDs
	number(d.head[:], "head.", "", 0)
	number(d.dock[:], "dock.", "", 0)
	number(d.read[:], "dock.", ".read", 0)
	number(d.trace[:], "trace.", "", 1)
	number(d.less[:], "less:", "", 1)
	number(d.more[:], "more:", "", 1)
	number(d.value[:], "value:", "", 1)
	number(d.row[:], "row:", "", 1)
	number(d.page[:], "page:", "", 1)
	for i := range d.pick {
		number(d.pick[i][:], "pick:"+itoa(i+1)+".", "", 1)
	}
	number(d.act[:], "act.", "", 1)
	number(d.done[:], "done.", "", 1)
	number(d.undone[:], "undone.", "", 1)
}

// hdPlaced adds a target that is somewhere.
// TRLC-LINKS: REQ-DSO-401
func hdPlaced(out []gesture.Target, id string, r image.Rectangle, a gesture.Area) []gesture.Target {
	if r.Empty() {
		return out
	}
	return append(out, gesture.Target{R: r, ID: id, Area: a})
}

// HDTargets appends to out what can be hit in the picture v with frame f, but
// for the traces, which only the drawing goroutine knows. It serves until each
// renderer lists its own, and the tests. It allocates nothing while out has
// room.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-405, REQ-DSO-416
func HDTargets(f *touchui.Frame, v *touchui.View, out []gesture.Target) []gesture.Target {
	if v.State.Print {
		return out
	}
	d := &hdIDs
	for i, r := range f.HeadCells {
		out = hdPlaced(out, d.head[i], r, gesture.Button)
	}
	for i, r := range f.Cells {
		if i < maxChans && !v.State.Focus && r.Dx() >= 2*touchTargetPx {
			mid := (r.Min.X + r.Max.X) / 2
			out = hdPlaced(out, d.read[i], image.Rect(mid, r.Min.Y, r.Max.X, r.Max.Y), gesture.Button)
			r.Max.X = mid
		}
		out = hdPlaced(out, d.dock[i], r, gesture.Button)
	}
	var room [16]touchui.Grip
	grips := touchui.GripsOf(f, v, room[:0])
	out = hdPlaced(out, hdTargetCut, touchui.CutMark(f, grips), gesture.Button)
	for i := range grips {
		out = hdPlaced(out, grips[i].ID, grips[i].R, gesture.Grip)
	}
	if v.State.Zoom && !f.Bar.Empty() {
		b, x := f.Bar, (f.Bar.Min.X+f.Bar.Max.X)/2
		out = hdPlaced(out, hdTargetLess, image.Rect(x-160, b.Min.Y, x-100, b.Max.Y), gesture.Button)
		out = hdPlaced(out, hdTargetMore, image.Rect(x, b.Min.Y, x+60, b.Max.Y), gesture.Button)
		out = hdPlaced(out, hdTargetOff, image.Rect(x+80, b.Min.Y, x+160, b.Max.Y), gesture.Button)
	}
	if l := f.List; !l.Empty() {
		head := image.Rect(l.Min.X, l.Min.Y, l.Max.X, l.Min.Y+hdListHead)
		if v.State.Workspace == touchui.Bus {
			out = hdPlaced(out, hdTargetErrs, image.Rect(head.Min.X, head.Min.Y, head.Min.X+140, head.Max.Y), gesture.Button)
		}
		for i := range min(len(v.Measure.Actions), 2) {
			x := head.Max.X - 140*(2-i)
			out = hdPlaced(out, d.act[i], image.Rect(x, head.Min.Y, x+140, head.Max.Y), gesture.Button)
		}
		out = hdPlaced(out, hdTargetList, image.Rect(l.Min.X, head.Max.Y, l.Max.X, l.Max.Y), gesture.Grip)
	}
	if v.State.Drawer && !f.Drawer.Empty() {
		out = hdDrawerTargets(f.Drawer, v, out)
	}
	return append(out, gesture.Target{R: f.Plot, ID: hdTargetPlot, Area: gesture.Plot})
}

// touchTargetPx is the least side of a target in the touch layout.
const touchTargetPx = 47

// hdDrawerTargets appends the open drawer's controls, each row of the full
// width.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func hdDrawerTargets(r image.Rectangle, v *touchui.View, out []gesture.Target) []gesture.Target {
	d := &hdIDs
	out = hdPlaced(out, hdTargetClose, image.Rect(r.Min.X, r.Min.Y, r.Min.X+touchui.DrawerRowH, r.Min.Y+touchui.DrawerTitleH), gesture.Button)
	at := func(y int) image.Rectangle {
		top := r.Min.Y + touchui.DrawerTitleH + y*touchui.DrawerRowH
		return image.Rect(r.Min.X, top, r.Max.X, top+touchui.DrawerRowH)
	}
	if v.Drawer.ID == hdDrawUndo {
		up := min(len(v.Undo.Undone), (hdDrawerRows-1)/2) // the bar is a row too
		for i := range up {
			out = hdPlaced(out, d.undone[i], at(up-1-i), gesture.Button)
		}
		for i := range min(len(v.Undo.Done), hdDrawerRows-1-up) {
			out = hdPlaced(out, d.done[i], at(up+1+i), gesture.Button)
		}
		return out
	}
	y := 0
	for i := range v.Drawer.Rows {
		if i >= hdDrawerRows {
			break
		}
		ct := &v.Drawer.Rows[i]
		b := at(y)
		y += ct.Height()
		switch ct.Kind {
		case touchui.Stepper:
			key := touchui.DrawerRowH
			out = hdPlaced(out, d.less[i], image.Rect(b.Min.X, b.Min.Y, b.Min.X+key, b.Max.Y), gesture.Button)
			out = hdPlaced(out, d.value[i], image.Rect(b.Min.X+key, b.Min.Y, b.Max.X-key, b.Max.Y), gesture.Grip)
			out = hdPlaced(out, d.more[i], image.Rect(b.Max.X-key, b.Min.Y, b.Max.X, b.Max.Y), gesture.Button)
		case touchui.More:
			out = hdPlaced(out, d.page[i], b, gesture.Grip)
		case touchui.Choice, touchui.Action, touchui.Remove:
			n := min(len(ct.Options), hdPicks)
			if n == 0 {
				out = hdPlaced(out, d.row[i], b, gesture.Button)
			}
			cols := choose(ct.Height() > 1, 2, max(n, 1))
			for k := range n {
				w := b.Dx() / cols
				p := image.Rect(b.Min.X+k%cols*w, b.Min.Y+k/cols*touchui.DrawerRowH, b.Min.X+(k%cols+1)*w, b.Min.Y+(k/cols+1)*touchui.DrawerRowH)
				out = hdPlaced(out, d.pick[i][k], p, gesture.Button)
			}
		case touchui.Switch, touchui.Link:
			out = hdPlaced(out, d.row[i], b, gesture.Button)
		case touchui.Gauge, touchui.Text: // nothing to touch
		}
	}
	return out
}

// The rows of a list below its header.
const (
	hdListHead   = 48
	hdPacketH    = 42
	hdPacketTall = 58 // the chosen one
	hdMeasureH   = 40
	hdMeasTall   = 48
)

// HDListRow is the row of the packets' or measurements' list at a place, from
// 1, 0 none. The chosen row stands as near the middle as the list's ends let
// it, so that the rows need no scrolling of their own.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func HDListRow(f *touchui.Frame, v *touchui.View, at image.Point) int {
	n, chosen, low, tall := len(v.Bus.Rows), v.Bus.Chosen, hdPacketH, hdPacketTall
	if v.State.Workspace == touchui.Measure {
		n, chosen, low, tall = len(v.Measure.Rows), v.Measure.Chosen, hdMeasureH, hdMeasTall
	}
	y := at.Y - f.List.Min.Y - hdListHead
	if !at.In(f.List) || y < 0 || n == 0 {
		return 0
	}
	fit := 1 + max(0, f.List.Dy()-hdListHead-tall)/low
	i := clampInt(max(chosen, 1)-1-fit/2, 0, max(0, n-fit))
	for ; i < n; i++ {
		h := choose(i+1 == chosen, tall, low)
		if y < h {
			return i + 1
		}
		y -= h
	}
	return 0
}

// ---- the picture on the screen ----

// hdSeenRow is a drawer's row as it was drawn.
type hdSeenRow struct {
	row, label, off string
	kind            touchui.ControlKind
	options         [hdPicks]string
}

// hdScreen is what the controller must know of the picture the fingers are on.
type hdScreen struct {
	n        uint64
	state    touchui.State
	frame    touchui.Frame
	targets  []gesture.Target
	grips    []touchui.Grip
	drawer   string
	page     int
	rows     [hdDrawerRows]hdSeenRow
	listed   []string // the ids or numbers of the list's rows
	at       float64
	window   [2]float64
	zoomed   [2]float64
	seconds  float64 // the record's length
	scale    [maxChans]float64
	ground   [maxChans]float64
	invert   [maxChans]bool
	selected int
	act      string // what a tap on the notice runs
	rowAt    []hdListPlace
	steps    uint64 // which list of steps it shows
}

// hdListPlace is a row of the list and the screen rows it covers.
type hdListPlace struct {
	y0, y1, n int
}

// fill takes from v, on the goroutine that draws, all that a finger may need.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-404, REQ-DSO-416
func (s *hdScreen) fill(h *HD, v *touchui.View) {
	s.state, s.frame = v.State, touchui.LayoutOf(v.State)
	s.grips = touchui.GripsOf(&s.frame, v, s.grips[:0])
	if h.opt.Targets != nil {
		s.targets = h.opt.Targets(&s.frame, v, s.targets[:0])
	} else {
		s.targets = h.traces(v, &s.frame, HDTargets(&s.frame, v, s.targets[:0]))
	}
	s.drawer, s.page = v.Drawer.ID, v.Drawer.Page
	s.rows = [hdDrawerRows]hdSeenRow{}
	for i := range v.Drawer.Rows {
		if i < len(s.rows) {
			s.rows[i] = hdSeen(&v.Drawer.Rows[i])
		}
	}
	s.at, s.window, s.zoomed, s.selected, s.act = v.Trigger.At, v.Window, v.Zoomed, v.Selected, v.Notice.Act
	for ch := range v.Channels {
		c := &v.Channels[ch]
		s.scale[ch], s.ground[ch], s.invert[ch] = c.Scale.V, c.Ground, c.Invert
	}
	s.steps = h.drawSteps.n
	s.seconds = 10 * v.Time.Div.V
	if f := h.c.view8.Of(h.draw.Frame); f != nil && f.Codes8Len() > 0 {
		if g := hdFrameGeom(f); g.sampleS > 0 && g.valid > 0 {
			s.seconds = float64(g.valid) * g.sampleS
		}
	}
	s.rowAt, s.listed = s.rowAt[:0], s.listed[:0]
	s.list(h, v)
}

// list notes which row of a list stands where.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (s *hdScreen) list(h *HD, v *touchui.View) {
	l := s.frame.List
	if l.Empty() {
		return
	}
	mid := (l.Min.X + l.Max.X) / 2
	last := 0
	for y := l.Min.Y + hdListHead; y < l.Max.Y; y++ {
		n := h.opt.ListRow(&s.frame, v, image.Pt(mid, y))
		if n < 1 || n > max(len(v.Bus.Rows), len(v.Measure.Rows)) {
			last = 0
			continue
		}
		if n == last {
			s.rowAt[len(s.rowAt)-1].y1 = y + 1
			continue
		}
		last = n
		p := hdListPlace{y0: y, y1: y + 1, n: n}
		if v.State.Workspace == touchui.Bus {
			p.n = v.Bus.Rows[n-1].Num
		} else {
			s.listed = append(s.listed, v.Measure.Rows[n-1].ID)
		}
		s.rowAt = append(s.rowAt, p)
	}
}

// hdSeen notes what a control says.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func hdSeen(ct *touchui.Control) hdSeenRow {
	r := hdSeenRow{row: ct.Row, label: ct.Label, off: ct.Off, kind: ct.Kind}
	if ct.Kind == touchui.Choice || ct.Kind == touchui.Action || ct.Kind == touchui.Remove {
		copy(r.options[:], ct.Options)
	}
	return r
}

// copy makes s a copy of from, in the room it has.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (s *hdScreen) copy(from *hdScreen) {
	was := *s
	*s = *from
	s.targets, s.grips = was.targets[:0], was.grips[:0]
	s.listed, s.rowAt = was.listed[:0], was.rowAt[:0]
	s.targets, s.grips = append(s.targets, from.targets...), append(s.grips, from.grips...)
	s.listed, s.rowAt = append(s.listed, from.listed...), append(s.rowAt, from.rowAt...)
}

// The boxes about a trace: so many columns of the record's miniature in one,
// and so much room above and below for a finger.
const (
	hdTraceCols = 4
	hdTraceRoom = 20
)

// traces appends the boxes round the traces of the channels that are on, from
// their miniatures (the drawing goroutine's).
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-416
func (h *HD) traces(v *touchui.View, f *touchui.Frame, out []gesture.Target) []gesture.Target {
	if v.State.Workspace == touchui.FFT || v.State.Print || f.Plot.Empty() {
		return out
	}
	win := v.Window
	if v.State.Zoom {
		win = v.Zoomed
	}
	for ch := range v.Channels {
		k := &h.draw.cache.chans[ch].strip
		if !v.State.On[ch] || !k.On {
			continue
		}
		area := choose(ch == v.Selected, gesture.SelectedTrace, gesture.Trace)
		for i := 0; i < touchui.StripCols; i += hdTraceCols {
			lo, hi := slices.Min(k.Low[i:i+hdTraceCols]), slices.Max(k.High[i:i+hdTraceCols])
			r := image.Rect(
				f.TimeX(float64(i)/touchui.StripCols, win), f.LevelY(float64(hi))-hdTraceRoom,
				f.TimeX(float64(i+hdTraceCols)/touchui.StripCols, win), f.LevelY(float64(lo))+hdTraceRoom,
			)
			out = hdPlaced(out, hdIDs.trace[ch], r.Intersect(f.Plot), area)
		}
	}
	return out
}

// ---- events ----

// hdPress is what a finger found when it landed on a button.
type hdPress struct {
	id     string
	seen   hdSeenRow
	drawer hdStop
	ws     touchui.Workspace
	steps  uint64
}

// play acts on the recogniser's events.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) play() {
	for i := range h.events {
		e := &h.events[i]
		switch e.Kind {
		case gesture.Press:
			h.press(e.Target)
		case gesture.Tap:
			h.tap(e)
		case gesture.DoubleTap:
			h.focus(!h.u.Focus)
		case gesture.Hold:
			h.hold(e)
		case gesture.DragStart:
			h.dragStart(e)
		case gesture.Drag, gesture.Pinch:
			h.drag.to(e)
			h.dragNow(h.c.now())
		case gesture.DragEnd, gesture.PinchEnd:
			h.drag.to(e)
			h.dragEnd()
		case gesture.PinchStart:
			h.pinchStart(e)
		case gesture.Cancel:
			h.cancel(e.Target)
		}
	}
	h.events = h.events[:0]
}

// press notes what the button under the finger says.
// TRLC-LINKS: REQ-DSO-406
func (h *HD) press(id string) {
	p := hdPress{id: id, drawer: hdStop{h.scr.drawer, h.scr.page}, ws: h.scr.state.Workspace, steps: h.scr.steps}
	if _, n, _, ok := hdPart(id); ok {
		p.seen = h.scr.rows[n]
	}
	copy(h.presses[1:], h.presses[:])
	h.presses[0] = p
}

// pressed takes the press of target id off the list.
// TRLC-LINKS: REQ-DSO-406
func (h *HD) pressed(id string) (p hdPress, ok bool) {
	for i := range h.presses {
		if h.presses[i].id == id {
			p = h.presses[i]
			copy(h.presses[i:], h.presses[i+1:])
			h.presses[len(h.presses)-1] = hdPress{}
			return p, true
		}
	}
	return p, false
}

// Lit is the button under a finger, "" none: it is drawn lit.
// TRLC-LINKS: REQ-DSO-406
func (h *HD) Lit() string {
	for i := range h.presses {
		if id := h.presses[i].id; id != "" && h.scr.area(id) == gesture.Button {
			return id
		}
	}
	return ""
}

// area is what target id is in the picture.
// TRLC-LINKS: REQ-DSO-405
func (s *hdScreen) area(id string) gesture.Area {
	for i := range s.targets {
		if s.targets[i].ID == id {
			return s.targets[i].Area
		}
	}
	return gesture.Plot
}

// hdPart takes a drawer target's id apart: its verb, its row and its button,
// both from 0.
// TRLC-LINKS: REQ-DSO-401
func hdPart(id string) (verb string, row, button int, ok bool) {
	verb, rest, ok := strings.Cut(id, ":")
	if !ok {
		return "", 0, 0, false
	}
	a, b, _ := strings.Cut(rest, ".")
	row, button = hdInt(a)-1, max(hdInt(b), 1)-1
	return verb, row, button, row >= 0 && row < hdDrawerRows && button < hdPicks
}

// hdInt is a small number at the end of an id, 0 none.
// TRLC-LINKS: REQ-DSO-401
func hdInt(t string) (n int) {
	for _, c := range []byte(t) {
		if c < '0' || c > '9' || n > 999 {
			return 0
		}
		n = 10*n + int(c-'0')
	}
	return n
}

// hdNth is the number of an id that begins with before; ok false for another.
// TRLC-LINKS: REQ-DSO-401
func hdNth(id, before string) (n int, ok bool) {
	t, ok := strings.CutPrefix(id, before)
	if !ok || t == "" || t[0] < '0' || t[0] > '9' {
		return 0, false
	}
	return hdInt(t), true
}

// tap runs a target.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-406
func (h *HD) tap(e *gesture.Event) {
	id := e.Target
	p, _ := h.pressed(id)
	if verb, n, k, ok := hdPart(id); ok {
		h.tapRow(verb, n, k, &p)
		return
	}
	if n, ok := hdNth(id, "head."); ok {
		h.tapHead(n)
		return
	}
	if n, ok := hdNth(strings.TrimSuffix(id, ".read"), "dock."); ok {
		h.tapDock(n, strings.HasSuffix(id, ".read"))
		return
	}
	for ch := range maxChans {
		if id == hdIDs.trace[ch] || id == hdGroundIDs[ch] {
			h.tapTrace(ch)
			return
		}
	}
	redo, isRedo := hdNth(id, "undone.")
	back, isBack := hdNth(id, "done.")
	switch {
	case !isRedo && !isBack:
	case p.steps != h.steps:
		h.refuse("The list has changed", "Tap again")
		return
	case isRedo:
		h.redo(redo)
		return
	default:
		h.backTo(back)
		return
	}
	if n, ok := hdNth(id, "act."); ok {
		h.listAct(n - 1)
		return
	}
	h.tapPlace(id, e)
}

// hdGroundIDs are the grips of the channels' grounds.
var hdGroundIDs = [maxChans]string{"ground.1", "ground.2", "ground.3", "ground.4"}

// tapPlace runs a target that has no number.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-405
func (h *HD) tapPlace(id string, e *gesture.Event) {
	switch id {
	case hdTargetPlot:
		h.say(HDChange, "Tap twice for Focus", "or hold it for Tools here")
	case hdTargetList:
		h.tapList(e.At.Y)
	case hdTargetCut:
		h.u.Panned = !h.u.Panned
	case hdTargetClose:
		h.closeDrawer()
	case hdTargetErrs:
		h.u.ErrorsOnly = !h.u.ErrorsOnly
		h.say(HDChange, "Packets", choose(h.u.ErrorsOnly, "Errors only", "All"))
	case hdTargetLess:
		h.zoomBy(-1)
	case hdTargetMore:
		h.zoomBy(1)
	case hdTargetOff:
		h.setRow(rowByID[hdRowZoom], 1)
	case touchui.GripDivider:
		h.say(HDChange, "Drag it up or down", "More trace or more list")
	case touchui.GripZoomFrom, touchui.GripZoomTo, touchui.GripZoomWindow:
		h.state("Zoom window", hdRowZoomPos)
	case touchui.GripLevel:
		h.state(hdRowName(hdRowLevel), hdRowLevel)
	case touchui.GripPosition:
		h.state(hdRowName(hdRowTrigPos), hdRowTrigPos)
	case hdCursorMarks[0], hdCursorMarks[1]:
		h.chooseCursor(b2ic(id == hdCursorMarks[1]))
	}
}

// state says a value that a drag would change.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) state(name, row string) {
	h.say(HDChange, name, h.words(&hdChange{row: rowByID[row]})[0])
}

// tapHead runs a cell of the head.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) tapHead(n int) {
	switch n {
	case touchui.HeadRun:
		h.runKey()
	case touchui.HeadTrigger, touchui.HeadTime:
		if h.u.Focus {
			h.refuse("Leave Focus to set it", "")
			return
		}
		h.toggle(choose(n == touchui.HeadTrigger, hdDrawTrigger, hdDrawTime))
	case touchui.HeadMemory:
		if act := h.scr.act; act != "" && h.u.notice.live(h.c.now()) && h.u.notice.act == act {
			h.offered(act)
			return
		}
		h.toggle(hdDrawAcquire)
	case touchui.HeadUndo:
		h.undo()
	case touchui.HeadPicture:
		h.picture()
	case touchui.HeadLeave:
		h.focus(false)
	default:
		h.tab(touchui.Workspace(clampInt(n, 0, int(touchui.Mask)))) //nolint:gosec // G115: one of five
	}
}

// tapDock runs a cell of the dock.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) tapDock(n int, readings bool) {
	switch {
	case n == touchui.CellTools:
		h.toggle(hdDrawTools)
	case n == touchui.CellExtra:
		h.result()
	case n < h.c.nch:
		h.pick(n, choose(readings, hdReadDrawers[n], hdChanDrawers[n]))
	default:
		h.refuse(join("No channel ", itoa(n+1)), join("This scope has ", itoa(h.c.nch)))
	}
}

// tapTrace selects a channel by its trace or its ground.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) tapTrace(ch int) {
	h.u.Selected = ch
	h.selected(ch)
}

// hdResultDrawers are the drawers of the extra cell's results.
var hdResultDrawers = map[string]string{
	hdDrawCursors: hdDrawCursors, hdDrawMath: hdDrawMath, hdRefIDs[0]: hdDrawRef, hdRefIDs[1]: hdDrawRef,
	"bus": hdDrawBus, "marker": hdDrawFFT, "mask": hdDrawMask,
}

// result opens the drawer of the extra cell's result.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) result() {
	id := h.look().Extra.ID
	if id == hdRefIDs[0] || id == hdRefIDs[1] {
		h.u.Reference = b2ic(id == hdRefIDs[1])
	}
	if d := hdResultDrawers[id]; d != "" {
		h.toggle(d)
		return
	}
	h.refuse("No result now", "")
}

// nextResult shows the next of several results in the extra cell.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) nextResult() {
	now, next, first, n := h.look().Extra.ID, "", "", 0
	h.with(func(f *hdFill) {
		for _, id := range hdResults {
			if !f.isOn(id) {
				continue
			}
			n++
			if first == "" {
				first = id
			}
			if now == "" && next == "" {
				next = id
			}
			if id == now {
				now = ""
			}
		}
	})
	if n < 2 || !slices.Contains(hdResults, h.v.Extra.ID) {
		h.refuse("No other result here", "")
		return
	}
	h.u.Result = choose(next != "", next, first)
	x := &h.look().Extra
	h.say(HDChange, "Result", hdFront(choose(x.ID == hdDrawCursors, hdRowName(hdRowCursors), choose(x.ID == hdDrawMath, hdRowName(hdRowMath), join("Reference ", x.Badge)))))
}

// tapList chooses the row of a list at screen row y.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (h *HD) tapList(y int) {
	for i, p := range h.scr.rowAt {
		if y < p.y0 || y >= p.y1 {
			continue
		}
		if h.scr.state.Workspace == touchui.Bus {
			h.packet(p.n)
		} else {
			h.measurement(h.scr.listed[i])
		}
		return
	}
	h.refuse("No row here", "")
}

// listAct runs a key of the list's header.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) listAct(n int) {
	v := h.look()
	if n < 0 || n >= len(v.Measure.Actions) {
		h.refuse("Not now", "")
		return
	}
	if v.Measure.Actions[n].Row != hdRemoveMeas {
		h.act("meas.stats", 0)
		return
	}
	id := v.Measure.Rows[v.Measure.Chosen-1].ID
	for ch := range hdMeasIDs {
		if p := slices.Index(hdMeasIDs[ch], id); p >= 0 {
			h.reading(ch, p, false)
			return
		}
	}
}

// reading switches measurement p of channel ch on or off.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) reading(ch, p int, on bool) {
	r := rowByID["meas."+measParams[p].id]
	mask := 0
	h.with(func(f *hdFill) { mask = r.get(f.s) })
	mask = choose(on, mask|1<<ch, mask&^(1<<ch))
	h.change(hdChange{name: hdMeasStep(ch, p), row: r, part: ch, run: func() error { return r.set(h.c, mask) }})
}

// hold runs what a long press is for; a button without a meaning for it takes
// it as its tap.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) hold(e *gesture.Event) {
	switch id := e.Target; id {
	case hdIDs.head[touchui.HeadUndo]:
		h.pressed(id)
		h.toggle(hdDrawUndo)
		return
	case hdIDs.dock[touchui.CellExtra]:
		h.pressed(id)
		h.nextResult()
		return
	case hdTargetPlot:
		h.holdPlot(e.At)
		return
	default:
		for ch := range maxChans {
			if id == hdIDs.trace[ch] {
				h.holdPlot(e.At)
				return
			}
		}
	}
	if verb, n, _, ok := hdPart(e.Target); ok && verb == "row" {
		if p := hdMeasIndex(h.scr.rows[n].row); p >= 0 && strings.HasPrefix(h.u.Drawer, hdDrawReadings) {
			h.pressed(e.Target)
			h.place(hdInt(h.u.Drawer[len(h.u.Drawer)-1:])-1, p)
			return
		}
	}
	h.tap(e)
}

// hdMeasIndex is the measurement of row "meas.<id>", -1 for another row.
// TRLC-LINKS: REQ-DSO-401
func hdMeasIndex(row string) int {
	r := rowByID[row]
	if r == nil {
		return -1
	}
	return r.meas - 1
}

// place gives measurement p the first place in channel ch's cell; the one that
// was there moves to the second.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) place(ch, p int) {
	was := [2]int{}
	h.with(func(f *hdFill) { was = f.places(ch) })
	h.change(hdChange{
		name: join("CH", hdBadges[ch], " first reading"), from: hdMeasName(was[0]), to: hdMeasName(p),
		run: func() error {
			if was[0] != p {
				h.u.Places[ch] = [2]int{p + 1, was[0] + 1}
			}
			return nil
		},
	})
}

// holdPlot opens Tools for the place under the finger: Zoom and Cursors go
// there.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) holdPlot(at image.Point) {
	s := &h.scr
	if s.state.Workspace == touchui.FFT || s.frame.Plot.Empty() {
		h.open(hdDrawTools)
		h.say(HDChange, "Tools", "")
		return
	}
	win := choose(s.state.Zoom, s.zoomed, s.window)
	part := win[0] + (win[1]-win[0])*float64(at.X-s.frame.Plot.Min.X)/float64(s.frame.Plot.Dx())
	h.open(hdDrawTools)
	h.spot = hdSpot{ok: true, part: part, t: (part - s.at) * s.seconds}
	h.say(HDChange, "Tools for this place", "Zoom and Cursors go here")
}

// offered runs what an offer's tap is for.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) offered(act string) {
	h.u.Withdraw(act)
	if n, ok := hdNth(act, hdReplace); ok {
		h.saveSetup(n)
	}
}

// ---- rows ----

// hdRowEdge is the row of the trigger's source and slope.
const hdRowEdge = "trig.edge"

// hdReplace begins the act of the offer to write over a setup.
const hdReplace = "replace."

// tapRow runs button k of row n of the open drawer, if it is still what the
// finger landed on.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-406, REQ-DSO-412
func (h *HD) tapRow(verb string, n, k int, p *hdPress) {
	v := h.look()
	seen := p.seen
	if p.id == "" { // a tap without its press
		seen = h.scr.rows[n]
		p.drawer, p.ws = hdStop{h.scr.drawer, h.scr.page}, h.scr.state.Workspace
	}
	if v.Drawer.ID != p.drawer.drawer || v.Drawer.Page != p.drawer.page || v.State.Workspace != p.ws || n >= len(v.Drawer.Rows) {
		h.refuse("The drawer has changed", "Tap again")
		return
	}
	ct := &v.Drawer.Rows[n]
	if now := hdSeen(ct); now.row != seen.row || now.label != seen.label || now.kind != seen.kind || now.options[k] != seen.options[k] {
		h.refuse("This has just changed", "Tap again")
		return
	}
	if ct.Off != "" {
		h.refuse(choose(ct.Label == "", "Not now", ct.Label), ct.Off)
		return
	}
	switch ct.Kind {
	case touchui.Stepper:
		h.tapStepper(verb, ct)
	case touchui.Choice:
		h.choice(ct, k)
	case touchui.Switch:
		h.switched(ct)
	case touchui.Action, touchui.Remove:
		if len(ct.Options) > k && ct.Options[k] == "" {
			h.refuse(choose(ct.Label == "", "Not now", ct.Label), "Not to be had now")
			return
		}
		h.act(ct.Row, k)
	case touchui.Link:
		h.follow(ct.Row)
	case touchui.More:
		h.turnPage(1)
	case touchui.Gauge, touchui.Text: // no target
	}
}

// tapStepper runs a Stepper's keys; its value gives it to Adjust.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) tapStepper(verb string, ct *touchui.Control) {
	switch verb {
	case "less":
		h.stepRow(rowByID[ct.Row], -1)
	case "more":
		h.stepRow(rowByID[ct.Row], 1)
	default:
		h.give(ct.Row, ct.Label)
	}
}

// choice runs button k of a Choice.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (h *HD) choice(ct *touchui.Control, k int) {
	if own := ct.Row == hdWhichRef || ct.Row == hdReadChan; own && k == ct.On-1 {
		h.say(HDChange, hdFront(ct.Label), "This one is shown")
		return
	}
	switch ct.Row {
	case hdWhichRef:
		h.u.Reference = k
		return
	case hdReadChan:
		h.u.Drawer = hdReadDrawers[k]
		return
	case hdRowEdge:
		h.edge(k, ct.Label == "Source")
		return
	}
	r, val, ok := rowByID[ct.Row], 0, false
	list := h.u.Drawer == ct.Row // a drawer of its own, with pages
	page := choose(list, h.u.Page, 1)
	h.with(func(f *hdFill) { val, ok = f.option(r, page, k+1) })
	if !ok {
		h.refuse("This has just changed", "Tap again")
		return
	}
	h.setRow(r, val)
	if list && !h.sweeps() {
		h.closeDrawer() // the choice is made: back to where it shows
	}
}

// switched turns a Switch.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (h *HD) switched(ct *touchui.Control) {
	switch ct.Row {
	case hdFocus:
		h.focus(!h.u.Focus)
		return
	case hdLock:
		h.lock(!h.u.Locked)
		return
	}
	r := rowByID[ct.Row]
	if r.meas > 0 {
		h.reading(hdInt(h.u.Drawer[len(h.u.Drawer)-1:])-1, r.meas-1, ct.On == 0)
		return
	}
	h.setRow(r, 1-ct.On)
}

// follow opens what a Link leads to.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (h *HD) follow(row string) {
	id, own := strings.CutPrefix(row, hdOpen)
	switch {
	case own && id == hdDrawCursors && h.spot.ok:
		spot := h.spot
		h.into(id)
		h.change(hdChange{name: "Cursor A", from: "", to: "Placed here", run: func() error {
			h.c.setCursorMode(1)
			h.c.setCursorAt(0, spot.t)
			return nil
		}})
	case hdDrawerDefs[id] != nil:
		h.into(id)
	default: // the bytes to match: the layout has no editor for them
		h.refuse("Bytes to match", "Set them on the web page")
	}
}

// turnPage goes n pages on in the drawer, round its end.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) turnPage(n int) {
	pages := max(h.look().Drawer.Pages, 1)
	h.u.Page = (h.v.Drawer.Page-1+n+pages)%pages + 1
	h.u.Adjust = ""
}

// setRow gives row r value v as one step.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) setRow(r *row, v int) {
	c := h.c
	if r.id == hdRowProto && v == framecalc.ProtoAuto {
		h.detect()
		return
	}
	h.change(hdChange{name: hdRowName(r.id), row: r, run: func() error { return r.set(c, v) }})
}

// edge sets the trigger's source, or its slope.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func (h *HD) edge(k int, source bool) {
	c, r, v := h.c, rowByID[hdRowEdge], 0
	h.with(func(f *hdFill) { v = r.get(f.s) })
	if !source {
		h.change(hdChange{name: "Trigger slope", row: r, part: hdSlope, run: func() error { return r.set(c, v&^1|k&1) }})
		return
	}
	was, at := "", ""
	h.change(hdChange{name: "Trigger source", row: r, part: hdSource, run: func() error {
		if k == v/2 {
			return nil
		}
		if err := r.set(c, 2*k+v&1); err != nil {
			return err
		}
		middle, in, lost := h.levelIn(k)
		if in {
			return nil
		}
		was, at = lost, "50 %"
		c.setTrigMid()
		if _, in, _ = h.levelIn(k); !in { // no signal there
			at = "the middle"
			return c.setTrigLevelV(middle)
		}
		return nil
	}})
	if was != "" {
		_ = c.hdSaid(time.Time{})
		h.say(HDSource, join("Level set to ", at), hdFront(join(was, " was off CH", hdBadges[k], "'s range")))
	}
}

// levelIn reports whether the trigger's level is on the screen of channel ch,
// what it is, and the level of the screen's middle.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) levelIn(ch int) (middle float64, in bool, level string) {
	h.with(func(f *hdFill) {
		s := f.s
		vd := s.vdivTip(ch)
		if !(vd > 0) {
			in = true
			return
		}
		g := f.ground(ch)
		if s.hasInv && s.inv[ch] {
			g = -g
		}
		middle, in, level = -g*vd, math.Abs(g+s.trigV/vd) <= 4, qty(s.trigV, hdUnitV, hdDigitsSet)
	})
	return middle, in, level
}

// stepRow turns number row r, or a row of named steps, n places. Turns of one
// row join.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-408
func (h *HD) stepRow(r *row, n int) {
	why := ""
	h.with(func(f *hdFill) { why = f.whyOff(r) })
	if why != "" {
		h.refuse(hdRowName(r.id), why)
		return
	}
	name := hdRowName(r.id)
	if r.id == hdRowZoomPos {
		name = h.panName()
	}
	h.change(hdChange{name: name, row: r, turn: true, step: true, run: func() error { return h.stepOnce(r, n) }})
}

// stepOnce moves row r by n of its steps, up is a greater value.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) stepOnce(r *row, n int) error {
	if r.stepN != nil {
		return r.stepN(h.c, n)
	}
	val, ok := 0, false
	h.with(func(f *hdFill) {
		o := f.opts(r, false)
		if len(o.vals) > 0 {
			val, ok = o.vals[clampInt(slices.Index(o.vals, f.choiceOf(r))+n, 0, len(o.vals)-1)], true
		}
	})
	if !ok {
		return nil
	}
	return r.set(h.c, val)
}

// ---- actions ----

// act runs button k of an Action or Remove row.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-412
func (h *HD) act(row string, k int) {
	r := rowByID[row]
	var a act
	h.with(func(f *hdFill) {
		if l := hdActs(f.s, r); k < len(l) {
			a = l[k]
		}
	})
	if a.run == nil || a.dim {
		h.refuse(hdRowName(row), choose(hdDimWhy[row] == "", "Not now", hdDimWhy[row]))
		return
	}
	c := h.c
	if r.slot > 0 {
		h.setup(r.slot, a.id)
		return
	}
	switch row + "/" + a.id {
	case "sys.autoset/autoset":
		h.autoSetup()
	case "sys.print/print":
		h.picture()
	case "sys.help/" + a.id:
		h.refuse("Help is not drawn yet", "It is on the web page")
	case "trig.force/half":
		h.levelMiddle()
	case "trig.force/force":
		h.otherKey(KeyForce)
	case hdRowZoom + "/on", hdRowZoom + "/off":
		h.zoomPush()
	case "bus.auto_detect/detect":
		h.detect()
	case hdRowBuild + "/build":
		h.begin("Build mask", "The dock counts captures", true, h.building, func() error { return a.run(c) })
	case "cmp.stack_master/stack":
		h.begin("Mask from average", "Captures are averaged", true, h.building, c.stackStart)
	case hdRowBuild + "/stop", "cmp.stack_master/cancel":
		h.dropBuild()
		h.change(hdChange{name: "Build mask", quiet: true, from: "Going on", to: "Stopped", run: func() error { return a.run(c) }})
		h.say(HDChange, "Build mask", "Stopped")
	case "cmp.clear_mask/clear":
		h.dropBuild()
		h.change(hdChange{name: "Clear mask", from: "Set", to: "None", run: func() error { return a.run(c) }})
	case "cmp.counters/reset", "meas.stats/zero", "view.bode_clear/clear", "snd.drift_clear/clear", "acq.sr_restart/restart":
		if err := a.run(c); err != nil {
			h.refuse(hdRowName(row), err.Error())
			return
		}
		_ = c.hdSaid(time.Time{})
		h.say(HDChange, hdRowName(row), "Begun again")
	default:
		h.change(h.actChange(r, a))
	}
}

// actChange is an action that sets something.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) actChange(r *row, a act) hdChange {
	x := hdChange{name: hdRowName(r.id), run: func() error { return a.run(h.c) }}
	if r.val != nil || r.get != nil {
		x.row = r
	}
	return x
}

// dropBuild forgets the mask that is being built: it is stopped.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) dropBuild() {
	h.work = slices.DeleteFunc(h.work, func(w hdWork) bool { return w.narrow })
}

// detect looks for the bus.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) detect() {
	h.begin("Bus settings", "Looking for the bus", false, h.sweeps, func() error { h.c.autoDecodeBus(); return nil })
}

// setup saves or recalls setup n. One that is used is written over after a
// second tap only: a file does not come back with Undo.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-417
func (h *HD) setup(n int, what string) {
	name := join("Setup ", itoa(n))
	if what == "recall" {
		h.change(hdChange{name: name, from: "Settings before", to: "Recalled", run: func() error { return h.c.recallSlot(n) }})
		return
	}
	h.c.mu.Lock()
	used := h.c.slotUsed[n]
	h.c.mu.Unlock()
	if used {
		h.u.Say(HDOffer, join(name, " is in use"), "Tap here to replace it", hdReplace+itoa(n), h.c.now())
		return
	}
	h.saveSetup(n)
}

// saveSetup writes setup n.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) saveSetup(n int) {
	if h.sweeping() {
		return
	}
	name := join("Setup ", itoa(n))
	if err := h.c.saveSlot(n); err != nil {
		h.say(HDSaveFailed, name, "Not saved")
		return
	}
	_ = h.c.hdSaid(time.Time{})
	h.say(HDSaved, name, "Saved")
}

// ---- names ----

// hdNames are the steps' names where a control's label alone would not say
// what it is; the rest are the label, after its drawer's name where that is
// needed.
var hdNames = map[string]string{
	hdRowLevel: "Trigger level", hdRowTrigPos: "Delay", hdRowZoomPos: "Zoom window", hdRowZoom: "Zoom",
	hdRowMath: "Math", hdRowMask: "Mask test", hdRowTol: "Mask tolerance", hdRowBuild: "Build mask", hdRowView: "View",
	"time.roll": "Roll", "trig.force": "Force trigger", "trig.pulse_level": "Pulse level", "trig.pulse_when": "Pulse condition",
	"trig.pulse_min": "Shortest pulse", "trig.pulse_max": "Longest pulse", "trig.slope_when": "Slope condition",
	"trig.slope_min": "Shortest slope", "trig.slope_max": "Longest slope", "trig.slope_low": "Slope from", "trig.slope_high": "Slope to",
	"trig.video_std": "Video standard", "trig.video_line": "Video line", "trig.video_sync": "Video sync",
	"acq.mode": "Acquire mode", "acq.sr_channel": "Super-res. channel", "acq.sr_grid": "Super-res. grid", "acq.sr_stop": "Super-res. stops on",
	"acq.sr_target": "Super-res. target", "acq.sr_show": "Super-res. shows", "acq.sr_restart": "Super-resolution stack",
	"acq.sr_gate_start": "Super-res. gate start", "acq.sr_gate_end": "Super-res. gate end",
	"bus.bit_rate": "Bus speed (bit rate)", "bus.spi_clock": "SPI speed", "bus.spi_mode": "SPI clock mode", "bus.spi_delay": "SPI read delay",
	"bus.layer_direction": "Bus layer direction", "bus.layer_address": "Bus layer address", "bus.trigger_on": "Trigger on the bus",
	"cmp.math_a": "Math, first", "cmp.math_b": "Math, second", "cmp.show_a": "R1 shown", "cmp.show_b": "R2 shown",
	"cmp.store_a": "Reference R1", "cmp.store_b": "Reference R2", "cmp.clear_refs": "References", "cmp.counters": "Mask counts",
	"cmp.mask_frames": "Captures to build", "cmp.master_depth": "Captures to average",
	"curs.active": "Adjust moves", "meas.readouts": "Readings on the plot", "meas.clear": "Measurements", "meas.stats": "Statistics",
	"view.fft_source": "FFT source", "view.bode_ref": "Bode reference", "view.bode_dut": "Bode measured", "view.bode_clear": "Bode points",
	"view.xy_x": "X-Y across", "view.xy_y": "X-Y up", "view.marker": "Marker",
	"snd.gate": "Envelope trigger", "snd.gate_v": "Envelope trigger level", "snd.pre": "Take before trigger", "snd.post": "Take after trigger",
	"snd.trig_gate": "Take trigger", "snd.env": "Envelope of", "snd.voct": "V/oct table", "snd.voct_auto": "V/oct points",
	"snd.ab_in": "A/B input", "snd.ref": "Meter 0 dB",
}

// hdPrefixes are what the names of a sheet's other rows begin with.
var hdPrefixes = map[string]string{"trig": "Trigger ", "bus": "Bus ", "snd": "Sound "}

// hdStepNames are every row's name, made once, after the tables of rows and
// places.
var hdStepNames = sync.OnceValue(func() map[string]string {
	names := map[string]string{}
	for i := range hdPlaces {
		if p := &hdPlaces[i]; rowByID[p.row] != nil && !p.own {
			names[p.row] = hdNameOf(p)
		}
	}
	return names
})

// hdNameOf is the name of a step that changes the row at place p.
// TRLC-LINKS: REQ-DSO-407
func hdNameOf(p *hdPlace) string {
	if n := hdNames[p.row]; n != "" {
		return n
	}
	if p.row == hdRowCursors {
		return rowByID[p.row].label
	}
	tab, name, _ := strings.Cut(p.row, ".")
	if ch := slices.Index(hdChanDrawers[:], tab); ch >= 0 {
		if name == "on" {
			return "CH" + hdBadges[ch]
		}
		return "CH" + hdBadges[ch] + " " + hdLower(p.label)
	}
	if b := hdPrefixes[tab]; b != "" {
		return b + hdLower(p.label)
	}
	return p.label
}

// hdLower is a label within a name: "Scale" is scale, "SCL" and "V/oct" stay.
// TRLC-LINKS: REQ-DSO-407
func hdLower(t string) string {
	if len(t) > 1 && t[0] >= 'A' && t[0] <= 'Z' && t[1] >= 'a' && t[1] <= 'z' {
		return string(t[0]+'a'-'A') + t[1:]
	}
	return t
}

// hdRowName is the name of a step that changes row id.
// TRLC-LINKS: REQ-DSO-407
func hdRowName(id string) string { return hdStepNames()[id] }

// hdMeasStep is the name of a step that switches a reading: "CH2 frequency".
// TRLC-LINKS: REQ-DSO-407
func hdMeasStep(ch, p int) string {
	return hdFront(join("CH", hdBadges[ch], " ", hdLower(hdMeasName(p))))
}
