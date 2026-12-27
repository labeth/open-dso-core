// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// Instrument actions: the one setter path each setting has, shared by the
// sheet rows, the knobs and pushes, the workspace tools and the remote API.
// They run on the panel goroutine (or a test) without c.mu held.

// setTrigLevelV puts the trigger level at v volts (probe tip).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setTrigLevelV(v float64) error {
	c.lv.SetTrigLevel(v, c.chOf(c.eng.Snapshot().TrigSource))
	return nil
}

// stepTrigLevel moves the level n knob detents (positive raises it), from
// one round level at the source's V/div to the next (levelStep).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213
func (c *Controller) stepTrigLevel(n int) error {
	s := c.snapLent()
	src := s.chOf(s.st.TrigSource)
	v, lo, hi, grid := s.trigV, s.trigLo, s.trigHi, s.trigGrid
	step := levelStep(s.vdivTip(src), grid)
	s.release()
	if step == 0 {
		c.lv.StepTrigLevel(n, src)
		return nil
	}
	c.lv.SetTrigLevel(clampF(levelDetents(v, step, grid, n), lo, hi), src)
	return nil
}

// zeroTrigLevel is the Level row's default: the trigger level to 0 V.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) zeroTrigLevel() error { return c.setTrigLevelV(0) }

// setNorm sets the trigger mode (Normal waits for a trigger).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setNorm(on bool) error {
	c.eng.SetNorm(on)
	c.mu.Lock()
	c.norm = on
	c.mu.Unlock()
	return nil
}

// setTrigType sets Edge, Pulse, Slope, Video or Serial. Serial needs a bus
// in the decoder settings: decode off refuses with a notice.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-013
func (c *Controller) setTrigType(v int) error {
	if v >= halTypeBase {
		e, ok := c.eng.(interface {
			SetTrigTypeOf(t instrument.TrigType) error
		})
		if !ok {
			return errors.New("this scope's trigger types are edge, pulse, slope, video and serial")
		}
		return e.SetTrigTypeOf(instrument.TrigType(v - halTypeBase))
	}
	st := c.eng.Snapshot()
	if v == trigSerial {
		if c.serialTrig() == nil {
			return errors.New("no serial trigger in this engine")
		}
		return c.armSerial()
	}
	v = clampInt(v, 0, 3)
	if err := c.trigTypeRefused(instrument.TrigType(v)); err != nil {
		return err
	}
	if v == trigPulse {
		c.startPulse(st)
	}
	c.setTrigTypeIndex(st, v)
	return nil
}

// trigTypeRefused is why the engine refuses trigger type t, nil when it
// runs it or does not say: a refused type stays as it was, and its row says
// why instead of reading the old type back as if set.
// TRLC-LINKS: REQ-DSO-011
func (c *Controller) trigTypeRefused(t instrument.TrigType) error {
	l, ok := c.eng.(interface{ TrigTypes() []instrument.TypeAvail })
	if !ok {
		return nil
	}
	for _, a := range l.TrigTypes() {
		if a.Type == t && !a.OK {
			return hal.Refuse("the "+t.String()+" trigger", a.Why)
		}
	}
	return nil
}

// armSerial switches the trigger to Serial on the bus the decoder settings
// name, as they stand: typed in or filled in by Auto.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-214, REQ-DSO-222
func (c *Controller) armSerial() error {
	c.mu.Lock()
	proto := c.decProto
	c.mu.Unlock()
	if proto == framecalc.ProtoOff {
		c.toast(choose(c.hd.Load() != nil, "The bus trigger needs a protocol", "Serial trigger needs a bus: BUS workspace (F2) finds it, or set Protocol"), 2200*time.Millisecond)
		return errors.New("the serial trigger needs a bus: decode is off")
	}
	if !serialProto(proto) {
		c.toast("The serial trigger needs a bus (decoding "+protoName(proto)+")", 2000*time.Millisecond)
		return fmt.Errorf("the serial trigger needs a bus, not %s", protoName(proto))
	}
	c.setTrigTypeIndex(c.eng.Snapshot(), trigSerial)
	return nil
}

