// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"image"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The touch layout's controller: keys, knobs and fingers come in, settings,
// steps of the undo list and the layout's own state go out. Nothing of it runs
// before EnableHD.
//
// Two goroutines meet here. The panel's (Run) owns u, the recogniser and the
// list of steps, and calls the setters; some of these wait for the picture under
// way, so that nothing is locked while one runs. The one that draws calls View
// with the record locked; it has a state of its own, draw, that it fills from
// pub. What was drawn goes back in shown. mu guards pub and shown alone.

// HDOptions is what the program gives the touch layout. The zero value serves.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
type HDOptions struct {
	Board touchui.Board // what the unit check has shown; not checked is false
	Fit   touchui.DrawerFit
	// Contacts are the board's fingers; nil: they come as touch events
	// (hal.TouchEvent), which have no time of their own.
	Contacts gesture.Source
}

// HD is the touch layout's controller.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-407, REQ-DSO-408
type HD struct {
	c   *Controller
	eng hdEngine
	opt HDOptions

	// the panel goroutine's
	u        HDState
	v        touchui.View // u looked at anew, without a record (look)
	rec      *gesture.Fingers
	hist     *history.List
	events   []gesture.Event
	scr      hdScreen // the picture the fingers are on
	presses  [10]hdPress
	drag     hdDrag
	own      [touchui.Mask + 1]bool // the workspaces whose own drawer is open
	way      []hdStop               // the drawers the open one was reached through
	padRow   *row                   // what the keypad types
	spot     hdSpot
	work     []hdWork
	mask     hdMaskSeen
	fitted   bool // the FFT's span was chosen once
	spin     hdSpin
	ranAt    time.Time // when Adjust did an action last
	probing  bool      // a step is asked who it is (stepOf)
	probed   *hdStep
	partly   bool // the last step could not be taken back whole
	fill     hdFill
	steps    uint64 // counts the changes of hist
	saved    chan hdSavedAs
	savedNow bool

	setupEnd    chan hdSavedAs // how the writing of a setup ended
	setupSaving bool
	swallow     [hdFingers]bool            // the fingers that woke the screen
	down        [hdFingers]gesture.Contact // the fingers of opt.Contacts, their last reports
	told        time.Time                  // the latest time the recogniser was told
	taken       [32]gesture.Contact
	dragNo      uint64 // counts the drags

	mu       sync.Mutex
	pub      HDState // what the drawing goroutine takes from u
	pubSteps hdSteps
	shown    hdScreen
	shownN   uint64

	changes    atomic.Uint64
	seconds    atomic.Uint64 // how long the record on the screen is, a float64's bits
	samples    atomic.Bool   // the picture shows a reading that needs the record's samples (leaseMeasure)
	busRefused string        // the refusal of the bus trigger that was said (busRefusal)
	leased     time.Time     // when they were asked for last, zero: not
	panned     uint64        // the picture whose window nearPan moved

	// the drawing goroutine's
	draw      HDState
	drawSteps hdSteps
	next      hdScreen

	printMu    sync.Mutex // copyView's
	print      HDState
	printSteps hdSteps
}

// hdStop is a drawer and its page.
type hdStop struct {
	drawer string
	page   int
}

// hdSpot is the place the plot was held at, for as long as Tools are open.
type hdSpot struct {
	ok   bool
	part float64 // of the record
	t    float64 // seconds from the trigger
}

// hdSavedAs is how the saving of a picture or a setup ended.
type hdSavedAs struct {
	name string
	err  error
}

// hdWork is a change that goes on in the background, and becomes one step when
// it ends.
type hdWork struct {
	name   string
	before *hdSettings
	busy   func() bool
	narrow bool      // only the mask is its own
	bus    bool      // it looks for the bus
	idle   time.Time // when it was first seen to be over
}

// hdSteps is a copy of the undo list for the goroutine that draws.
type hdSteps struct {
	n            uint64
	done, undone []history.Step
}

// take copies the list, when it changed.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-416
func (s *hdSteps) take(n uint64, done, undone []history.Step) {
	if s.n != n {
		s.n, s.done, s.undone = n, append(s.done[:0], done...), append(s.undone[:0], undone...)
	}
}

// Steps are the copied steps; the others are no part of a copy.
// TRLC-LINKS: REQ-DSO-407
func (s *hdSteps) Steps() (done, undone []history.Step) { return s.done, s.undone }

// Add does nothing: a copy is only read.
// TRLC-LINKS: REQ-DSO-407
func (*hdSteps) Add(history.Step) {}

// Undo does nothing.
// TRLC-LINKS: REQ-DSO-407
func (*hdSteps) Undo() (history.Step, bool) { return history.Step{}, false }

// Redo does nothing.
// TRLC-LINKS: REQ-DSO-407
func (*hdSteps) Redo() (history.Step, bool) { return history.Step{}, false }

// BackTo does nothing.
// TRLC-LINKS: REQ-DSO-407
func (*hdSteps) BackTo(int) int { return 0 }

// errNoHD is why a scope cannot have the touch layout.
var errNoHD = errors.New("the touch layout needs an engine that keeps its settings as one value")

