// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/analysis"
	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/engine"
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
	Adjust   string                // the row a tap gave to Adjust; "": the drawer's first
	Split    [touchui.Mask + 1]int // where each workspace's divider was dragged; 0: default
	Focus    bool
	Print    bool // the view of the picture that is saved
	copied   bool // for a copy, which has no plane of the scope's hardware under it: software draws the traces
	Panned   bool // the cut mark was tapped: beside a drawer the end of the window is in sight, not its beginning
	Locked   bool // "Lock touch"
	Selected int  // the channel the vertical knobs turn

	Result     string // the Extra cell's choice among several results; "": the workspace's
	Reference  int    // the reference the drawer shows, 0 or 1
	Measure    string // the chosen row of the Measure workspace, a reading's id
	ErrorsOnly bool   // Bus lists the packets with an error only
	// Places are the readings a channel's dock cell was given by hand, as
	// numbers of measParams from 1; 0: the first ones chosen, else frequency
	// and peak-peak.
	Places [maxChans][2]int

	History history.History // nil: nothing to undo

	notice  hdNotice
	lit     string // the target under a finger
	dragged hdDragged
	cache   hdCache
	fill    hdFill
}

// hdFill is one filling of the view: what it reads and what it fills.
type hdFill struct {
	probe   [maxChans]float64 // what the record was taken with
	c       *Controller
	s       *sv
	u       *HDState
	v       *touchui.View
	f       *sample.Frame // the record on the 8-bit view, nil none
	g       geom
	key     frameKey // the record's
	anaKey  frameKey // the record OnFrame analysed last
	shape   rowShape
	optsKey hdOptsKey
	def     *hdDrawerDef
	texts   int             // the texts in use of cache.texts
	ct      touchui.Control // the control that is being made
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
	bus       hdBusRows
	spec      hdLevels32
	mask      hdMaskBand
	bars      []hdBar
	barsKey   frameKey
	barsN     int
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
	kind         HDNoticeKind
	line1, line2 string
	act          string
	until        time.Time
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
	n := hdNotice{kind: k, line1: line1, line2: line2, act: act, until: now.Add(hdNoticeFor)}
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
	n, now := &h.u.notice, h.s.now
	switch {
	case n.live(now):
		h.v.Notice = touchui.Notice{ID: hdNoticeIDs[n.kind], Line1: n.line1, Line2: n.line2, Refusal: n.kind.rank() == 2, Act: n.act}
	case h.s.ui.notice != "" && now.Before(h.s.ui.noticeUnt):
		a, b := hdTwoLines(h.s.ui.notice)
		h.v.Notice = touchui.Notice{ID: "report", Line1: a, Line2: b}
	}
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
	s := c.snapLent()
	defer s.release()
	h := &u.fill
	*h = hdFill{c: c, s: s, u: u, v: v, shape: rowShape{nch: s.nch, boot: s.boot}}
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
	h.anaKey = h.c.ana.key
	if h.f == nil {
		h.anaKey = h.key
	}
	h.workspace()
	h.extra()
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
	h.probe = h.c.hdTaken.of(f, &h.s.probe)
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
	case s.ui.busDetecting:
		r.Note = "Looking for the bus"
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
	} else {
		k := clampInt(s.st.TrigType, 0, len(hdTypeWords)-1)
		t.Type, t.Icon = hdTypeWords[k].word, hdTypeWords[k].icon
		if hdSloped[k] {
			t.Icon = join(t.Icon, choose(s.st.TrigRising, ".rise", ".fall"))
		}
	}
	t.At = h.at()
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
func (h *hdFill) edge() float64 {
	if h.g.edgeX < 0 {
		return float64(h.g.valid) / 2
	}
	return h.g.edgeX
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
		if v.State.Zoom || v.State.Workspace == touchui.FFT { // the whole window; FFT's zoom is along frequency
			s.zoom = 1
		}
		v.Window = h.windowNow()
		s.zoom = z
	}
	if h.u.Layout != nil {
		f := h.u.Layout(v.State)
		from, to := f.Seen()
		at, w := v.Window[0], v.Window[1]-v.Window[0]
		v.Window = [2]float64{at + w*from, at + w*to}
	}
	if !v.State.Zoom {
		return
	}
	v.Factor = h.settingOf(hdRowZoom)
	v.Time.Zoomed = v.Time.Div
	v.Time.Zoomed.ID, v.Time.Zoomed.V = "time.zoomed", v.Time.Div.V/float64(max(z, 1))
	if h.f != nil {
		v.Zoomed = h.windowNow()
	}
}

