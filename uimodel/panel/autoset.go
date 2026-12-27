// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

const divX = 10 // horizontal graticule divisions (spec 07)

// settleMs is how long autoset waits after each scale change before it waits
// for frames captured after it (waitFrame): the offset DAC and the relays
// moving. 100 ms frames as 220 did, a third faster; at 50 ms traces not yet
// settled framed two-cycle views at one and a half.
const settleMs = 100

// Cycle counts for the two autoset scales: fit the vertical over many cycles so
// Vpp is read on the full swing (measCycles), then show a few cycles (dispCycles).
const (
	measCycles = 30
	dispCycles = 4
)

// SetFrameSource wires the latest-frame accessor (fo.WithFrame) so autoset can
// measure the live signal. Optional — without it, AUTO falls back to plain run.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-138, REQ-DSO-139, REQ-DSO-140
func (c *Controller) SetFrameSource(fn func(func(*sample.Frame))) {
	if fn == nil {
		c.frameFn = nil
		return
	}
	c.frameFn = func(read func(*sample.Frame)) {
		fn(func(f *sample.Frame) { read(c.view8.Of(f)) })
	}
}

// autoset is the AUTO button: it starts a background sweep that fits the whole
// scope to the live signal. A second AUTO press while it's running CANCELS it
// (the LCD shows "AUTOSET…" with that hint). Multi-frame — measuring at the old
// scale then applying a big scale change never translates (offset/trigger land
// off-screen), so it settles and RE-MEASURES between steps.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) autoset() {
	if c.frameFn == nil { // no frame source: best-effort AUTO/run
		c.norm, c.running = false, true
		c.eng.SetNorm(false)
		c.eng.SetRunning(true)
		c.pushLEDs()
		return
	}
	from := c.markChanges() // the settings before the sweep, for the rows it changes
	c.mu.Lock()
	if c.autosetBusy { // second press cancels
		if c.autosetStop != nil {
			close(c.autosetStop)
			c.autosetStop = nil
		}
		c.mu.Unlock()
		c.dropSearch()
		return
	}
	stop := make(chan struct{})
	c.autosetBusy, c.autosetStop, c.autosetMsg = true, stop, "AUTOSET..."
	c.autosetRun++
	c.autoDry = false
	c.autosetFrom = from
	c.searchAnew()
	ws, view := c.autoTargetLocked()
	c.mu.Unlock()
	c.pushLEDs()
	if e, ok := c.eng.(spectrumViewLeaser); ok {
		e.LeaseSpectrumView(0) // the sweep's frames come faster without (spectrumAuto takes it back)
	}
	c.work(func() { c.runAutosetFor(stop, ws, view) })
}

// runAutosetFor is the sweep for workspace ws showing view.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224, REQ-DSO-226
func (c *Controller) runAutosetFor(stop chan struct{}, ws wsview.WS, view int) {
	defer c.endAutoset(stop)
	if ws == wsview.Spectrum && view == viewSound {
		c.soundAutoFit(stop) // the audio stream owns the fabric: fit the channels to it
		return
	}
	c.syncStream(true) // a stream ends (a page's AUTO while BUS streams): the sweep reads live captures
	c.waitSoundOff(stop)
	g := goalFor(ws, view)
	entry, framed := c.autoEntryNow(), false
	defer func() { c.offerAutoUndo(entry, framed) }()
	if ws == wsview.Compare {
		if note, ok := c.compareAuto(); ok {
			c.zoomOut()
			c.toast(note, autoNoticeFor)
			framed = true
			return
		}
	}
	defer c.autoSuspend(entry)()
	defer c.failed(func() { c.restoreAuto(entry, true) }) // before they pass for the user's (lend)
	c.autoClearMatch(entry)
	c.autoShow(&entry)
	res, ok := c.autosetSweep(stop, g)
	if !ok {
		c.endedAuto(stop, entry)
		return
	}
	var seen [maxChans]bool
	for ch := range seen {
		seen[ch] = has(res.m[ch])
	}
	c.autoShowOnly(entry, seen)
	c.offAsBefore(entry)
	if g.spectrum {
		c.spectrumAuto(stop, &res)
	}
	c.zoomOut() // what was framed is the screen, not a part of it
	if g.cursors {
		c.measureCursors()
	}
	c.toast(autoNotice(g, res, c.vdivAt), autoNoticeFor)
	framed = true
}

// zoomOut ends the horizontal zoom.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-212
func (c *Controller) zoomOut() { _ = c.setZoom(1) } // 1 is always offered

// autoSuspend switches off what of e keeps captures from AUTO's sweep: the zone
// trigger, a mask test that stops at a fail, and a holdoff longer than the sweep
// waits for a capture. The function returned puts them back, however AUTO ended,
// and says so.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-014
func (c *Controller) autoSuspend(e autoEntry) func() {
	var names []string
	var back []func()
	off := func(name string, end, again func()) {
		end()
		names, back = append(names, name), append(back, again)
	}
	if z, ok := c.eng.(interface{ SetZoneMode(int) }); ok && e.zone != instrument.ZoneOff {
		off("zone trigger", func() { z.SetZoneMode(instrument.ZoneOff) }, func() { z.SetZoneMode(e.zone) })
	}
	if e.mask == maskStops {
		off("mask test", func() { c.eng.SetMaskMode(0) }, func() { c.eng.SetMaskMode(e.mask) })
	}
	if e.holdoff >= sweepGap.Seconds() {
		off("holdoff", func() { c.eng.SetHoldoff(0) }, func() { c.eng.SetHoldoff(e.holdoff) })
	}
	return func() {
		if len(names) == 0 {
			return
		}
		for _, f := range back {
			f()
		}
		last := len(names) - 1
		said := names[last]
		if last > 0 {
			said = strings.Join(names[:last], ", ") + " and " + said
		}
		c.addToNotice(said+" on again", "AUTO: ")
	}
}

// maskStops is the mask test that stops the scope at a fail.
const maskStops = 2

// addToNotice adds t to the notice that is up, or puts it up after head.
// TRLC-LINKS: REQ-DSO-211
func (c *Controller) addToNotice(t, head string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := c.now(); c.ui.notice != "" && now.Before(c.ui.noticeUnt) {
		c.toastLocked(c.ui.notice+" · "+t, max(c.ui.noticeUnt.Sub(now), noticeFor))
		return
	}
	c.toastLocked(head+t, noticeFor)
}

// offerAutoUndo offers what an AUTO that framed something replaced (e) back: the
// Autoset row's Undo, on the scope and on a page. The key again is a new AUTO.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-137
func (c *Controller) offerAutoUndo(e autoEntry, framed bool) {
	if !framed || c.touchLayout() { // which has Undo on the screen
		return
	}
	after := c.setupMarkNow()
	c.mu.Lock()
	c.undo = undoOffer{key: undoAuto, until: c.now().Add(autoUndoFor), after: after, done: undoneText(undoAuto), put: func() { c.undoAuto(e) }}
	c.mu.Unlock()
	c.addToNotice(autoUndoHow, "AUTO: ")
}

// autoUndoFor is how long AUTO can be undone: its Undo is on a menu.
const autoUndoFor = time.Minute

// autoUndoHow says where the undo of AUTO is; the web page, which has its own
// button for it, leaves this off (app_core.js).
const autoUndoHow = "Help, Autoset, F2 to undo"

// closed reports a sweep's stop channel closed: a second press cancelled it.
// TRLC-LINKS: REQ-DSO-137
func closed(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

// undoAuto puts back what AUTO changed, with what only one that framed something
// changes.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-137
func (c *Controller) undoAuto(e autoEntry) {
	c.restoreAuto(e, true)
	c.mu.Lock()
	c.zoom, c.zoomOff = e.zoom, e.zoomOff
	c.curT, c.curV, c.curVCh = e.curT, e.curV, e.curVCh
	c.ui.specF, c.ui.specFSet = e.specF, e.specFSet
	c.mu.Unlock()
	c.pushLEDs()
}

// undoAutoset is the Autoset row's Undo.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-137
func (c *Controller) undoAutoset() error {
	if !c.undoOn(undoAuto) {
		return errors.New("Autoset: nothing to undo, a setting changed since") //nolint:staticcheck // a notice
	}
	c.takeUndo()
	return nil
}

// autoEntry is what AUTO changes, as it stood when AUTO was pressed: an AUTO
// that ends without a signal, a bus or its time puts it back. A cancelled sweep left the scope at its 2 V/div and
// 1us/div, the user's setup gone, and said nothing (in BUS the decoder off
// and the trigger an edge too).
type autoEntry struct {
	tdiv          float64
	vdiv          [maxChans]float64 // at the BNC
	off           [maxChans]float64
	trig          int  // instrument.TrigType
	serial        bool // a serial trigger is armed in its place
	src           int
	rising        bool
	level         instrument.TrigLevelSaved
	norm, running bool
	single        bool      // a single shot was armed
	replaced      hal.Sweep // the trigger mode a single shot, armed or taken, replaced
	shot          bool      // there was one
	zone, mask    int       // the zone trigger and the mask test
	holdoff       float64
	zoom          int
	zoomOff       float64
	curT, curV    [2]float64
	curVCh        int
	specF         float64
	specFSet      bool
	acq           int // the acquisition mode chosen
	proto, mode   int
	auto          autoWatch
	match         []string // the serial trigger's match: AUTO starts without it
	hasMatch      bool
	eye           decode.SPIEye // the data delay measured on the bus before
	eyeKey        spiEyeK
	eyeVotes      decode.SPIEyeVotes
	rows          map[string]rowState // every row AUTO may change (autoRow)
	allOff        bool                // no channel was on, and AUTO switched them on to look (autoShow)
}

// autoRow reports a sheet row AUTO may change. A channel's own switch is none:
// one switched off while AUTO ran stays off (all of them off is autoShow's). The acquisition mode is acq: its
// row says Normal for a Peak the scope has not at its settings.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func autoRow(id string) bool {
	tab, name, _ := strings.Cut(id, ".")
	switch tab {
	case "trig":
		return true
	case "time":
		return name != "roll"
	case "bus":
		return !strings.HasPrefix(name, "stream") && name != "strip_format"
	}
	return strings.HasPrefix(tab, "ch") && (name == "vdiv" || name == "offset" || name == "coupling")
}

// autoEntryNow reads what AUTO may change.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) autoEntryNow() autoEntry {
	st := c.eng.Snapshot()
	e := autoEntry{
		tdiv: st.TdivSet(), trig: st.TrigType, src: st.TrigSource, rising: st.TrigRising, level: c.lv.SaveTrigLevelIn(st),
		norm: st.Norm, running: st.Running, single: st.Running && st.Single, acq: st.AcqMode,
		zone: st.ZoneMode, mask: st.MaskMode, holdoff: st.HoldoffS,
	}
	if x, ok := c.eng.(interface{ SingleReplaced() (hal.Sweep, bool) }); ok {
		e.replaced, e.shot = x.SingleReplaced()
	}
	e.serial = st.SerialMode != 0
	if c.fe != nil {
		for ch := range c.nch {
			e.vdiv[ch], e.off[ch] = c.fe.VdivV(ch), c.fe.OffsetReqV(ch)
		}
	}
	c.mu.Lock()
	e.proto, e.mode, e.auto = c.decProto, c.decMode, c.auto
	e.eye, e.eyeKey, e.eyeVotes = c.spiEye, c.spiEyeKey, c.spiEyeVotes
	e.zoom, e.zoomOff, e.curT, e.curV, e.curVCh = c.zoom, c.zoomOff, c.curT, c.curV, c.curVCh
	e.specF, e.specFSet = c.ui.specF, c.ui.specFSet
	c.mu.Unlock()
	s := c.snap()
	e.rows = map[string]rowState{}
	eachRow(s, func(r *row) {
		if autoRow(r.id) {
			e.rows[r.id] = stateOf(s, r)
		}
	})
	if se := c.serialTrig(); se != nil {
		e.match, e.hasMatch = tokensOf(se.SerialConfig()), true
	}
	return e
}