// EnableHD gives the panel to the touch layout: keys, knobs and touches go to
// it, and the view says Layout.HD. Call it before Run.
// TRLC-LINKS: REQ-DSO-401
func (c *Controller) EnableHD(opt HDOptions) (*HD, error) {
	e, ok := c.eng.(hdEngine)
	if !ok {
		return nil, errNoHD
	}
	h := &HD{
		c: c, eng: e, opt: opt, rec: gesture.New(), hist: history.New(), events: make([]gesture.Event, 0, 32),
		saved: make(chan hdSavedAs, 1), setupEnd: make(chan hdSavedAs, 1),
	}
	h.u.Board, h.u.Fit, h.u.Layout, h.u.History = opt.Board, opt.Fit, touchui.LayoutOf, h.hist
	h.steps = 1
	c.mu.Lock()
	c.ui.touch = true
	c.mu.Unlock()
	h.settle()
	h.publish()
	c.hd.Store(h)
	return h, nil
}

// shell is the view of the F-key interface's kind while the touch layout is
// on: it says so, and gives back what other views have on loan.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) shell(s *sv) wsview.View {
	c, u := h.c, &s.ui
	if u.ws != wsview.Bus || !u.busEye {
		c.endEyeRaw()
	}
	if u.ws != wsview.Bus {
		c.endBusRaw()
	}
	in := u.ws == wsview.Spectrum && s.viewMode == viewSound
	c.snd.setLCD(in, in)
	return wsview.View{WS: u.ws, Layout: wsview.Layout{HD: true, Skin: s.skin, Typeface: s.typeface}}
}

// ---- the picture ----

// View fills v for record f, which the caller holds. It belongs to the
// goroutine that draws, which then draws v and calls Shown with what can be hit
// in it: a finger is always on the picture that is on the screen.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (h *HD) View(v *touchui.View, f *sample.Frame) {
	h.mu.Lock()
	hdCopyState(&h.draw, &h.pub)
	h.drawSteps.take(h.pubSteps.n, h.pubSteps.done, h.pubSteps.undone)
	h.mu.Unlock()
	h.draw.Frame, h.draw.History = f, &h.drawSteps
	h.c.HDView(v, &h.draw)
	h.samples.Store(h.draw.samples)
	h.next.fill(h, v)
	h.draw.Frame = nil
}

// Shown says that the picture of the last View is on the screen and what can be
// hit there, by touchui's ids; targets is copied.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-416
func (h *HD) Shown(targets []gesture.Target) {
	h.next.targets = append(h.next.targets[:0], targets...)
	h.mu.Lock()
	h.shown, h.next = h.next, h.shown
	h.shownN++
	h.shown.n = h.shownN
	h.seconds.Store(math.Float64bits(h.shown.seconds))
	h.mu.Unlock()
}

// PrintView fills v for the picture that is saved, which has no key and no
// target. Any goroutine may call it that holds f.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) PrintView(v *touchui.View, f *sample.Frame) { h.copyView(v, f, true) }

// MirrorView fills v for a copy of what is on the screen, as a page or a remote
// asks for it: with drawers, keys and the notice. Any goroutine may call it that
// holds f.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) MirrorView(v *touchui.View, f *sample.Frame) { h.copyView(v, f, false) }

// copyView fills v without touching the picture on the screen.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) copyView(v *touchui.View, f *sample.Frame, printed bool) {
	h.printMu.Lock()
	defer h.printMu.Unlock()
	h.mu.Lock()
	hdCopyState(&h.print, &h.pub)
	h.printSteps.take(h.pubSteps.n, h.pubSteps.done, h.pubSteps.undone)
	h.mu.Unlock()
	h.print.Frame, h.print.History, h.print.Print, h.print.copied = f, &h.printSteps, printed, true
	if printed {
		h.print.notice = hdNotice{}
	}
	h.c.HDView(v, &h.print)
	h.print.Frame = nil
}

// hdCopyState copies what is open and chosen, and the notice: all but the
// record, the list of steps and the room of the figures.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func hdCopyState(to, from *HDState) {
	to.Board, to.Fit, to.Layout = from.Board, from.Fit, from.Layout
	to.Drawer, to.Page, to.Adjust, to.Split = from.Drawer, from.Page, from.Adjust, from.Split
	to.First = from.First
	to.Focus, to.Print, to.Panned, to.Locked, to.Selected = from.Focus, from.Print, from.Panned, from.Locked, from.Selected
	to.Result, to.Reference, to.Measure, to.ErrorsOnly, to.Places = from.Result, from.Reference, from.Measure, from.ErrorsOnly, from.Places
	to.Slot = from.Slot
	to.NoSnap, to.want = from.NoSnap, from.want
	to.Near, to.Pad, to.Scrolled = from.Near, from.Pad, from.Scrolled
	to.notice, to.lit, to.dragged = from.notice, from.lit, from.dragged
}

// Changes is another number after each key, knob, gesture and page switch: the
// one who draws need not wait for its next picture. What changes by itself, or
// from a page's setting, is not counted. Any goroutine may ask.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) Changes() uint64 { return h.changes.Load() }

// publish gives the drawing goroutine what is open now.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (h *HD) publish() {
	h.u.lit, h.u.dragged = h.Lit(), h.dragSeen()
	h.mu.Lock()
	hdCopyState(&h.pub, &h.u)
	done, undone := h.hist.Steps()
	h.pubSteps.take(h.steps, done, undone)
	h.mu.Unlock()
}

// sync takes the picture that is on the screen, when there is a new one.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (h *HD) sync() {
	h.mu.Lock()
	if h.scr.n != h.shown.n {
		h.scr.copy(&h.shown)
	}
	h.mu.Unlock()
}

// look fills h.v with what is on the screen after the last change, before it is
// drawn. It has no record: readings are none, settings are all there.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (h *HD) look() *touchui.View {
	h.c.HDView(&h.v, &h.u)
	return &h.v
}

// ---- input ----

