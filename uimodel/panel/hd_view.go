// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The touch layout's view of the instrument: HDView fills a touchui.View from
// the same state the F-key interface's views read (snapLent, OnFrame's
// analysis, the settings rows). Nothing here changes a setting.

// HDState is what the controller keeps of the touch layout between pictures:
// what is open, what is chosen, and the room of the figures that are made once
// a record. The zero value is a scope just switched on. It belongs to the
// goroutine that draws.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
type HDState struct {
	// Frame is the record that is drawn, nil before the first. The caller
	// holds it for the time of HDView (the fan-out's lock).
	Frame *sample.Frame

	Board touchui.Board
	Fit   touchui.DrawerFit
	// Layout is the layout function, touchui.LayoutOf: the view asks it which
	// part of the ten divisions the plot shows (Frame.Seen). nil: all.
	Layout func(touchui.State) touchui.Frame

	Drawer   string                // the open drawer's id; "" none
	Page     int                   // its page, from 1
	Pad      *render.HDKeypad      // the keypad, while Drawer is the one it has; it does not change, a key makes another
	Scrolled int                   // how far the Undo list was dragged, in rows
	Adjust   string                // what a tap or a push gave to Adjust: a number's row, or hdAtRow and a place; "": the drawer's first
	Split    [touchui.Mask + 1]int // where each workspace's divider was dragged; 0: default
	First    [touchui.Mask + 1]int // the first row in sight of each workspace's list, from 1, where a finger moved it; 0: the chosen row decides
	Focus    bool
	Print    bool // the view of the picture that is saved
	copied   bool // for a copy, which has no plane of the scope's hardware under it: software draws the traces
	NoSnap   bool // a dragged cursor stands where the finger is, near an edge as well
	Panned   bool // the cut mark was tapped: beside a drawer the end of the window is in sight, not its beginning
	Locked   bool // "Lock touch"
	Selected int  // the channel the vertical knobs turn

	Result     string // the Extra cell's choice among several results; "": the workspace's
	Slot       int    // the setup the keys of the drawer are for, from 1; 0: none
	Reference  int    // the reference the drawer shows, 0 or 1
	Measure    string // the chosen row of the Measure workspace, a reading's id
	ErrorsOnly bool   // Bus lists the packets with an error only
	Near       hdNear // Bus's window about the chosen packet
	// Places are the readings a channel's dock cell was given by hand, as
	// numbers of measParams from 1; 0: the first ones chosen, else frequency
	// and peak-peak.
	Places [maxChans][2]int

	History history.History // nil: nothing to undo

	notice  hdNotice
	lit     string // the target under a finger
	dragged hdDragged
	want    hdWant // where a finger holds a time cursor
	cache   hdCache
	fill    hdFill
	samples bool // a reading that the view shows needs the record's samples
}

// hdFill is one filling of the view: what it reads and what it fills.
type hdFill struct {
	c       *Controller
	s       *sv
	u       *HDState
	v       *touchui.View
	f       *sample.Frame // the record on the 8-bit view, nil none
	g       geom
	key     frameKey  // the record's
	anaKey  frameKey  // the record OnFrame analysed last
	anaAt   time.Time // when it did
	shape   rowShape
	optsKey hdOptsKey
	def     *hdDrawerDef
	texts   int             // the texts in use of cache.texts
	ct      touchui.Control // the control that is being made
	page    bool            // for the page of a phone, which has room for all
}

// hdTexts is how many made texts a drawer page may show.
const hdTexts = 16

// hdCache is the room of what is made once a record or a change.
type hdCache struct {
	chans     [maxChans]hdChan
	couple    []uint8
	math      hdMath
	ghost     hdGhost
	signal    bool // one was seen since the start
	refs      [2][maxChans]hdRefLines
	opts      map[string]*hdOpts
	acts      map[string]*hdOpts
	optsKey   hdOptsKey
	texts     [hdTexts]string
	matchMade bool
	matchHas  bool
	match     engine.SerialParams
	matchText string
	pageAt    [2]int               // what pageText was made of
	snap      hdEdgeAt             // the edge near a finger's cursor
	setupsOf  [setupSlots + 1]bool // what setups was made of
	setups    [setupSlots]string   // the setups' names
	nextAt    hdNextPage           // what next was made of
	next      [1]string            // what the page row says of the next page of a list
	pageText  string
	bus       hdBusRows
	nearAt    [2]float64 // where the chosen packet was last, as parts of the record
	nearStep  int        // the window about it, as it is shown: its width, and its place from the packet's middle
	nearPan   float64
	spec      hdLevels32
	mask      hdMaskBand
	edge      hdEdgeSeen
	bars      []hdBar
	barsKey   frameKey
	barsN     int
	edges     hdEdges
}

// ---- notices ----

// HDNoticeKind is which of the design's notices one is; it decides what it
// replaces and when it ends.
// TRLC-LINKS: REQ-DSO-417
type HDNoticeKind uint8

// The notices of the design's section 7, but for progress, which stands on
// the mask's own key.
const (
	HDChange     HDNoticeKind = iota + 1 // a change by touch
	HDRefusal                            // what was asked cannot be
	HDOffer                              // something to run with a tap
	HDSaved                              // a picture or a setup saved
	HDSaveFailed                         // or not
	HDSource                             // the source changed and moved the level
	hdNoticeKinds
)

