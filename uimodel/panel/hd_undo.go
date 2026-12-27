// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// What Undo brings back. A step keeps the settings before and after a change;
// to undo it, only what the change changed is put back, so that a setting that
// a web page or SCPI changed meanwhile stays. Captures, statistics, counts and
// files are no settings, and neither are Run, Stop and Single.

// hdEngine is the part of a HAL scope's engine that Undo needs: the settings as
// one value.
type hdEngine interface {
	Engine
	State() instrument.State
	Change(fn func(*instrument.State) error) error
	SingleReplaced() (sweep hal.Sweep, set bool)
}

// hdSettings is every setting at one moment. Its fields and those of its parts
// are exported because hdMerge sets them one by one.
type hdSettings struct {
	Inst  instrument.State // Running, Single, Sweep, and Uses, CaptureGen and ScaleGen, which are no settings, are left at zero
	Norm  bool             // the sweep, as it is without a Single that waits
	Panel hdPanelSet       // guarded by Controller.mu
	Mask  hdMaskSet
	Bode  [2]int
	Inv   [maxChans]bool
	Roll  bool
	Super bool // Super-resolution is on
	Boot  int
	Sound SoundSettings
	// Places are the readings given to the channels' cells (HDState.Places).
	Places [maxChans][2]int
}

// hdPanelSet are the settings that the panel keeps itself.
type hdPanelSet struct {
	Shown                [maxChans]bool
	Meas                 []measItem
	ShowMeas, Persist    bool
	Views                [5]int // each workspace's view, the one on screen too
	BusEye, BusStream    bool
	BusVisual, StreamTop bool // StreamTop: a stopped stream shows its list

	Math, FFTSource, Peaks int
	FFTWindow              framecalc.Window
	FFTLog, Second         bool // Second: the FFT's second marker is on, at SecondAt
	SecondAt               float64
	MathOf, XYOf           [2]int

	// The zoom of the time axis and of the frequency axis, whichever is shown.
	Zoom, ZoomLast int
	ZoomAt         float64
	Span           int
	SpanAt         float64

	Cursors          bool
	CursorKind       int
	CursorT, CursorV [2]float64
	CursorOf         int
	CursorHome       *[2][2]float64

	Bus hdBusSet

	SuperStop, SuperGrid, SuperOf, SuperShow, SuperFrom, SuperTo int
	SuperTarget                                                  float64

	MaskFrames, MaskTolerance, MasterDepth int
	Refs                                   [2]refWave

	RemoteNotices                    bool
	Skin, Typeface, Saver, ScreenOff int
}

// hdBusSet are the decoder's settings.
type hdBusSet struct {
	Proto, Baud, DataBaud, A, B         int
	Bits, Format                        int
	CPOL, CPHA, LSB, Inv                bool
	Parity, Layer                       string
	LayerAddr, LayerDir, StopOn, StopAt int
	DelayNs                             float64
	DelayAuto, Fine                     bool
}

// hdMaskSet is the mask test: the mask, the setup it was built at, the mode.
type hdMaskSet struct {
	Mask  *engine.Mask
	Setup cmpSetup
	Mode  int
}

// hdMaskSeen is the mask as it was copied last: a copy is made for a new one
// only.
type hdMaskSeen struct {
	made bool
	gen  uint64
	mask *engine.Mask
}

// settings reads every setting.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) settings() *hdSettings {
	c := h.c
	s := c.snapLent() // it places the cursors that wait for a record
	x := &hdSettings{Inst: h.eng.State(), Inv: s.inv, Sound: s.snd, Boot: s.bootNext, Places: h.u.Places, Super: s.srActive || s.srSeeding || s.srFPGABusy}
	x.Norm = x.Inst.Sweep == hal.NormalSweep
	if sweep, set := h.eng.SingleReplaced(); set { // the next Run brings it back
		x.Norm = sweep == hal.NormalSweep
	}
	x.Inst.Sweep, x.Inst.Single, x.Inst.Running = 0, false, false
	x.Inst.CaptureGen, x.Inst.ScaleGen = 0, 0
	x.Bode, x.Roll, x.Mask.Mode = [2]int{s.st.BodeRef, s.st.BodeDut}, s.st.RollStream, s.st.MaskMode
	gen, set := s.st.MaskGen, s.st.MaskSet
	s.release()
	if !h.mask.made || h.mask.gen != gen {
		h.mask = hdMaskSeen{made: true, gen: gen}
		if set {
			h.mask.mask = c.maskNow()
		}
	}
	x.Mask.Mask = h.mask.mask
	c.mu.Lock()
	defer c.mu.Unlock()
	if x.Mask.Mask != nil && c.maskSetupGen == gen {
		x.Mask.Setup = c.maskSetup
	}
	x.Panel = c.hdPanelLocked()
	return x
}