// Input runs one event of the scope's own keys, knobs and glass.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-408
func (h *HD) Input(ev hal.InputEvent) {
	c, now := h.c, h.c.now()
	switch ev.Kind {
	case hal.KeyEvent:
		if !ev.Down || !h.knows(ev.Key) {
			return
		}
		if c.noteInput(ev.Source != hal.FromRemote) { // it woke the screen
			return
		}
		h.breakDrag()
		h.u.Input()
		h.key(strings.ToLower(ev.Key), ev.Source == hal.FromPanel)
		h.rebase()
	case hal.KnobEvent:
		if ev.Steps == 0 || !knobNames[ev.Knob] || !c.hasKey(ev.Knob) || c.noteInput(ev.Source != hal.FromRemote) {
			return
		}
		h.breakDrag()
		h.u.Input()
		if ev.Knob != KnobAdjust && h.sweeps() { // it ends Auto setup or the search, as on the other scopes
			c.leaveKnob(ev.Knob)
			h.workEnds()
		}
		h.knob(ev.Knob, ev.Steps, ev.Source == hal.FromPanel)
		h.rebase()
	case hal.TouchEvent:
		h.touch(ev, now)
		h.settle()
		h.publish()
		return // moves come often: what changes a setting has told of it
	case hal.Overload: // the board's own alarm
		return
	}
	h.done()
}

// done ends an input that may have changed something.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) done() {
	h.changes.Add(1)
	h.settle()
	h.views()
	h.c.afterInput()
	h.publish()
}

// touch gives a finger's report to the recogniser and acts on what it means.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) touch(ev hal.InputEvent, now time.Time) {
	h.contact(gesture.Contact{
		ID: ev.Contact, At: image.Pt(ev.TouchX, ev.TouchY), Down: ev.Down, Began: ev.Down && ev.Gesture != hal.TouchMove, T: now,
	}, ev.Source != hal.FromRemote)
}

// hdFingers is how many fingers are followed.
const hdFingers = 10

// contact gives a report of a finger to the recogniser and acts on what it
// means; own: it is on the scope's own glass.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) contact(ct gesture.Contact, own bool) {
	if ct.ID < 0 || ct.ID >= len(h.swallow) {
		return
	}
	if woke := h.c.noteInput(own); ct.Began {
		h.swallow[ct.ID] = woke
		if woke {
			return // the recogniser counts the finger, whose landing it never saw
		}
		h.u.Input()
	}
	if h.u.Locked {
		if ct.Began {
			h.say(HDRefusal, "Touch is locked", "Press Touch or Menu")
		}
		return
	}
	h.sync()
	h.events = h.rec.Contact(ct, h.scr.targets, h.events[:0])
	h.play()
}

// hdContacts wakes when the board has news of fingers; nil without a source.
// TRLC-LINKS: REQ-DSO-405
func (c *Controller) hdContacts() <-chan struct{} {
	h := c.hd.Load()
	if h == nil || h.opt.Contacts == nil {
		return nil
	}
	return h.opt.Contacts.Wake()
}

// takeContacts acts on the contacts that wait.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) takeContacts() {
	for h.opt.Contacts != nil {
		n, reset := h.opt.Contacts.Take(h.taken[:])
		if reset { // at the last time told, not now: what comes next is older
			h.down = [hdFingers]gesture.Contact{}
			h.events = h.rec.Reset(h.told, h.events[:0])
			h.play()
		}
		for _, ct := range h.taken[:n] {
			if ct.T.After(h.told) {
				h.told = ct.T
			}
			if ct.ID >= 0 && ct.ID < hdFingers {
				h.down[ct.ID] = ct
			}
			h.contact(ct, true)
		}
		if n > 0 || reset {
			h.settle()
			h.publish()
		}
		if n == 0 {
			return
		}
	}
}

// hdSay is after how long a finger of opt.Contacts that rests is reported
// again: the source tells of every end, so that its silence means rest, and the
// recogniser must not give the finger up.
const hdSay = 2 * time.Second

// tellTime tells the recogniser the time. With a source of contacts, whose times
// are older than now, what waits goes first, and with no finger down it is not
// told: a tap that comes late would else end at the time it began.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (h *HD) tellTime(now time.Time) {
	if h.opt.Contacts != nil {
		h.takeContacts()
		rests := false
		for i := range h.down {
			ct := &h.down[i]
			rests = rests || ct.Down
			if ct.Down && now.Sub(ct.T) >= hdSay {
				ct.T, ct.Began = now, false
				h.contact(*ct, true)
			}
		}
		if !rests {
			return
		}
		h.told = now
	}
	h.events = h.rec.Tick(now, h.events[:0])
	h.play()
}

// Tick tells the time: a hold, a drag that waits for a slow board, work that
// ended. Run calls it every hdTickEvery.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406, REQ-DSO-417
func (h *HD) Tick() {
	now := h.c.now()
	h.sync()
	h.tellTime(now)
	h.snapNow()
	h.dragNow(now)
	if h.drag.id == "" && len(h.work) == 0 && h.c.placeFoundLevel() {
		h.changes.Add(1)
	}
	h.workEnds()
	h.leaseMeasure(now)
	h.offerEnds()
	h.busRefusal()
	select {
	case s := <-h.saved:
		h.savedNow = false
		h.c.toast(printEnd(s.name, s.err), hdPrintFor)
		if s.err != nil {
			h.say(HDSaveFailed, "Picture not saved", hdReason(s.err.Error()))
		} else {
			h.say(HDSaved, "Picture saved", hdTail(s.name))
		}
	default:
	}
	h.setupEnds()
	if h.drag.id != "" {
		h.changes.Add(1)
	}
	h.settle()
	h.fitSpan()
	h.publish()
}