// hdNoticeIDs are the notices' ids in the view.
var hdNoticeIDs = [hdNoticeKinds]string{"", "change", "refusal", "offer", "saved", "save.failed", "source"}

// How long a notice stands.
const (
	hdNoticeFor = 4 * time.Second
	hdFailedFor = 10 * time.Second
)

// hdNotice is the notice that stands, and until when (zero: until it is
// taken away).
type hdNotice struct {
	kind  HDNoticeKind
	lines [2 + touchui.NoticeLines]string
	act   string
	until time.Time
}

// rank orders the notices: a refusal over an offer, an offer over a report.
// TRLC-LINKS: REQ-DSO-417
func (k HDNoticeKind) rank() int {
	switch k { //nolint:exhaustive // default: a report
	case HDRefusal, HDSaveFailed:
		return 2
	case HDOffer:
		return 1
	case 0:
		return -1
	}
	return 0
}

// Say puts up a notice; act is what a tap on it runs. It replaces one of its
// own rank or below; one above it stays, and Say reports false.
// TRLC-LINKS: REQ-DSO-417
func (u *HDState) Say(k HDNoticeKind, line1, line2, act string, now time.Time) bool {
	if k == 0 || k >= hdNoticeKinds {
		return false
	}
	if u.notice.live(now) && k.rank() < u.notice.kind.rank() {
		return false
	}
	n := hdNotice{kind: k, lines: hdNoticeLines(line1, line2), act: act, until: now.Add(hdNoticeFor)}
	switch k { //nolint:exhaustive // default: four seconds
	case HDOffer:
		n.until = time.Time{}
	case HDSaveFailed:
		n.until = now.Add(hdFailedFor)
	}
	u.notice = n
	return true
}

// Input ends the notices that stand until the next input: a refusal and a
// failed saving.
// TRLC-LINKS: REQ-DSO-417
func (u *HDState) Input() {
	if u.notice.kind.rank() == 2 {
		u.notice = hdNotice{}
	}
}

// Withdraw takes away the offer that runs act: it was used, or its state is
// gone.
// TRLC-LINKS: REQ-DSO-417
func (u *HDState) Withdraw(act string) {
	if u.notice.kind == HDOffer && u.notice.act == act {
		u.notice = hdNotice{}
	}
}

// live reports whether n still stands.
// TRLC-LINKS: REQ-DSO-417
func (n *hdNotice) live(now time.Time) bool {
	return n.kind != 0 && (n.until.IsZero() || now.Before(n.until))
}

// hdNoticeChars is how many letters a notice's line has room for: 190 px of
// the smallest text.
const hdNoticeChars = 27

// notice fills the notice: the touch layout's own, else what the panel says
// at the plot, so that no message of it is lost.
// TRLC-LINKS: REQ-DSO-417
func (h *hdFill) notice() {
	n, now, st := &h.u.notice, h.s.now, &h.s.st
	switch {
	case st.CaptureFault, st.Notice != "" && !n.live(now):
		l := hdNoticeLines(st.Notice, "")
		h.v.Notice = touchui.Notice{ID: "scope", Line1: l[0], Line2: l[1]}
		copy(h.v.Notice.More[:], l[2:])
	case n.live(now):
		h.v.Notice = touchui.Notice{ID: hdNoticeIDs[n.kind], Refusal: n.kind.rank() == 2, Act: n.act}
		h.v.Notice.Line1, h.v.Notice.Line2 = n.lines[0], n.lines[1]
		copy(h.v.Notice.More[:], n.lines[2:])
	case h.s.ui.notice != "" && now.Before(h.s.ui.noticeUnt):
		l := hdNoticeLines(h.s.ui.notice, "")
		h.v.Notice = touchui.Notice{ID: "report", Line1: l[0], Line2: l[1]}
		copy(h.v.Notice.More[:], l[2:])
	}
}

// hdNoticeLines are the lines of a notice that says a, and b on a line of its
// own. Only a text longer than all of them loses its end.
// TRLC-LINKS: REQ-DSO-417
func hdNoticeLines(a, b string) (l [2 + touchui.NoticeLines]string) {
	n := 0
	for _, t := range [2]string{a, b} {
		for t != "" && n < len(l) {
			if n == len(l)-1 {
				l[n], t = hdFront(t), ""
			} else {
				l[n], t = hdTwoLines(t)
			}
			l[n] = hdFront(l[n]) // one long word
			n++
		}
		n = max(n, 1)
	}
	return l
}

// hdTwoLines breaks a text at the last space of its first line; the parts
// share its bytes.
// TRLC-LINKS: REQ-DSO-417
func hdTwoLines(t string) (a, b string) {
	n, cut := 0, -1
	for i, r := range t {
		if r == ' ' {
			cut = i
		}
		if n++; n > hdNoticeChars {
			if cut < 0 {
				return t, ""
			}
			return t[:cut], t[cut+1:]
		}
	}
	return t, ""
}

// ---- the view ----