// hdPanelLocked reads the panel's own settings (mu held).
// TRLC-LINKS: REQ-DSO-407
func (c *Controller) hdPanelLocked() hdPanelSet {
	u := &c.ui
	p := hdPanelSet{
		Shown: c.chDisp, Meas: slices.Clone(c.meas), ShowMeas: c.showMeas, Persist: c.persist,
		BusEye: u.busEye, BusStream: u.busStream, BusVisual: u.busVisual, StreamTop: c.streamList,
		Math: c.mathMode, FFTSource: c.fftSrc, Peaks: c.peakN, FFTWindow: c.fftWin, FFTLog: c.fftLog, Second: u.specRefSet, SecondAt: u.specRef, MathOf: c.mathCh, XYOf: c.xyCh,
		Zoom: max(c.zoom, 1), ZoomAt: c.zoomOff, Span: max(u.zoomAside, 1), SpanAt: u.zoomAsideOff, ZoomLast: u.zoomLast,
		Cursors: c.curOn, CursorKind: c.curType, CursorT: c.curT, CursorV: c.curV, CursorOf: c.curVCh, CursorHome: c.curPend,
		Bus: hdBusSet{
			Proto: c.decProto, Baud: c.decBaud, DataBaud: c.decDataBaud, A: c.decChA, B: c.decChB, Bits: c.decBits, Format: c.decFormat,
			CPOL: c.decCPOL, CPHA: c.decCPHA, LSB: c.decLSB, Inv: c.decInv, Parity: c.decParity, Layer: c.decLayer,
			LayerAddr: c.decLayerAddr, LayerDir: c.decLayerDir, StopOn: c.decTrig, StopAt: c.decValue,
			DelayNs: c.decDelayNs, DelayAuto: c.decDelayAuto, Fine: c.decFine,
		},
		SuperStop: c.srStopMode, SuperGrid: c.srK, SuperOf: c.srCh, SuperShow: c.srFocus, SuperFrom: c.srManLo, SuperTo: c.srManHi,
		SuperTarget: c.srStopVal, MaskFrames: c.maskN, MaskTolerance: c.maskTol, MasterDepth: c.stackN, Refs: c.refs,
		RemoteNotices: c.remoteNotices, Skin: c.skin, Typeface: c.typeface, Saver: c.saverMin, ScreenOff: c.offMin,
	}
	copy(p.Views[:], u.views[:])
	p.Views[u.ws] = c.viewMode
	if u.ws.Workspace() == touchui.FFT {
		p.Zoom, p.ZoomAt, p.Span, p.SpanAt = p.Span, p.SpanAt, p.Zoom, p.ZoomAt
	}
	return p
}

// hdSetPanelLocked writes the panel's own settings (mu held).
// TRLC-LINKS: REQ-DSO-407
func (c *Controller) hdSetPanelLocked(p *hdPanelSet) {
	u := &c.ui
	c.chDisp, c.meas, c.showMeas, c.persist = p.Shown, slices.Clone(p.Meas), p.ShowMeas, p.Persist
	u.busEye, u.busStream, u.busVisual, c.streamList = p.BusEye, p.BusStream, p.BusVisual, p.StreamTop
	c.mathMode, c.fftSrc, c.peakN, c.mathCh, c.xyCh = p.Math, p.FFTSource, p.Peaks, p.MathOf, p.XYOf
	c.fftWin, c.fftLog, u.specRefSet, u.specRef = p.FFTWindow, p.FFTLog, p.Second, p.SecondAt
	a, b := &c.zoom, &u.zoomAside
	at, bt := &c.zoomOff, &u.zoomAsideOff
	if u.ws.Workspace() == touchui.FFT {
		a, b, at, bt = b, a, bt, at
	}
	*a, *b, *at, *bt, u.zoomLast = p.Zoom, p.Span, p.ZoomAt, p.SpanAt, p.ZoomLast
	c.curOn, c.curType, c.curT, c.curV, c.curVCh, c.curPend = p.Cursors, p.CursorKind, p.CursorT, p.CursorV, p.CursorOf, p.CursorHome
	if d := &p.Bus; c.hdPanelLocked().Bus != *d {
		c.decProto, c.decBaud, c.decChA, c.decChB, c.decBits, c.decFormat = d.Proto, d.Baud, d.A, d.B, d.Bits, d.Format
		c.decCPOL, c.decCPHA, c.decLSB, c.decInv, c.decParity, c.decLayer = d.CPOL, d.CPHA, d.LSB, d.Inv, d.Parity, d.Layer
		c.decDataBaud = d.DataBaud
		c.decLayerAddr, c.decLayerDir, c.decTrig, c.decValue = d.LayerAddr, d.LayerDir, d.StopOn, d.StopAt
		c.decDelayNs, c.decDelayAuto, c.decFine = d.DelayNs, d.DelayAuto, d.Fine
		c.decGen++ // a search under way must not write over them
		c.auto = autoWatch{}
	}
	c.srStopMode, c.srK, c.srCh, c.srFocus = p.SuperStop, p.SuperGrid, p.SuperOf, p.SuperShow
	c.srManLo, c.srManHi, c.srStopVal = p.SuperFrom, p.SuperTo, p.SuperTarget
	c.maskN, c.maskTol, c.stackN, c.refs = p.MaskFrames, p.MaskTolerance, p.MasterDepth, p.Refs
	if !c.refs[0].has {
		u.hasMaster = false
	}
	c.remoteNotices, c.skin, c.typeface, c.saverMin, c.offMin = p.RemoteNotices, p.Skin, p.Typeface, p.Saver, p.ScreenOff
	copy(u.views[:], p.Views[:])
	c.viewMode = u.views[u.ws]
}