// autoClearMatch starts AUTO from a clean setup: the serial trigger's match
// from before goes (a recalled setup's bytes armed BUS's AUTO on them instead
// of the frame start); a cancelled AUTO puts it back.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (c *Controller) autoClearMatch(e autoEntry) {
	if e.hasMatch && len(e.match) > 0 {
		_ = c.setMatchTokens(nil)
	}
}

// cancelledAuto puts back what AUTO changed when a second press cancelled it
// (a sweep that found no signal restores the scale itself), and says so.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) cancelledAuto(stop chan struct{}, e autoEntry) {
	select {
	case <-stop:
	default:
		return // not cancelled
	}
	c.droppedAuto(e)
}

// droppedAuto is cancelledAuto for an AUTO known to have been dropped.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (c *Controller) droppedAuto(e autoEntry) {
	c.restoreAuto(e, true)
	c.toast("AUTO cancelled: the settings are as before", autoNoticeFor)
}

// endedAuto puts the settings back after an AUTO that framed nothing: one
// cancelled, or without a signal or captures to fit.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (c *Controller) endedAuto(stop chan struct{}, e autoEntry) {
	select {
	case <-stop:
		c.cancelledAuto(stop, e)
	default:
		c.restoreAuto(e, false)
	}
}

// restoreAuto puts every setting AUTO changes back to what it was at e, watch
// also the watch over the bus decoded then (without it, that bus is not looked
// for again by itself: AUTO just did).
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (c *Controller) restoreAuto(e autoEntry, watch bool) {
	if e.tdiv > 0 {
		c.setTdivNearest(e.tdiv)
	}
	if e.hasMatch {
		_ = c.setMatchTokens(e.match)
	}
	if c.fe != nil {
		for ch := range c.nch {
			c.setVdivV(ch, e.vdiv[ch])
			c.lv.SetOffset(ch, e.off[ch])
		}
	}
	c.mu.Lock()
	restoreBus := c.decProto != e.proto
	if restoreBus {
		c.decProto, c.decMode = e.proto, e.mode
		c.decGen++
		if watch {
			c.auto = e.auto
		}
	}
	c.spiEye, c.spiEyeKey, c.spiEyeVotes = e.eye, e.eyeKey, e.eyeVotes
	c.mu.Unlock()
	if restoreBus {
		c.syncDecodeView(e.proto != framecalc.ProtoOff)
	}
	c.eng.SetTrigSource(e.src)
	c.eng.SetTrigSlope(e.rising)
	c.lv.RestoreTrigLevel(e.level)
	if st := c.eng.Snapshot(); e.trig != st.TrigType || e.serial != (st.SerialMode != 0) {
		c.setTrigTypeIndex(st, choose(e.serial, trigSerial, halTypeBase+e.trig))
	}
	if c.eng.Snapshot().AcqMode != e.acq {
		c.eng.SetAcqMode(e.acq)
	}
	for id := range c.setAll(e.rows) {
		c.logf("panel: AUTO: %s is not back as before", id)
	}
	if e.allOff { // after the trigger, which switches its channel on; that one last, or it would move on
		for ch := range c.nch {
			if ch != c.chOf(e.src) {
				c.switchChan(ch, false)
			}
		}
		c.switchChan(c.chOf(e.src), false)
	}
	c.autoRunBack(e)
}

// autoRunBack puts the trigger mode and Run, Stop or Single of e back: the next Run
// after a single shot goes to the mode it replaced.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-011
func (c *Controller) autoRunBack(e autoEntry) {
	if !e.shot {
		c.eng.SetNorm(e.norm)
	} else {
		c.eng.SetNorm(e.replaced == hal.NormalSweep)
		c.eng.SetSingle() // which notes what it replaces, also of a shot that was taken
	}
	switch {
	case !e.single:
		c.eng.SetRunning(e.running)
	case !e.shot:
		c.eng.SetSingle()
	}
	st := c.eng.Snapshot()
	c.mu.Lock()
	c.norm, c.running, c.single = st.Norm, st.Running, st.Single
	c.mu.Unlock()
}

// autoShow switches every channel on for an AUTO pressed with none on, and notes
// it in e: a scope with no channel on captures nothing, and AUTO waited out its
// longest wait, twenty seconds on the CML+, for a picture that could not come.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223, REQ-DSO-300
func (c *Controller) autoShow(e *autoEntry) {
	if on, _ := c.sampledNow(); slices.Contains(on[:c.nch], true) {
		return
	}
	e.allOff = true
	for ch := range c.nch {
		c.switchChan(ch, true)
	}
	c.pushLEDs()
}

// autoShowOnly leaves, of the channels autoShow switched on, those in keep: the
// ones AUTO framed something on. With none to keep they all stay.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223, REQ-DSO-300
func (c *Controller) autoShowOnly(e autoEntry, keep [maxChans]bool) {
	if !e.allOff || !slices.Contains(keep[:c.nch], true) {
		return
	}
	for ch := range c.nch {
		if !keep[ch] {
			c.switchChan(ch, false)
		}
	}
	c.pushLEDs()
}

// offAsBefore gives the channels that are off their V/div and offset of before
// AUTO, whose sweep took them all to one scale: nothing of them is shown to have
// been framed. The trigger's channel and the bus's lines keep what AUTO read
// them at.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) offAsBefore(e autoEntry) {
	if c.fe == nil {
		return
	}
	s := c.snap()
	defer s.release()
	for ch := range c.nch {
		if s.chDisp[ch] || ch == s.chOf(s.st.TrigSource) || s.decProto != framecalc.ProtoOff && (ch == s.decChA || framecalc.TwoLine(s.decProto) && ch == s.decChB) {
			continue
		}
		c.setVdivV(ch, e.vdiv[ch])
		c.lv.SetOffset(ch, e.off[ch])
	}
}

// autoGoal is what AUTO frames the signal for in a workspace: the cycles of
// the trigger source across the screen, the most divisions its swing may
// span, and the slowest timebase it may take.
type autoGoal struct {
	tag      string  // the workspace the notice names ("" in SCOPE)
	cycles   float64 // cycles of the signal across the ten divisions
	atLeast  bool    // cycles is a floor (the fastest timebase holding them), else the nearest
	fill     float64 // the most divisions the swing may span (of the eight)
	maxTdiv  float64 // the slowest display timebase (0: any)
	fitTdiv  float64 // the slowest timebase the vertical is fitted at (0: any)
	spectrum bool    // timed on the FFT source, the marker on its fundamental
	centre   bool    // a rising edge at mid-screen
	cursors  bool    // the cursors on one period and the top and base (measureCursors)
	searched bool    // the caller sets the timebase after (AUTO in BUS's search): no display timebase of its own
}

// sparseLooks is the captures more the sweep's slowest step reads while it
// sees no signal.
const sparseLooks = 2

// The workspaces' AUTO framings (REQ-DSO-224). SCOPE shows the waveform: two
// cycles, the swing on about six of the eight divisions - at most 7.2, as
// the detents step 1-2-5 and a 3.3 V logic swing, read to a code at the
// sweep's 2 V/div, must land on 500 mV/div every time. MEASURE takes ten
// cycles for its frequency and statistics, SPECTRUM fifty for a fine
// resolution (on a sampled timebase: the envelope bands from 5 ms/div hold
// no spectrum); both fit the swing as large as stays on the screen, the
// finest volts per code. BUS fits the vertical as it always has and then
// frames the bus itself (busAuto); its fit reads at 1 ms/div at the
// slowest: a bus found only at 10 ms/div (an IR remote) has its swing from
// the sweep already, and the fit's captures at 5 ms/div took 6 s.
var (
	goalScope    = autoGoal{cycles: 2, fill: 7.2, centre: true}
	goalMeasure  = autoGoal{tag: "MEASURE", cycles: 10, atLeast: true, fill: 7.5, centre: true, cursors: true}
	goalSpectrum = autoGoal{tag: "SPECTRUM", cycles: 50, atLeast: true, fill: 7.5, maxTdiv: 2e-3, spectrum: true, centre: true}
	goalBus      = autoGoal{cycles: dispCycles, fill: 6, fitTdiv: 1e-3, searched: true}
)

// measureCursors sets MEASURE's cursors up on the signal AUTO framed, so a
// measurement by hand starts from them: the time cursors on one period from
// the trigger's rising edge (one period before it when the next is off the
// screen), the voltage cursors on the trigger source's top and base as drawn. A
// cursor stays where it was when the signal gives no period or level, or
// the screen is zoomed.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-224
func (c *Controller) measureCursors() {
	m, ok := c.measureChans()
	s := c.snap()
	src := s.chOf(s.st.TrigSource)
	if !ok || m[src] == nil {
		return
	}
	r := m[src]
	var drawn *measure.Result // in the volts the measurement table has
	c.frameFn(func(f *sample.Frame) {
		if f != nil && f.Codes8Len() > 0 && !f.Flags.Has(sample.Envelope) {
			drawn = measureCh(f, s, src)
		}
	})
	pos := s.st.TrigPosFrac
	if !(pos >= 0 && pos <= 1) {
		pos = 0.5
	}
	screen := 10 * s.st.TdivS
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.HasTiming && r.Period > 0 && screen > 0 && s.zoom <= 1 {
		p := r.Period / screen
		a, b := pos, pos+p
		if b > 1 {
			a, b = pos-p, pos
		}
		if a >= 0 && b <= 1 {
			c.curT = [2]float64{(a - pos) * screen, (b - pos) * screen}
		}
	}
	if s.vdivTip(src) > 0 && drawn != nil && drawn.Vtop > drawn.Vbase &&
		cursorYOf(s, drawn.Vtop, src) >= 0 && cursorYOf(s, drawn.Vbase, src) <= 1 {
		c.curV, c.curVCh = [2]float64{s.shown(src, drawn.Vtop), s.shown(src, drawn.Vbase)}, src
	}
}

// autoNoticeFor is how long AUTO's notice says what it did.
const autoNoticeFor = 3 * time.Second

// goalFor is the framing AUTO takes in workspace ws on view: SPECTRUM's
// Bode sweeps its own source, so it frames as SCOPE does.
// TRLC-LINKS: REQ-DSO-224
func goalFor(ws wsview.WS, view int) autoGoal {
	switch {
	case ws == wsview.Measure:
		return goalMeasure
	case ws == wsview.Spectrum && view != viewBode:
		return goalSpectrum
	case ws == wsview.Bus:
		return goalBus
	case ws == wsview.Compare:
		g := goalScope
		g.tag = "COMPARE"
		return g
	}
	return goalScope
}

// autoResult is what a sweep fitted: the trigger source, both channels'
// measurements, the display timebase, how many detents the clipping check
// stepped coarser, and SPECTRUM's span (0: not read).
type autoResult struct {
	src    int
	m      [maxChans]*measure.Result
	tdiv   float64
	clip   int
	spanHz float64
}

// autoNotice is the notice line after AUTO: the cycles on the screen and the
// V/div it fitted ("AUTO: 2 cycles, C1 500mV/div"), SPECTRUM's span and
// marker, and a coarser V/div taken for clipping.
// TRLC-LINKS: REQ-DSO-224, REQ-DSO-225
func autoNotice(g autoGoal, r autoResult, vdivAt func(ch int) float64) string {
	head := "AUTO"
	if g.tag != "" {
		head += " (" + g.tag + ")"
	}
	parts := []string{}
	if f := r.m[r.src]; has(f) && f.Freq > 0 && r.tdiv > 0 {
		parts = append(parts, g3(f.Freq*r.tdiv*divX)+" cycles")
	}
	if r.spanHz > 0 {
		parts = append(parts, "span "+si(r.spanHz, "Hz"))
	}
	if g.spectrum && has(r.m[r.src]) && r.m[r.src].Freq > 0 {
		parts = append(parts, "marker "+si(r.m[r.src].Freq, "Hz"))
	} else {
		for ch := range r.m {
			if has(r.m[ch]) {
				parts = append(parts, fmt.Sprintf("C%d %s/div", ch+1, si(vdivAt(ch), "V")))
			}
		}
	}
	if r.clip > 0 {
		parts = append(parts, "coarser: it clipped")
	}
	return head + ": " + strings.Join(parts, ", ")
}