// HDView empties v and fills it from the instrument's state and u: head,
// dock, drawer, workspace, knob marks. The record is u.Frame. It is called by
// the goroutine that draws and must not read frames through the frame source.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-404, REQ-DSO-408, REQ-DSO-412, REQ-DSO-416, REQ-DSO-417
func (c *Controller) HDView(v *touchui.View, u *HDState) {
	v.Reset()
	u.samples = false
	s := c.snapLent()
	defer s.release()
	h := &u.fill
	*h = hdFill{c: c, s: s, u: u, v: v, shape: s.shape()}
	defer func() { *h = hdFill{} }()
	h.optsKey = hdOptsKeyOf(s)
	h.record()
	v.Skin, v.Typeface = clampInt(s.skin, 0, len(design.Skins)-1), clampInt(s.typeface, 0, len(design.Typefaces)-1)
	if t := s.now; u.Print && t.Year() >= hdKnownYear {
		v.Clock = t.Format("2006-01-02 15:04")
	}
	if s.persist {
		v.Persist = hdPersistFor
	}
	h.state()
	h.run()
	h.trigger()
	h.time()
	h.busNow()
	h.window()
	v.Selected, v.Lit = h.selected(), u.lit
	for ch := range s.nch {
		h.dockChannel(ch)
	}
	v.State.Old = h.old()
	h.memory()
	h.dragged()
	h.lines()
	h.cursors()
	h.edgeMark()
	h.analysis()
	h.v.State.Extra = v.Extra.ID != ""
	h.drawer()
	h.knobs()
	h.notice()
	h.undo()
	h.firstRun()
}

// analysis fills what stands on OnFrame's analysis under one lock: the
// workspace and the result cell are of the same one.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) analysis() {
	h.c.amu.Lock()
	defer h.c.amu.Unlock()
	if h.anaKey, h.anaAt = h.c.ana.key, h.c.ana.at; h.v.State.Workspace == touchui.Bus {
		h.anaKey, h.anaAt = h.c.ana.busKey, h.c.ana.busAt
	}
	if h.f == nil {
		h.anaKey = h.key
	}
	h.workspace()
	h.extra()
	h.snapEdge()
}

// hdPersistFor is how long a trace stays with Persistence on; the row has no
// time.
const hdPersistFor = time.Second

// record takes the record that is drawn; View.Seq is set here alone.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) record() {
	f := h.c.view8.Of(h.u.Frame)
	if f == nil || f.Codes8Len() == 0 {
		return
	}
	h.f, h.g, h.key = f, hdFrameGeom(f), keyOf(f)
	h.v.Seq = f.Seq
}

// state fills what the layout depends on, Extra aside; State.On is set here
// alone.
// TRLC-LINKS: REQ-DSO-401
func (h *hdFill) state() {
	s, u := h.s, h.u
	st := &h.v.State
	st.Workspace, st.Focus, st.Print, st.Panned = s.ui.ws.Workspace(), u.Focus, u.Print, u.Panned
	st.SplitRow = max(u.Split[st.Workspace], 0)
	st.Fit, st.Board = u.Fit, u.Board
	st.OwnColours = u.copied || design.Skins[h.v.Skin].OwnTraces()
	copy(st.On[:], s.chDisp[:s.nch])
	h.def = hdDrawerDefs[u.Drawer]
	if u.Drawer == render.HDKeypadDrawer && u.Pad != nil {
		h.def = &hdPadDef
	}
	if h.def != nil && !u.Focus && !u.Print && h.shown(u.Drawer) {
		st.Drawer = true
	} else {
		h.def = nil
	}
	st.Zoom = s.zoom > 1 && (st.Workspace == touchui.Scope || st.Workspace == touchui.Mask)
}

// shown reports whether the scope has the thing drawer id is for: a channel
// past its last has none.
// TRLC-LINKS: REQ-DSO-401
func (h *hdFill) shown(id string) bool {
	for ch := h.s.nch; ch < maxChans; ch++ {
		if id == hdChanDrawers[ch] || id == hdReadDrawers[ch] {
			return false
		}
	}
	return true
}

// hdBusyAfter is how long a long read goes on before the head says Busy, as
// the F-key interface does.
const hdBusyAfter = 150

// hdReadsAfter is how long, in ms, a running scope reads a record before the run
// cell says so.
const hdReadsAfter = 1000

// hdReads reports a running scope that reads its next record or works on it. It
// does that for every one, and a deep one takes long. The picture is the last
// record meanwhile, as it is between any two: neither busy nor waiting, and not
// old, or it would dim and leave the scope's hardware with every capture.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func hdReads(st *instrument.Stats) bool {
	return st.Running && (st.Busy == "reading" || st.Busy == "processing")
}