// restore puts back what differs between the settings was and will: was is
// what they are now, but for what somebody else changed meanwhile, which stays.
// It calls setters that wait for the picture under way: nothing of this
// layout's is locked here.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) restore(was, will *hdSettings) {
	c, now := h.c, h.settings()
	defer c.HoldReaders()()
	c.mid.Store(nil) // Default setup's level still to come: these settings have their own
	if !hdSame(&was.Inst, &will.Inst) {
		to := will.Inst.Clone()
		if err := h.eng.Change(func(s *instrument.State) error { hdMerge(s, &was.Inst, &to); return nil }); err != nil {
			c.logf("panel: undo: %v", err)
		}
	}
	if was.Norm != will.Norm && now.Norm != will.Norm {
		_ = c.setNorm(will.Norm) // cannot fail
	}
	if inv := c.inverts(); inv != nil {
		for ch := range c.nch {
			if was.Inv[ch] != will.Inv[ch] {
				inv.SetInverted(ch, will.Inv[ch])
			}
		}
	}
	if e, ok := c.eng.(rollStreamer); ok && was.Roll != will.Roll {
		e.SetRollStream(will.Roll)
	}
	if e, ok := c.eng.(interface{ SetBodeMode(bool, int, int) }); ok && was.Bode != will.Bode {
		e.SetBodeMode(c.eng.Snapshot().BodeMode != 0, will.Bode[0], will.Bode[1])
	}
	if was.Sound != will.Sound {
		c.snd.update(func(s *SoundSettings) { hdMerge(s, &was.Sound, &will.Sound) })
	}
	if was.Boot != will.Boot {
		_ = rowByID["sys.boot"].set(c, will.Boot) // one of the row's own values
	}
	hdMerge(&h.u.Places, &was.Places, &will.Places)
	h.restorePanel(was, will)
	h.restoreMask(was, will)
	if was.Super != will.Super && now.Super != will.Super {
		_ = rowByID["acq.superres"].set(c, b2ic(will.Super)) // what it cannot do its status says
	}
}

// restorePanel puts back the panel's own settings, and tells the engine what it
// must know of them.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) restorePanel(was, will *hdSettings) {
	c := h.c
	if !hdSame(&was.Panel, &will.Panel) {
		c.mu.Lock()
		p := c.hdPanelLocked()
		hdMerge(&p, &was.Panel, &will.Panel)
		if a, b := &was.Panel, &will.Panel; !hdSame(&a.CursorV, &b.CursorV) || a.CursorOf != b.CursorOf {
			p.CursorV, p.CursorOf = b.CursorV, b.CursorOf // volts are of a channel
		}
		c.hdSetPanelLocked(&p)
		c.mu.Unlock()
		c.pushShown()
	}
	if was.Panel.Bus != will.Panel.Bus {
		c.syncDecodeView(will.Panel.Bus.Proto != framecalc.ProtoOff)
	}
	if was.Panel.Bus != will.Panel.Bus || was.Panel.BusStream != will.Panel.BusStream {
		c.syncStreamView()
	}
	c.resync()
	st := c.eng.Snapshot()
	c.mu.Lock()
	c.adoptQual(&st)
	stacks := c.srActive
	c.mu.Unlock()
	if a, b := &was.Panel, &will.Panel; stacks && (a.SuperGrid != b.SuperGrid || a.SuperOf != b.SuperOf) {
		c.srRestack() // it stacks for another grid or channel now
	}
}