// setHoldoff sets the trigger holdoff (0 = off), as the engine clamps it.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setHoldoff(v float64) error {
	c.eng.SetHoldoff(v)
	return nil
}

// force triggers once now, or returns why the scope cannot.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) force() error {
	f, ok := c.eng.(interface{ ForceTrigger() })
	switch {
	case !ok:
		return errors.New("this scope has no forced trigger")
	case !c.eng.Snapshot().Running:
		return errors.New("stopped - press Run or Single first")
	}
	f.ForceTrigger()
	c.toast("Forced: one capture without waiting for the trigger", noticeFor)
	return nil
}

// ForceNow is the Force key for SCPI, refused as the key is.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-212
func (c *Controller) ForceNow() error {
	err := errFault // unless force returns
	if !c.onPanel(func() { err = c.force() }) {
		return errPanelBusy
	}
	return err
}

// editPulse changes the pulse qualifier, keeping min < max.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) editPulse(fn func(), maxEdited bool) error {
	st := c.eng.Snapshot()
	c.mu.Lock()
	c.adoptQual(&st)
	fn()
	c.pulseLvl = clampF(c.pulseLvl, instrument.MinLevelFrac, instrument.MaxLevelFrac)
	c.pulseMin, c.pulseMax = orderNs(c.pulseMin, c.pulseMax, maxEdited)
	pl, pmn, pmx, pc := c.pulseLvl, c.pulseMin, c.pulseMax, c.pulseCond
	c.mu.Unlock()
	c.eng.SetPulseParams(pl, pmn, pmx, pc)
	return nil
}

// placePulse has the pulse trigger at its share of the swing, where a level in
// volts was set before.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-011
func (c *Controller) placePulse() {
	if e, ok := c.eng.(interface{ PlacePulse() }); ok {
		e.PlacePulse()
	}
}

// trigPulse is the pulse trigger's number in the Type row.
const trigPulse = 1

// startPulse gives the pulse trigger a condition when it is chosen with
// none: any pulse triggers then, as an edge would, and looks broken. It
// becomes "< min" with the limit just over the signal's own pulse, where one
// is measured, so the pulses on screen trigger and a longer one does not.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) startPulse(st instrument.Stats) {
	q := st.TrigQual
	if q.PulseLvl <= 0 {
		c.mu.Lock()
		q.PulseCond = c.pulseCond
		c.mu.Unlock()
	}
	if q.PulseCond&3 != 0 || st.TrigType == trigPulse && st.SerialMode == 0 {
		return
	}
	src, w := c.chOf(st.TrigSource), 0.0
	if m, ok := c.measureChans(); ok && has(m[src]) && m[src].HasTiming {
		w = choose(st.TrigRising != c.upsideDown(src), m[src].PosWidthS, m[src].NegWidthS)
	}
	note := "Pulse: triggers on widths under "
	_ = c.editPulse(func() {
		c.pulseCond = 1
		if w > 0 {
			for c.pulseMin = 10; c.pulseMin < 1.2e9*w && c.pulseMin < 10e9; {
				c.pulseMin = nsLadderStep(c.pulseMin, 1)
			}
		}
		note += qty(c.pulseMin*1e-9, "s", 3)
	}, false) // cannot fail
	c.toast(note, 2500*time.Millisecond)
}

// editSlope changes the slope qualifier, keeping low < high and min < max.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) editSlope(fn func(), hiEdited, maxEdited bool) error {
	st := c.eng.Snapshot()
	c.mu.Lock()
	c.adoptQual(&st)
	fn()
	c.slopeLo, c.slopeHi = clampF(c.slopeLo, instrument.MinLevelFrac, instrument.MaxLevelFrac), clampF(c.slopeHi, instrument.MinLevelFrac, instrument.MaxLevelFrac)
	c.slopeLo, c.slopeHi = orderFrac(c.slopeLo, c.slopeHi, hiEdited)
	c.slopeMin, c.slopeMax = orderNs(c.slopeMin, c.slopeMax, maxEdited)
	lo, hi, tmn, tmx, sc := c.slopeLo, c.slopeHi, c.slopeMin, c.slopeMax, c.slopeCond
	c.mu.Unlock()
	c.eng.SetSlopeParams(lo, hi, tmn, tmx, sc)
	return nil
}