// hdTickEvery is the time between two Ticks.
const hdTickEvery = 15 * time.Millisecond

// hdTicks is the touch layout's ticker, nil without the layout; stop ends it.
// TRLC-LINKS: REQ-DSO-405
func (c *Controller) hdTicks() (ticks <-chan time.Time, stop func()) {
	if c.hd.Load() == nil {
		return nil, func() {}
	}
	t := time.NewTicker(hdTickEvery)
	return t.C, t.Stop
}

// settle makes the state fit the instrument after any change, also one of a web
// page: a channel that is on is selected, the open drawer exists.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) settle() {
	c := h.c
	c.mu.Lock()
	on, nch := c.chDisp, c.nch
	c.mu.Unlock()
	h.u.Selected = clampInt(h.u.Selected, 0, max(nch-1, 0))
	if !on[h.u.Selected] {
		for i := 1; i < nch; i++ {
			if ch := (h.u.Selected + i) % nch; on[ch] {
				h.u.Selected = ch
				break
			}
		}
	}
	h.cursorsFollow(on[h.u.Selected])
	if h.u.Drawer == "" {
		h.u.Page, h.u.Panned, h.u.Adjust = 1, false, ""
	}
	if h.u.Drawer != hdDrawTools && h.u.Drawer != hdDrawCursors {
		h.spot = hdSpot{}
	}
}

// HDSwitch and SetHDSwitch are Focus and Lock touch for a page (HDSwitches);
// the second runs on the panel's goroutine.
// TRLC-LINKS: REQ-DSO-418
func (h *HD) HDSwitch(row string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return row == hdFocus && h.pub.Focus || row == hdLock && h.pub.Locked || row == hdSnap && !h.pub.NoSnap
}

// SetHDSwitch sets the switch of that row.
// TRLC-LINKS: REQ-DSO-418
func (h *HD) SetHDSwitch(row string, on bool) {
	switch {
	case row == hdFocus && on != h.u.Focus:
		h.focus(on)
	case row == hdLock && on != h.u.Locked:
		h.lock(on)
	case row == hdSnap && on == h.u.NoSnap:
		h.setSnap(on)
	}
	h.settle()
	h.publish()
}

// ---- notices ----

// say puts up a notice; what its two lines have no room for goes on below.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) say(k HDNoticeKind, a, b string) { h.u.Say(k, a, b, "", h.c.now()) }

// refuse says why something cannot be.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) refuse(what, why string) {
	if utf8.RuneCountInString(why) > hdNoticeChars { // the panel's own sentence
		what, why = hdReason(why), ""
	}
	h.say(HDRefusal, what, why)
}

// hdReason is a sentence of the panel as a notice says it.
// TRLC-LINKS: REQ-DSO-417
func hdReason(t string) string {
	t, _, _ = strings.Cut(t, "\n")
	t = strings.TrimPrefix(t, "super-res: ")
	if r, n := utf8.DecodeRuneInString(t); n > 0 {
		t = strings.ToUpper(string(r)) + t[n:]
	}
	return t
}

// hdFront is a text's beginning, as much as a line of a notice holds.
// TRLC-LINKS: REQ-DSO-417
func hdFront(t string) string {
	if utf8.RuneCountInString(t) <= hdNoticeChars {
		return t
	}
	return string([]rune(t)[:hdNoticeChars-1]) + "…"
}

// hdTail is a file name's end, which tells it from the others.
// TRLC-LINKS: REQ-DSO-417
func hdTail(t string) string {
	r := []rune(t[strings.LastIndexByte(t, '/')+1:])
	if len(r) <= hdNoticeChars {
		return string(r)
	}
	return "…" + string(r[len(r)-hdNoticeChars+1:])
}

// ---- keys ----

// The front panel's keys that the F-key interface has none for.
const (
	hdKeyDigital  = "digital"
	hdKeyNavigate = "navigate"
	hdKeyPrev     = "nav-prev"
	hdKeyStop     = "nav-stop"
	hdKeyNext     = "nav-next"
	hdKeyQuick    = "quick"
	hdKeyRoll     = "roll"
	hdKeyClear    = "clear"
	hdKeyTouch    = "touch"
)

// hdOwnKeys are the keys of the touch layout alone.
var hdOwnKeys = map[string]func(h *HD){
	hdKeyDigital:  func(h *HD) { h.refuse("No digital channels", "This scope has none") },
	hdKeyNavigate: func(h *HD) { h.navigate(0) },
	hdKeyPrev:     func(h *HD) { h.navigate(-1) },
	hdKeyStop:     func(h *HD) { h.navigate(0) },
	hdKeyNext:     func(h *HD) { h.navigate(1) },
	hdKeyQuick:    (*HD).undo, // Menu has Tools; the glass has no other way back that a key does not
	hdKeyRoll:     (*HD).rollKey,
	hdKeyClear:    (*HD).clearKey,
	hdKeyTouch:    func(h *HD) { h.lock(!h.u.Locked) },
}

// hdDrawerKeys are the keys that open a drawer, and close it again.
var hdDrawerKeys = map[string]string{
	KeyTrigMenu: hdDrawTrigger, KeyAcquire: hdDrawAcquire, KeyDisplay: hdDrawDisplay, KeyHorizMenu: hdDrawTime,
	KeyCursors: hdDrawCursors, KeyMath: hdDrawMath, KeyRef: hdDrawRef, KeySaveRecall: hdDrawSetups, KeyHelp: hdDrawSystem,
}