// restoreMask puts back the mask and its mode.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) restoreMask(was, will *hdSettings) {
	c := h.c
	if !hdSame(was.Mask.Mask, will.Mask.Mask) {
		if will.Mask.Mask == nil {
			_ = c.clearMaskAction() // it ends a build too, and cannot fail
		} else {
			c.eng.SetMask(will.Mask.Mask)
			gen := c.eng.Snapshot().MaskGen
			c.mu.Lock()
			c.maskSetup, c.maskSetupGen = will.Mask.Setup, gen
			c.mu.Unlock()
		}
	}
	if was.Mask.Mode != will.Mask.Mode || !hdSame(was.Mask.Mask, will.Mask.Mask) {
		c.eng.SetMaskMode(will.Mask.Mode)
	}
}

// hdSame reports whether two settings are equal. Numbers that are none are
// equal to each other.
// TRLC-LINKS: REQ-DSO-407
func hdSame[T any](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return hdEqual(reflect.ValueOf(a).Elem(), reflect.ValueOf(b).Elem())
}

// hdEqual is hdSame for any part of a setting.
// TRLC-LINKS: REQ-DSO-407
func hdEqual(a, b reflect.Value) bool {
	switch a.Kind() { //nolint:exhaustive // default: as Go has it
	case reflect.Float64:
		x, y := a.Float(), b.Float()
		return x == y || math.IsNaN(x) && math.IsNaN(y)
	// plain values without an interface about each: a setting has hundreds
	case reflect.Bool:
		return a.Bool() == b.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return a.Int() == b.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return a.Uint() == b.Uint()
	case reflect.String:
		return a.String() == b.String()
	case reflect.Struct:
		if !hdOpenStruct(a.Type()) {
			return reflect.DeepEqual(a.Interface(), b.Interface())
		}
		for i := range a.NumField() {
			if !hdEqual(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if a.Len() != b.Len() {
			return false
		}
		fallthrough
	case reflect.Array:
		for i := range a.Len() {
			if !hdEqual(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a.Interface(), b.Interface())
}

// hdOpenStruct reports whether every field of struct type t is exported, so
// that each can be set alone.
// TRLC-LINKS: REQ-DSO-407
func hdOpenStruct(t reflect.Type) bool {
	if open, ok := hdOpenStructs.Load(t); ok {
		return open == true
	}
	open := true
	for f := range t.Fields() {
		open = open && f.IsExported()
	}
	hdOpenStructs.Store(t, open)
	return open
}

// hdOpenStructs keeps what hdOpenStruct found: there are few types, and each
// place of a finger compares them.
var hdOpenStructs sync.Map

// hdMerge gives now the parts of will that differ from was.
// TRLC-LINKS: REQ-DSO-407
func hdMerge[T any](now, was, will *T) {
	hdMergeValue(reflect.ValueOf(now).Elem(), reflect.ValueOf(was).Elem(), reflect.ValueOf(will).Elem())
}

// hdMergeValue is hdMerge for any part of a setting: a struct and a list of
// unchanged length part by part, all else whole.
// TRLC-LINKS: REQ-DSO-407
func hdMergeValue(now, was, will reflect.Value) {
	switch {
	case hdEqual(was, will):
	case was.Kind() == reflect.Struct && hdOpenStruct(was.Type()):
		for i := range was.NumField() {
			hdMergeValue(now.Field(i), was.Field(i), will.Field(i))
		}
	case was.Kind() == reflect.Array, was.Kind() == reflect.Slice && was.Len() == will.Len() && was.Len() == now.Len():
		for i := range was.Len() {
			hdMergeValue(now.Index(i), was.Index(i), will.Index(i))
		}
	default:
		now.Set(will)
	}
}

// ---- steps ----

// hdStep is what a step of the list puts back and does again.
type hdStep struct {
	before, after *hdSettings
	mid           *midPlaced // of a Default setup: the trigger level comes after it
}

// hdChange is a change that is asked for.
type hdChange struct {
	name     string // the setting, and the channel's where it has one: turns join by it
	row      *row   // whose value the notice and the step state; nil: from and to
	part     int    // which value of a row with several: hdSource, hdSlope, or a channel of a reading
	from, to string
	turn     bool       // a knob's: it joins the turn before it
	step     bool       // one of many places: without a change it is at its end
	quiet    bool       // nothing is said when nothing changes
	same     string     // what is said then instead of what the panel says
	mid      *midPlaced // change sets it: a Default setup was run
	run      func() error
}

// The parts of row trig.edge.
const (
	hdSource = iota
	hdSlope
)

// change runs x as one step with a name, and says what came of it: the change,
// why it cannot be, or that nothing changed. It reports whether a setting
// changed.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-417
func (h *HD) change(x hdChange) bool {
	if h.sweeping() {
		return false
	}
	h.c.resync()
	building := h.building()
	before, from := h.settings(), h.words(&x)
	till, mid := h.c.hdNoticeTill(), h.c.midTo.Load()
	_ = h.c.hdWent()
	err := x.run()
	if to := h.c.midTo.Load(); to != mid {
		x.mid = to
	}
	h.c.sayReaders()
	went := h.c.hdWent()
	after := h.settings()
	if building && !h.building() { // the mask was ready just now: a step of its own
		i := &before.Inst
		before.Mask, before.Panel.Refs, i.Mode, i.Averages = after.Mask, after.Panel.Refs, after.Inst.Mode, after.Inst.Averages
	}
	changed := !hdSame(before, after)
	if changed {
		h.enterStep(&x, from, before, after)
	}
	switch said := h.c.hdSaid(till); {
	case err != nil:
		h.refuse(x.name, err.Error())
	case changed && went != "": // more than what was asked for
		name, rest, _ := strings.Cut(went, ", ")
		if !strings.HasPrefix(went, x.name) || rest == "" {
			name, rest = x.name, went
		}
		if utf8.RuneCountInString(rest) > hdNoticeChars {
			rest = strings.ReplaceAll(rest, "bus decode", "decode")
		}
		h.say(HDChange, name, hdReason(rest))
	case changed:
	case x.quiet:
	case x.same != "" && !strings.Contains(said, "no signal"):
		h.say(HDChange, x.name, x.same)
	case said != "":
		h.say(HDRefusal, hdReason(said), "")
	case x.step:
		h.ends(&x, from[0])
	case from[0] != "":
		h.say(HDChange, x.name, join("stays ", from[0]))
	default:
		h.say(HDChange, x.name, "Done")
	}
	return changed
}

// views makes a step of the channel that a view just opened switched on.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-407
func (h *HD) views() {
	if h.sweeps() {
		return
	}
	before := h.settings()
	h.c.sayReaders()
	if after := h.settings(); !hdSame(before, after) {
		h.add("Channel for this view", "", "", false, &hdStep{before: before, after: after})
	}
}

// ends says that a value cannot go farther.
// TRLC-LINKS: REQ-DSO-417
func (h *HD) ends(x *hdChange, at string) {
	name := x.name
	a, b := join(name, " stops at ", at), "The range ends there"
	if x.row != nil && x.row.id == hdRowTrigPos { // five divisions, however long the record is
		b = "A longer time/div has more"
	}
	if utf8.RuneCountInString(a) > hdNoticeChars {
		a, b = name, join("The range ends at ", at)
	}
	h.say(HDRefusal, a, b)
}

// enterStep puts a change that was made on the list and says it.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func (h *HD) enterStep(x *hdChange, was hdWords, before, after *hdSettings) {
	from, to := x.from, x.to
	if x.row != nil {
		from, to = was.beside(h.words(x))
	}
	h.add(x.name, from, to, x.turn, &hdStep{before: before, after: after, mid: x.mid})
	h.say(HDChange, x.name, hdFromTo(from, to))
}

// add puts a step on the list. A turn that joins the step at the bar gives it
// its own end.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) add(name, from, to string, turn bool, r *hdStep) {
	now := h.c.now()
	if done, _ := h.hist.Steps(); turn && len(done) > 0 {
		last := &done[0]
		if since := now.Sub(last.At); last.Turn && last.Name == name && since >= 0 && since <= history.JoinWithin {
			if old := h.stepOf(last); old != nil {
				old.after, r = r.after, old
			}
		}
	}
	h.hist.Add(history.Step{
		Name: name, From: from, To: to, At: now, Turn: turn,
		Undo: func() { h.goTo(r, r.after, r.before) }, Redo: func() { h.goTo(r, r.before, r.after) },
	})
	h.steps++
}

// stepOf is what step s puts back.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) stepOf(s *history.Step) *hdStep {
	h.probing, h.probed = true, nil
	s.Undo()
	h.probing = false
	return h.probed
}

// goTo runs a step one way.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) goTo(r *hdStep, was, will *hdSettings) {
	h.probed = r
	if h.probing {
		return
	}
	if m := r.mid.moved(); m != nil {
		hdMerge(&r.after.Inst.Trigger, &m.was, &m.now)
	}
	coming := h.c.mid.Load()
	want := h.settings()
	hdMerge(want, was, will)
	if a, b := &was.Panel, &will.Panel; !hdSame(&a.CursorV, &b.CursorV) || a.CursorOf != b.CursorOf {
		want.Panel.CursorV, want.Panel.CursorOf = b.CursorV, b.CursorOf
	}
	h.restore(was, will)
	switch {
	case r.mid == nil && coming != nil: // of another step, which stands
		h.c.mid.CompareAndSwap(nil, coming)
	case r.mid != nil && will == r.after && r.mid.moved() == nil: // undone before a capture had shown it
		h.c.midLevelDue()
		r.mid = h.c.midTo.Load()
	}
	now := h.settings()
	now.Super = want.Super // it needs records to start
	if !hdSame(want, now) {
		h.partly = true
	}
}