// windowNow is windowOf as parts of the record.
// TRLC-LINKS: REQ-DSO-404
func (h *hdFill) windowNow() [2]float64 {
	left, win := windowOf(h.g, h.s)
	return [2]float64{h.part(left), h.part(left + float64(win))}
}

// selected is the channel the vertical knobs turn: the mask test's own in
// its workspace, else the one selected.
// TRLC-LINKS: REQ-DSO-408
func (h *hdFill) selected() int {
	if h.v.State.Workspace == touchui.Mask {
		return h.s.chOf(h.s.st.TrigSource)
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
	k.Coupling, k.Probe = h.coupling(ch), join(itoa(int(s.probe[ch]+.5)), hdTimes)
	k.Invert, k.Probed = s.hasInv && s.inv[ch], h.probed(ch)
	if s.hasBWL && s.bwl[ch] {
		k.Limit = "20M"
	}
	for i, p := range h.places(ch) {
		k.Readings[i] = h.reading(ch, p)
	}
	if s.chDisp[ch] {
		k.Clipped, k.Used = d.clipped, d.used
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
		if h.g.peak && h.g.captureS > 0 { // as acqInfoRows: the converters' rate, not the pairs'
			at = h.g.captureS
		}
	}
	rate := math.NaN()
	if at > 0 {
		rate = 1 / at
	}
	m.Rate = h.measured("memory.rate", rate, "S/s", hdDigits, why)
	m.Depth = h.measured("memory.depth", float64(depth), "S", hdDigits, why)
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
				ID: hdRefIDs[i], Badge: badge, Colour: hdRefColours[i], Dashed: true, Ground: h.ground(ch), Window: span, Low: h.refPoints(i, ch, r),
			})
			badge = "" // one tag a reference, at its first channel's zero
		}
	}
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
	if !s.curOn {
		return
	}
	for k := range 2 {
		m := touchui.Mark{
			ID: hdCursorMarks[k], Text: hdCursorNames[k], Value: h.settingOf(cursorRowID(k)), Colour: hdCursorInk, Active: s.curSel == k,
		}
		if s.curType == 1 {
			y := h.level(s.curVCh, s.curV[k])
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
	case touchui.Bus:
		h.bus(&h.c.ana)
	case touchui.Measure:
		h.measure(&h.c.ana)
	case touchui.FFT:
		h.spectrum(&h.c.ana)
	case touchui.Mask:
		h.mask()
	case touchui.Scope: // nothing beyond the traces
	}
}

// ---- Bus ----

// hdBusWindow is how many packets the view lists about the chosen one; the
// list shows about six at once.
const hdBusWindow = 48

// hdBusKey is what the listed packets depend on.
type hdBusKey struct {
	first, live *Packet
	n, nLive    int
	ana         frameKey
	sel, proto  int
	layer       string
	edge, smplS float64
	valid       int
	errs, part  bool
}

// hdBusRows are the packets the view lists, made once for a key.
type hdBusRows struct {
	made          bool
	key           hdBusKey
	rows          []touchui.BusRow
	starts        []int // the rows' first samples, -1: not in this record
	chosen        int
	total, errors int
}

// hdPacketError is what is wrong with a packet, "" nothing.
// TRLC-LINKS: REQ-DSO-403
func hdPacketError(p *Packet) string {
	switch {
	case p.Err != "":
		if e := strings.ToLower(p.Err); strings.Contains(e, "nack") || strings.Contains(e, "no ack") {
			return "No answer"
		}
		return p.Err
	case slices.Contains(p.ByteErr, true):
		return "Byte error"
	case p.NoteErr:
		return "Not valid here"
	}
	return ""
}