// knows reports whether the scope has key name.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) knows(name string) bool {
	if hdOwnKeys[strings.ToLower(name)] != nil {
		return true
	}
	key, ok := KeyName(name)
	return ok && h.c.hasKey(key)
}

// key runs a key. A channel's push of the scope's own panel is the push of the
// one vertical knob: it is for the channel that is selected here.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) key(name string, own bool) {
	if f := hdOwnKeys[name]; f != nil {
		f(h)
		return
	}
	key, _ := KeyName(name)
	if d := hdDrawerKeys[key]; d != "" {
		h.toggle(d)
		return
	}
	if ch, rest, ok := keyChan(key); ok {
		h.channelKey(ch, rest, own)
		return
	}
	for i, k := range softkeys {
		if k == key {
			h.tab(touchui.Workspace(i))
			return
		}
	}
	h.otherKey(key)
}

// otherKey runs a key that is no channel's, no drawer's and no workspace's.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) otherKey(key string) {
	c := h.c
	switch key {
	case KeyRunStop:
		h.runKey()
	case KeySingle:
		if !h.sweeping() {
			if err := c.single1(); err != nil {
				h.refuse("No single capture", err.Error())
				return
			}
			h.say(HDChange, "Single", "Waits for one trigger")
		}
	case KeyForce:
		if !h.sweeping() {
			if err := c.force(); err != nil {
				h.refuse("Trigger not forced", err.Error())
				return
			}
			h.say(HDChange, "Trigger forced", "")
		}
	case KeyAuto:
		h.autoSetup()
	case KeyDefaultSetup:
		h.defaultSetup(func() error { c.defaultSetupUI(); return nil })
	case KeySet50, KeyTrigLvlPush:
		h.levelMiddle()
	case KeyTrigAuto, KeyTrigNormal:
		h.setRow(rowByID["trig.mode"], b2ic(key == KeyTrigNormal))
	case KeyPrint:
		h.picture()
	case KeyMenu:
		switch {
		case h.u.Locked:
			h.lock(false)
		case h.u.Focus:
			h.focus(false)
		case h.u.Drawer != "":
			h.closeAll()
		default:
			h.open(hdDrawTools)
		}
	case KeyMeasure:
		h.tabKey(touchui.Measure)
	case KeyUtility:
		h.tabKey(touchui.Bus)
	case KeyTdivPush:
		h.zoomPush()
	case KeyHorizPosPush:
		h.positionPush()
	case KeyAdjustPush:
		h.adjustPush()
	default:
		h.refuse("This key", "has nothing to do here")
	}
}

// channelKey runs a channel's key, or a push of a vertical knob.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) channelKey(ch int, rest string, own bool) {
	switch rest {
	case "":
		h.channel(ch)
	case "vdivpush":
		h.refuse("V/div has no fine steps", "The scales are fixed ones")
	default: // the position's push
		if own {
			ch = h.vertical()
		}
		h.change(hdChange{name: hdRowName(hdOffsetIDs[ch]), row: rowByID[hdOffsetIDs[ch]], run: func() error { return h.c.setOffsetTip(ch, 0) }})
	}
}

// hdRunning is the notice of a run that began.
const hdRunning = "Running"

// runKey is Run/Stop: a stream has its own.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) runKey() {
	c := h.c
	if auto, _ := c.hdSweep(); auto { // the run cell says so
		h.autoSetup()
		return
	}
	if _, search := c.hdSweep(); search { // the run cell says so
		c.leave(KeyRunStop)
		h.say(HDChange, "Search for the bus", "Stopped")
		return
	}
	if c.snap().maskBusy { // the run cell says so
		h.act(hdRowBuild, 0)
		return
	}
	run, _ := c.runControl(RunToggle) // cannot fail
	if !run {                         // the run cell says it, in the brightest place of the screen
		h.u.notice = hdNotice{}
		return
	}
	h.say(HDChange, hdRunning, "")
}

// levelMiddle is "Level 50 %".
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) levelMiddle() {
	h.change(hdChange{name: hdRowName(hdRowLevel), row: rowByID[hdRowLevel], same: "Is at 50 % already", run: func() error { h.c.setTrigMid(); return nil }})
}

// zoomPush is the push of the time/div knob and the Zoom key.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) zoomPush() {
	switch h.workspace() {
	case touchui.Bus:
		h.nearPush()
		return
	case touchui.Measure:
		h.refuse("Measure has no Zoom", "Scope and Mask have one")
		return
	case touchui.Scope, touchui.FFT, touchui.Mask:
	}
	c, z := h.c, 1
	h.with(func(f *hdFill) {
		if f.s.zoom <= 1 {
			z = hdZoomFactor(f.s)
		}
	})
	spot, at := h.spot, h.scr.at
	fft := h.workspace() == touchui.FFT
	h.change(hdChange{name: choose(fft, "FFT zoom", "Zoom"), row: rowByID[hdRowZoom], run: func() error {
		err := c.setZoom(z)
		if z > 1 {
			to := choose(spot.ok, spot.part-at, 0)
			if fft {
				to = h.markerPlace()
			}
			_ = c.setZoomOff(to) // cannot fail
		}
		return err
	}})
}