// hdFromTo is a change in a notice's second line: "−3.00 to −6.00 V".
// TRLC-LINKS: REQ-DSO-417
func hdFromTo(from, to string) string {
	if from == to && to != "" {
		return hdFront(join("stays ", to))
	}
	if to == "" {
		return "Undo takes it back"
	}
	if from == "" {
		return hdFront(to)
	}
	if i, k := strings.LastIndexByte(from, ' '), strings.LastIndexByte(to, ' '); i > 0 && k > 0 && from[i:] == to[k:] {
		from = from[:i]
	}
	if t := join(from, " to ", to); utf8.RuneCountInString(t) <= hdNoticeChars {
		return t
	}
	return hdFront(join("Now ", to))
}

// undo takes the newest step back.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) undo() {
	h.travel("Undone", "Nothing to undo", func() (history.Step, bool) { return h.hist.Undo() })
}

// backTo undoes the steps 1 to n of those done.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) backTo(n int) {
	h.travel("Undone", "Nothing to undo", func() (s history.Step, ok bool) {
		done, _ := h.hist.Steps()
		if n < 1 || n > len(done) {
			return s, false
		}
		s = done[n-1]
		return s, h.hist.BackTo(n-1) > 0
	})
}

// redo does the steps 1 to n of those undone again.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) redo(n int) {
	h.travel("Done again", "Nothing to redo", func() (s history.Step, ok bool) {
		for range n {
			next, more := h.hist.Redo()
			if !more {
				break
			}
			s, ok = next, true
		}
		return s, ok
	})
}