// bus fills the packets of the decoded bus.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) bus(a *anaState) {
	b, s := &h.v.Bus, h.s
	if !busDecoding(s) {
		b.Empty = "No bus is set up"
		return
	}
	b.Protocol, b.ErrorsOnly = hdProtoWord(s.decProto), h.u.ErrorsOnly
	rows, partial := busRows(a)
	sel := busSelected(a, rows, partial)
	l := &h.u.cache.bus
	k := hdBusKey{
		n: len(rows), nLive: len(a.live), ana: a.key, sel: sel, proto: s.decProto, layer: s.decLayer,
		edge: h.edge(), smplS: h.g.sampleS, valid: h.g.valid, errs: b.ErrorsOnly, part: partial,
	}
	if len(rows) > 0 {
		k.first = &rows[0]
	}
	if len(a.live) > 0 {
		k.live = &a.live[0]
	}
	if !l.made || l.key != k {
		l.key, l.made = k, true
		h.busRows(l, a, rows, sel, partial)
	}
	for i := range l.rows {
		r := l.rows[i]
		at, why := math.NaN(), hdNotInRecord
		if x := l.starts[i]; x >= 0 && h.f != nil && h.g.sampleS > 0 {
			at, why = (float64(x)-h.edge())*h.g.sampleS, ""
		}
		r.At = h.analysed(r.At.ID, at, hdUnitS, hdDigits, why)
		b.Rows = append(b.Rows, r)
	}
	b.Chosen, b.Total, b.Errors = l.chosen, l.total, l.errors
	switch {
	case len(b.Rows) > 0:
	case !a.res.OK && a.res.Error != "":
		b.Empty = a.res.Error
	case b.ErrorsOnly && b.Total > 0:
		b.Empty = "No packet has an error"
	default:
		b.Empty = "No packets in this record"
	}
}

// busRows makes the listed packets: those about the chosen one, each with its
// place in the record that is drawn. A row that this record does not hold (the
// list stands still while captures go on) has none.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) busRows(l *hdBusRows, a *anaState, rows []Packet, sel int, partial bool) {
	l.rows, l.starts, l.chosen, l.total, l.errors = l.rows[:0], l.starts[:0], 0, len(rows), 0
	at, listed := 0, 0 // the chosen one's place among the listed, how many are
	for i := range rows {
		bad := hdPacketError(&rows[i]) != ""
		l.errors += b2ic(bad)
		if h.u.ErrorsOnly && !bad {
			continue
		}
		if i <= sel {
			at = listed
		}
		listed++
	}
	from := clampInt(at-hdBusWindow/2, 0, max(0, listed-hdBusWindow))
	n := -1
	for i := range rows {
		p := &rows[i]
		bad := hdPacketError(p)
		if h.u.ErrorsOnly && bad == "" {
			continue
		}
		if n++; n < from {
			continue
		}
		if n >= from+hdBusWindow {
			break
		}
		l.rows = append(l.rows, h.busRow(a, p, i, bad))
		start := -1
		if h.key == h.anaKey {
			start = rowStart(rows, a.live, i, partial)
		}
		l.starts = append(l.starts, start)
		if start >= 0 && h.g.valid > 0 {
			l.rows[len(l.rows)-1].Part = [2]float64{h.part(float64(start)), h.part(float64(start + max(p.I1-p.I0, 0) + 1))}
		}
		if i == sel {
			l.chosen = len(l.rows)
		}
	}
}

// hdRowBytes is how many bytes of a packet its row writes out.
const hdRowBytes = 16