// positionPush is the push of the horizontal position: the trigger, or the
// zoom's window, to the middle.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) positionPush() {
	if h.near() {
		h.u.Near.Pan = 0
		h.say(HDChange, "Window at the packet", "In the middle")
		return
	}
	if h.zoomed() {
		h.change(hdChange{name: h.panName(), row: rowByID[hdRowZoomPos], run: func() error { return h.c.setZoomOff(0) }})
		return
	}
	h.change(hdChange{name: hdRowName(hdRowTrigPos), row: rowByID[hdRowTrigPos], run: h.c.centreTrigger})
}

// rollKey turns the roll mode, where the time/div allows one.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-417
func (h *HD) rollKey() {
	r, why, v := rowByID["time.roll"], "", 0
	h.with(func(f *hdFill) { why, v = f.whyOff(r), r.get(f.s) })
	if why != "" {
		h.refuse("Roll", why)
		return
	}
	h.setRow(r, 1-v)
}

// clearKey forgets what was gathered: statistics, and the mask test's counts.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) clearKey() {
	h.c.statsReset()
	if h.workspace() == touchui.Mask {
		_ = h.c.resetMaskCounters() // cannot fail
	}
	h.say(HDChange, "Cleared", "Statistics and counts")
}

// lock locks or frees the glass. A finger that is down is forgotten.
// TRLC-LINKS: REQ-DSO-405
func (h *HD) lock(on bool) {
	h.u.Locked = on
	h.events = h.rec.Reset(h.c.now(), h.events[:0])
	h.play()
	if on {
		h.say(HDChange, "Touch is locked", "Touch or Menu key frees it")
	} else {
		h.say(HDChange, "Touch is on again", "")
	}
}

// hdPrintFor is how long the panel's notice says how a picture's saving ended, for
// the page that asked for it: the touch screen says it in words of its own, for
// longer.
const hdPrintFor = 2 * time.Second

// picture saves the picture, off this goroutine; Tick says how it ended.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func (h *HD) picture() {
	h.c.mu.Lock()
	save := h.c.hardcopy
	h.c.mu.Unlock()
	switch {
	case save == nil:
		h.c.toast(noPrint, hdPrintFor)
		h.say(HDSaveFailed, "No USB stick output here", "Picture not saved")
	case h.savedNow:
		h.c.toast("Print: a picture is being saved already", hdPrintFor)
		h.refuse("Picture", "One is being saved")
	default:
		h.savedNow = true
		h.say(HDChange, "Picture", "Being saved")
		h.c.keeper().Go("the picture's saving", func() {
			saved := hdSavedAs{err: errors.New("a fault in the scope's program")}
			defer func() { h.saved <- saved }()
			name, err := save()
			saved = hdSavedAs{name, err}
		})
	}
}

// ---- knobs ----

// knob turns a knob n detents, clockwise positive. The scope has one pair of
// vertical knobs, for the channel that is selected here; a remote names its own.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) knob(name string, n int, own bool) {
	switch name {
	case KnobTdiv:
		if h.near() {
			h.nearBy(n)
			return
		}
		if h.zoomed() || h.workspace() == touchui.FFT {
			h.zoomBy(n)
			return
		}
		h.stepRow(rowByID[hdRowTdiv], -n)
	case KnobHorizPos:
		if h.near() {
			h.nearPan(-.05 * float64(n)) // clockwise: the trace to the right
			return
		}
		if h.zoomed() {
			h.stepRow(rowByID[hdRowZoomPos], n)
			return
		}
		if h.workspace() == touchui.FFT {
			h.refuse("The whole span is shown", "Time/div knob narrows it")
			return
		}
		h.stepRow(rowByID[hdRowTrigPos], n)
	case KnobTrigLevel:
		h.stepRow(rowByID[hdRowLevel], n)
	case KnobAdjust:
		h.adjust(n)
	default:
		ch, rest, _ := keyChan(name)
		if own {
			ch = h.vertical()
		}
		if rest == "vdiv" {
			h.stepRow(rowByID[hdVdivIDs[ch]], -n)
		} else {
			h.stepRow(rowByID[hdOffsetIDs[ch]], n)
		}
	}
}

// zoomBy turns the zoom's factor n places. A Zoom does not turn itself off.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) zoomBy(n int) {
	fft := h.workspace() == touchui.FFT
	h.change(hdChange{name: choose(fft, hdSpanName, "Zoom"), row: rowByID[hdRowZoom], turn: true, step: true, run: func() error {
		at := 0
		for i, z := range zoomFactors {
			if z == h.zoom() {
				at = i
			}
		}
		place := h.markerPlace()
		w := 1 / float64(h.zoom())
		seen := fft && math.Abs(place-h.zoomAt()) <= w/2
		h.fitted = h.fitted || fft // from here on the span is the owner's
		err := h.c.setZoom(zoomFactors[clampInt(at+n, b2ic(!fft), len(zoomFactors)-1)])
		if seen && n > 0 { // the marker that is in sight stays there, in the middle if it can
			_ = h.c.setZoomOff(place) // cannot fail
		}
		return err
	}})
}

// chooseCursor makes a cursor the one that moves.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) chooseCursor(k int) {
	h.c.mu.Lock()
	h.c.curSel = k
	h.c.mu.Unlock()
	h.say(HDChange, "Adjust turns", choose(k == 0, "Cursor A", "Cursor B"))
}