// travel moves over the bar and says where it got to, and when the scope could
// not take back all of it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407, REQ-DSO-417
func (h *HD) travel(done, none string, move func() (history.Step, bool)) {
	if h.sweeping() {
		return
	}
	h.partly = false
	s, ok := move()
	h.steps++
	h.u.Scrolled = 0 // the bar is in sight
	to := choose(done == "Undone", s.From, s.To)
	switch {
	case !ok:
		h.refuse(none, "")
	case h.partly:
		h.say(HDRefusal, s.Name, "Not all of it came back")
	case to != "":
		h.say(HDChange, s.Name, join(done, ", ", to))
	default:
		h.say(HDChange, s.Name, done)
	}
}

// ---- work in the background ----

// sweeping ends Auto setup or a search for a bus before a setting is changed,
// as on the other scopes (makeWay), and reports one that did not end in time.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func (h *HD) sweeping() bool {
	if !h.sweeps() {
		return false
	}
	if err := h.c.makeWay(); err != nil {
		h.refuse("Auto setup is running", "Nothing was changed")
		return true
	}
	h.workEnds()
	return false
}

// hdSweep reports Auto setup, and a search for a bus.
// TRLC-LINKS: REQ-DSO-407
func (c *Controller) hdSweep() (auto, search bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.autosetBusy, c.ui.busDetecting
}

// sweeps reports whether either runs.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) sweeps() bool {
	a, b := h.c.hdSweep()
	return a || b
}

// building reports whether a mask is built or averaged.
// TRLC-LINKS: REQ-DSO-407
func (h *HD) building() bool {
	h.c.mu.Lock()
	defer h.c.mu.Unlock()
	return h.c.maskBuilding || h.c.stack != nil
}