// busRow is packet p, number i of the list.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) busRow(a *anaState, p *Packet, i int, bad string) touchui.BusRow {
	r := touchui.BusRow{Num: i + 1, At: touchui.Value{ID: "bus." + itoa(i+1) + ".at"}, Error: bad}
	r.Address = strings.TrimRight(analysis.AddrText(a.res.Proto, *p), " RWT")
	if a.res.Proto == "mil1553" {
		r.Address = "RT" + itoa(p.Addr)
	}
	if a.res.Proto == "i2c" && p.HasAddr {
		r.Direction = choose(p.Read, "read", "write")
	}
	var b strings.Builder
	for j, x := range p.Bytes[:min(len(p.Bytes), hdRowBytes)] {
		if j > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(hex2(x))
	}
	if len(p.Bytes) > hdRowBytes {
		b.WriteString(" …")
	}
	r.Data = b.String()
	if l, ok := analysis.LayerByID(h.s.decLayer); ok && h.s.decLayer != "" {
		r.Meaning = [2]string{l.Name, p.Note}
	}
	return r
}

// ---- Measure ----

// hdBar is the history of one measurement.
type hdBar struct {
	it measItem
	v  [touchui.HistoryBars]float64
	n  int
}

// measure fills the table: the readings are the dock's own, the statistics
// OnFrame's.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) measure(a *anaState) {
	t := &h.v.Measure
	h.history(a)
	t.Captures = uint64(max(a.statN, 0))
	for i, it := range h.s.meas {
		if it.ch >= h.s.nch {
			continue
		}
		p := measParams[it.param]
		r := touchui.MeasureRow{ID: hdMeasIDs[it.ch][it.param], Name: hdMeasName(it.param), Colour: hdChanTokens[it.ch], Now: h.reading(it.ch, it.param)}
		vals, why := [4]float64{}, "no captures yet"
		if st := a.stats[it]; st != nil && st.N() > 0 {
			vals, why = [4]float64{st.Mean(), st.Min(), st.Max(), st.Sdev()}, ""
		}
		for k, dst := range [4]*touchui.Value{&r.Mean, &r.Minimum, &r.Maximum, &r.Spread} {
			*dst = h.analysed(join(r.ID, hdStatIDs[k]), vals[k], p.unit, r.Now.Digits, why)
		}
		for k, q := range h.places(it.ch) {
			if q == it.param {
				r.Place = k + 1
			}
		}
		h.u.cache.bars[i].scaled(&r.Bars)
		t.Rows = append(t.Rows, r)
		if r.ID == h.u.Measure {
			t.Chosen = len(t.Rows)
		}
	}
	if len(t.Rows) == 0 {
		return
	}
	t.Chosen = max(t.Chosen, 1)
	t.Actions = append(
		t.Actions,
		touchui.Control{Row: hdRemoveMeas, Kind: touchui.Remove, Label: "Remove"},
		touchui.Control{Row: "meas.stats", Kind: touchui.Action, Label: "Reset statistics"},
	)
}

// history adds a new record's readings to the bars. They begin again with the
// statistics.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) history(a *anaState) {
	c := &h.u.cache
	for i, it := range h.s.meas {
		if i >= len(c.bars) {
			c.bars = append(c.bars, hdBar{it: it})
		}
		if c.bars[i].it != it {
			old := slices.IndexFunc(c.bars, func(b hdBar) bool { return b.it == it })
			if old >= 0 {
				c.bars[i], c.bars[old] = c.bars[old], c.bars[i]
			} else {
				c.bars = slices.Insert(c.bars, i, hdBar{it: it})
			}
		}
	}
	c.bars = c.bars[:len(h.s.meas)]
	if a.statN < c.barsN {
		for i := range c.bars {
			c.bars[i].n = 0
		}
	}
	c.barsN = a.statN
	if h.key == (frameKey{}) || h.key == c.barsKey {
		return
	}
	c.barsKey = h.key
	for i := range c.bars {
		b := &c.bars[i]
		if b.it.ch >= h.s.nch {
			continue
		}
		if x := h.reading(b.it.ch, b.it.param); x.Why == "" {
			copy(b.v[:], b.v[1:])
			b.v[len(b.v)-1] = x.V
			b.n = min(b.n+1, len(b.v))
		}
	}
}