// run fills the head's run cell.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (h *hdFill) run() {
	s, r := h.s, &h.v.Run
	held := h.f != nil
	switch {
	case h.busy(r):
		r.State, r.Stale = touchui.Busy, held
	case !s.st.Running:
		r.State, r.Note = touchui.Stopped, choose(held, "Record held", "No record")
	default:
		if s.st.CaptureFault {
			r.State, r.Word, r.Stale, r.Note = touchui.Waiting, "No captures", held, "Not live"
			return
		}
		var hud render.HUD
		hud.SerialArmed, hud.ZoneTrig, hud.TrigType = s.st.SerialMode != 0, s.st.ZoneMode != 0, s.st.TrigType
		h.c.fillHUDWait(&hud, &s.st)
		reads := hdReads(&s.st)
		if hud.Waiting && !reads || s.st.Single {
			r.State, r.Stale = touchui.Waiting, held
			r.Note = choose(s.st.Single, "Single", hdWaitNote(hud.WaitS))
			return
		}
		r.State = touchui.Running
		switch {
		case reads && s.st.BusyMs >= hdReadsAfter:
			r.Note = "Reading a record"
		case !held:
			r.Note = "No record yet"
		case h.f.Flags.Has(sample.Roll):
			r.Note = "Rolling"
		case h.f.Status.Triggered:
			r.Note = "Triggered"
		default:
			r.Note = "No trigger"
		}
	}
}

// busy reports a long work and says which.
// TRLC-LINKS: REQ-DSO-401
func (h *hdFill) busy(r *touchui.Run) bool {
	s := h.s
	switch {
	case s.maskBusy:
		built, of := h.maskProgress()
		r.Word, r.Note = "Building", join(itoa(built), "/", itoa(of), ", tap: stop")
	case s.ui.busDetecting:
		r.Word, r.Note = "Bus search", "Tap to stop"
	case s.autoBusy:
		r.Word, r.Note = "Auto setup", "Tap to stop"
	case s.ui.busy != "":
		r.Note = s.ui.busy
	case s.st.Busy != "" && s.st.BusyMs >= hdBusyAfter && !hdReads(&s.st):
		r.Note = s.st.Busy
	default:
		return false
	}
	return true
}

// hdWaitNote is how long a trigger is waited for: "For 2.4 s".
// TRLC-LINKS: REQ-DSO-401
func hdWaitNote(sec float64) string {
	if sec >= 10 {
		return join("For ", itoa(int(sec)), " s")
	}
	return join("For ", fixed(sec, 1), " s")
}

// hdTypeWords are the trigger types' words and their icons' names, by
// instrument.TrigType.
var hdTypeWords = [instrument.NumTrigTypes]struct{ word, icon string }{
	{"Edge", "edge"},
	{"Pulse width", "pulse"},
	{"Slope", "slope"},
	{"Video", "video"},
	{"Window", "window"},
	{"Interval", "interval"},
	{"Dropout", "dropout"},
	{"Runt", "runt"},
	{"Pattern", "pattern"},
	{"Qualified", "qualified"},
	{"Nth edge", "nth_edge"},
	{"Delay", "delay"},
	{"Setup/hold", "setup_hold"},
	{"I²C", "bus"},
	{"SPI", "bus"},
	{"UART", "bus"},
	{"CAN", "bus"},
	{"LIN", "bus"},
}

// hdSloped are the types whose icon shows a rising or a falling side.
var hdSloped = [instrument.NumTrigTypes]bool{
	instrument.TrigEdge: true, instrument.TrigPulse: true, instrument.TrigSlope: true, instrument.TrigInterval: true, instrument.TrigDropout: true,
	instrument.TrigRunt: true, instrument.TrigQualified: true, instrument.TrigNthEdge: true, instrument.TrigDelay: true, instrument.TrigSetupHold: true,
}

// trigger fills the trigger that is set.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) trigger() {
	s, t := h.s, &h.v.Trigger
	t.Mode = "Auto"
	if s.st.Norm {
		t.Mode = "Normal"
	}
	if s.st.Single && s.st.Running {
		t.Mode = "Single"
	}
	t.Source = s.chOf(s.st.TrigSource)
	t.Level = h.settingOf(hdRowLevel)
	if s.st.SerialMode != 0 {
		t.Type, t.Icon, t.Source = join(hdProtoWord(s.decProto), " bytes"), "bus", s.chOf(s.decChA)
		if hdSerialRefused(&s.st) != "" {
			t.Type = "No trigger"
		}
	} else {
		k := clampInt(s.st.TrigType, 0, len(hdTypeWords)-1)
		t.Type, t.Icon = hdTypeWords[k].word, hdTypeWords[k].icon
		if hdSloped[k] {
			t.Icon = join(t.Icon, choose(s.st.TrigRising, ".rise", ".fall"))
		}
	}
	t.At = h.at()
}

// hdSerialRefused is why the board does not run the bus trigger that is armed;
// "" while it runs, while none is armed, and while the board still waits (for
// its levels, a rate or an image).
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-403
func hdSerialRefused(st *instrument.Stats) string {
	why, ok := strings.CutPrefix(st.SerialBackend, "none: ")
	if !ok || st.SerialMode == 0 || engine.Waiting(why) {
		return ""
	}
	return why
}

// at is the trigger's place in the record; before one, in the window.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) at() float64 {
	if h.f == nil {
		p := h.s.st.TrigPosFrac
		if !(p >= 0 && p <= 1) {
			p = .5
		}
		return p
	}
	return h.part(h.edge())
}

// edge is the sample the time zero stands on: the record's trigger, its
// middle when it has none, as the traces are drawn.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) edge() float64 { return h.g.edge() }

