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
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// hdPicks is how many buttons a control may have.
const hdPicks = touchui.MostPicks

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
	rows     [touchui.MostControls]hdSeenRow
	listed   []string // the ids or numbers of the list's rows
	at       float64
	window   [2]float64
	zoomed   [2]float64
	seconds  float64 // the record's length
	scale    [maxChans]float64
	ground   [maxChans]float64
	invert   [maxChans]bool
	selected int
	first    [2]int // the first row in sight of the list among all there are, from 1, and how many there are
	act      string // what a tap on the notice runs
	notice   bool   // one stands
	rowAt    []hdListPlace
	edge     hdEdgeAt
	peaks    []float64 // the frequencies of the spectrum's peaks
	steps    uint64    // which list of steps it shows

	acts       [hdListKeys]string // the rows of the list's keys
	match      hdMatch            // what the first of a packet's sets
	errorsOnly bool
	isNear     bool    // the plot is at the chosen packet
	near       int     // the plot's window about the packet, a place in hdNearFactors; 0: the whole
	pan        float64 // and where it is from the packet's middle
}

// hdListKeys is how many keys a list has at the most.
const hdListKeys = 3

// hdListPlace is a row of the list and the screen rows it covers.
type hdListPlace struct {
	y0, y1, n int
}

// fill takes from v, on the goroutine that draws, all that a finger may need.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-404, REQ-DSO-416
func (s *hdScreen) fill(h *HD, v *touchui.View) {
	s.state, s.frame = v.State, touchui.LayoutOf(v.State)
	s.grips = touchui.GripsOf(&s.frame, v, s.grips[:0])
	s.drawer, s.page = v.Drawer.ID, v.Drawer.Page
	s.rows = [touchui.MostControls]hdSeenRow{}
	for i := range v.Drawer.Rows {
		if i < len(s.rows) {
			s.rows[i] = hdSeen(&v.Drawer.Rows[i])
		}
	}
	s.at, s.window, s.zoomed, s.selected, s.act = v.Trigger.At, v.Window, v.Zoomed, v.Selected, v.Notice.Act
	for i, x := range v.Window {
		h.c.hdWindow[i].Store(math.Float64bits(x))
	}
	s.notice, s.edge = v.Notice.ID != "", h.draw.cache.snap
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
	s.acts = [hdListKeys]string{}
	for i, ct := range touchui.ListActions(v) {
		if i < len(s.acts) {
			s.acts[i] = ct.Row
		}
	}
	s.match, s.errorsOnly, s.isNear, s.near, s.pan = h.draw.cache.bus.match, v.Bus.ErrorsOnly, false, 0, 0
	if v.State.Workspace == touchui.Bus && v.Time.Zoomed.ID != "" {
		s.isNear, s.near, s.pan = true, h.draw.cache.nearStep, h.draw.cache.nearPan
	}
	s.list(v, &h.draw.cache.bus)
	s.peakRows(v)
}

// list notes which row of a list stands where.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (s *hdScreen) list(v *touchui.View, bus *hdBusRows) {
	s.first = [2]int{}
	l := s.frame.List
	if l.Empty() {
		return
	}
	s.first = [2]int{touchui.ListFirst(&s.frame, v), len(v.Measure.Rows)}
	if v.State.Workspace == touchui.Bus && s.first[0] > 0 {
		s.first = [2]int{s.first[0] + bus.off, bus.listed}
	}
	mid := (l.Min.X + l.Max.X) / 2
	last := 0
	for y := l.Min.Y + touchui.ListHeadH; y < l.Max.Y; y++ {
		n := touchui.ListRow(&s.frame, v, image.Pt(mid, y))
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
	s.peaks = was.peaks[:0]
	s.targets, s.grips = was.targets[:0], was.grips[:0]
	s.listed, s.rowAt = was.listed[:0], was.rowAt[:0]
	s.targets, s.grips = append(s.targets, from.targets...), append(s.grips, from.grips...)
	s.listed, s.rowAt = append(s.listed, from.listed...), append(s.rowAt, from.rowAt...)
	s.peaks = append(s.peaks, from.peaks...)
}

// ---- events ----