// scaled writes the bars from the least to the greatest of them as 0.1 to 1,
// the newest last; 0 is no reading.
// TRLC-LINKS: REQ-DSO-403
func (b *hdBar) scaled(out *[touchui.HistoryBars]float32) {
	l := b.v[len(b.v)-b.n:]
	if len(l) == 0 {
		return
	}
	lo, hi := slices.Min(l), slices.Max(l)
	for i, x := range l {
		y := .55
		if hi > lo {
			y = .1 + .9*(x-lo)/(hi-lo)
		}
		out[len(out)-b.n+i] = float32(y)
	}
}

// ---- FFT ----

// hdSpecCols is how many levels the spectrum has at the most.
const hdSpecCols = 804

// hdSpecPerDiv is the spectrum's level a division.
const hdSpecPerDiv = 10

// hdLevels32 are the spectrum's levels, made once a spectrum and span.
type hdLevels32 struct {
	made        bool
	ana         frameKey
	ch, bins    int
	lo, hi, vpc float64
	top         float64
	levels      []float32
}

// spectrum fills the FFT workspace. Its span is the frequency zoom's.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) spectrum(a *anaState) {
	x, s := &h.v.FFT, h.s
	x.Source = s.chOf(s.fftSrc)
	why := ""
	if !a.specOK || len(a.specDBV) == 0 || !(a.spec.BinHz > 0) {
		why = "no spectrum"
		x.Empty = "No spectrum of this record"
	}
	var lo, hi float64
	if why == "" {
		lo, hi = specBand(a.spec.SpanHz, s.zoom, s.zoomOff)
	}
	x.Span = h.analysed("fft.span", hi-lo, hdUnitHz, hdDigits, why)
	x.Centre = h.analysed("fft.centre", (lo+hi)/2, hdUnitHz, hdDigits, why)
	if why != "" {
		x.Top, x.PerDiv = h.analysed("fft.top", 0, hdUnitDBV, 2, why), h.analysed("fft.division", hdSpecPerDiv, hdUnitDB, 2, "")
		return
	}
	l := &h.u.cache.spec
	if !l.made || a.key == (frameKey{}) || l.ana != a.key || l.ch != a.specCh || l.bins != len(a.specDBV) || l.lo != lo || l.hi != hi || l.vpc != a.specVPC {
		l.made, l.ana, l.ch, l.bins, l.lo, l.hi, l.vpc = true, a.key, a.specCh, len(a.specDBV), lo, hi, a.specVPC
		l.compute(a.specDBV, a.spec.BinHz)
	}
	x.Top, x.PerDiv = h.analysed("fft.top", l.top, hdUnitDBV, 2, ""), h.analysed("fft.division", hdSpecPerDiv, hdUnitDB, 2, "")
	x.Levels = append(x.Levels, l.levels...)
	_, _, row, _ := specMarker(&s.ui, a)
	x.Chosen = row + 1
	others := 0
	for i := range a.peaks {
		p := &a.peaks[i]
		n := harmName(*p, a.spec.RBWHz)
		name := n
		if n == "" || n == belowRBW { // any number of these: the values are told apart by their place
			others++
			n = join("S", itoa(others))
			name = choose(name == "", n, name)
		}
		x.Peaks = append(x.Peaks, touchui.Peak{
			Name:      name,
			Frequency: h.analysed(join("fft.", n, ".frequency"), p.Freq, hdUnitHz, hdDigitsFreq, ""),
			Level:     h.analysed(join("fft.", n, ".level"), p.DB, hdUnitDBV, hdDigits, ""),
		})
	}
}