// edge is the sample the time zero stands on.
// TRLC-LINKS: REQ-DSO-403
func (g *geom) edge() float64 {
	if g.edgeX < 0 {
		return float64(g.valid) / 2
	}
	return g.edgeX
}

// part is sample x as a part of the record.
// TRLC-LINKS: REQ-DSO-404
func (h *hdFill) part(x float64) float64 { return x / float64(max(h.g.valid, 1)) }

// time fills the head's time cell.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) time() {
	h.v.Time = touchui.Timebase{Div: h.settingOf(hdRowTdiv), Delay: h.settingOf(hdRowTrigPos)}
	h.v.Time.Roll = h.s.st.Roll || h.f != nil && h.f.Flags.Has(sample.Roll)
}

// window fills the part of the record that the plot shows, and the zoom's.
// TRLC-LINKS: REQ-DSO-404
func (h *hdFill) window() {
	v, s := h.v, h.s
	v.Window = [2]float64{0, 1}
	z := s.zoom
	if h.f != nil {
		s.zoom = 1 // the whole window: a zoom has its own, FFT's is along frequency, and Bus and Measure have none
		v.Window = h.windowNow()
		s.zoom = z
	}
	if h.u.Layout != nil {
		f := h.u.Layout(v.State)
		from, to := f.Seen()
		at, w := v.Window[0], v.Window[1]-v.Window[0]
		v.Window = [2]float64{at + w*from, at + w*to}
	}
	h.near()
	if !v.State.Zoom {
		return
	}
	v.Factor = h.settingOf(hdRowZoom)
	v.Time.Zoomed = v.Time.Div
	v.Time.Zoomed.ID, v.Time.Zoomed.V = hdZoomedID, v.Time.Div.V/float64(max(z, 1))
	if h.f != nil {
		v.Zoomed = h.windowNow()
	}
}

// windowNow is windowOf as parts of the record, at the time/div of now: a
// record of another one, held or shown until the next is there, is stretched
// about the trigger, so that it stands where the axis says.
// TRLC-LINKS: REQ-DSO-404
func (h *hdFill) windowNow() [2]float64 {
	left, columns := windowOf(h.g, h.s)
	win := float64(columns)
	if k := h.stretch(); k != 1 {
		still := .5 // a zoom's middle
		if pos := h.s.st.TrigPosFrac; h.s.zoom <= 1 && pos >= 0 && pos <= 1 {
			still = pos
		}
		left -= win * (k - 1) * still
		win *= k
	}
	return [2]float64{h.part(left), h.part(left + win)}
}

// stretch is the time/div of now over the record's own, 1 when it is the same
// or the record does not say.
// TRLC-LINKS: REQ-DSO-404
func (h *hdFill) stretch() float64 {
	if now := h.s.st.TdivSet(); h.g.tdivS > 0 && now > 0 && math.Abs(h.g.tdivS/now-1) > .01 {
		return now / h.g.tdivS
	}
	return 1
}

// selected is the channel the vertical knobs turn: the mask test's own in
// its workspace, else the one selected.
// TRLC-LINKS: REQ-DSO-408
func (h *hdFill) selected() int {
	if h.v.State.Workspace == touchui.Mask {
		return h.maskChannel()
	}
	return clampInt(h.u.Selected, 0, max(h.s.nch-1, 0))
}

// coupling is channel ch's coupling in its row's words.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) coupling(ch int) string {
	o := h.opts(rowByID[hdCouplingIDs[ch]], false)
	if i := slices.Index(o.vals, h.s.cpl[ch]); i >= 0 {
		return o.labels[i]
	}
	return ""
}

// places are the measurements in channel ch's dock cell: those given to it,
// else the first ones chosen, filled up with frequency and peak-peak; of
// these frequency is the first.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) places(ch int) [2]int {
	out, n := [2]int{-1, -1}, 0
	put := func(p int) {
		if n < 2 && (n == 0 || out[0] != p) {
			out[n] = p
			n++
		}
	}
	by := h.u.Places[ch]
	if by != [2]int{} {
		for _, p := range by {
			if p > 0 && p <= len(measParams) {
				put(p - 1)
			}
		}
	}
	for _, it := range h.s.meas {
		if it.ch == ch {
			put(it.param)
		}
	}
	put(mFreq)
	put(mPkpk)
	if by == [2]int{} && out[1] == mFreq {
		out[0], out[1] = out[1], out[0]
	}
	return out
}

// dockChannel fills channel ch's cell, trace and grip.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (h *hdFill) dockChannel(ch int) {
	s, d := h.s, h.channel(ch)
	k := &h.v.Channels[ch]
	k.Scale, k.Position, k.Ground = h.settingOf(hdVdivIDs[ch]), h.settingOf(hdOffsetIDs[ch]), h.ground(ch)
	k.Coupling, k.Probe = h.coupling(ch), join(probeText(s.probe[ch]), hdTimes)
	k.Invert, k.Probed = s.hasInv && s.inv[ch], h.probed(ch)
	if s.hasBWL && s.bwl[ch] {
		k.Limit = "20M"
	}
	for i, p := range h.places(ch) {
		k.Readings[i] = h.reading(ch, p)
	}
	if s.chDisp[ch] {
		k.Clipped, k.Away, k.Used = d.clipped, d.away, d.used
	}
}