// vdivAt is a channel's V/div at the probe tip.
// TRLC-LINKS: REQ-DSO-224
func (c *Controller) vdivAt(ch int) float64 {
	if c.fe == nil {
		return noFrontEnd.vdiv
	}
	return c.fe.VdivV(ch) * c.fe.ProbeFactor(ch)
}

// displayTdiv is the ladder timebase g shows a signal of frequency f on: the
// nearest to g's cycles, or for a floor the fastest holding them, no slower
// than g's slowest.
// TRLC-LINKS: REQ-DSO-224
func (c *Controller) displayTdiv(g autoGoal, f float64) float64 {
	target := g.cycles / f / divX
	tds := slices.Sorted(slices.Values(c.tdivs))
	if len(tds) == 0 {
		return target
	}
	td := target
	if g.atLeast {
		td = tds[len(tds)-1]
		for _, t := range tds {
			if t >= target*0.98 {
				td = t
				break
			}
		}
	}
	if g.maxTdiv > 0 && td > g.maxTdiv {
		td = tds[0]
		for _, t := range tds {
			if t <= g.maxTdiv*1.001 {
				td = t
			}
		}
	}
	return td
}

// spectrumAuto finishes AUTO in SPECTRUM: the marker on the fundamental of
// the FFT source and the span the spectrum reaches at the timebase taken.
// TRLC-LINKS: REQ-DSO-224
func (c *Controller) spectrumAuto(stop chan struct{}, r *autoResult) {
	if f := r.m[r.src]; has(f) && f.Freq > 0 {
		c.mu.Lock()
		c.ui.specF, c.ui.specFSet = f.Freq, true
		c.mu.Unlock()
	}
	if e, ok := c.eng.(spectrumViewLeaser); ok {
		e.LeaseSpectrumView(3 * time.Second)
	}
	for range 2 { // the fit stands whether they come or not
		if came, _ := c.frameAfter(stop); !came {
			return
		}
	}
	if c.frameFn == nil {
		return
	}
	c.frameFn(func(f *sample.Frame) {
		if f == nil {
			return
		}
		if sp, ok := framecalc.Spectrum(f, r.src, f.SampleS); ok {
			r.spanHz = sp.SpanHz
		}
	})
}

// autosetSweep is the autoset sweep: the signal found, the vertical fitted
// and centred for g, an edge trigger at the midpoint, g's cycles on screen,
// and no trace left clipped. It reports what it fitted, and false for no
// signal or cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224, REQ-DSO-225
func (c *Controller) autosetSweep(stop chan struct{}, g autoGoal) (autoResult, bool) {
	var res autoResult
	if !c.awaitDetection(stop) {
		return res, false
	}
	defer c.logFit(time.Now())
	entry := c.eng.Snapshot()
	restore := c.entryScale(entry)
	// No-signal exit: restore the scale and show a brief "no signal" banner.
	noSignal := func() {
		restore()
		c.mu.Lock()
		c.autosetMsg = "AUTOSET: no signal"
		c.mu.Unlock()
		c.pushLEDs()
		c.waitFrames(stop, 2) // hold the note briefly (cancelable)
	}
	c.eng.SetNorm(false)
	c.eng.SetRunning(true)
	c.mu.Lock()
	c.norm, c.running = false, true // keep the shadows in step (RUN/STOP + LEDs)
	c.mu.Unlock()
	slow, slowS := c.leaveSlowBand(entry)
	c.edgeOnGeneralImage() // the sweep measures on the general image, edge-triggered

	// 1. Coarse vertical first so nothing is railed (a clipped trace measures as
	//    ~0 Vpp and can't be fit), then sweep the timebase fast→slow to find the
	//    signal (an unknown frequency needs a scale where a few cycles are on
	//    screen and native — not decimated — so the frequency reads true).
	if c.fe != nil {
		for ch := range c.nch {
			// 2 V/div at the probe tip: ±8 V unclipped. The detents are the
			// BNC's: with a 10x probe 2 V/div there was 20 V/div at the tip,
			// a 3.3 V logic swing four codes, and AUTO found no signal.
			c.setVdiv(ch, nearestLadderStep(c.ladder(ch), 2.0/c.fe.ProbeFactor(ch)))
			c.lv.SetOffset(ch, 0)
		}
	}
	// From a slow band, wait for a real per-sample frame, so the sweep begins
	// from a clean decimated state (autoset from ≥5 ms/div used to converge on
	// a low aliased frequency).
	if slow && !c.waitBandFrame(stop, slowS) {
		return res, false
	}
	sw, ok := c.autoSweepFind(stop)
	if !ok {
		return res, false
	}
	if sw.found == nil || sw.found.Freq <= 0 && sw.found.Vpp < refineMinVpp {
		noSignal() // restore the user's scale + tell them nothing was found
		return res, false
	}

	// 1b. One capture of a long window widens each channel's swing: levels that
	//     change slower than the frequency found never showed in the sweep's
	//     fast captures (an ARINC 429 line without the bandwidth limit, found
	//     on its 50 MHz NULL toggle at 1us/div, read +-0.38 V there, fitted
	//     200mV/div, and its 3.3 V data level ran off the screen).
	if !c.autoWidenSwing(stop, &sw) {
		return res, false
	}
	found, swing, timed := sw.found, sw.swing, sw.timed

	// 2. Fit the VERTICAL from a window holding MANY cycles: a short capture of an
	//    aperiodic/serial signal (UART, a bursty stream) can miss the full swing,
	//    under-reading Vpp — which then picks a too-sensitive V/div that CLIPS.
	//    Measuring over ~30 cycles captures the true min/max regardless of pattern.
	fit := sw.foundTd // a clear swing that no capture timed: where it was seen
	if found.Freq > 0 {
		fit = (measCycles / found.Freq) / divX
	}
	if g.fitTdiv > 0 {
		fit = min(fit, g.fitTdiv)
	}
	ss := c.setTdivNearest(fit)
	if !c.waitBandFrame(stop, ss) {
		return res, false
	}
	m, _ := c.measureChans()
	for ch := range m {
		timed[ch] = timed[ch] || has(m[ch]) && m[ch].Freq > 0
		// A bursty bus (FlexRay: two frames each 240 us, idle high between)
		// can leave this capture without its burst: a flat line read as a few
		// tens of mV fitted 100 mV/div and pushed the trace off the screen.
		m[ch] = widestSwing(m[ch], swing[ch])
		swing[ch] = m[ch]
	}
	// A channel that showed no frequency and no more swing than noise is a
	// quiet line, or a pulse slower than every capture so far (a 10 Hz pulse
	// beside a 1 kHz square, seen at one level): fitted, its level went off
	// the screen when the other came. It keeps the sweep's 2 V/div at 0 V,
	// where either level of a logic line shows, and is fitted no further.
	if c.fe != nil {
		for ch := range c.nch {
			if has(m[ch]) && !timed[ch] && swing[ch].Vpp < refineMinVpp {
				c.lv.SetOffset(ch, 0)
				m[ch], swing[ch] = nil, nil
			}
		}
	}
	if noneHas(m) {
		noSignal()
		return res, false
	}

	if c.fe != nil && !c.autoFitVertical(stop, m, swing, g) {
		return res, false
	}

	// 3c. Coarsen off the screen edge: on the sensitive ×1 ranges (V/div ≤ 200 mV,
	//     attenuator bit off) the vertical offset DAC is DEAD — its code moves but
	//     the trace does not — so a small AC riding a large DC lands there (the AC
	//     fits) yet the DC can't be pulled to centre. detentForVpp only sees the AC,
	//     so it has no way to know. That off-screen trace shows up two ways: a hard
	//     ADC RAIL (codes pinned ≤1/≥254), OR — when the large DC SATURATES THE
	//     FRONT-END AMP before the ADC — the trace pins at the screen EDGE (mean
	//     ~251, ~+4.9 div) while the codes never quite reach the rail. So coarsen
	//     while the trace is either railed OR still > 2.5 div off centre after the
	//     offset nudge, OR clipped (a stretch of it past the screen's top or
	//     bottom, which a capture missing part of the swing does not judge by its
	//     centre): step up one detent (coarser) and re-centre. Each step is
	//     model-independent (re-measure Vpp/midpoint at the new V/div, re-run the
	//     midpoint offset + the rawCenterErr nudge from 3b). This walks a DC-heavy
	//     signal onto an ATTENUATED range (V/div ≥ 500 mV) where the offset actually
	//     works. Bounded by the detent count so it can never spin.
	if c.fe != nil && !c.autoCoarsenOffScreen(stop, m, &swing, g, &res) {
		return res, false
	}

	// 3d. SPECTRUM is timed on the FFT source: a slower signal there than the
	//     one the sweep found shows no frequency at the fit's timebase, so it
	//     is looked for on slower ones.
	if g.spectrum {
		c.mu.Lock()
		fs := c.chOf(c.fftSrc)
		c.mu.Unlock()
		if !c.freqOn(stop, fs) {
			return res, false
		}
	}

	// 4. Trigger: re-measure the now-centred trace and put an EDGE trigger at its
	//    midpoint (this is why it must be measured AFTER the vertical settles —
	//    else the level lands off-screen).
	steady, ok := c.autoTime(stop, &m, &swing)
	if !ok {
		return res, false
	}
	src, ok := c.autoTrigger(stop, m, g)
	if !ok {
		return res, false
	}
	res.src, res.m = src, m
	if !has(m[src]) {
		return res, true
	}

	// 5. Finally, set the DISPLAY timebase to g's cycles of the (accurately
	//    measured) signal. The trigger level is in volts, so this timebase
	//    change does not disturb it. A searched goal's caller sets the
	//    timebase next: the clipping check below reads the fit's.
	if f := m[src].Freq; f > 0 && !g.searched && !c.autoDisplayTimebase(stop, src, f, steady[src], m, swing, g, &res) {
		return res, false
	}

	// 6. The clipping check on the screen AUTO leaves, over a few captures: a
	//    capture at the fit's timebase can miss part of the swing (a bus's rare
	//    level, a burst), so a trace that still runs past the screen's top or
	//    bottom steps one detent coarser and re-centres, at most twice, and the
	//    trigger follows.
	if c.fe != nil {
		again, ok := c.autoClipCheck(stop, &swing, g, &res)
		if !ok {
			return res, false
		}
		if again {
			for ch := range m {
				m[ch] = widestSwing(m[ch], swing[ch])
			}
			src, ok := c.autoTrigger(stop, m, g)
			if !ok {
				return res, false
			}
			res.src, res.m = src, m
		}
	}
	return res, true
}

// leaveSlowBand moves a sweep that starts on an envelope or roll band (from
// 5 ms/div) to a decimated one (slow), sampled every sampleS: the direct jump
// to 1 us/div passes a slow, envelope-publishing state, and the first
// measurable frame can arrive aliased. It goes before the trigger's step back
// to an edge: at 50 ms/div the edge rolls, a roll keeps the image it started
// on, and the wait for the general one ran its whole ten seconds.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) leaveSlowBand(entry instrument.Stats) (slow bool, sampleS float64) {
	if entry.TdivS < 5e-3 {
		return false, 0
	}
	return true, c.setTdivNearest(500e-6)
}

// entryScale snapshots the scale autoset starts from (entry the engine's
// state then) and returns what restores it, so a no-signal sweep does not
// abandon the user on the coarse sweep state.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) entryScale(entry instrument.Stats) (restore func()) {
	entryTdiv := entry.TdivS
	var entryVdiv, entryOff [maxChans]float64
	if c.fe != nil {
		for ch := range c.nch {
			entryVdiv[ch], entryOff[ch] = c.fe.VdivV(ch), c.fe.OffsetReqV(ch)
		}
	}
	return func() {
		if entryTdiv > 0 {
			c.setTdivNearest(entryTdiv)
		}
		if c.fe != nil {
			for ch := range c.nch {
				c.setVdivV(ch, entryVdiv[ch])
				c.lv.SetOffset(ch, entryOff[ch])
			}
		}
	}
}