// editVideo changes the video qualifier; its line stays one the standard has.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) editVideo(fn func()) error {
	st := c.eng.Snapshot()
	c.mu.Lock()
	c.adoptQual(&st)
	fn()
	c.videoLine = clampInt(c.videoLine, 0, instrument.VideoLines(c.videoStd))
	std, ln, neg := c.videoStd, c.videoLine, c.videoNeg
	c.mu.Unlock()
	c.eng.SetVideoParams(std, ln, neg)
	return nil
}

// ---- vertical ----

// setVdivPos puts a channel on step pos of its V/div ladder.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setVdivPos(ch, pos int) error {
	if c.fe == nil {
		return errors.New("no analog front end")
	}
	return c.setVpos(ch, clampInt(pos, 0, len(c.ladder(ch))-1))
}

// stepVdiv moves a channel n ladder steps (positive = larger V/div).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) stepVdiv(ch, n int) error {
	if c.fe == nil {
		return errors.New("no analog front end")
	}
	return c.setVdivPos(ch, c.vpos(ch)+n)
}

// setOffsetTip puts a channel's offset at v volts (probe tip).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setOffsetTip(ch int, v float64) error {
	if c.fe == nil {
		return errors.New("no analog front end")
	}
	c.lv.SetOffset(ch, v/c.fe.ProbeFactor(ch))
	return nil
}

// stepOffset moves a channel's offset n knob steps (0.2 div each).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-213
func (c *Controller) stepOffset(ch, n int) error {
	if c.fe == nil {
		return nil
	}
	v := c.fe.OffsetReqV(ch) + float64(n)*panelOffsetStepDiv*c.fe.VdivV(ch)
	c.lv.SetOffset(ch, v)
	return nil
}

// setCoupling sets DC, AC or GND.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setCoupling(ch, mode int) error {
	if c.fe == nil {
		return errors.New("no analog front end")
	}
	return c.fe.SetCoupling(ch, mode)
}

// probePicker is a front end whose trigger level is kept in volts at the
// probe tip: the level moves with the factor. (A board that keeps the level
// as a code at the comparator needs nothing done.)
type probePicker interface{ PickProbe(ch int, x float64) }

// setProbe sets the probe factor.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-318
func (c *Controller) setProbe(ch, x int) error {
	if c.fe == nil {
		return errors.New("no analog front end")
	}
	if p, ok := c.fe.(probePicker); ok {
		p.PickProbe(ch, float64(x))
		return nil
	}
	c.fe.SetProbe(ch, float64(x))
	return nil
}

// setBWL sets the 20 MHz bandwidth limit.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setBWL(ch int, on bool) error {
	b, ok := c.fe.(bwLimiter)
	if !ok {
		return errors.New("no bandwidth limit on this front end")
	}
	return b.SetBWL(ch, on)
}

// setInvert sets the display-level trace invert (SCPI Cn:INVS's state).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setInvert(ch int, on bool) error {
	i := c.inverts()
	if i == nil {
		return errors.New(noInvert)
	}
	if t, ok := i.(turner); ok {
		t.TurnOver(ch, on)
	} else {
		i.SetInverted(ch, on)
	}
	return nil
}

// upsideDown reports whether channel ch is drawn upside down.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) upsideDown(ch int) bool {
	i := c.inverts()
	return i != nil && i.IsInverted(ch)
}

// shownV is volts v of channel ch's record as the screen shows them, and back:
// the trigger level is the screen's.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-011
func (c *Controller) shownV(ch int, v float64) float64 {
	if c.upsideDown(ch) {
		return 0 - v // no negative zero
	}
	return v
}