// memory fills the head's memory cell from the record.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (h *hdFill) memory() {
	m := &h.v.Memory
	at, depth, why := h.g.sampleS, 0, hdNoRecord
	if h.f != nil {
		depth, why = h.f.Depth, ""
		if depth <= 0 {
			depth = h.g.valid
		}
		if h.g.peak && h.g.storedS > 0 { // as acqInfoRows: the record's rate, not the pairs'
			at = h.g.storedS
		}
	}
	rate := math.NaN()
	if at > 0 {
		rate = 1 / at
	}
	m.Rate = h.measured("memory.rate", rate, "S/s", hdDigits, why)
	m.Depth = h.measured("memory.depth", float64(depth), "S", hdDigits, why)
	m.Mode = AcqName(h.f, &h.s.st)
	if h.v.State.Workspace != touchui.Bus || !busDecoding(h.s) {
		m.Strip[0] = h.channel(h.v.Selected).strip
		return
	}
	a := h.s.chOf(h.s.decChA)
	m.Strip[0] = h.channel(a).strip
	if b := h.s.chOf(h.s.decChB); b != a && !lineProto(h.s.decProto) {
		m.Strip[1] = h.channel(b).strip
	}
}

// hdRefColours are the references' tokens, hdRefIDs their ids.
var (
	hdRefColours = [2]string{"ref", "ref-b"}
	hdRefIDs     = [2]string{"ref1", "ref2"}
)

// lines fills the traces that are no channel's. A reference is placed by time
// about the trigger, so that it is true at another time/div too.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) lines() {
	v, s := h.v, h.s
	win := v.Window
	if v.State.Zoom {
		win = v.Zoomed
	}
	if s.mathMode != 0 {
		l := touchui.Line{ID: hdDrawMath, Badge: "M", Colour: hdDrawMath, Window: win}
		if m := h.maths(win); m.ok {
			l.Low, l.High = m.low, m.high
		}
		v.Lines = append(v.Lines, l)
	}
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	for i := range h.c.refs {
		r := &h.c.refs[i]
		if !r.has || !h.isOn(hdRefIDs[i]) {
			continue
		}
		span, badge := v.Window, hdRefBadges[i]
		if h.f != nil && h.g.sampleS > 0 && r.tdiv > 0 {
			w := h.part(10 * r.tdiv / h.g.sampleS)
			span[0] = v.Trigger.At - r.posFrac*w
			span[1] = span[0] + w
		}
		for ch := range s.nch {
			if len(r.cs[ch]) == 0 {
				continue
			}
			v.Lines = append(v.Lines, touchui.Line{
				ID: hdRefIDs[i], Badge: badge, Colour: hdRefColours[i], Dashed: true, Ground: h.refGround(ch, r), Window: span, Low: h.refPoints(i, ch, r),
			})
			badge = "" // one tag a reference, at its first channel's zero
		}
	}
}

// refGround is where channel ch's zero of reference r stands.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) refGround(ch int, r *refWave) float64 {
	if r.own && r.vdiv[ch] > 0 {
		return r.off[ch] / r.vdiv[ch]
	}
	return h.ground(ch)
}

// The cursors' marks and rows.
var (
	hdCursorMarks = [2]string{"cursor.a", "cursor.b"}
	hdCursorNames = [2]string{"A", "B"}
)

// cursors fills the cursors' marks: at their time from the record's trigger,
// or at their level on their channel.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) cursors() {
	s, v := h.s, h.v
	if !s.curOn || v.State.Workspace == touchui.FFT { // they are of time and of volts
		return
	}
	for k := range 2 {
		m := touchui.Mark{
			ID: hdCursorMarks[k], Text: hdCursorNames[k], Value: h.settingOf(cursorRowID(k)), Colour: hdCursorInk, Active: s.curSel == k,
		}
		if s.curType == 1 {
			y := h.level(s.curVCh, s.shown(s.curVCh, s.curV[k]))
			m.Axis, m.From, m.To = touchui.LevelAxis, [2]float64{v.Window[0], y}, [2]float64{v.Window[1], y}
		} else {
			x := h.timePart(s.curT[k])
			m.From, m.To = [2]float64{x, -4}, [2]float64{x, 4}
		}
		v.Marks = append(v.Marks, m)
	}
}

// level is where channel ch shows val volts, in divisions.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) level(ch int, val float64) float64 {
	d := val / h.s.vdivTip(ch)
	if math.IsNaN(d) || math.IsInf(d, 0) {
		return 0
	}
	if h.s.hasInv && h.s.inv[h.s.chOf(ch)] {
		d = -d
	}
	return h.ground(h.s.chOf(ch)) + d
}

// timePart is where t seconds from the trigger are in the record.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) timePart(t float64) float64 {
	if h.f != nil && h.g.sampleS > 0 {
		return h.part(h.edge() + t/h.g.sampleS)
	}
	if td := h.s.st.TdivSet(); td > 0 {
		return h.v.Trigger.At + t/(10*td)
	}
	return h.v.Trigger.At
}