// compute fills the levels: the greatest bin of each column, in divisions
// below the top, which is the next ten above the greatest of all.
// TRLC-LINKS: REQ-DSO-403
func (l *hdLevels32) compute(db []float64, bin float64) {
	most := math.Inf(-1)
	for _, v := range db[min(1, len(db)-1):] { // the first bin is the offset
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			most = max(most, v)
		}
	}
	if math.IsInf(most, -1) {
		most = 0
	}
	l.top = hdSpecPerDiv * math.Ceil(most/hdSpecPerDiv)
	l.levels = l.levels[:0]
	n := len(db)
	for x := range hdSpecCols {
		at := func(x int) float64 { return (l.lo + (l.hi-l.lo)*float64(x)/hdSpecCols) / bin }
		a := clampInt(int(at(x)), 0, n-1)
		b := clampInt(int(at(x+1)), a+1, max(n, a+1))
		v := math.Inf(-1)
		for _, d := range db[a:min(b, n)] {
			v = max(v, d)
		}
		d := (v - l.top) / hdSpecPerDiv
		if !(d > -100) { // no level at all is far below the plot
			d = -100
		}
		l.levels = append(l.levels, float32(d))
	}
}

// ---- Mask ----

// hdMaskBand is the mask in divisions, made once for each mask and scale.
type hdMaskBand struct {
	made      bool
	gen       uint64
	cpd       float64
	zoom      int
	inv       bool
	low, high []float32
	win, ch   int
	tdiv      float64
	msg       string
	built, of int
}

// mask fills the mask test. The channel is the trigger's source: the mask is
// built around it.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) mask() {
	m, s := &h.v.Mask, h.s
	m.Channel = s.chOf(s.st.TrigSource)
	m.Failed = uint64(max(s.st.MaskFail, 0))
	m.Tested = uint64(max(s.st.MaskPass+s.st.MaskFail, 0))
	b := &h.u.cache.mask
	switch {
	case s.maskBusy:
		m.Phase = touchui.MaskBuilding
		if b.msg != s.maskMsg {
			b.msg = s.maskMsg
			b.built, b.of = hdProgress(s.maskMsg)
		}
		m.Built, m.Of = b.built, b.of
		if m.Of == 0 {
			m.Of = s.maskN
		}
		return
	case !s.st.MaskSet:
		m.Phase = touchui.MaskNone
		return
	case s.st.MaskStopped:
		m.Phase = touchui.MaskFailed
	case s.st.MaskMode == 0:
		m.Phase = touchui.MaskPaused
	default:
		m.Phase = touchui.MaskTesting
	}
	h.maskBand(b)
	if h.f == nil || b.win != h.f.WinPoints || b.tdiv != h.f.Snapshot.TdivS || len(b.low) == 0 {
		return // made for another window: it does not lie here
	}
	n := len(b.low)
	if full := h.fullWindow(); full > 0 { // a drawer that leaves less than all divisions
		n = clampInt(int(math.Round(float64(n)*(h.v.Window[1]-h.v.Window[0])/full)), 1, n)
	}
	m.Low, m.High = append(m.Low, b.low[:n]...), append(m.High, b.high[:n]...)
}

// fullWindow is the whole window of ten divisions as a part of the record.
// TRLC-LINKS: REQ-DSO-404
func (h *hdFill) fullWindow() float64 {
	win := h.g.winCols
	if win <= 0 || win > h.g.valid {
		win = h.g.valid
	}
	return h.part(float64(win))
}

// maskBand reads the mask off the engine once for each mask and scale.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *hdFill) maskBand(b *hdMaskBand) {
	s := h.s
	ch := h.v.Mask.Channel
	cpd, zoom, inv := s.cpdOf(ch), max(s.vert[ch].zoom, 1), s.hasInv && s.inv[ch]
	if b.made && b.gen == s.st.MaskGen && b.cpd == cpd && b.zoom == zoom && b.inv == inv {
		return
	}
	me, ok := h.c.eng.(hudMaskEnvelope)
	if !ok {
		return
	}
	k := me.MaskEnvelope()
	b.made, b.gen, b.cpd, b.zoom, b.inv = true, s.st.MaskGen, cpd, zoom, inv
	b.low, b.high, b.win = b.low[:0], b.high[:0], 0
	if k == nil || len(k.Lo) != len(k.Hi) {
		return
	}
	b.win, b.ch, b.tdiv = k.WinCols, k.Ch, k.TdivS
	z := float64(zoom) / cpd
	for i := range k.Lo {
		lo, hi := (float64(k.Lo[i])-sample.Mid8)*z, (float64(k.Hi[i])-sample.Mid8)*z
		if inv {
			lo, hi = -hi, -lo
		}
		b.low, b.high = append(b.low, float32(lo)), append(b.high, float32(hi))
	}
}