// setChanShown shows or hides a channel's trace; what goes with it is said.
// The instrument state is given this channel's state itself: a snapshot
// taken meanwhile (a page reading the sheets) adopts the instrument's older
// states into chDisp, after which pushing chDisp would find nothing to
// change.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-300
func (c *Controller) setChanShown(ch int, on bool) error {
	ch = c.chOf(ch)
	if notes := c.switchChan(ch, on); len(notes) > 0 {
		c.sayChan(ch, on, notes)
	}
	return nil
}

// ---- horizontal ----

// setTdivIdx puts the timebase on a ladder index.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setTdivIdx(i int) error {
	if len(c.tdivs) == 0 {
		return errors.New("no timebase ladder")
	}
	i = clampInt(i, 0, len(c.tdivs)-1)
	// An image that records raw samples only (2.1 ms) shows no slower screen
	// whole, and the trigger set up stays.
	if st := c.eng.Snapshot(); st.TdivMaxS > 0 && c.tdivs[i] > st.TdivMaxS*(1+1e-6) {
		for i > 0 && c.tdivs[i] > st.TdivMaxS*(1+1e-6) {
			i--
		}
		c.toast(fmt.Sprintf("%s/div at most on this trigger: its image records raw samples only, %s", si(c.tdivs[i], "s"), si(max(st.RecordS, 10*c.tdivs[i]), "s")), 2500*time.Millisecond)
	}
	c.mu.Lock()
	c.tdivIdx = i
	c.mu.Unlock()
	c.eng.SetTdiv(c.tdivs[i])
	return nil
}

// stepTdiv moves the timebase n ladder steps (positive = slower).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) stepTdiv(n int) error {
	c.resync()
	c.mu.Lock()
	i := c.tdivIdx + n
	c.mu.Unlock()
	return c.setTdivIdx(i)
}

// setTrigPos puts the trigger at a fraction of the screen.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setTrigPos(frac float64) error {
	c.eng.SetTrigPosFrac(clampF(frac, 0, 1))
	return nil
}

// centreTrigger is the Position push: trigger to the centre, zoom pan to 0.
// TRLC-LINKS: REQ-DSO-213
func (c *Controller) centreTrigger() error {
	c.mu.Lock()
	c.zoomOff = 0
	c.mu.Unlock()
	c.eng.SetTrigPosFrac(0.5)
	return nil
}

// zoomFactors are the horizontal zoom steps.
var zoomFactors = []int{1, 2, 5, 10, 20, 50}

// setZoom sets the horizontal zoom (1 = off); off resets the pan.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setZoom(z int) error {
	ok := false
	for _, f := range zoomFactors {
		ok = ok || f == z
	}
	if !ok {
		return fmt.Errorf("zoom %dx is not offered", z)
	}
	c.mu.Lock()
	if c.zoom > 1 {
		c.ui.zoomLast = c.zoom
	}
	c.zoom = z
	if z <= 1 {
		c.zoomOff = 0
	} else {
		c.ui.zoomLast = z
	}
	c.keepSpanLocked()
	c.mu.Unlock()
	return nil
}

// setZoomOff pans the zoom window (fraction of the record, -0.5..0.5).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setZoomOff(f float64) error {
	c.mu.Lock()
	c.zoomOff = clampF(f, -0.5, 0.5)
	c.keepSpanLocked()
	c.mu.Unlock()
	return nil
}

// setRollStream picks how roll runs (chunked or the gap-free stream image).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setRollStream(on bool) error {
	e, ok := c.eng.(rollStreamer)
	if rs, has := c.eng.(interface{ RollStreams() bool }); has && !rs.RollStreams() {
		ok = false // a HAL scope whose board rolls one way only
	}
	if !ok {
		return errors.New("no roll stream in this engine")
	}
	e.SetRollStream(on)
	return nil
}

// ---- acquisition ----

// setAcqMode sets Normal, Average, ERes, Peak or Precision; Peak and Precision
// are refused, with the reason, where the scope would record picked samples in
// their place.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setAcqMode(m int) error {
	if st := c.eng.Snapshot(); st.AcqRefused(m) != nil {
		return st.AcqRefused(m)
	}
	if m == engine.AcqPrecision {
		if why := c.snap().absentWhy(featPrecision); why != "" {
			return hal.Refuse(featPrecision, why)
		}
	}
	c.eng.SetAcqMode(m)
	return nil
}