// autoWidenSwing is autoset's step 1b: one capture of a long window widens
// each channel's swing (sw's), levels that change slower than the frequency
// found never showing in the sweep's fast captures. It returns false when
// cancelled.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) autoWidenSwing(stop chan struct{}, sw *autoSweep) bool {
	if sw.foundTd >= swingTdiv {
		return true // the sweep's own window was as long
	}
	ss := c.setTdivNearest(swingTdiv)
	if !c.waitBandFrame(stop, ss) {
		return false
	}
	ms, _ := c.measureChans()
	for ch := range ms {
		if has(ms[ch]) {
			sw.timed[ch] = sw.timed[ch] || ms[ch].Freq > 0
			sw.swing[ch] = widestSwing(sw.swing[ch], ms[ch])
		}
	}
	return true
}

// autoFitVertical is autoset's steps 3 to 3b: each channel with a signal
// fitted and centred for g, refined at the fitted V/div, and its centre
// nudged where the trace landed. It returns false when cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-225
func (c *Controller) autoFitVertical(stop chan struct{}, m, swing [maxChans]*measure.Result, g autoGoal) bool {
	// 3. Vertical: fit Vpp into g's divisions, centred on the MIDPOINT
	//    (Vmax+Vmin)/2 — NOT the mean, which for a duty-cycled signal (UART idles
	//    high) skews toward a rail and would push the other rail off-screen.
	for ch := range c.nch {
		if !has(m[ch]) {
			continue
		}
		p := c.fe.ProbeFactor(ch)
		c.setVdiv(ch, ladderStepFor(c.ladder(ch), m[ch].Vpp/p, g.fill))
		c.lv.SetOffset(ch, -(m[ch].Vmax+m[ch].Vmin)/2/p)
	}
	if !c.waitFrame(stop) {
		return false
	}

	// 3a. Refine: the sweep read the swing at 2 V/div, 80 mV a code, and a
	//     3.3 V logic swing read a code or two wide fitted 1 V/div one time
	//     and 500 mV/div the next. Read again at the fitted V/div, when the
	//     capture holds the swing (a bursty or fast bus's may not), and take
	//     a finer detent that fits.
	if _, ok := c.refineVertical(stop, m, swing, g); !ok {
		return false
	}

	// 3b. Close the loop on centring: the offset-DAC volts→code model drifts across
	//     detents (up to a couple divisions), so read where the trace ACTUALLY
	//     landed and nudge the offset to bring the mean to screen centre. This is
	//     model-independent — it works off the raw codes. A larger fill leaves
	//     less room above and below, so it centres closer.
	for ch := range c.nch {
		if !has(m[ch]) {
			continue
		}
		c.nudgeCentre(ch, swing[ch], g)
	}
	return c.waitFrame(stop)
}

// autoSweep is what autoset's sweep found: the result found (nil for
// none), each channel's widest swing and whether a capture timed it, and
// the sweep step the signal was found at.
type autoSweep struct {
	found   *measure.Result
	swing   [maxChans]*measure.Result
	timed   [maxChans]bool
	foundTd float64
}

// restShare is the share of a swing already seen under which a finer read shows
// the signal at rest.
const restShare = 0.25

// autoSweepTdivs are the timebases the sweep steps through, fast to slow.
var autoSweepTdivs = []float64{1e-6, 1e-5, 1e-4, 1e-3, 1e-2}

// autoSweepFind is autoset's search for the signal: the timebase swept fast
// to slow until a channel shows its frequency. A signal under a few codes
// at 2 V/div (a 3.3 V logic line through a 10x probe whose factor reads 1x,
// as Default setup leaves it) is looked for again at 200 mV/div at the tip
// before AUTO says there is none. It returns false when cancelled.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) autoSweepFind(stop chan struct{}) (autoSweep, bool) {
	var sw autoSweep
	if !c.firstCapture(stop) {
		return sw, false
	}
	for pass, tip := range []float64{2.0, 0.2} {
		if pass > 0 {
			if c.fe == nil || (sw.found != nil && sw.found.Freq > 0) {
				break
			}
			seen := sw.swing
			sw = autoSweep{foundTd: sw.foundTd}
			for ch := range c.nch {
				p := c.fe.ProbeFactor(ch)
				if r := seen[ch]; has(r) && r.Vpp >= refineMinVpp {
					// a swing seen whole and only not timed (a burst): read finer,
					// not cut off at a scale for a few codes
					sw.swing[ch] = r
					c.setVdiv(ch, ladderStepFor(c.ladder(ch), r.Vpp/p, goalMeasure.fill))
					c.lv.SetOffset(ch, -(r.Vmax+r.Vmin)/2/p)
					continue
				}
				c.setVdiv(ch, nearestLadderStep(c.ladder(ch), tip/p))
				c.lv.SetOffset(ch, 0)
			}
		}
		for _, td := range autoSweepTdivs {
			m, small, ok := c.autoSweepLook(stop, pass, td)
			if !ok {
				return sw, false
			}
			if small {
				break
			}
			// every step's capture counts towards the swing: a pulse slower than
			// the screen shows one level in one capture and the other in the next
			for ch := range m {
				if pass > 0 && has(m[ch]) && has(sw.swing[ch]) && sw.swing[ch].Vpp >= refineMinVpp && m[ch].Vpp < restShare*sw.swing[ch].Vpp {
					m[ch] = nil // the noise of a burst's rest, read finer: its frequency is none
				}
				sw.timed[ch] = sw.timed[ch] || has(m[ch]) && m[ch].Freq > 0
				m[ch] = widestSwing(m[ch], sw.swing[ch])
				sw.swing[ch] = m[ch]
			}
			if ch, ok := foundChannel(m, td == autoSweepTdivs[len(autoSweepTdivs)-1]); ok {
				sw.found, sw.foundTd = m[ch], td
				break
			}
		}
	}
	return sw, true
}

// firstCapture waits for a scope that has captured nothing yet, no longer than
// captureGap: it runs, and a busy processor's first capture can take seconds. A
// sweep without one judged nothing at every step, found no signal, or went on to
// 200 mV/div, where a 3.3 V line is cut off: AUTO ends then. It returns false
// when cancelled or ended.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) firstCapture(stop chan struct{}) bool {
	if c.frameFn == nil {
		return true
	}
	for end := time.Now().Add(captureGap); time.Now().Before(end); {
		there := false
		c.frameFn(func(f *sample.Frame) { there = f != nil })
		if there {
			return true
		}
		select {
		case <-stop:
			return false
		case <-time.After(20 * time.Millisecond):
		}
	}
	return c.endDry()
}

// autoSweepLook is one step of the sweep: the timebase td set and its
// capture measured. small reports a first-pass capture of a signal
// switching a few codes, which the 200 mV/div pass times; ok is false when
// cancelled.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) autoSweepLook(stop chan struct{}, pass int, td float64) (m [maxChans]*measure.Result, small, ok bool) {
	select {
	case <-stop:
		return m, false, false
	default:
	}
	ss := c.setTdivNearest(td)
	if !c.waitBandFrame(stop, ss) {
		return m, false, false
	}
	m, _ = c.measureChans()
	// A signal switching a few codes at 2 V/div, with none larger
	// beside it, is timed by the 200 mV/div pass: the steps left here
	// read the same few codes (a 3.3 V bus through a 10x probe set as
	// 1x spent 1.5 s, and 4.5 s with the slowest step's extra looks,
	// before that pass began).
	if pass == 0 && c.fe != nil && !fq2(m) && c.smallActive() {
		return m, true, true
	}
	// The slowest step reads up to two captures more while it sees
	// nothing: a bus that sends a 23 ms frame every 120 ms (an IR
	// remote) is missed by a 100 ms screen now and then. The last
	// pass's, while nothing is timed: a quiet line's noise at
	// 200 mV/div reads as a swing, and an IR bus was left unfound.
	lastPass := pass == 1 || c.fe == nil
	missing := func() bool { return noneHas(m) || lastPass && !fq2(m) }
	if td != autoSweepTdivs[len(autoSweepTdivs)-1] || !missing() {
		return m, false, true
	}
	// whole records, not the roll view's chunks with their gaps
	e, leased := c.eng.(searchViewLeaser)
	if leased {
		defer e.LeaseSearchView(0) // cancelled too: the live view is back at once
	}
	for k := 0; k < sparseLooks && missing(); k++ {
		if leased {
			e.LeaseSearchView(searchLease)
		}
		if !c.waitFrames(stop, 2) {
			return m, false, false
		}
		m, _ = c.measureChans()
	}
	return m, false, true
}

// foundChannel reports whether a sweep step found the signal, and on which
// channel. "Found" requires a measurable FREQUENCY at this band, not just
// amplitude: a low-duty pulse train (e.g. a 400 µs-period, 100 µs-wide
// pulse) shows only a brief edge at a fast band — enough amplitude to trip
// a Vpp test but NO visible period, so autoset would lock a far-too-fast
// timebase and read no frequency. Requiring Freq>0 makes the sweep continue
// to a band where the repetition is actually resolved. The LAST (slowest)
// sweep step falls back to amplitude-only so a genuinely aperiodic-looking
// capture is still fitted rather than lost.
// TRLC-LINKS: REQ-DSO-137
func foundChannel(m [maxChans]*measure.Result, lastStep bool) (int, bool) {
	fq := func(r *measure.Result) bool { return has(r) && r.Freq > 0 }
	if !fq2(m) && (!lastStep || noneHas(m)) {
		return 0, false
	}
	if !fq2(m) {
		return strongerCh(m), true
	}
	// prefer the channel that actually has timing
	return strongestBy(m, fq), true
}

// autoCoarsenOffScreen is autoset's step 3c: each channel's trace still
// railed, clipped or off the screen's centre steps one detent coarser and
// re-centres, bounded by the detent count. It returns false when cancelled.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) autoCoarsenOffScreen(stop chan struct{}, m [maxChans]*measure.Result, swing *[maxChans]*measure.Result, g autoGoal, res *autoResult) bool {
	for ch := range c.nch {
		if !has(m[ch]) {
			continue
		}
		for range len(c.ladder(ch)) {
			clip := c.clipped(ch)
			if !clip && !c.offScreenFor(ch, swing[ch]) {
				break // trace is on-screen AND centred — nothing to coarsen
			}
			stepped, ok := c.coarsen(stop, ch, swing, g)
			if !ok {
				return false
			}
			if !stepped {
				break
			}
			if clip {
				res.clip++
			}
		}
	}
	return true
}

// nearCycles is the share of g's cycles that counts as all of them: two cycles of
// 10.02 us are no reason to leave 2 us/div on ten divisions.
const nearCycles = 0.95

// showsFreq reports whether channel src reads a frequency in one of a few
// captures: one between two bursts of a clock reads none. ok is false when
// cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func (c *Controller) showsFreq(stop chan struct{}, src int) (timed, ok bool) {
	for i := range timeLooks {
		if i > 0 && !c.nextFrame(stop) {
			return false, false
		}
		if now, _ := c.measureChans(); has(now[src]) && now[src].Freq > 0 {
			return true, true
		}
	}
	return false, true
}