// workspace fills the workspace that is on the screen (c.amu held).
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (h *hdFill) workspace() {
	switch h.v.State.Workspace {
	case touchui.Measure:
		h.measure(&h.c.ana)
	case touchui.FFT:
		h.spectrum(&h.c.ana)
	case touchui.Mask:
		h.mask()
	case touchui.Scope, touchui.Bus: // nothing beyond the traces; busNow's
	}
}

// ---- the extra cell ----

// extra fills the cell beside the channels: the workspace's result, else the
// one chosen, else the first there is.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (h *hdFill) extra() {
	x := &h.v.Extra
	switch h.v.State.Workspace {
	case touchui.Bus:
		h.extraBus(x, &h.c.ana)
	case touchui.FFT:
		h.extraMarker(x)
	case touchui.Mask:
		h.extraMask(x)
	case touchui.Scope, touchui.Measure:
	}
	if x.ID != "" {
		return
	}
	first := ""
	for _, id := range hdResults {
		if !h.isOn(id) {
			continue
		}
		if first == "" || id == h.u.Result {
			first = id
		}
	}
	switch first {
	case "":
	case hdDrawCursors:
		h.extraCursors(x)
	case hdDrawMath:
		h.extraMath(x)
	default:
		h.extraRef(x, slices.Index(hdRefIDs[:], first))
	}
}

// hdResults are the results a workspace does not bring, first the one that is
// shown when several are on and none was chosen.
var hdResults = []string{hdDrawCursors, hdDrawMath, hdRefIDs[0], hdRefIDs[1]}

// isOn reports whether result id is on.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) isOn(id string) bool {
	switch s := h.s; id {
	case hdDrawCursors:
		return s.curOn
	case hdDrawMath:
		return s.mathMode != 0
	case hdRefIDs[0]:
		return s.refHas[0] && s.refShow[0]
	case hdRefIDs[1]:
		return s.refHas[1] && s.refShow[1]
	}
	return false
}

// difference is a value between two settings: it is no record's, and never
// old.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) difference(id string, val float64, unit, why string) touchui.Value {
	x := h.measured(id, val, unit, hdDigits, why)
	x.Stale = false
	return x
}

// extraMath is the maths' own.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraMath(x *touchui.Extra) {
	s := h.s
	x.ID, x.Badge, x.Colour = hdDrawMath, "M", hdDrawMath
	x.Title = hdMathWord(s.mathMode, hdBadges[s.chOf(s.mathCh[0])], hdBadges[s.chOf(s.mathCh[1])])
	m := &h.u.cache.math
	why := ""
	switch {
	case !m.ok:
		why = hdNoRecord
	case m.clipped:
		why = hdClippedWhy
	}
	unit := choose(s.mathMode == 4, "V²", hdUnitV)
	x.Values[0] = touchui.Labelled{Label: "Peak-peak", Value: h.measured("math.pkpk", m.hi-m.lo, unit, hdDigits, why)}
	x.Values[1] = touchui.Labelled{Label: "per div", Value: h.difference("math.scale", hdMathScale(s), unit, "")}
}

// extraRef is reference i's time/div, and the scale it is drawn at: the
// channel's now, for it is drawn at its volts. Another scale that it was stored
// at is said in the title, else which channels it holds when they are several.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraRef(x *touchui.Extra, i int) {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	r := &h.c.refs[i]
	x.ID, x.Badge, x.Title, x.Colour = hdRefIDs[i], hdRefNames[i], "Reference", hdRefColours[i]
	x.Values[0] = touchui.Labelled{Label: "per div", Value: h.difference(join(hdRefIDs[i], ".tdiv"), r.tdiv, hdUnitS, "")}
	first, holds := -1, ""
	for ch := range h.s.nch {
		if len(r.cs[ch]) == 0 {
			continue
		}
		if first >= 0 {
			holds = join(holds, ", ", hdBadges[ch])
			continue
		}
		first, holds = ch, join("CH", hdBadges[ch])
	}
	if first < 0 {
		return
	}
	if len(holds) > len("CH1") {
		x.Title = holds
	}
	stored := r.vdiv[first] * hal.ProbeFactor(r.probe[first])
	drawn := stored
	if h.s.chDisp[first] && !r.own {
		drawn = h.s.vdivTip(first)
	}
	if math.Abs(drawn-stored) > 1e-6*stored {
		x.Title = join("Stored at ", qty(stored, hdUnitV, hdDigitsSet))
	}
	x.Values[1] = touchui.Labelled{Label: join("CH", hdBadges[first]), Value: h.difference(join(hdRefIDs[i], ".vdiv"), drawn, hdUnitV, "")}
}

// ---- knobs ----