// navigate goes to the next or the previous packet, row or peak; 0 says what
// the arrows do.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) navigate(n int) {
	v := h.look()
	ws := v.State.Workspace
	if n != 0 && h.u.First[ws] != 0 { // the chosen row comes back in sight
		h.u.First[ws] = 0
		v = h.look()
	}
	switch {
	case ws == touchui.Bus && len(v.Bus.Rows) > 0:
		if n == 0 {
			h.say(HDChange, "Navigate", "The arrows change packets")
			return
		}
		if at := max(v.Bus.Chosen, 1) - 1 + n; v.Bus.ErrorsOnly || at >= 0 && at < len(v.Bus.Rows) {
			h.packet(v.Bus.Rows[clampInt(at, 0, len(v.Bus.Rows)-1)].Num)
			return
		}
		h.packet(clampInt(v.Bus.Rows[max(v.Bus.Chosen, 1)-1].Num+n, 1, v.Bus.Total)) // past what the view lists
	case ws == touchui.Measure && len(v.Measure.Rows) > 0:
		if n == 0 {
			h.say(HDChange, "Navigate", "The arrows change rows")
			return
		}
		h.measurement(v.Measure.Rows[clampInt(v.Measure.Chosen-1+n, 0, len(v.Measure.Rows)-1)].ID)
	case ws == touchui.FFT && n != 0:
		h.marker(n)
	case ws == touchui.FFT:
		h.say(HDChange, "Navigate", "The arrows change peaks")
	case ws == touchui.Bus:
		h.refuse("No packet to go to", choose(v.Bus.Empty == "No bus is set up", v.Bus.Empty, ""))
	default:
		h.refuse("Nothing to go through", "Bus, FFT, Measure have some")
	}
}

// measurement chooses a row of the Measure workspace.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-408
func (h *HD) measurement(id string) {
	h.u.Measure = id
	v := h.look()
	i := v.Measure.Chosen
	if i < 1 {
		h.refuse("No measurement", "Choose one in Readings")
		return
	}
	h.say(HDChange, v.Measure.Rows[i-1].Name, join("Row ", itoa(i), " of ", itoa(len(v.Measure.Rows))))
}

// marker moves the FFT's marker n peaks, or what else its view has.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) marker(n int) {
	c := h.c
	view := c.hdView()
	c.mu.Lock()
	f0, set, b0, till := c.ui.specF, c.ui.specFSet, c.ui.bodeIdx, c.ui.noticeUnt
	c.mu.Unlock()
	if view == viewSound {
		h.stepRow(rowByID["snd.page"], n)
		return
	}
	dir := 1
	if n < 0 {
		dir, n = -1, -n
	}
	c.specAdjust(dir, n)
	c.mu.Lock()
	moved := c.ui.specF != f0 || c.ui.specFSet != set || c.ui.bodeIdx != b0
	said := c.ui.notice
	if c.ui.noticeUnt.Equal(till) {
		said = ""
	}
	c.mu.Unlock()
	switch {
	case moved:
		h.say(HDChange, "Marker", choose(view == viewBode, "Next point", "Next peak"))
	case said != "":
		h.say(HDRefusal, hdReason(said), "")
	default:
		h.refuse("Marker", choose(view == viewBode, "No more points", "No more peaks"))
	}
}

// hdView is the view of the workspace on the screen.
// TRLC-LINKS: REQ-DSO-401
func (c *Controller) hdView() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.viewMode
}

// ---- where we are ----

// workspace is the one on the screen.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) workspace() touchui.Workspace {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	return h.c.ui.ws.Workspace()
}

// zoom is the factor of the axis on the screen.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) zoom() int {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	return max(h.c.zoom, 1)
}

// zoomed reports whether the horizontal knobs turn a zoom: that of Scope and
// Mask, or the FFT's narrowed span.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) zoomed() bool {
	ws := h.workspace()
	return h.zoom() > 1 && (ws == touchui.Scope || ws == touchui.Mask || ws == touchui.FFT)
}

// panName is what the zoom's window is called.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) panName() string {
	return choose(h.workspace() == touchui.FFT, "FFT centre", hdRowName(hdRowZoomPos))
}

// vertical is the channel the vertical knobs turn: in Mask the tested one.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) vertical() int {
	if h.workspace() == touchui.Mask {
		return h.c.chOf(h.c.eng.Snapshot().TrigSource)
	}
	return h.u.Selected
}

// cursorsOn reports whether the cursors are on.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) cursorsOn() bool {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	return h.c.curOn
}

// cursor is the active cursor, 0 or 1.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) cursor() int {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	return h.c.curSel & 1
}

// cursorRow is the active cursor's row.
// TRLC-LINKS: REQ-DSO-408
func (h *HD) cursorRow() string { return cursorRowID(h.cursor()) }

// ---- drawers and workspaces ----

// hdOwnDrawer is each workspace's own drawer; Scope has none. Measure has the
// selected channel's readings.
var hdOwnDrawer = [touchui.Mask + 1]string{touchui.Bus: hdDrawBus, touchui.FFT: hdDrawFFT, touchui.Mask: hdDrawMask}

// ownDrawer is the drawer of the workspace on the screen, "" none.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) ownDrawer() string {
	ws := h.workspace()
	if ws == touchui.Measure {
		return hdReadDrawers[h.u.Selected]
	}
	return hdOwnDrawer[ws]
}

// isOwn reports whether drawer id is the workspace's own.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) isOwn(id string) bool {
	return id != "" && (id == h.ownDrawer() || h.workspace() == touchui.Measure && strings.HasPrefix(id, hdDrawReadings))
}

// open opens a drawer from the screen or a key. In Focus there is no room for
// one, so that Focus ends.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) open(id string) {
	h.way = h.way[:0]
	h.show(id, 1)
	if h.isOwn(id) {
		h.own[h.workspace()] = true
	}
}