// autoDisplayTimebase is autoset's step 5: the display timebase set to g's
// cycles of frequency f, then the vertical refined on that screen; steady says
// that src's signal repeats. It returns false when cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-225
func (c *Controller) autoDisplayTimebase(stop chan struct{}, src int, f float64, steady bool, m, swing [maxChans]*measure.Result, g autoGoal, res *autoResult) bool {
	ss := c.setTdivNearest(c.displayTdiv(g, f))
	if !c.waitBandFrame(stop, ss) {
		return false
	}
	// The screen must still time the signal: a detent faster than g's
	// cycles may hold too few samples for it (a 150 MHz tone at 1 ns/div is
	// ten samples at 1 GSa/s, and reads no frequency), so step slower, a
	// detent at a time, until it reads.
	for range choose(steady, autoTimeSteps, 0) { // a data line has no frequency to read
		if c.eng.Snapshot().TdivSet() >= g.cycles/f/divX*nearCycles {
			break
		}
		timed, ok := c.showsFreq(stop, src)
		if !ok {
			return false
		}
		if timed {
			break
		}
		next, ok := c.slowerTdiv(c.eng.Snapshot().TdivSet())
		if !ok {
			break
		}
		if !c.waitBandFrame(stop, c.setTdivNearest(next)) {
			return false
		}
	}
	res.tdiv = c.eng.Snapshot().TdivSet()
	// 5a. Refine on the screen AUTO leaves: the fit's capture, filtered at
	//     a slower timebase, read a 1 MHz square's ringing (3.8 V of a
	//     3.4 V swing) and fitted 1 V/div when the sweep timed the screen
	//     by the slower signal on the other channel.
	if c.fe == nil {
		return true
	}
	moved, ok := c.refineVertical(stop, m, swing, g)
	if !ok {
		return false
	}
	for ch := 0; ch < c.nch && moved; ch++ {
		if has(m[ch]) && c.nudgeCentre(ch, swing[ch], g) && !c.waitFrame(stop) {
			return false
		}
	}
	return true
}

// autoClipCheck is autoset's step 6, over autoClipLooks captures: a trace
// still past the screen's top or bottom re-centres or steps one detent
// coarser, at most autoClipSteps times unless railed or wider than the
// screen. again reports a change the trigger must follow; ok is false when
// cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-225
func (c *Controller) autoClipCheck(stop chan struct{}, swing *[maxChans]*measure.Result, g autoGoal, res *autoResult) (again, ok bool) {
	var steps [maxChans]int // each channel's steps, at most autoClipSteps off the rail
	for look := range autoClipLooks {
		if look > 0 && !c.waitFrame(stop) {
			return again, false
		}
		for ch := range c.nch {
			if !has(swing[ch]) {
				continue // (a railed trace measures no swing now: the sweep's says it had one)
			}
			// a trace pinned at the ADC's rail says nothing of how far past it
			// the signal goes, and one whose own span is more than the screen
			// cannot fit (an ARINC 429 line left at 200mV/div spanning 9.8
			// div): those step on past the two
			for ; steps[ch] < len(c.ladder(ch)) && c.clipped(ch) && (steps[ch] < autoClipSteps || c.railing(ch) || c.overScreen(ch)); steps[ch]++ {
				fixed, ok := c.recentreClipped(stop, ch, g)
				if !ok {
					return again, false
				}
				if fixed {
					again = true
					break
				}
				stepped, ok := c.coarsen(stop, ch, swing, g)
				if !ok {
					return again, false
				}
				if !stepped {
					break
				}
				res.clip++
				again = true
			}
		}
	}
	return again, true
}

// detectionWait bounds how long AUTO waits for a bus detection under way.
const detectionWait = 30 * time.Second

// awaitDetection waits (bounded) for a bus detection under way to end before
// the sweep: pressed during BUS entry's detection, both set the timebase and
// the vertical each for itself (the detection's search at the full rate), and
// the one ending last left its own. It returns false when cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (c *Controller) awaitDetection(stop chan struct{}) bool {
	for end := time.Now().Add(detectionWait); time.Now().Before(end); {
		c.mu.Lock()
		busy := c.ui.busDetecting
		c.mu.Unlock()
		if !busy {
			return true
		}
		select {
		case <-stop:
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
	return true
}

// freqOn steps the timebase a decade slower at a time, within the sampled
// bands, until channel ch, showing a signal without a frequency, shows its
// frequency. It returns false when cancelled.
// TRLC-LINKS: REQ-DSO-224
func (c *Controller) freqOn(stop chan struct{}, ch int) bool {
	m, _ := c.measureChans()
	td := c.eng.Snapshot().TdivSet()
	for i := 0; i < 3 && has(m[ch]) && !(m[ch].Freq > 0); i++ {
		if td *= 10; td >= 5e-3 {
			break
		}
		if !c.waitBandFrame(stop, c.setTdivNearest(td)) {
			return false
		}
		m, _ = c.measureChans()
	}
	return true
}

// swingTdiv is the timebase of the long window that widens the sweep's swing
// (10 ms of the signal, decimated).
const swingTdiv = 1e-3

// autoTimeSteps bounds the detents the display timebase steps slower to
// time the signal.
const autoTimeSteps = 3

// slowerTdiv is the ladder's next timebase slower than td.
// TRLC-LINKS: REQ-DSO-224
func (c *Controller) slowerTdiv(td float64) (float64, bool) {
	next, ok := 0.0, false
	for _, t := range c.tdivs {
		if t > td*1.001 && (!ok || t < next) {
			next, ok = t, true
		}
	}
	return next, ok
}

// autoClipSteps bounds the clipping check on the final screen, but for a
// trace at the ADC's rail; it looks at autoClipLooks captures, as a bus's
// level can show in one capture and not the next.
const (
	autoClipSteps = 2
	autoClipLooks = 3
)

// refineMinVpp is the least swing autoset refines: four codes of the
// sweep's 2 V/div at the probe tip; less is a quiet line's noise. The capture at the fitted
// V/div must hold refineShare of the swing: a filtered capture of a fast bus
// read its bits smaller (2.9 V of FlexRay's 3.3 V), refined to 500 mV/div,
// and the bus clipped at the full rate.
const (
	refineMinVpp = 4 * 2.0 / 25
	refineShare  = 0.9
)

// refineVertical reads the swing again at the V/div in use, on several captures
// (fitSpan), and takes the detent that fits g, re-centred, for each channel whose
// captures hold the swing seen: finer or coarser, so that what AUTO leaves does
// not hang on the detent it came from. It reports whether a channel moved; ok
// false when cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func (c *Controller) refineVertical(stop chan struct{}, m, swing [maxChans]*measure.Result, g autoGoal) (moved, ok bool) {
	ls, ok := c.looks(stop, fitLooks, 0, 0, &swing)
	if !ok {
		return false, false
	}
	for ch := range c.nch {
		if !has(m[ch]) || !has(swing[ch]) || swing[ch].Vpp < refineMinVpp || c.clipped(ch) {
			continue
		}
		span, r := fitSpan(ls, ch, swing[ch], g.fill)
		if r == nil {
			continue
		}
		p := c.fe.ProbeFactor(ch)
		if d := ladderStepFor(c.ladder(ch), span/p, g.fill); d != c.vposs()[ch] {
			c.setVdiv(ch, d)
			c.lv.SetOffset(ch, -(r.Vmax+r.Vmin)/2/p)
			moved = true
		}
	}
	if moved && !c.waitFrame(stop) {
		return moved, false
	}
	return moved, true
}

// refineMargin is how much room a finer detent must leave: a swing at the
// edge of g's fill (the bench's 100 kHz square, 3.55 V with its overshoot,
// against 3.6 V at 500mV/div) read one capture finer and the next not.
const refineMargin = 1.03

// nudgeCentre moves a channel's offset so the swing it shows sits at the
// screen's centre, read off the raw codes (centreErrOver), when it is off by
// more than g's fill leaves room for.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func (c *Controller) nudgeCentre(ch int, swing *measure.Result, g autoGoal) bool {
	errDiv, full := c.centreErrOver(ch, swing) // +ve => trace sits above centre
	tol := min(0.4, (8-g.fill)/2*0.6)
	if !full || math.Abs(errDiv) <= tol {
		return false
	}
	vdiv := c.fe.RangeV(ch) // raw-code divisions are on the analog range
	c.lv.SetOffset(ch, c.fe.OffsetReqV(ch)-errDiv*vdiv)
	return true
}

// overScreen reports a channel whose trace spans more than the screen's
// eight divisions (1 % trimmed each end): no offset fits it.
// TRLC-LINKS: REQ-DSO-225
func (c *Controller) overScreen(ch int) bool {
	_, span := c.rawCentre(ch)
	return float64(span) > 8*c.codesPerDiv(ch)
}

// recentreClipped centres a clipped trace whose own span fits g's fill: it
// runs past the screen's edge off centre, and centred it fits (an ARINC 429
// line without the bandwidth limit, its NULL a 50 MHz toggle, was left 2 div
// high at 500mV/div after two coarser steps). A trace at the ADC's rail shows
// part of its span: centring that brings the rest in sight, or the step
// coarser that follows does. fixed reports it no longer clips; ok false when
// cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-225
func (c *Controller) recentreClipped(stop chan struct{}, ch int, g autoGoal) (fixed, ok bool) {
	errDiv, span := c.rawCentre(ch)
	if span <= 0 || float64(span) > g.fill*c.codesPerDiv(ch) || math.Abs(errDiv) < 0.2 {
		return false, true
	}
	c.lv.SetOffset(ch, c.fe.OffsetReqV(ch)-errDiv*c.fe.RangeV(ch))
	if !c.waitFrame(stop) {
		return false, false
	}
	return !c.clipped(ch), true
}

// coarsen steps a channel one detent coarser and re-centres it there on the
// widest swing seen: the capture that clipped (its rail a bound of the swing)
// and the one at the new V/div widen sw[ch] first, as a capture of a bus
// shows a level the last did not. Then the raw-code nudge. stepped is false
// at the coarsest detent or with the signal gone; ok false when cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-225
func (c *Controller) coarsen(stop chan struct{}, ch int, sw *[maxChans]*measure.Result, g autoGoal) (stepped, ok bool) {
	snap := c.vposs()
	if snap[ch] >= len(c.ladder(ch))-1 {
		return false, true // already the coarsest detent — can't fit it any better
	}
	m0, _ := c.measureChans()
	sw[ch] = widestSwing(m0[ch], sw[ch])
	c.setVdiv(ch, snap[ch]+1) // one detent coarser
	if !c.waitFrame(stop) {
		return false, false
	}
	mc, _ := c.measureChans() // re-measure Vpp/midpoint at the new V/div
	mc[ch] = widestSwing(mc[ch], sw[ch])
	if !has(mc[ch]) {
		return false, true
	}
	sw[ch] = mc[ch]
	p := c.fe.ProbeFactor(ch)
	c.lv.SetOffset(ch, -(mc[ch].Vmax+mc[ch].Vmin)/2/p) // re-centre on midpoint
	if !c.waitFrame(stop) {
		return false, false
	}
	if c.nudgeCentre(ch, sw[ch], g) { // close the loop on centring (as in 3b)
		if !c.waitFrame(stop) {
			return false, false
		}
	}
	return true, true
}

// autoTrigger puts an EDGE trigger at the midpoint of the fitted trace (m) on
// the source AUTO times the screen by (SPECTRUM: the FFT source
// when it shows a frequency), rising at mid-screen for g.centre, then checks
// the comparator fires there. It returns the source; ok false when cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func (c *Controller) autoTrigger(stop chan struct{}, m [maxChans]*measure.Result, g autoGoal) (src int, ok bool) {
	src = autosetTrigSource(m)
	if g.spectrum {
		c.mu.Lock()
		fs := c.chOf(c.fftSrc)
		c.mu.Unlock()
		if has(m[fs]) && m[fs].Freq > 0 {
			src = fs
		}
	}
	if !has(m[src]) {
		return src, true
	}
	// The board maps tip volts to its DAC with the source's calibration at
	// this V/div (the global fit without a front end).
	mid := c.shownV(src, c.offIdle(src, m[src]))
	c.lv.SetTrigLevel(mid, src)
	c.eng.SetTrigSource(src)
	c.eng.SetTrigType(0) // EDGE
	if g.centre {
		c.eng.SetTrigSlope(true)
		_ = c.setTrigPos(0.5)
	}

	// VERIFY the level actually fires the comparator, closed-loop. The
	// code←volts fit above is exact only at 1–2 V/div; at other detents the
	// comparator's real mapping shifts and the computed code can land outside
	// the signal's band — the display then free-runs untriggered (honest, but
	// not what AUTO promises). Rather than model every detent, probe the
	// hardware: if the comparator isn't firing, scan the code range and centre
	// on the band that fires (WYSIWYG — same discipline as the level recommit).
	if !c.verifyTrigLevel(stop, mid, m[src]) {
		return src, false
	}
	select {
	case <-stop:
		return src, false
	default:
	}
	return src, true
}