// What RunControl is asked for. The first three are the Acquisition row's
// values (setRun).
const (
	RunGo     = iota // run
	RunStop          // stop
	RunSingle        // one triggered capture, then stop
	RunToggle        // the Run/Stop key
	RunAuto          // the trigger mode Auto, and run
	RunNormal        // the trigger mode Normal, and run
)

// errStreamRuns refuses what needs the captures a bus stream has.
var errStreamRuns = errors.New("the bus stream is running - Run/Stop stops it")

// RunControl is Run, Stop, Single and the Run/Stop key for the page and SCPI,
// as the scope's own keys do them: the scope's bus stream is what runs and
// stops while BUS shows it, and a decoded capture a page holds ends. It says
// whether the scope runs then, and why it did not do as asked: Single, or a
// run in a trigger mode, while the bus stream has the captures.
// TRLC-LINKS: REQ-DSO-024, REQ-DSO-162, REQ-DSO-212
func (c *Controller) RunControl(ask int) (running bool, err error) {
	err = errFault // unless runControl returns
	if !c.onPanel(func() { running, err = c.runControl(ask) }) {
		return false, errPanelBusy
	}
	return running, err
}

// runControl is RunControl on the panel goroutine.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) runControl(ask int) (running bool, err error) {
	if ask == RunToggle {
		ask = b2ic(c.runsNow()) // stop what runs
	} else if ask != RunStop && c.streamHolds() {
		return true, errStreamRuns
	}
	if ask == RunAuto || ask == RunNormal {
		_ = c.setNorm(ask == RunNormal) // cannot fail
		ask = RunGo
	}
	return ask != RunStop, c.setRun(ask)
}

// runsNow reports what the Run/Stop key stops: the bus stream of BUS's Stream
// view, or the captures. The engine's state, not the shadow's: a single that
// stopped itself a moment ago may not be synced into the shadow yet.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212
func (c *Controller) runsNow() bool {
	if c.streaming() {
		return c.streamRuns()
	}
	return c.eng.Snapshot().Running
}

// setRun is the Acquisition row: 0 run, 1 stop, 2 single.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setRun(v int) error {
	c.endWebCapture()
	if v != RunSingle && c.streaming() { // the scope's own stream is what runs and stops
		switch {
		case v != RunGo:
			c.haltStream()
		case !c.streamHolds():
			c.startStream()
		}
		return nil
	}
	switch v {
	case 2:
		return c.single1()
	default:
		r := v == 0
		c.runReq.Add(1)
		was := c.eng.Snapshot().Norm
		c.eng.SetRunning(r) // the mode a Single replaced comes back with Run (instrument.Model)
		norm := c.eng.Snapshot().Norm
		c.mu.Lock()
		c.running, c.single, c.norm = r, false, norm
		c.mu.Unlock()
		if was && !norm {
			c.toast("Run: trigger mode Auto, as before Single", 1500*time.Millisecond)
		}
	}
	return nil
}