// hdProgress reads "38/64" at the end of the panel's word on a build, the one
// place it is kept.
// TRLC-LINKS: REQ-DSO-403
func hdProgress(msg string) (got, of int) {
	msg = msg[strings.LastIndexByte(msg, ' ')+1:]
	a, b, ok := strings.Cut(msg, "/")
	num := func(t string) (n int) {
		for _, c := range t {
			if c < '0' || c > '9' || n > 1e6 {
				ok = false
				return 0
			}
			n = 10*n + int(c-'0')
		}
		return n
	}
	got, of = num(a), num(b)
	if !ok || of == 0 {
		return 0, 0
	}
	return got, of
}

// ---- the extra cell ----

// extra fills the cell beside the channels: the workspace's result, else the
// one chosen, else the first there is.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (h *hdFill) extra() {
	x := &h.v.Extra
	switch h.v.State.Workspace {
	case touchui.Bus:
		h.extraBus(x)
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

// extraCursors is the difference of the cursors.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraCursors(x *touchui.Extra) {
	s := h.s
	x.ID, x.Badge, x.Title, x.Colour = hdDrawCursors, hdCursorNames[s.curSel&1], "B − A", "cursor"
	if s.curType == 1 {
		va, vb := cursorVolts(s, s.curVCh)
		x.Title = join("B − A, CH", hdBadges[s.chOf(s.curVCh)])
		x.Values[0] = touchui.Labelled{Value: h.difference("cursors.level", vb-va, hdUnitV, "")}
		return
	}
	ta, tb := cursorTimes(s)
	x.Values[0] = touchui.Labelled{Value: h.difference("cursors.time", tb-ta, hdUnitS, "")}
	why := ""
	if tb == ta {
		why = "A and B are together"
	}
	x.Values[1] = touchui.Labelled{Label: "1/Δ", Value: h.difference("cursors.rate", 1/math.Abs(tb-ta), hdUnitHz, why)}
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

// extraRef is reference i's time/div, and the scale it was stored at.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraRef(x *touchui.Extra, i int) {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	r := &h.c.refs[i]
	x.ID, x.Badge, x.Title, x.Colour = hdRefIDs[i], hdRefNames[i], "Reference", hdRefColours[i]
	x.Values[0] = touchui.Labelled{Label: "per div", Value: h.difference(join(hdRefIDs[i], ".tdiv"), r.tdiv, hdUnitS, "")}
	for ch := range h.s.nch {
		if len(r.cs[ch]) > 0 {
			x.Values[1] = touchui.Labelled{
				Label: join("CH", hdBadges[ch]), Value: h.difference(join(hdRefIDs[i], ".vdiv"), r.vdiv[ch]*max(r.probe[ch], 1), hdUnitV, ""),
			}
			return
		}
	}
}

// extraBus is the decoded bus: its packets and errors as the list counts
// them.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraBus(x *touchui.Extra) {
	b := &h.v.Bus
	if b.Protocol == "" {
		return
	}
	x.ID, x.Title, x.Colour = "bus", b.Protocol, "bus"
	why := ""
	if b.Total == 0 {
		why = "no packets"
	}
	x.Values[0] = touchui.Labelled{Label: "Packets", Value: h.analysed("bus.packets", float64(b.Total), "", hdDigitsFreq, why)}
	x.Values[1] = touchui.Labelled{Label: "Errors", Value: h.analysed("bus.errors", float64(b.Errors), "", hdDigitsFreq, why)}
	x.Bad = b.Errors > 0
}