// hdPress is what a finger found when it landed on a button.
type hdPress struct {
	id     string
	seen   hdSeenRow
	drawer hdStop
	ws     touchui.Workspace
	steps  uint64
	acts   [hdListKeys]string
	match  hdMatch
}

// play acts on the recogniser's events.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) play() {
	if len(h.events) > 0 {
		h.changes.Add(1)
	}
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
		case gesture.Swipe:
			h.swipe()
		}
	}
	h.events = h.events[:0]
}

// swipe says how a view that can be moved is moved: with one finger the traces
// and grips are, and a hand that brushes the plot changes nothing.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-417
func (h *HD) swipe() {
	if h.near() || h.zoomed() || h.workspace() == touchui.FFT {
		h.say(HDChange, "Two fingers move the view", "One moves traces and marks")
	}
}

// press notes what the button under the finger says.
// TRLC-LINKS: REQ-DSO-406
func (h *HD) press(id string) {
	p := hdPress{id: id, drawer: hdStop{h.scr.drawer, h.scr.page}, ws: h.scr.state.Workspace, steps: h.scr.steps, acts: h.scr.acts, match: h.scr.match}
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
		id := h.presses[i].id
		if verb, _, _, ok := hdPart(id); id != "" && (h.scr.area(id) == gesture.Button || ok && verb == "pick") {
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
	return verb, row, button, row >= 0 && row < touchui.MostControls && button < hdPicks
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
	if n := slices.Index(touchui.TargetsHead[:], id); n >= 0 {
		h.tapHead(n)
		return
	}
	if n := slices.Index(touchui.TargetsDock[:], id); n >= 0 {
		h.tapDock(n, false)
		return
	}
	if n := slices.Index(touchui.TargetsReadings[:], id); n >= 0 {
		h.tapDock(n, true)
		return
	}
	for ch := range maxChans {
		if id == touchui.TargetsTrace[ch] || id == touchui.TargetsGround[ch] {
			if id != touchui.TargetsTrace[ch] || !h.packetAt(e.At) { // on the trace of a packet: that
				h.tapTrace(ch)
			}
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
		h.listAct(n-1, &p)
		return
	}
	h.tapPlace(id, e)
}

// tapPlace runs a target that has no number.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-405
func (h *HD) tapPlace(id string, e *gesture.Event) {
	switch id {
	case touchui.TargetPlot:
		h.tapPlot(e.At)
	case touchui.TargetLane:
		h.tapLane(e.At)
	case touchui.TargetList:
		h.tapList(e.At.Y)
	case touchui.TargetCut:
		h.u.Panned = !h.u.Panned
	case touchui.TargetClose:
		h.closeDrawer()
	case touchui.TargetErrors:
		h.errorsOnly()
	case touchui.TargetLess:
		h.zoomBy(-1)
	case touchui.TargetMore:
		h.zoomBy(1)
	case touchui.TargetOff:
		h.setRow(rowByID[hdRowZoom], 1)
	case touchui.TargetNotice:
		h.tapNotice()
	case touchui.TargetFirst:
		h.autoSetup()
	case hdDrawMath, hdRefIDs[0], hdRefIDs[1]: // the tag at its zero
		h.resultOf(id)
	case touchui.GripDivider:
		h.say(HDChange, "Drag it up or down", "More trace or more list")
	case touchui.GripZoomFrom, touchui.GripZoomTo, touchui.GripZoomWindow:
		h.state("Zoom window", hdRowZoomPos)
	case touchui.GripLevel:
		h.state(hdRowName(hdRowLevel), hdRowLevel)
	case touchui.GripPosition:
		h.state(hdRowName(hdRowTrigPos), hdRowTrigPos)
	case touchui.GripMarker:
		h.sayMarker()
	case touchui.GripSecond:
		h.say(HDChange, "Second marker", "Drag it, or drag the marker")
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

// tapNotice runs what the notice offers; one that only reports goes away, and
// the memory cell is back.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func (h *HD) tapNotice() {
	if act := h.scr.act; act != "" && h.u.notice.live(h.c.now()) && h.u.notice.act == act {
		h.offered(act)
		return
	}
	report := h.u.notice.kind == HDChange || h.u.notice.kind == HDSource || h.u.notice.kind == HDSaved
	h.u.notice = hdNotice{}
	h.c.mu.Lock()
	h.c.ui.notice = ""
	h.c.mu.Unlock()
	if report && !h.scr.state.Focus { // it asks nothing: the tap is for the cell that it covers
		h.toggle(hdDrawAcquire)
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
	h.resultOf(h.look().Extra.ID)
}

// resultOf opens the drawer of the result id.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) resultOf(id string) {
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
	ws := h.scr.state.Workspace
	for i, p := range h.scr.rowAt {
		if y < p.y0 || y >= p.y1 {
			continue
		}
		switch ws {
		case touchui.Bus:
			h.packet(p.n)
		case touchui.FFT:
			h.tapPeak(p.n)
		case touchui.Measure:
			h.measurement(h.scr.listed[i])
		case touchui.Scope, touchui.Mask: // they have no list
		}
		return
	}
	h.refuse("No row here", "")
}

// listAct runs key n of the list, the one the finger landed on.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413, REQ-DSO-414
func (h *HD) listAct(n int, p *hdPress) {
	v := h.look()
	l := touchui.ListActions(v)
	i := -1
	if n >= 0 && n < len(p.acts) && p.acts[n] != "" {
		i = slices.IndexFunc(l, func(c touchui.Control) bool { return c.Row == p.acts[n] })
	}
	if i < 0 {
		h.refuse("The list has changed", "Tap again")
		return
	}
	ct := &l[i]
	switch {
	case v.State.Workspace == touchui.Bus:
		h.busAct(ct, p.match)
	case ct.Off != "":
		h.refuse(ct.Label, ct.Off)
	case ct.Row == hdAddMeas:
		h.open(hdReadDrawers[v.Selected])
	case ct.Row != hdRemoveMeas:
		h.act("meas.stats", 0)
	default:
		id := v.Measure.Rows[v.Measure.Chosen-1].ID
		for ch := range hdMeasIDs {
			if k := slices.Index(hdMeasIDs[ch], id); k >= 0 {
				h.reading(ch, k, false)
				return
			}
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
	was, now := [2]int{}, [2]int{}
	h.with(func(f *hdFill) { was = f.places(ch) })
	if !h.change(hdChange{name: hdMeasStep(ch, p), row: r, part: ch, run: func() error { return r.set(h.c, mask) }}) || !on {
		return
	}
	h.with(func(f *hdFill) { now = f.places(ch) })
	for _, q := range was { // the cell has two places: what this one takes is said
		if q != now[0] && q != now[1] {
			h.say(HDChange, hdMeasStep(ch, p), join("In place of ", hdMeasName(q)))
		}
	}
}

// hold runs what a long press is for; a button without a meaning for it takes
// it as its tap.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) hold(e *gesture.Event) {
	switch id := e.Target; id {
	case touchui.TargetUndo:
		h.pressed(id)
		h.toggle(hdDrawUndo)
		return
	case touchui.TargetExtra:
		h.pressed(id)
		h.nextResult()
		return
	case touchui.TargetPlot:
		h.holdPlot(e.At)
		return
	default:
		for ch := range maxChans {
			if id == touchui.TargetsTrace[ch] {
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
		name: join("CH", hdBadges[ch], " first reading"), from: hdMeasName(was[0]), to: hdMeasName(p), same: "Is the first already",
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
	if act == hdRunWait {
		h.runAndWait()
	}
	if n, ok := hdNth(act, hdReplaceRef); ok {
		h.storeRef(clampInt(n-1, 0, 1))
		return
	}
	if n, ok := hdNth(act, hdReplace); ok {
		h.saveSetup(n)
	}
}

// ---- rows ----

// hdRowEdge is the row of the trigger's source and slope.
const hdRowEdge = "trig.edge"

// hdReplace begins the act of the offer to write over a setup.
const hdReplace = "replace."

// hdReplaceRef begins the act of the offer to write over a reference.
const hdReplaceRef = "replace.reference."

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
	if strings.HasPrefix(ct.Row, render.HDKeypadRow) {
		h.typeKey(ct.Row, k)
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
		if !ct.Has(k) {
			h.refuse("Peak detect", "Peak detect is "+h.c.eng.Snapshot().PeakWhy) // the one choice that comes and goes
			return
		}
		h.choice(ct, k)
	case touchui.Switch:
		h.switched(ct)
	case touchui.Action, touchui.Remove:
		if !ct.Has(k) {
			h.refuse(choose(ct.Options[k] == "", ct.Label, ct.Options[k]), "Not to be had now")
			return
		}
		h.act(ct.Row, k)
	case touchui.Link:
		h.follow(ct.Row)
	case touchui.More:
		h.turnPage(choose(verb == "less", -1, 1))
	case touchui.Gauge, touchui.Text, touchui.Heading: // no target
	}
}

// tapStepper runs a Stepper's keys; its number opens the keypad, a name gives
// it to Adjust.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408, REQ-DSO-409
func (h *HD) tapStepper(verb string, ct *touchui.Control) {
	switch verb {
	case "less":
		h.stepShown(rowByID[ct.Row], -1)
	case "more":
		h.stepShown(rowByID[ct.Row], 1)
	default:
		if ct.Typed {
			h.openPad(rowByID[ct.Row], ct)
			return
		}
		h.give(ct.Row, ct.Label)
	}
}

// stepShown steps row r so that the number a drawer shows for it grows with n:
// the row of the delay counts the way the trace goes, which is the other one.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-408
func (h *HD) stepShown(r *row, n int) {
	if r.id == hdRowTrigPos {
		n = -n
	}
	if r.id == hdRowZoom && h.workspace() == touchui.FFT && h.u.Drawer == hdDrawFFT { // more span is less zoom
		h.zoomBy(-n)
		return
	}
	h.stepRow(r, n)
}

// drawRef draws reference i with its channel, or as it was stored.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-401, REQ-DSO-407
func (h *HD) drawRef(i, k int) {
	c := h.c
	c.mu.Lock()
	was := b2ic(c.refs[i].own)
	c.mu.Unlock()
	h.change(hdChange{name: join(hdRefNames[i], " drawn"), from: hdRefPlaces[was], to: hdRefPlaces[k], same: hdRefPlaces[k], run: func() error {
		c.mu.Lock()
		c.refs[i].own = k == 1
		c.mu.Unlock()
		return nil
	}})
}

// storeRef stores reference i; one that is there is written over after a second
// tap only, as a setup.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-401, REQ-DSO-417
func (h *HD) storeRef(i int) {
	h.change(hdChange{name: join("Reference ", hdRefNames[i]), from: "", to: "Stored", run: func() error { return h.c.storeRef(i) }})
}

// choice runs button k of a Choice.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (h *HD) choice(ct *touchui.Control, k int) {
	if own := ct.Row == hdWhichRef || ct.Row == hdReadChan; own && k == ct.On-1 {
		h.say(HDChange, ct.Label, "This one is shown")
		return
	}
	switch ct.Row {
	case hdWhichRef:
		h.u.Reference = k
		return
	case hdRefDrawn:
		h.drawRef(clampInt(h.u.Reference, 0, 1), k)
		return
	case hdReadChan:
		h.u.Drawer = hdReadDrawers[k]
		return
	case hdWhichSetup:
		h.u.Slot = (h.look().Drawer.Page-1)*hdSetupsPage + k + 1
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
	case hdSnap:
		h.setSnap(h.u.NoSnap)
		return
	}
	r := rowByID[ct.Row]
	if r.meas > 0 {
		h.reading(hdInt(h.u.Drawer[len(h.u.Drawer)-1:])-1, r.meas-1, ct.On == 0)
		return
	}
	if r.id == hdRowZoom {
		h.zoomPush()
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
	default:
		h.openBytes(rowByID[row])
	}
}

// turnPage goes n pages on in the drawer: with two pages round the end, with
// more it stops there.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) turnPage(n int) {
	pages := max(h.look().Drawer.Pages, 1)
	if to := h.v.Drawer.Page + n; pages > 2 && (to < 1 || to > pages) {
		h.refuse(choose(n < 0, "This is the first page", "This is the last page"), "")
		return
	}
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
	if r.id == hdRowLog {
		h.setLog(r, v)
		return
	}
	h.change(hdChange{name: hdRowName(r.id), row: r, run: func() error { return r.set(c, v) }})
}

// edge sets the trigger's source, or its slope.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func (h *HD) edge(k int, source bool) {
	c, r, v := h.c, rowByID[hdRowEdge], 0
	h.with(func(f *hdFill) { v = r.get(f.s) })
	was, slope := edgeOf(v)
	if !source {
		h.change(hdChange{name: "Trigger slope", row: r, part: hdSlope, run: func() error { return r.set(c, edgeWith(was, k)) }})
		return
	}
	lost, at := "", ""
	h.change(hdChange{name: "Trigger source", row: r, part: hdSource, run: func() error {
		if k == was {
			return nil
		}
		if err := r.set(c, edgeWith(k, slope)); err != nil {
			return err
		}
		middle, in, off := h.levelIn(k)
		if in {
			return nil
		}
		lost, at = off, "50 %"
		c.setTrigMid()
		if _, in, _ = h.levelIn(k); !in { // no signal there
			at = "the middle"
			return c.setTrigLevelV(middle)
		}
		return nil
	}})
	if lost != "" {
		_ = c.hdSaid(time.Time{})
		h.say(HDSource, join("Level set to ", at), join(lost, " was off CH", hdBadges[k], "'s range"))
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
	if r.id == hdRowZoomPos { // a part of what is seen, so that a turn skips nothing
		return h.c.setZoomOff(h.zoomAt() + float64(n)*hdPanPart*h.shownPart())
	}
	if r.id == rowCursA || r.id == rowCursB {
		return h.cursorBy(r, n)
	}
	if r.id == hdRowPulseAt { // from the share that is shown, also of a level in volts
		at, lo, hi, by := 0.0, 0.0, 0.0, 0.0
		h.with(func(f *hdFill) {
			at, by = f.setting(r).V, r.step(f.s)
			lo, hi = r.lim(f.s)
		})
		if math.IsNaN(at) {
			at = 50 - float64(n)*by
		}
		return r.setN(h.c, clampF(at+float64(n)*by, lo, hi))
	}
	if r.stepN != nil {
		return r.stepN(h.c, n)
	}
	val, ok := 0, false
	h.with(func(f *hdFill) {
		o := f.opts(r, false)
		if len(o.vals) > 0 {
			i := clampInt(slices.Index(o.vals, f.choiceOf(r))+n, 0, len(o.vals)-1)
			i = pastUnfit(i, n, len(o.vals), func(k int) bool { return k < 8 && o.unfit>>k&1 != 0 })
			val, ok = o.vals[skipsAuto(r, o.vals, i, n)], true
		}
	})
	if !ok {
		return nil
	}
	return r.set(h.c, val)
}

// pastUnfit is choice i of n reached by a turn dir, or the next one that way
// when i cannot be had now, or the one before it when none is.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-212
func pastUnfit(i, dir, n int, unfit func(int) bool) int {
	by := choose(dir < 0, -1, 1)
	for _, d := range [2]int{by, -by} {
		for k := i; k >= 0 && k < n; k += d {
			if !unfit(k) {
				return k
			}
		}
	}
	return i
}

// hdPanPart is a detent of the horizontal position in a Zoom, as a part of the
// window.
const hdPanPart = .1

// ---- actions ----

// act runs button k of an Action or Remove row.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-412
func (h *HD) act(row string, k int) {
	if row == hdSpanKeys {
		h.spanKey(k)
		return
	}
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
	case "trig.force/half":
		h.levelMiddle()
	case "trig.force/force":
		h.otherKey(KeyForce)
	case hdRowZoom + "/on", hdRowZoom + "/off":
		h.zoomPush()
	case "bus.auto_detect/detect":
		h.detect()
	case "cmp.store_a/store", "cmp.store_b/store", "cmp.store_a/replace", "cmp.store_b/replace":
		i := b2ic(row == "cmp.store_b")
		c.mu.Lock()
		used := c.refs[i].has
		c.mu.Unlock()
		if used {
			h.u.Say(HDOffer, join(hdRefNames[i], " is in use"), "Tap here to replace it", hdReplaceRef+itoa(i+1), c.now())
			return
		}
		h.storeRef(i)
	case "sys.default/default":
		h.defaultSetup(func() error { return a.run(c) })
	case hdRowBuild + "/build":
		h.begin("Build mask", "It learns from new captures", true, h.building, func() error {
			mode := max(c.eng.Snapshot().MaskMode, 1)
			c.mu.Lock()
			c.maskAutoTest, c.maskAutoMode = true, mode // what is built is tested, as it was before
			c.mu.Unlock()
			return a.run(c)
		})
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

// defaultSetup is the setup of a new scope, with its readings; one step.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-401, REQ-DSO-407
func (h *HD) defaultSetup(run func() error) {
	h.change(hdChange{name: "Default setup", same: "All is as when new", run: func() error {
		h.u.Places = [maxChans][2]int{}
		return run()
	}})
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

// hdBusWork is the name of a search for the bus.
const hdBusWork = "Bus settings"

// detect looks for the bus.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) detect() {
	h.begin(hdBusWork, "Looking for the bus", false, h.sweeps, func() error { h.c.autoDecodeBus(); return nil })
}

// setup saves or recalls setup n. One that is used is written over after a
// second tap only: a file does not come back with Undo.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-417
func (h *HD) setup(n int, what string) {
	name := join("Setup ", itoa(n))
	if what == "recall" {
		h.change(hdChange{name: name, from: "", to: "Recalled", same: "Recalled", run: func() error { return h.c.recallSlot(n) }})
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

// saveSetup writes setup n off this goroutine; setupEnds says how it ended.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) saveSetup(n int) {
	if h.sweeping() {
		return
	}
	name := join("Setup ", itoa(n))
	if h.setupSaving {
		h.refuse(name, "One is being saved")
		return
	}
	h.setupSaving = true
	h.say(HDChange, name, "Being saved")
	if err := h.c.saveSlotThen(n, func(err error) { h.setupEnd <- hdSavedAs{name, err} }); err != nil {
		h.setupEnd <- hdSavedAs{name, err}
	}
	h.setupEnds()
}

// setupEnds says how the writing of a setup ended, once it has.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) setupEnds() {
	select {
	case s := <-h.setupEnd:
		h.setupSaving = false
		_ = h.c.hdSaid(time.Time{})
		if s.err != nil {
			h.say(HDSaveFailed, s.name+" not saved", hdReason(s.err.Error()))
		} else {
			h.say(HDSaved, s.name, "Saved")
		}
	default:
	}
}

// ---- names ----

// hdNames are the steps' names where a control's label alone would not say
// what it is; the rest are the label, after its drawer's name where that is
// needed.
var hdNames = map[string]string{
	hdRowLevel: "Trigger level", hdRowTrigPos: "Delay", hdRowZoomPos: "Zoom window", hdRowZoom: "Zoom",
	hdRowMath: "Math", hdRowMask: "Mask test", hdRowTol: "Mask tolerance", hdRowBuild: "Build mask", hdRowView: "View",
	"time.roll": "Roll", "trig.force": "Force trigger", hdRowPulseAt: "Pulse level", "trig.pulse_when": "Pulse condition",
	"trig.pulse_min": "Pulse limit", "trig.pulse_max": "Upper pulse limit", "trig.slope_when": "Slope condition",
	"trig.slope_min": "Slope limit", "trig.slope_max": "Upper slope limit", "trig.slope_low": "Slope from", "trig.slope_high": "Slope to",
	"trig.video_std": "Video standard", "trig.video_line": "Video line", "trig.video_sync": "Video sync",
	"acq.mode": "Acquire mode", "acq.sr_channel": "Super-res. channel", "acq.sr_grid": "Super-res. grid", "acq.sr_stop": "Super-res. stops on",
	"acq.sr_target": "Super-res. target", "acq.sr_show": "Super-res. shows", "acq.sr_restart": "Super-resolution stack",
	"acq.sr_gate_start": "Super-res. gate start", "acq.sr_gate_end": "Super-res. gate end",
	"bus.bit_rate": "Bus speed (bit rate)", "bus.spi_clock": "SPI speed", "bus.spi_mode": "SPI clock mode", "bus.spi_delay": "SPI read delay",
	"bus.layer_direction": "Bus layer direction", rowLayerAddr: "Bus layer address", "bus.trigger_on": "Trigger on the bus",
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