// begin runs what goes on in the background while busy says so, and becomes one
// step when it has ended.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func (h *HD) begin(name, note string, narrow bool, busy func() bool, run func() error) {
	if h.sweeping() {
		return
	}
	h.c.resync()
	before, till := h.settings(), h.c.hdNoticeTill()
	err := run()
	if err != nil {
		h.refuse(name, err.Error())
	}
	if !busy() && err == nil && name != hdBusWork { // that one has its own words
		if said := h.c.hdSaid(till); said != "" && hdSame(before, h.settings()) {
			h.say(HDRefusal, hdReason(said), "")
			return
		}
	}
	bus := name == hdBusWork || name == hdAutoWork && h.workspace() == touchui.Bus // Auto setup looks for the bus there
	h.work = append(h.work, hdWork{name: name, before: before, busy: busy, narrow: narrow, bus: bus})
	if err == nil {
		h.say(HDChange, name, note)
	}
	h.workEnds()
}

// hdMaskRest is how long a build must have been over: the panel says it is
// before it installs the mask, and between averaging and building.
// While its line still says that it builds, a slow scope may be at the last of
// it; not for ever, since a build that was taken back can leave that line.
const (
	hdMaskRest = 200 * time.Millisecond
	hdMaskLate = 5 * time.Second
)

// hdAutoWork is the name of an Auto setup.
const hdAutoWork = "Auto setup"

// workEnds makes the steps of the work that has ended.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func (h *HD) workEnds() {
	for i := 0; i < len(h.work); i++ {
		w := h.work[i]
		if t := h.c.now(); w.busy() {
			h.work[i].idle = time.Time{}
			continue
		} else if w.idle.IsZero() {
			h.work[i].idle = t
		}
		if w.narrow {
			rest := choose(strings.HasPrefix(h.c.MaskStatus(), "MASK: building"), hdMaskLate, hdMaskRest)
			if h.c.now().Sub(h.work[i].idle) < rest {
				continue
			}
		}
		h.work = slices.Delete(h.work, i, i+1)
		i--
		now := h.settings()
		if w.narrow { // what else changed meanwhile has steps of its own
			own := *w.before
			own.Mask, own.Panel.Refs = now.Mask, now.Panel.Refs
			own.Inst.Mode, own.Inst.Averages = now.Inst.Mode, now.Inst.Averages // averaging lends these
			now = &own
		}
		if hdSame(w.before, now) {
			why, failed := strings.CutPrefix(h.c.MaskStatus(), "MASK: ")
			switch {
			case w.narrow && failed:
				h.refuse(w.name, why)
			case w.bus:
				h.say(HDRefusal, "No bus found", h.c.hdNoBus())
			case w.narrow: // stopped, or the new one is equal
				h.say(HDChange, w.name, "The mask is as it was")
			default:
				h.say(HDChange, w.name, "Ended, nothing changed")
			}
			continue
		}
		h.add(w.name, "", "", false, &hdStep{before: w.before, after: now})
		switch {
		case w.bus && h.c.hdProto() != framecalc.ProtoOff:
			h.say(HDChange, h.c.hdBusFound(), hdAlso(w.before, now))
			continue
		case w.bus:
			h.say(HDRefusal, "No bus found", h.c.hdNoBus())
			continue
		}
		h.say(HDChange, w.name, "Ready, Undo takes it back")
	}
}

// hdBusFound names the bus a search has found.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-417
func (c *Controller) hdBusFound() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Replace(c.busNameLocked(), " on C", " on CH", 1)
}

// hdAlso is what a search for the bus has set besides the bus: the owner's
// trigger and time/div are not replaced without a word.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func hdAlso(was, now *hdSettings) string {
	trig := !hdSame(&was.Inst.Trigger, &now.Inst.Trigger) || was.Inst.SerialMode != now.Inst.SerialMode || was.Inst.Qual != now.Inst.Qual
	tdiv := was.Inst.TimeDivS != now.Inst.TimeDivS
	switch {
	case trig && tdiv:
		return "Trigger and time/div are changed too, Undo takes all back"
	case trig:
		return "The trigger is changed too, Undo takes all back"
	case tdiv:
		return "Time/div is changed too, Undo takes all back"
	}
	return "Undo takes it back"
}

// hdNoBus is why a search may have found none: what the owner can see and
// change.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-417
func (c *Controller) hdNoBus() string {
	s := c.snap()
	defer s.release()
	if c.waitingForTrigger(s) {
		return "The scope waits for a trigger: no new record"
	}
	var off []string
	for ch := range s.nch {
		if !s.chDisp[ch] {
			off = append(off, allChans[ch].t)
		}
	}
	switch n := len(off); {
	case n == 1:
		return off[0] + " is off. Is the bus there?"
	case n > 1:
		return strings.Join(off[:n-1], ", ") + " and " + off[n-1] + " are off. Is the bus there?"
	}
	if small := c.smallSwing(false); small != "" {
		return "A signal is too small, set its V/div"
	}
	return "Check the lines, V/div and time/div"
}