// knobs marks the values the knobs turn now: the table of the design's
// section 8. A value that one of the first two turns keeps that mark in the
// table when Adjust is given to it too; the drawer's row then has Adjust's.
// TRLC-LINKS: REQ-DSO-408
func (h *hdFill) knobs() {
	v := h.v
	k := &v.Knobs
	k.Set(hdVdivIDs[v.Selected], touchui.Vertical)
	k.Set(hdOffsetIDs[v.Selected], touchui.Vertical)
	k.Set(hdRowLevel, touchui.Vertical)
	switch {
	case v.State.Workspace == touchui.FFT:
		k.Set("fft.span", touchui.Horizontal)
		k.Set("fft.centre", touchui.Horizontal)
	case v.State.Zoom:
		k.Set(hdRowZoom, touchui.Horizontal)
		k.Set(hdRowZoomPos, touchui.Horizontal)
	case v.Time.Zoomed.ID != "":
		k.Set(hdZoomedID, touchui.Horizontal)
		k.Set(hdNearID, touchui.Horizontal)
	default:
		k.Set(hdRowTdiv, touchui.Horizontal)
		k.Set(hdRowTrigPos, touchui.Horizontal)
	}
	id := h.adjusts()
	if id != "" && k.Of(id) == touchui.NoKnob {
		k.Set(id, touchui.Adjust)
	}
	at := -1
	if h.def != nil && id == "" {
		at = h.adjustsPlace()
	}
	for i := range v.Drawer.Rows {
		ct := &v.Drawer.Rows[i]
		if i == at {
			ct.Knob = touchui.Adjust
		}
		if ct.Kind != touchui.Stepper || ct.Off != "" {
			continue
		}
		if ct.Knob = k.Of(ct.Value.ID); ct.Value.ID == id && id != "" {
			ct.Knob = touchui.Adjust
		}
	}
}

// adjustsPlace is the place of the control without a number that Adjust stands
// on: the one it was given; else, where Adjust has nothing else to turn, the
// drawer's first that can be used. -1 none.
// TRLC-LINKS: REQ-DSO-408
func (h *hdFill) adjustsPlace() int {
	if h.def == &hdPadDef {
		return -1
	}
	rows := h.v.Drawer.Rows
	if t, ok := strings.CutPrefix(h.u.Adjust, hdAtRow); ok {
		if i := hdInt(t) - 1; i >= 0 && i < len(rows) && hdTurns(&rows[i]) {
			return i
		}
	}
	switch h.v.State.Workspace {
	case touchui.Bus, touchui.Measure, touchui.FFT:
		return -1 // the list
	case touchui.Scope, touchui.Mask:
	}
	for i := range rows {
		if hdTurns(&rows[i]) {
			return i
		}
	}
	return -1
}

// adjusts is the value Adjust turns, "" none.
// TRLC-LINKS: REQ-DSO-408
func (h *hdFill) adjusts() string {
	v, s := h.v, h.s
	ws := v.State.Workspace
	if strings.HasPrefix(h.u.Adjust, hdAtRow) && h.def != nil && h.adjustsPlace() >= 0 {
		return ""
	}
	if h.def != nil {
		if id := h.adjustsRow(); id != "" {
			return id
		}
	}
	switch {
	case ws == touchui.Bus && v.Bus.Chosen > 0:
		return v.Bus.Rows[v.Bus.Chosen-1].At.ID
	case ws == touchui.FFT && v.Extra.ID == "marker" && v.Extra.Values[0].Value.Why == "":
		return "fft.marker"
	case ws == touchui.Measure && v.Measure.Chosen > 0:
		return v.Measure.Rows[v.Measure.Chosen-1].ID
	case ws == touchui.Mask && !v.State.Zoom:
		return hdRowTol
	case ws == touchui.Scope && !v.State.Zoom && s.curOn:
		return cursorRowID(s.curSel)
	}
	return ""
}

// adjustsRow is the value of the open drawer that Adjust turns: the one it
// was given, else the drawer's own, else its first that no other knob turns.
// TRLC-LINKS: REQ-DSO-408
func (h *hdFill) adjustsRow() string {
	v := h.v
	first := ""
	own := ""
	switch h.def.id {
	case hdDrawBus:
		own = hdThreshold(h.s)
	case hdDrawCursors:
		own = cursorRowID(h.s.curSel)
	}
	hasOwn := false
	for i := range v.Drawer.Rows {
		ct := &v.Drawer.Rows[i]
		if ct.Kind != touchui.Stepper || ct.Off != "" {
			continue
		}
		if ct.Row == h.u.Adjust {
			return ct.Value.ID
		}
		hasOwn = hasOwn || ct.Row == own
		if first == "" && v.Knobs.Of(ct.Value.ID) == touchui.NoKnob {
			first = ct.Value.ID
		}
	}
	if hasOwn {
		return own
	}
	return first
}

// ---- undo ----

// hdAge is how long ago a step was made, in whole seconds; -1 where that is not
// known: the clock was set since.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-407
func hdAge(now, at time.Time) float64 {
	if now.Before(at) || now.Sub(at) > 365*24*time.Hour {
		return -1
	}
	return math.Floor(now.Sub(at).Seconds())
}

// undo copies the list of steps.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (h *hdFill) undo() {
	if h.u.History == nil {
		return
	}
	l := &h.v.Undo
	defer func() { h.u.Scrolled = l.Scroll(h.u.Scrolled) }()
	now := h.c.now()
	done, undone := h.u.History.Steps()
	for i := range done {
		l.Done = append(l.Done, touchui.UndoStep{Name: done[i].Name, From: done[i].From, To: done[i].To, Age: hdAge(now, done[i].At)})
	}
	for i := range undone {
		l.Undone = append(l.Undone, touchui.UndoStep{Name: undone[i].Name, From: undone[i].From, To: undone[i].To, Age: hdAge(now, undone[i].At)})
	}
}