// endWebCapture ends a decoded capture a web page holds before a run-control
// key or DEFAULT SETUP runs: the scope's keys always get the acquisition back,
// also from a page closed mid-session. The scope's own stream is its RUN/STOP's
// to stop and restart.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-013
func (c *Controller) endWebCapture() {
	e, ok := c.eng.(interface {
		EndWebDecodedCapture(context.Context) (bool, error)
	})
	if !ok || !c.eng.Snapshot().DecodedWeb {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ended, err := e.EndWebDecodedCapture(ctx)
	switch {
	case err != nil:
		c.logf("panel: ending the web page's decoded capture: %v", err)
	case ended:
		c.toast("Ended the web page's decoded capture", 1800*time.Millisecond)
	}
}

// single1 is SINGLE: Normal mode, one triggered capture, then stop. A bus
// stream under way has the captures: it refuses, and leaves the stream.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-018
func (c *Controller) single1() error {
	if c.streamHolds() {
		return errStreamRuns
	}
	c.endWebCapture()
	c.runReq.Add(1)
	c.mu.Lock()
	c.norm, c.running, c.single = true, true, true
	c.mu.Unlock()
	c.eng.SetSingle()
	return nil
}

// ---- display ----

// setView sets the display view; the active workspace remembers it.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-211
func (c *Controller) setView(v int) error {
	if v < 0 || v >= numViews {
		return fmt.Errorf("no view %d", v)
	}
	c.mu.Lock()
	c.viewMode = v
	c.ui.views[c.ui.ws] = v
	c.mu.Unlock()
	return nil
}

// setMath sets the math function (0 off).
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setMath(m int) error {
	c.mu.Lock()
	c.mathMode = mod5(m)
	c.mu.Unlock()
	return nil
}

// setPairCh puts role k (0 or 1) of a channel pair (math's operands, X-Y's
// axes) on channel ch; the other role leaves ch for the channel k left.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) setPairCh(p *[2]int, k, ch int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	k &= 1
	p[k], p[1-k] = c.otherRole(c.chOf(ch), p[k], p[1-k])
	return nil
}

// ---- references ----

// clearRefs deletes both references.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-138
func (c *Controller) clearRefs() error {
	c.mu.Lock()
	c.refs = [2]refWave{}
	c.ui.hasMaster = false // the master was REF A
	c.mu.Unlock()
	return nil
}

// clearRef deletes one reference (REF A is the master).
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-227
func (c *Controller) clearRef(i int) error {
	c.mu.Lock()
	c.refs[i&1] = refWave{}
	if i&1 == 0 {
		c.ui.hasMaster = false
	}
	c.mu.Unlock()
	return nil
}

// replaceRef stores the screen as reference i; one it replaces can be put
// back.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-136
func (c *Controller) replaceRef(i int) error {
	n := "AB"[i&1 : i&1+1]
	if !c.undoOn(undoStore+n) && !c.snap().refHas[i&1] {
		return c.storeRef(i)
	}
	return c.undoable(undoStore+n, "Ref "+n+" replaced", "press again", func() error { return c.storeRef(i) })
}

// clearRefUndo and clearRefsUndo delete one reference and both; again: undo.
// TRLC-LINKS: REQ-DSO-138, REQ-DSO-136
func (c *Controller) clearRefUndo(i int) error {
	n := "AB"[i&1 : i&1+1]
	return c.undoable(undoClear+n, "Ref "+n+" deleted", "press again", func() error { return c.clearRef(i) })
}

// TRLC-LINKS: REQ-DSO-138, REQ-DSO-136
func (c *Controller) clearRefsUndo() error {
	return c.undoable(undoClear, "References deleted", "press again", c.clearRefs)
}

// showRef shows or hides a stored reference.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-138
func (c *Controller) showRef(i int, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.refs[i&1].has {
		return fmt.Errorf("reference %c is empty", 'A'+i&1)
	}
	c.refs[i&1].show = on
	return nil
}

// storeRef snapshots the screen into a reference slot: REF A is then a plain
// screen, no longer the master.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-138, REQ-DSO-227
func (c *Controller) storeRef(i int) error {
	if err := c.captureRef(i & 1); err != nil {
		return err
	}
	if i&1 == 0 {
		c.mu.Lock()
		c.ui.hasMaster = false
		c.mu.Unlock()
	}
	return nil
}

// ---- mask ----

// setMaskMode sets Off, Test or Stop on fail.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-139
func (c *Controller) setMaskMode(m int) error {
	m = clampInt(m, 0, 2)
	if m > 0 {
		c.mu.Lock()
		c.maskGoOn = m
		c.mu.Unlock()
	}
	c.eng.SetMaskMode(m)
	c.maskSetMsg("")
	return nil
}

// resetMaskCounters zeroes the pass/fail counts.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-139
func (c *Controller) resetMaskCounters() error {
	c.eng.ClearMaskFails()
	c.maskSetMsg("")
	return nil
}