// into opens drawer id from the open one, which its arrow goes back to.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-412
func (h *HD) into(id string) {
	h.way = append(h.way, hdStop{h.u.Drawer, h.u.Page})
	page := 1
	if r := rowByID[id]; r != nil && id != hdRowProto { // a list opens where its chosen one is, that of the protocols with the common ones
		h.with(func(f *hdFill) {
			page = max(slices.Index(f.opts(r, false).vals, f.choiceOf(r)), 0)/hdListLen + 1
		})
	}
	h.show(id, page)
}

// show puts drawer id on the screen.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) show(id string, page int) {
	h.u.Focus, h.u.Drawer, h.u.Page, h.u.Adjust = false, id, page, ""
	h.u.Pad, h.u.Scrolled = nil, 0
}

// closeDrawer is the cross or the arrow in the drawer's title: back to where it
// was opened from, else to the workspace's own drawer if that was open.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) closeDrawer() {
	if n := len(h.way); n > 0 {
		s := h.way[n-1]
		h.way = h.way[:n-1]
		pad := h.u.Pad != nil
		h.show(s.drawer, s.page)
		if pad {
			h.u.Adjust = h.padRow.id
		}
		return
	}
	ws, was := h.workspace(), h.u.Drawer
	if h.isOwn(was) {
		h.own[ws] = false
	}
	if h.own[ws] {
		h.show(h.ownDrawer(), 1)
		return
	}
	h.u.Drawer = ""
}

// closeAll closes the drawer, whichever way led to it.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) closeAll() {
	h.own[h.workspace()] = false
	h.way = h.way[:0]
	h.u.Drawer = ""
}

// toggle opens drawer id, or closes it when it is open.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) toggle(id string) {
	if h.u.Drawer == id {
		h.closeDrawer()
		return
	}
	h.open(id)
}

// enter goes to a workspace, with its own drawer if that was open there. A
// Measure without a measurement gets the first ones, which is no step: nobody
// set them.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) enter(ws touchui.Workspace) {
	c := h.c
	i := wsview.WSOf(ws)
	c.mu.Lock()
	c.enterWSLocked(i)
	c.mu.Unlock()
	if ws != touchui.Bus {
		c.endEyeRaw()
	}
	c.syncStreamView()
	if ws == touchui.Measure && !h.sweeps() {
		c.seedMeas()
	}
	h.way, h.u.Near = h.way[:0], hdNear{}
	h.u.Drawer = ""
	if h.own[ws] {
		h.show(h.ownDrawer(), 1)
	}
}

// tab is a tab of the head: another workspace, or this one's own drawer.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) tab(ws touchui.Workspace) {
	switch own := h.ownDrawer(); {
	case ws != h.workspace():
		h.u.Focus = false
		h.enter(ws)
	case h.u.Focus:
		h.focus(false)
	case own != "" && h.isOwn(h.u.Drawer):
		h.closeAll()
	case own != "":
		h.open(own)
	case h.u.Drawer != "":
		h.closeAll()
	default:
		h.say(HDChange, "Scope is on the screen", "Tap a cell for its settings")
	}
}

// tabKey is a key with a workspace: it goes there, and pressed again opens and
// closes its drawer.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) tabKey(ws touchui.Workspace) { h.tab(ws) }

// hdFocusHint is what a tap on the plot says, outside Focus and in it.
var hdFocusHint = [2]string{"Tap twice for Focus", "Tap twice to leave Focus"}

// focus gives the plot the whole screen, or takes it back.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) focus(on bool) {
	if t := h.u.notice.lines[0]; on != h.u.Focus && (t == hdFocusHint[0] || t == hdFocusHint[1]) {
		h.u.notice = hdNotice{} // it was done
	}
	h.u.Focus = on
	h.way = h.way[:0]
	h.u.Drawer = ""
	if ws := h.workspace(); !on && h.own[ws] {
		h.show(h.ownDrawer(), 1)
	}
}

// channel is a channel's key or the settings' half of its cell: it switches the
// channel on, selects it, opens its drawer, closes it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) channel(ch int) {
	h.pick(ch, hdChanDrawers[ch])
}

// pick selects channel ch; one that is selected opens drawer id, or closes it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-408
func (h *HD) pick(ch int, id string) {
	c := h.c
	c.mu.Lock()
	on := c.chDisp[ch]
	c.mu.Unlock()
	switch {
	case !on:
		h.u.Selected = ch
		h.setRow(rowByID[hdChanDrawers[ch]+".on"], 1)
	case h.u.Selected == ch && h.u.Focus:
		h.refuse("Leave Focus to set it", "")
		return
	case h.u.Selected == ch:
		h.toggle(id)
		return
	default:
		h.u.Selected = ch
		h.selected(ch)
	}
	if !h.u.Focus && h.u.Drawer != "" && h.isChannel(h.u.Drawer) { // its drawer follows the choice
		h.open(id)
	}
}

// isChannel reports whether drawer id is a channel's.
// TRLC-LINKS: REQ-DSO-401
func (h *HD) isChannel(id string) bool {
	for ch := range maxChans {
		if id == hdChanDrawers[ch] || id == hdReadDrawers[ch] {
			return true
		}
	}
	return false
}

// selected says which channel was selected, and in Mask that the knobs stay.
// TRLC-LINKS: REQ-DSO-408, REQ-DSO-417
func (h *HD) selected(ch int) {
	if k := h.vertical(); k != ch {
		h.say(HDChange, join("CH", hdBadges[k], " is being tested"), "The knobs stay on it")
		return
	}
	h.say(HDChange, join("CH", hdBadges[ch], " is selected"), "The vertical knobs turn it")
}