// autoSetup starts Auto setup, or stops the one that runs.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func (h *HD) autoSetup() {
	if auto, _ := h.c.hdSweep(); auto {
		h.c.runAuto()
		h.say(HDChange, hdAutoWork, "Being stopped")
		return
	}
	h.begin(hdAutoWork, "Press Run to stop it", false, h.sweeps, func() error { h.c.runAuto(); return nil })
}

// hdNoticeTill and hdSaid tell whether a setter had something to say: the time
// its notice ends, and the notice when that has changed since.
// TRLC-LINKS: REQ-DSO-417
func (c *Controller) hdNoticeTill() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ui.noticeUnt
}

// hdSaid takes the notice that a setter put up since, "" none.
// TRLC-LINKS: REQ-DSO-417
func (c *Controller) hdSaid(since time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ui.noticeUnt.Equal(since) {
		return ""
	}
	t := c.ui.notice
	c.ui.notice, c.ui.noticeUnt = "", time.Time{}
	return t
}

// hdWent takes what went with the last change of the channels, "" nothing.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-417
func (c *Controller) hdWent() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.ui.went
	c.ui.went = ""
	return strings.ReplaceAll(strings.ReplaceAll(t, " on CH", " on C"), " on C", " on CH") // the small screens' C2
}

// ---- names and values ----

// with runs fn with the instrument's state as a drawer's controls read it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-416
func (h *HD) with(fn func(f *hdFill)) {
	s := h.c.snapLent()
	defer s.release()
	h.fill = hdFill{c: h.c, s: s, u: &h.u, v: &h.v, shape: s.shape(), optsKey: hdOptsKeyOf(s)}
	fn(&h.fill)
	h.fill = hdFill{}
}

// hdWords is a value with ever more digits: a change may need more than a
// setting shows.
type hdWords [3]string

// hdWordDigits are their digits.
var hdWordDigits = [len(hdWords{})]int{hdDigitsSet, hdDigitsSet + 1, hdDigitsSet + 3}

// beside are the values before and after a change, with digits enough to tell
// them apart.
// TRLC-LINKS: REQ-DSO-407, REQ-DSO-417
func (w hdWords) beside(to hdWords) (string, string) {
	for i := range w {
		if w[i] != to[i] {
			return w[i], to[i]
		}
	}
	return w[0], to[0]
}

// words is the value of x's row now; empty without a row.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-407
func (h *HD) words(x *hdChange) (t hdWords) {
	if x.row != nil {
		h.with(func(f *hdFill) {
			for i, n := range hdWordDigits {
				t[i] = f.words(x.row, x.part, n)
			}
		})
	}
	return t
}

// words is the value of row r in the words of its control.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-407
func (h *hdFill) words(r *row, part, digits int) string {
	if t := h.axisWord(r, digits); t != "" {
		return t
	}
	switch {
	case r.id == hdRowEdge && part == hdSource:
		return join("CH", hdBadges[h.s.chOf(h.s.st.TrigSource)])
	case r.id == hdRowEdge:
		var ct touchui.Control
		hdTrigSlope(h, &ct)
		return ct.Options[ct.On-1]
	case r.meas > 0:
		return onOff[b2ic(r.get(h.s)&(1<<part) != 0)].t
	case r.kind == wsview.Bytes:
		return h.matchWord()
	case r.val != nil:
		if t := h.numberWord(r); t != "" {
			return t
		}
		x := h.setting(r)
		return hdNumber(x.V, x.Unit, digits)
	case r.get == nil:
		return ""
	}
	o, v := h.opts(r, false), h.choiceOf(r)
	if i := slices.Index(o.vals, v); i >= 0 {
		return o.labels[i]
	}
	if r.id == hdRowType {
		return hdTypeWords[clampInt(h.s.st.TrigType, 0, len(hdTypeWords)-1)].word
	}
	return choose(v == 0, choose(r.id == hdRowMask, "Paused", onOff[0].t), "—")
}

// hdNumber is a setting's number in a notice. A share and a count have no
// prefix.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-417
func hdNumber(v float64, unit string, digits int) string {
	switch {
	case math.IsNaN(v) || math.IsInf(v, 0):
		return "—"
	case unit == "%" || unit == "" || unit == hdUnitDB:
		p := math.Pow10(digits - 1)
		v = math.Round(v*p) / p
		t := strings.Replace(strconv.FormatFloat(v+0, 'f', -1, 64), "-", hdMinus, 1)
		return strings.TrimSuffix(join(t, " ", unit), " ")
	}
	return qty(v, unit, digits)
}