// trigFiring reports whether the comparator fired on most recent captures.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) trigFiring() bool {
	var log []engine.AcqSample
	if lg, ok := c.eng.(acqLogger); ok {
		log, _ = lg.AcqLog(4)
	}
	if c.eng.Snapshot().BandKind == "sram" && c.frameFn != nil {
		fired := false
		c.frameFn(func(f *sample.Frame) { fired = f != nil && f.Status.Coherent && f.Status.Triggered })
		return fired
	}
	n := 0
	for _, e := range log {
		if e.SawTrig {
			n++
		}
	}
	return n >= 2 && len(log) >= 2
}

// offIdle is the trigger level for a signal of swing r on channel ch: its
// middle, unless the signal rests there (a burst about 0 V, a line with a
// level between its two): in the noise of the rest the trigger would fire at
// any time, so the level is half-way from the middle to the top.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) offIdle(ch int, r *measure.Result) float64 {
	mid := (r.Vmax + r.Vmin) / 2
	rests := false
	st := c.eng.Snapshot()
	c.frameFn(func(f *sample.Frame) {
		if f == nil || f.Flags.Has(sample.Envelope) {
			return
		}
		sig := f.Codes8(ch)
		sig = sig[:min(max(f.Len(), 0), len(sig))]
		vpc, offV := c.tipScale(f, ch, &st)
		at, band := (mid+offV)/vpc+sample.Mid8, max(1, idleBand*r.Vpp/vpc)
		n := 0
		for _, v := range sig {
			if math.Abs(float64(v)-at) <= band {
				n++
			}
		}
		rests = float64(n) > idleShare*float64(len(sig))
	})
	if rests {
		return mid + r.Vpp/4
	}
	return mid
}

// A signal rests at a level where more than idleShare of a capture lies
// within idleBand of its swing about it (a triangle has a tenth there); a
// trigger level found by trying keeps as far from the swing's ends, where the
// noise of a resting line fires too.
const (
	idleBand  = 0.05
	idleShare = 0.25
)

// verifyTrigLevel checks the committed level fires; if not, it scans the
// level's range and centres the level on the empirically-firing band inside
// the swing of.
// Returns false only when cancelled; a no-fire-anywhere signal keeps the
// computed level (a quiet or non-repetitive input legitimately never fires —
// AUTO free-runs).
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) verifyTrigLevel(stop chan struct{}, computed float64, of *measure.Result) bool {
	if !c.waitFrames(stop, 2) {
		return false
	}
	if c.trigFiring() {
		return true // the fit was right at this detent — nothing to do
	}
	src := c.chOf(c.eng.Snapshot().TrigSource)
	var fires []float64
	for _, v := range c.trigScanLevels() {
		c.lv.SetTrigLevel(v, src)
		if !c.waitFrame(stop) {
			return false
		}
		if c.trigFiring() && v > of.Vmin+idleBand*of.Vpp && v < of.Vmax-idleBand*of.Vpp {
			fires = append(fires, v)
		}
	}
	pick := computed
	if len(fires) > 0 {
		pick = fires[len(fires)/2] // centre of the firing band
	}
	c.lv.SetTrigLevel(pick, src)
	return true
}

// waitFrames waits for n frames in turn (waitFrame), returning false if
// autoset was cancelled during a wait.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) waitFrames(stop chan struct{}, n int) bool {
	for range n {
		if !c.waitFrame(stop) {
			return false
		}
	}
	return true
}

// waitFrame sleeps ~one publish interval so a frame at the new scale exists,
// returning false if autoset was cancelled during the wait, or no capture came
// for as long as sweepPatience waits: then it ends, and says so.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) waitFrame(stop chan struct{}) bool {
	came, dry := c.frameAfter(stop)
	if dry {
		return c.endDry()
	}
	return came
}

// frameAfter is waitFrame's wait: whether a frame came, and without one whether
// for want of captures (dry) and not for a cancel.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) frameAfter(stop chan struct{}) (came, dry bool) {
	// Autoset measures chronological samples. Renew its own lease (evenly
	// sampled frames; a decimated live capture keeps the sweep fast).
	defer c.fitWaited(c.eng.Snapshot().TdivSet(), time.Now())
	e, leased := c.eng.(sampleViewLeaser)
	if leased {
		e.LeaseSampleView(sweepLease)
	}
	seq0 := c.frameSeq()
	select {
	case <-stop:
		return false, false
	case <-time.After(settleMs * time.Millisecond):
	}
	// A frame published after the change can have been captured before it:
	// measured at the new V/div, it read a wrong midpoint and the offset
	// pushed the trace two divisions off (SPECTRUM draws ~5 frames a
	// second). The second frame published since is captured after it. Where
	// captures take longer than freshWait for the two, the first one that says
	// it was made with the settings of now will do; a frame of other settings
	// is never one (a 2.5 kHz pulse captured every 1.5 s was fitted 2 V/div
	// from the V/div before).
	waits := c.sweepPatience(freshWait)
	for seq0 != 0 {
		seq, other := c.frameNow()
		if !other && seq >= seq0+2 || waits.out() || !other && seq > seq0 && !time.Now().Before(waits.end) {
			break
		}
		if leased {
			e.LeaseSampleView(sweepLease)
		}
		select {
		case <-stop:
			return false, false
		case <-time.After(20 * time.Millisecond):
		}
	}
	// None came since the change: the last one shows other settings, and AUTO
	// fitted the signal by it.
	if seq0 == 0 || !waits.dry() {
		return true, false
	}
	if _, other := c.frameNow(); !other {
		return true, false
	}
	return false, true
}

// endDry ends an AUTO that no captures come to: false, as for one cancelled.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (c *Controller) endDry() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.autoDry = true
	c.toastLocked("AUTO: no captures come - the settings are as before", autoNoticeFor)
	return false
}

// fitWait is what the sweep waited at one of its timebases: n waits, for d.
type fitWait struct {
	tdiv float64
	n    int
	d    time.Duration
}

// fitWaited notes a wait begun at t0 with the timebase at tdiv, for the log.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) fitWaited(tdiv float64, t0 time.Time) {
	d := time.Since(t0)
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := len(c.fitWaits); n > 0 && c.fitWaits[n-1].tdiv == tdiv {
		c.fitWaits[n-1].n++
		c.fitWaits[n-1].d += d
		return
	}
	c.fitWaits = append(c.fitWaits, fitWait{tdiv, 1, d})
}

// logFit logs how long a sweep begun at t0 took, and where: its timebases in
// their order, how often it waited for a capture there and how long.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) logFit(t0 time.Time) {
	c.mu.Lock()
	waits := c.fitWaits
	c.fitWaits = nil
	c.mu.Unlock()
	var b strings.Builder
	for _, w := range waits {
		fmt.Fprintf(&b, " %s/div %dx %dms", si(w.tdiv, "s"), w.n, w.d.Milliseconds())
	}
	c.logf("panel: autoset: the fit took %dms:%s", time.Since(t0).Milliseconds(), b.String())
}

// freshWait is how long waitFrame waits for two frames published after a
// change, before one captured after it will do (patience). sweepLease is the
// sweep's lease of evenly sampled frames, renewed while it waits.
const (
	freshWait  = time.Second
	sweepLease = 3 * time.Second
)

// frameNow is the latest frame's publish number and whether it was captured
// with other settings than the ones set now.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) frameNow() (seq uint64, other bool) {
	st := c.eng.Snapshot()
	c.frameFn(func(f *sample.Frame) {
		if f != nil {
			seq, other = f.Seq, otherCapture(&st, f)
		}
	})
	return seq, other
}

// frameSeq is the latest frame's publish number (0: none or unnumbered).
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) frameSeq() uint64 {
	var seq uint64
	if c.frameFn != nil {
		c.frameFn(func(f *sample.Frame) {
			if f != nil {
				seq = f.Seq
			}
		})
	}
	return seq
}

// readingWait is the longest a measurement asked for just after a setting waits
// for a capture at it: the input settles in 50 ms.
const readingWait = 300 * time.Millisecond

// awaitReading waits until the newest frame's values are readings at the
// settings of now.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-311
func (c *Controller) awaitReading() {
	for end := time.Now().Add(readingWait); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		st, reads := c.eng.Snapshot(), true
		c.frameFn(func(f *sample.Frame) { reads = f == nil || f.Reads(st.Running, st.ScaleGen) })
		if reads {
			return
		}
	}
}

// measureChans reads the latest frame and computes each channel's measurement in
// tip-referred volts (using the CURRENT V/div + offset), plus whether it holds
// real signal.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) measureChans() ([maxChans]*measure.Result, bool) {
	var m [maxChans]*measure.Result
	ok := false
	if c.frameFn == nil {
		return m, false
	}
	c.awaitReading()
	st := c.eng.Snapshot()
	c.frameFn(func(f *sample.Frame) {
		if f == nil || !f.Reads(st.Running, st.ScaleGen) || f.Codes8Len() == 0 || f.Flags.Has(sample.Envelope) {
			return
		}
		ok = true
		m = c.measureFrame(f, &st)
	})
	return m, ok
}

// measureFrame is each channel's measurement in frame f, whose samples are not
// an envelope's, in volts at the probe tip with the settings of st; of a roll with gaps as
// measure.OfFrame has it.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) measureFrame(f *sample.Frame, st *instrument.Stats) (m [maxChans]*measure.Result) {
	valid := min(max(f.Len(), 1), f.Codes8Len())
	for ch := range c.nch {
		sig := f.Codes8(ch)
		if len(sig) < valid {
			continue
		}
		sig = sig[:valid]
		vpc, offV := c.tipScale(f, ch, st)
		m[ch] = measure.OfFrame(f, sig, f.Precision(ch), func(sig []uint8, q []uint16) (r *measure.Result) {
			if q != nil {
				r = measure.ComputeQ8(q, vpc, offV, f.SampleS)
			} else {
				r = measure.Compute(sig, vpc, offV, f.SampleS)
			}
			if f.Content == sample.PeakPairs {
				r = r.WithEnvelopeTiming(sig, vpc, offV, f.SampleS)
			}
			if f.Cond.BandwidthHz > 0 {
				r = ringFree(r, sig, vpc, offV)
			}
			return rippleFree(r, sig, vpc, offV, f.SampleS)
		})
	}
	return m
}

// tipScale is channel ch's volts per code of frame f and its offset, at the
// probe tip, in the engine's snapshot st.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) tipScale(f *sample.Frame, ch int, st *instrument.Stats) (vpc, offV float64) {
	rng, probe := noFrontEnd.rng, 1.0 // volts per code on the analog range
	if c.fe != nil {
		rng, probe = c.fe.RangeV(ch), c.fe.ProbeFactor(ch)
		offV = c.lv.OffsetStagedIn(ch, *st) * probe // calibrated per-detent zero, not the fixed fallback
	}
	return rng / traceCodesPerDiv(f, ch) * probe, offV
}