// extraMarker is the spectrum's marker: its level, and that against the
// fundamental or, without one, the largest peak (c.amu held).
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraMarker(x *touchui.Extra) {
	a := &h.c.ana
	x.ID, x.Title, x.Colour = "marker", "Marker", "fft-cursor"
	f, db, row, ok := specMarker(&h.s.ui, a)
	why := ""
	if !ok {
		why = "no peak"
	}
	rel, relWhy := math.NaN(), why
	if row >= 0 && row < len(h.v.FFT.Peaks) {
		x.Badge = h.v.FFT.Peaks[row].Name
		rel = a.peaks[row].RelDB
		x.Values[2].Label = "to largest"
		if n := a.thd.Fund; n >= 0 && n < len(a.peaks) && a.peaks[n].Harm == 1 {
			rel, x.Values[2].Label = db-a.peaks[n].DB, "to H1"
		}
	} else if ok {
		relWhy = "between peaks"
	}
	x.Values[0] = touchui.Labelled{Value: h.analysed("fft.marker", f, hdUnitHz, hdDigitsFreq, why)}
	x.Values[1] = touchui.Labelled{Value: h.analysed("fft.marker.level", db, hdUnitDBV, hdDigits, why)}
	x.Values[2].Value = h.analysed("fft.marker.relative", rel, hdUnitDB, hdDigits, relWhy)
}

// extraMask is the verdict, from the counts beside it.
// TRLC-LINKS: REQ-DSO-403
func (h *hdFill) extraMask(x *touchui.Extra) {
	m := &h.v.Mask
	switch m.Phase {
	case touchui.MaskNone:
		return
	case touchui.MaskBuilding:
		x.Word = "Building"
	case touchui.MaskPaused:
		x.Word = "Paused"
	case touchui.MaskTesting, touchui.MaskFailed:
		switch {
		case m.Failed > 0:
			x.Word, x.Bad = "Failed", true
		case m.Tested > 0:
			x.Word = "Passing"
		default:
			x.Word = "No captures yet"
		}
	}
	x.ID, x.Badge, x.Title, x.Colour = "mask", hdBadges[m.Channel], "Mask test", hdChanTokens[m.Channel]
	if m.Phase == touchui.MaskBuilding {
		return
	}
	x.Values[0] = touchui.Labelled{Label: "Failures", Value: h.difference("mask.failed", float64(m.Failed), "", "")}
	x.Values[1] = touchui.Labelled{Label: "Passes", Value: h.difference("mask.passed", float64(m.Tested-m.Failed), "", "")}
	x.Values[0].Value.Digits, x.Values[1].Value.Digits = hdDigitsCount, hdDigitsCount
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
	default:
		k.Set(hdRowTdiv, touchui.Horizontal)
		k.Set(hdRowTrigPos, touchui.Horizontal)
	}
	id := h.adjusts()
	if id != "" && k.Of(id) == touchui.NoKnob {
		k.Set(id, touchui.Adjust)
	}
	for i := range v.Drawer.Rows {
		ct := &v.Drawer.Rows[i]
		if ct.Kind != touchui.Stepper || ct.Off != "" {
			continue
		}
		if ct.Knob = k.Of(ct.Value.ID); ct.Value.ID == id && id != "" {
			ct.Knob = touchui.Adjust
		}
	}
}

// adjusts is the value Adjust turns, "" none.
// TRLC-LINKS: REQ-DSO-408
func (h *hdFill) adjusts() string {
	v, s := h.v, h.s
	ws := v.State.Workspace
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

// undo copies the list of steps.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (h *hdFill) undo() {
	if h.u.History == nil {
		return
	}
	l := &h.v.Undo
	done, undone := h.u.History.Steps()
	for i := range done {
		l.Done = append(l.Done, touchui.UndoStep{Name: done[i].Name, From: done[i].From, To: done[i].To})
	}
	for i := range undone {
		l.Undone = append(l.Undone, touchui.UndoStep{Name: undone[i].Name, From: undone[i].From, To: undone[i].To})
	}
}