// rippleFree is r with its frequency read off whole cycles where noise about
// the signal's middle counts as cycles: on a slope that fills the capture
// (a 1 kHz sine burst at 10us/div read 10 MHz, and AUTO left it at 200ns/div)
// or on the level a burst rests at (its 1 kHz was timed in some captures and
// AUTO said "no signal" at the others). A signal's own cycles reach
// rippleBand of the swing from the middle to both sides; without two alike
// there is no frequency.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func rippleFree(r *measure.Result, sig []uint8, vpc, offV, sampleS float64) *measure.Result {
	if r == nil || !(vpc > 0) || !(sampleS > 0) || r.EnvTiming || r.Vpp < refineMinVpp {
		return r
	}
	// the extremes: the histogram's top and base of a burst are its rest
	mid, band := ((r.Vmax+r.Vmin)/2+offV)/vpc+sample.Mid8, rippleBand*r.Vpp/vpc
	small, full := risesThrough(sig, mid, max(1, band/rippleRatio)), risesThrough(sig, mid, band)
	if len(full) > 1 && 2*len(full) >= len(small) {
		return r
	}
	if len(small) < 2 {
		// No cycle reaches a twentieth of the swing: what the measurement timed is
		// noise, unless the signal goes between its top and base and the extremes
		// are a rare spike's: a slope near a sine's peak has its top and base a
		// code or two apart, noise between them, and most of itself outside.
		own, at := (r.Vtop-r.Vbase)/vpc, ((r.Vtop+r.Vbase)/2+offV)/vpc+sample.Mid8
		if !r.HasTiming || shareBeyond(sig, at, max(rippleNoise, own)) < spikeShare && len(risesThrough(sig, at, max(1, rippleBand*own))) > 1 {
			return r
		}
	}
	w := *r
	w.Freq, w.Period, w.HasTiming = 0, 0, false
	for i := len(full) - 1; i > 0; i-- {
		full[i] -= full[i-1]
	}
	if len(full) > 2 {
		gaps := full[1:]
		slices.Sort(gaps)
		p := gaps[len(gaps)/2]
		alike := 0
		for _, g := range gaps {
			if math.Abs(float64(g-p)) <= rippleSpread*float64(p)+1 {
				alike++
			}
		}
		if p > 0 && 2*alike > len(gaps) {
			w.Period, w.HasTiming = float64(p)*sampleS, true
			w.Freq = 1 / w.Period
		}
	}
	return &w
}

// A cycle is a ripple's where it does not reach rippleBand of the swing from
// the middle; the measurement counts one from a rippleRatio-th of that band. Whole cycles are alike within rippleSpread.
const (
	rippleBand   = 0.2
	rippleRatio  = 4
	rippleSpread = 0.1
)

// A spike's samples, those further from the middle of the signal's top and
// base than the two are apart (rippleNoise codes at the least), are under
// spikeShare of a capture.
const (
	spikeShare  = 0.05
	rippleNoise = 4
)

// shareBeyond is the share of sig further than band from mid.
// TRLC-LINKS: REQ-DSO-137
func shareBeyond(sig []uint8, mid, band float64) float64 {
	n := 0
	for _, v := range sig {
		if math.Abs(float64(v)-mid) > band {
			n++
		}
	}
	return float64(n) / float64(max(len(sig), 1))
}

// risesThrough is where sig rises from under mid-band to over mid+band.
// TRLC-LINKS: REQ-DSO-137
func risesThrough(sig []uint8, mid, band float64) (at []int) {
	low := false
	for i, v := range sig {
		switch fv := float64(v); {
		case fv < mid-band:
			low = true
		case low && fv > mid+band:
			low = false
			at = append(at, i)
		}
	}
	return at
}

// ringFree is r of a filtered decimated capture without the filter's ringing
// on a two-level signal's edges: the extremes held within ringAllow of the
// step past its top and base. The sweep's captures are filtered, and a 3.3 V
// square read 3.8 V there (the screen's trace, 3.4 V) and fitted 1 V/div. A
// signal with most of its samples elsewhere than its two levels keeps its
// extremes.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func ringFree(r *measure.Result, sig []uint8, vpc, offV float64) *measure.Result {
	if r == nil || !(vpc > 0) {
		return r
	}
	a := r.Vtop - r.Vbase
	if !twoLevel(r, sig, vpc, offV) {
		return r
	}
	w := *r
	w.Vmax, w.Vmin = min(r.Vmax, r.Vtop+ringAllow*a), max(r.Vmin, r.Vbase-ringAllow*a)
	w.Vpp = w.Vmax - w.Vmin
	return &w
}

// twoLevel reports whether r, measured on sig, is a two-level signal: most
// of its samples at its top or its base.
// TRLC-LINKS: REQ-DSO-224, REQ-DSO-225
func twoLevel(r *measure.Result, sig []uint8, vpc, offV float64) bool {
	if r == nil || !(r.Vtop > r.Vbase) || !(vpc > 0) || len(sig) == 0 {
		return false
	}
	a := r.Vtop - r.Vbase
	code := func(v float64) float64 { return (v+offV)/vpc + 128 }
	top, base, band := code(r.Vtop), code(r.Vbase), max(levelBand*a/vpc, 1)
	n := 0
	for _, v := range sig {
		if fv := float64(v); math.Abs(fv-top) <= band || math.Abs(fv-base) <= band {
			n++
		}
	}
	return float64(n) >= twoLevelShare*float64(len(sig))
}

// A two-level signal (twoLevel) holds twoLevelShare of its samples within
// levelBand of its step at its top or base (a sine about 30 %, a square
// ringing on a hundred edges a screen more than half); its fit allows
// ringAllow of the step past each (a fast edge's own overshoot on the
// screen's trace).
const (
	levelBand     = 0.05
	twoLevelShare = 0.5
	ringAllow     = 0.02
)

// rawCentre is rawCenterErr and the trimmed span (codes) it was read over.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) rawCentre(ch int) (errDiv float64, span int) {
	c.frameFn(func(f *sample.Frame) {
		if f == nil {
			return
		}
		sig := f.Codes8(ch)
		valid := f.Len()
		if valid < 1 || valid > len(sig) {
			valid = len(sig)
		}
		if valid < 8 {
			return
		}
		var h [256]int
		for _, v := range sig[:valid] {
			h[v]++
		}
		trim := valid / 100 // ignore the extreme 1% each end
		lo, hi, acc := 0, 255, 0
		for i := range 256 {
			if acc += h[i]; acc > trim {
				lo = i
				break
			}
		}
		acc = 0
		for i := 255; i >= 0; i-- {
			if acc += h[i]; acc > trim {
				hi = i
				break
			}
		}
		errDiv, span = (float64(lo+hi)/2-sample.Mid8)/traceCodesPerDiv(f, ch), hi-lo
	})
	return errDiv, span
}

// centreErrOver is rawCenterErr when the latest capture holds most of swing,
// the channel's widest swing seen (volts): a capture of a bursty bus's idle
// line alone reads its rail as the midpoint, and centring on it put the
// burst's other rail near the screen's edge. full is false for such a
// capture, whose midpoint says nothing.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) centreErrOver(ch int, swing *measure.Result) (errDiv float64, full bool) {
	errDiv, span := c.rawCentre(ch)
	if !has(swing) || c.fe == nil {
		return errDiv, true
	}
	volts := float64(span) * c.fe.RangeV(ch) / c.codesPerDiv(ch) * c.fe.ProbeFactor(ch)
	return errDiv, volts >= 0.7*swing.Vpp
}

// railing reports whether a channel's trace is clipped against a rail: more than
// ~5% of its valid samples pinned at an extreme code (≤1 or ≥254, or the ends of
// a converter whose range is less than the view: railCodes). A DC-heavy
// signal parked on a sensitive ×1 range (V/div ≤ 200 mV, where the offset DAC is
// dead) stays railed even after centring; the 3c guard uses this to coarsen onto
// an attenuated range where the offset works. Model-independent — reads raw ADC
// codes straight off the latest frame, so it needs no calibration model.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) railing(ch int) bool {
	railed := false
	c.frameFn(func(f *sample.Frame) {
		if f == nil || f.Flags.Has(sample.Envelope) {
			return // an envelope frame's min/max bands aren't per-sample rails
		}
		sig := f.Codes8(ch)
		valid := f.Len()
		if valid < 1 || valid > len(sig) {
			valid = len(sig)
		}
		if valid < 8 {
			return
		}
		n := 0
		lo, hi := railCodes(f, ch)
		for _, v := range sig[:valid] {
			if v <= lo || v >= hi {
				n++
			}
		}
		railed = n*20 > valid // >5% pinned at a rail
	})
	return railed
}

// railCodes are the codes of the 8-bit view at and past which channel ch of f
// stands at the converter's rail: 1 and 254, and for a converter of more bits
// its own ends, which lie inside the view (8 and 247 for 0x080 and 0xF7F of
// 12 bits).
// TRLC-LINKS: REQ-DSO-225, REQ-DSO-1003
func railCodes(f *sample.Frame, ch int) (lo, hi uint8) {
	lo, hi = 1, 254
	if ch < len(f.Traces) {
		if fm := f.Traces[ch].Format; fm.Max > fm.Min {
			lo, hi = max(lo, fm.Code8(fm.Min)), min(hi, fm.Code8(fm.Max))
		}
	}
	return lo, hi
}

// Clipping (autoset steps 3c and 6): a stretch of at least clipRun samples
// past the screen's top or bottom (more than clipMargin divisions beyond the
// eight divisions, four either side of the 8-bit view's centre): the trace
// pinned at the ADC or the screen's edge. A ringing edge's sample or two
// past it is not. The margin is two codes at 25 a division.
const (
	clipRun    = 4
	clipMargin = 0.08
)

// clipped reports whether a channel's latest sampled capture runs past the
// screen's top or bottom for a stretch (clipRun). Unlike offScreen it needs
// no judgement of the centre, so a capture holding one level of the swing
// (a bus's rare level at the ADC's floor) still reads as clipped. Envelope
// frames are not judged.
// TRLC-LINKS: REQ-DSO-225
func (c *Controller) clipped(ch int) bool {
	clip := false
	c.frameFn(func(f *sample.Frame) {
		if f == nil || f.Flags.Has(sample.Envelope) {
			return
		}
		sig := f.Codes8(ch)
		valid := f.Len()
		if valid < 1 || valid > len(sig) {
			valid = len(sig)
		}
		if low, high := measure.TraceClips(&f.Traces[ch], valid); low || high {
			clip = true // at the converter's end, wherever on the screen that is
			return
		}
		w := clipWindowAt(traceCodesPerDiv(f, ch))
		if f.Cond.BandwidthHz > 0 {
			w.railLo, w.railHi = railCodes(f, ch)
			clip = w.filtered(sig[:valid])
			return
		}
		clip = w.stretch(sig[:valid])
	})
	return clip
}

// clipWindow is the screen's codes on the 8-bit view, clipMargin past its
// eight divisions, and the converter's rails on it.
type clipWindow struct {
	lo, hi         int
	railLo, railHi uint8
}

// clipWindowAt is the clip window of a trace of cpd codes a division
// (128 -/+ 102 at 25).
// TRLC-LINKS: REQ-DSO-225
func clipWindowAt(cpd float64) clipWindow {
	m := int(math.Round((4 + clipMargin) * cpd))
	return clipWindow{lo: sample.Mid8 - m, hi: sample.Mid8 + m, railLo: 1, railHi: 254}
}

// clip25 is the clip window of an 8-bit converter's 25 codes a division.
var clip25 = clipWindowAt(defaultCodesPerDiv)

// clipStretch is stretch at 25 codes a division.
// TRLC-LINKS: REQ-DSO-225
func clipStretch(codes []uint8) bool { return clip25.stretch(codes) }

// clipFiltered is filtered at 25 codes a division.
// TRLC-LINKS: REQ-DSO-225
func clipFiltered(codes []uint8) bool { return clip25.filtered(codes) }

// stretch reports whether codes hold a run of clipRun samples past the
// screen's top or bottom.
// TRLC-LINKS: REQ-DSO-225
func (w clipWindow) stretch(codes []uint8) bool {
	return runOf(codes, func(v uint8) bool { return int(v) < w.lo || int(v) > w.hi })
}

// filtered is stretch for a filtered decimated capture, whose filter
// rings past a square's levels on every edge (a square on 7.5 divisions rang
// past the screen at 10us/div while the screen's trace held inside it): a
// two-level signal is clipped when a level itself lies past the screen, any
// signal when a stretch of it is at the ADC's rail, and any other signal by
// stretch.
// TRLC-LINKS: REQ-DSO-225
func (w clipWindow) filtered(codes []uint8) bool {
	if runOf(codes, func(v uint8) bool { return v <= w.railLo || v >= w.railHi }) {
		return true
	}
	r := measure.Compute(codes, 1, -128, 1) // in codes
	if twoLevel(r, codes, 1, -128) {
		return r.Vtop > float64(w.hi) || r.Vbase < float64(w.lo)
	}
	return w.stretch(codes)
}

// runOf reports whether codes hold a run of clipRun samples that out holds.
// TRLC-LINKS: REQ-DSO-225
func runOf(codes []uint8, out func(uint8) bool) bool {
	run := 0
	for _, v := range codes {
		if out(v) {
			if run++; run >= clipRun {
				return true
			}
			continue
		}
		run = 0
	}
	return false
}

// offScreenFor is offScreen judging the centre only on a capture that holds
// most of swing (centreErrOver); a rail is off-screen in any capture.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) offScreenFor(ch int, swing *measure.Result) bool {
	if c.railing(ch) {
		return true
	}
	errDiv, full := c.centreErrOver(ch, swing)
	return full && math.Abs(errDiv) > 2.5
}

// has reports a measured channel with a swing above noise (20 mV).
// TRLC-LINKS: REQ-DSO-137
func has(r *measure.Result) bool { return r != nil && r.Vpp > 0.02 }

// fq2 reports a capture that timed either channel's frequency.
// TRLC-LINKS: REQ-DSO-137
func fq2(m [maxChans]*measure.Result) bool {
	for _, r := range m {
		if has(r) && r.Freq > 0 {
			return true
		}
	}
	return false
}

// noneHas reports a capture with no channel's swing above noise.
// TRLC-LINKS: REQ-DSO-137
func noneHas(m [maxChans]*measure.Result) bool {
	for _, r := range m {
		if has(r) {
			return false
		}
	}
	return true
}

// strongestBy is the first channel whose swing is about the largest (alikeSwing)
// among those ok accepts: of two lines of one bus the noise makes either the
// larger. C1 when ok accepts none.
// TRLC-LINKS: REQ-DSO-137
func strongestBy(m [maxChans]*measure.Result, ok func(*measure.Result) bool) int {
	most := 0.0
	for _, r := range m {
		if ok(r) {
			most = max(most, r.Vpp)
		}
	}
	for ch, r := range m {
		if ok(r) && r.Vpp >= alikeSwing*most {
			return ch
		}
	}
	return 0
}

// Codes a line's swing spans for smallActive: from smallActiveMin (a 3.3 V
// logic line through a 10x probe set as 1x spans four at 2 V/div, a quiet
// line's noise two) to smallActiveMax, over which a signal is timed at the
// coarse scale (and could clip at the fine one).
const (
	smallActiveMin = 4
	smallActiveMax = 8
)

// smallActive reports a capture with a line switching across a swing of
// smallActiveMin to smallActiveMax codes - crossing its midpoint with a code
// of hysteresis at least four times - and no line swinging wider.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) smallActive() bool {
	if c.frameFn == nil {
		return false
	}
	small, wide := false, false
	c.frameFn(func(f *sample.Frame) {
		if f == nil || f.Flags.Has(sample.Envelope) || f.Len() < 64 {
			return
		}
		for ch := range c.nch {
			codes := f.Codes8(ch)
			if len(codes) < f.Len() {
				continue
			}
			sw, x := codeSwing(codes[:f.Len()])
			switch {
			case sw > smallActiveMax:
				wide = true
			case sw >= smallActiveMin && x >= 4:
				small = true
			}
		}
	})
	return small && !wide
}

// codeSwing is a line's swing in codes (its 1st to 99th percentile) and how
// often it crosses the middle of that swing by more than a code either way.
// TRLC-LINKS: REQ-DSO-137
func codeSwing(codes []uint8) (swing, crossings int) {
	// Four tables, summed after: a run of one code would otherwise make
	// each increment wait for the previous one's store.
	var h4 [4][256]int32
	i := 0
	for ; i+4 <= len(codes); i += 4 {
		q := codes[i : i+4 : i+4]
		h4[0][q[0]]++
		h4[1][q[1]]++
		h4[2][q[2]]++
		h4[3][q[3]]++
	}
	for _, v := range codes[i:] {
		h4[0][v]++
	}
	var h [256]int
	for v := range h {
		h[v] = int(h4[0][v] + h4[1][v] + h4[2][v] + h4[3][v])
	}
	lo, hi := codePercentile(&h, len(codes), 0.01), codePercentile(&h, len(codes), 0.99)
	mid2 := lo + hi // twice the midpoint
	// 2v > mid2+2 is v >= hiAt, 2v < mid2-2 is v < loAt (codes are >= 0)
	hiAt, loAt := (mid2+2)/2+1, 0
	if m := mid2 - 2; m > 0 {
		loAt = (m + 1) / 2
	}
	state := -1
	for _, v := range codes {
		switch x := int(v); {
		case x >= hiAt:
			if state == 0 {
				crossings++
			}
			state = 1
		case x < loAt:
			if state == 1 {
				crossings++
			}
			state = 0
		}
	}
	return hi - lo, crossings
}

// widestSwing is r with its extremes widened to those of seen, an earlier
// capture of the same channel in volts (tip-referred, so a V/div change since
// does not matter), and its step (top to base) the wider of the two: the
// vertical fit and the trigger midpoint then hold the signal's whole swing
// although the latest capture missed a burst. Timing stays r's.
// TRLC-LINKS: REQ-DSO-137
func widestSwing(r, seen *measure.Result) *measure.Result {
	if !has(seen) {
		return r
	}
	if !has(r) {
		w := *seen
		return &w
	}
	w := *r
	w.Vmax, w.Vmin = math.Max(r.Vmax, seen.Vmax), math.Min(r.Vmin, seen.Vmin)
	w.Vpp = w.Vmax - w.Vmin
	if seen.Vtop-seen.Vbase > r.Vtop-r.Vbase {
		w.Vtop, w.Vbase = seen.Vtop, seen.Vbase
	}
	return &w
}

// strongerCh is the first channel whose swing is about the largest.
// TRLC-LINKS: REQ-DSO-137
func strongerCh(m [maxChans]*measure.Result) int { return strongestBy(m, has) }

// autosetTrigSource is the channel AUTO triggers on: the first of the strongest, unless
// only the other's repetition is resolved at the fitted timebase - a stronger
// channel without a frequency there (a 10 Hz pulse beside a 1 kHz square)
// fires on few screens, and the display timebase follows the trigger source.
// TRLC-LINKS: REQ-DSO-137
func autosetTrigSource(m [maxChans]*measure.Result) int {
	src := strongerCh(m)
	hasFreq := func(r *measure.Result) bool { return has(r) && r.Freq > 0 }
	if !hasFreq(m[src]) && fq2(m) {
		src = strongestBy(m, hasFreq)
	}
	return src
}

// AutosetBusy reports whether an autoset sweep is in progress (for the LCD hint).
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) AutosetBusy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.autosetBusy
}

// setVdiv puts a channel on step pos of its V/div ladder.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) setVdiv(ch, pos int) {
	if c.fe == nil {
		return
	}
	if err := c.setVpos(ch, pos); err != nil {
		c.logf("panel: autoset V/div: %v", err)
	}
}

// setVdivV puts a channel at v V/div at the BNC, a step of its ladder.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) setVdivV(ch int, v float64) {
	if c.fe == nil {
		return
	}
	if err := c.fe.SetVdivV(ch, v); err != nil {
		c.logf("panel: autoset V/div: %v", err)
	}
}

// setTdivNearest snaps the timebase ladder to the detent nearest target and
// returns the new band's per-sample seconds (0 if no ladder) so the caller can
// wait for a frame that ACTUALLY reflects the new band before measuring.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) setTdivNearest(target float64) float64 {
	if len(c.tdivs) == 0 {
		return 0
	}
	best, bd := 0, 1e30
	for i, t := range c.tdivs {
		d := t - target
		if d < 0 {
			d = -d
		}
		if d < bd {
			bd, best = d, i
		}
	}
	c.mu.Lock()
	c.tdivIdx = best
	c.mu.Unlock()
	tb, _ := c.eng.SetTdiv(c.tdivs[best])
	return tb.SampleS
}

// waitBandFrame waits for a published frame whose sample rate matches the band
// just installed (wantSampleS) — a band change from a SLOW timebase publishes
// its last old-band frame for a while, and measuring THAT aliases the signal
// (autoset landed on the wrong timebase / read a bogus frequency, found by the
// 1 MHz operator workflow from a slow start). Bounded so autoset never hangs;
// on timeout it returns true and the caller measures best-effort.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) waitBandFrame(stop chan struct{}, wantSampleS float64) bool {
	if wantSampleS <= 0 || c.frameFn == nil {
		return c.waitFrame(stop) // no band info: fall back to the fixed settle
	}
	// The target sweep/fit bands are always per-sample (non-envelope); an
	// envelope/roll START keeps publishing ENVELOPE frames through the
	// transition, and measuring one of those aliases the signal. Require a
	// FRESH, NON-ENVELOPE frame whose sample rate matches the new band before
	// the caller measures (found by the 1 MHz workflow from a 10 ms/div start).
	for range 16 { // ~16×settle ≈ 3.5 s worst case (roll→fast)
		if !c.waitFrame(stop) {
			return false // cancelled
		}
		matched := false
		c.frameFn(func(f *sample.Frame) {
			if f == nil || f.Codes8Len() == 0 || f.Flags.Has(sample.Envelope) {
				return // an envelope/roll frame from the old band aliases the measurement
			}
			// A genuine band change moves SampleS by integer decimation factors,
			// so a 1% window is unambiguous — and since the old band had a
			// different SampleS, a match here is necessarily a post-change frame.
			if c.eng.Snapshot().BandKind == "sram" {
				c.mu.Lock()
				target := c.tdivs[c.tdivIdx]
				c.mu.Unlock()
				matched = f.Snapshot.TdivS > 0 && math.Abs(f.Snapshot.TdivS-target) <= target*0.01
				return
			}
			if f.SampleS > 0 && math.Abs(f.SampleS-wantSampleS) <= wantSampleS*0.01 {
				matched = true
			}
		})
		if matched {
			return true
		}
	}
	return true // best-effort: don't stall autoset on a stubborn transition
}

// ladderStepFor picks the most sensitive V/div whose 8-division window still
// fits Vpp within fill divisions — so autoset never lands on a range that
// clips (a clipped trace measures a too-small Vpp, which would pick an even
// more sensitive range: a trap). The steps of l (at the BNC) ascend, so the
// first that fits wins.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func ladderStepFor(l []vstep, vpp, fill float64) int {
	for i := range l {
		if vpp/l[i].vdiv <= fill {
			return i
		}
	}
	return len(l) - 1
}

// nearestLadderStep returns the step of ladder l whose V/div is nearest the
// (electrical, pre-probe) target.
// TRLC-LINKS: REQ-DSO-137
func nearestLadderStep(l []vstep, target float64) int {
	best, bd := ladderPos(l, defaultVdivV), 1e30
	for i, d := range l {
		diff := d.vdiv - target
		if diff < 0 {
			diff = -diff
		}
		if diff < bd {
			bd, best = diff, i
		}
	}
	return best
}

// trigScanLevels is verifyTrigLevel's scan: ten levels at the probe tip, as
// the screen shows them (an inverted channel's mirrored), across the trigger
// source's screen (-4.5 to +4.5 div about the offset).
// Ten steps across a fixed window of the level DAC were 0.88 V apart, 88 div
// at 10 mV/div.
// TRLC-LINKS: REQ-DSO-137
func (c *Controller) trigScanLevels() []float64 {
	src := c.chOf(c.eng.Snapshot().TrigSource)
	vdiv, off, probe := 1.0, 0.0, 1.0
	if c.fe != nil {
		vdiv, off, probe = c.fe.VdivV(src), c.fe.OffsetReqV(src), c.fe.ProbeFactor(src)
	}
	levels := make([]float64, 0, 10)
	for i := range 10 {
		v := (float64(i)-4.5)*vdiv - off // BNC volts at this screen height
		levels = append(levels, c.shownV(src, v*probe))
	}
	return levels
}
