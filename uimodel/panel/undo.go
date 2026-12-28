// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/settings"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// What Default Setup, a recalled setup and a reference replaced or deleted
// overwrite is kept, and for undoFor the same press puts it back: they apply
// at once, and a slip on their key cost the whole setup. The offer ends when
// its time is out, when another such action takes its place, and when a
// setting changed since (the press then does its own job again, on the new
// settings). A remote's press or *RST never undoes: a script that sends it
// twice means it.

// undoFor is how long the press again undoes, and the notice says so.
const undoFor = 10 * time.Second

// The actions that can be undone (undoOffer.key); a slot's and a
// reference's have their number after.
const (
	undoDefault = "default"
	undoRecall  = "recall"
	undoStore   = "store"
	undoClear   = "clear"
	undoAuto    = "auto" // the Autoset row's Undo, not the key again
)

// undoOffer is the state one action replaced, to put back.
type undoOffer struct {
	key   string // the action offered back; "" none
	until time.Time
	after setupMark // the settings the action left
	was   *savedState
	put   func() // puts it back in was's place
	done  string // what the notice says when it is put back
}

// setupMark tells whether a setting changed: the setup without what only
// shows it (the workspace, the cursors, the screen).
type setupMark struct {
	set     settings.Settings
	level   instrument.TrigLevelSaved
	mask    uint64
	refs    uint64
	mathOn  int
	hidden  [maxChans]bool
	persist bool
}

// savedState is everything the undoable actions can change.
type savedState struct {
	set       settings.Settings
	st        instrument.Stats
	level     instrument.TrigLevelSaved
	snd       SoundSettings
	mask      *engine.Mask
	maskSetup cmpSetup
	zones     []instrument.Zone
	refs      [2]refWave
	ui        uiState
	auto      autoWatch
	lastSetup int
	lastPrint string
	lastSt    settings.Settings
	skin      int // the look, which only a factory reset changes
	typeface  int
	look      bool // it did
}

// undoFront is the front end as a setup is collected from and applied to
// it: the offsets through the board's levels.
type undoFront struct {
	Analog
	c *Controller
}

// TRLC-LINKS: REQ-DSO-136
func (f undoFront) Emitted() bool { return true }

// TRLC-LINKS: REQ-DSO-136
func (f undoFront) Channels() int { return f.c.nch }

// TRLC-LINKS: REQ-DSO-136
func (f undoFront) OffsetSet(int) bool { return true }

// TRLC-LINKS: REQ-DSO-136
func (f undoFront) SetOffsetV(ch int, v float64) { f.c.lv.SetOffset(ch, v) }

// TRLC-LINKS: REQ-DSO-136
func (f undoFront) BWL(ch int) bool {
	b, ok := f.Analog.(interface{ BWL(ch int) bool })
	return ok && b.BWL(ch)
}

// TRLC-LINKS: REQ-DSO-136
func (f undoFront) SetBWL(ch int, on bool) error {
	if b, ok := f.Analog.(bwLimiter); ok {
		return b.SetBWL(ch, on)
	}
	return nil
}

// ProbeOK takes any factor: it was read from the front end itself.
// TRLC-LINKS: REQ-DSO-136
func (f undoFront) ProbeOK(x float64) bool { return x > 0 }

// front is the front end for settings.Collect and Apply, nil without one.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) front() settings.Analog {
	if c.fe == nil {
		return nil
	}
	return undoFront{c.fe, c}
}

// saveState keeps the whole state.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) saveState() *savedState {
	s := c.snap()
	u := &savedState{set: settings.Collect(c.eng, c.front(), c, nil), st: s.st, level: c.lv.SaveTrigLevelIn(s.st), snd: s.snd}
	u.set.Screen = settings.Screen{} // the instrument's own: no action here changes it
	if m, ok := c.eng.(hudMaskEnvelope); ok && s.st.MaskSet {
		u.mask = m.MaskEnvelope()
	}
	if zs, ok := c.eng.(hudZones); ok && s.st.ZoneCount > 0 {
		u.zones = zs.Zones()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	u.maskSetup, u.refs, u.ui, u.auto = c.maskSetup, c.refs, c.ui, c.auto
	u.skin, u.typeface = c.skin, c.typeface
	u.lastSetup, u.lastPrint, u.lastSt = c.lastSetup, c.lastSetupPrint, c.lastSetupSt
	return u
}

// setupMarkNow is the settings now.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) setupMarkNow() setupMark {
	set := settings.Collect(c.eng, c.front(), c, nil)
	st := c.eng.Snapshot()
	m := setupMark{level: c.lv.SaveTrigLevelIn(st), mask: st.MaskGen, mathOn: set.Display.MathMode, persist: set.Display.Persist}
	set.UI, set.ViewMode, set.Display, set.Screen, set.Sound = settings.UI{}, 0, settings.Display{}, settings.Screen{}, settings.Sound{}
	m.set = set
	c.mu.Lock()
	m.refs, m.hidden = c.refGen, c.chDisp
	c.mu.Unlock()
	return m
}

// undoOn reports whether the press of action key on the LCD undoes it; AUTO's
// undo has an action of its own, which a page's press means too.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) undoOn(key string) bool {
	c.mu.Lock()
	u, remote := c.undo, c.apiDepth > 0
	c.mu.Unlock()
	return key != "" && u.key == key && (!remote || key == undoAuto) && c.now().Before(u.until) && c.setupMarkNow() == u.after
}

// dropUndo ends the offer.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) dropUndo() {
	c.mu.Lock()
	c.undo = undoOffer{}
	c.mu.Unlock()
}

// undoable runs do, the action key, and offers its undo; or, pressed again
// while that is offered, puts back what it replaced. said is what the action
// did, for its notice, and again how it is undone.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) undoable(key, said, again string, do func() error) error {
	return c.undoableSaid(key, func() string { return said }, again, do)
}

// undoableSaid is undoable for an action that knows what it did once it has run.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) undoableSaid(key string, said func() string, again string, do func() error) error {
	if c.touchLayout() { // it has Undo on the screen: the action again is the action again
		c.dropUndo()
		return do()
	}
	if c.undoOn(key) {
		c.takeUndo()
		return nil
	}
	c.dropUndo()
	was := c.saveState()
	if err := do(); err != nil {
		return err
	}
	after := c.setupMarkNow()
	c.mu.Lock()
	was.look = c.skin != was.skin || c.typeface != was.typeface
	c.undo = undoOffer{key: key, until: c.now().Add(undoFor), after: after, was: was, done: undoneText(key)}
	c.toastLocked(said()+" · "+again+" to undo", undoFor)
	c.mu.Unlock()
	return nil
}

// takeUndo puts back what is offered.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) takeUndo() {
	c.mu.Lock()
	u := c.undo
	c.undo = undoOffer{}
	c.mu.Unlock()
	if u.put != nil {
		u.put()
	} else {
		c.restoreState(u.was)
	}
	c.toast("Undone: "+u.done, noticeFor)
}

// undoneText is what is back once action key is undone.
// TRLC-LINKS: REQ-DSO-136
func undoneText(key string) string {
	switch {
	case strings.HasPrefix(key, undoStore):
		return "the reference is the one before"
	case strings.HasPrefix(key, undoClear):
		return "the reference is back"
	}
	return "the settings are as before"
}

// restoreState puts a kept state back. What cannot be kept starts again: a
// mask test's counts, a frequency response's points, a super-res stack.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) restoreState(u *savedState) {
	defer c.HoldReaders()()
	c.mid.Store(nil)
	c.clearMask() // with a build or a master's stack under way
	c.mu.Lock()
	streaming := c.decMode == decModeStream
	c.decMode, c.ui.busStream = decModeView, false
	c.mu.Unlock()
	if streaming {
		c.leaveStream()
	}
	if b, ok := c.eng.(interface{ SetBodeMode(bool, int, int) }); ok {
		b.SetBodeMode(u.st.BodeMode != 0, u.st.BodeRef, u.st.BodeDut)
	}
	if !u.set.UI.BusStream { // a stream's own start stops the scope
		c.eng.SetRunning(u.st.Running)
	}
	settings.Apply(u.set, c.eng, c.front(), c, nil, c.logf)
	c.lv.RestoreTrigLevel(u.level) // after the V/div and offsets, which move it
	c.snd.update(func(s *SoundSettings) { *s = u.snd })
	if u.st.Single && u.st.Running {
		c.eng.SetSingle()
	}
	if u.mask != nil {
		c.eng.SetMask(u.mask)
		c.eng.SetMaskMode(u.st.MaskMode)
	}
	if e, ok := c.eng.(interface{ SetZones([]instrument.Zone) }); ok {
		e.SetZones(u.zones)
	}
	if e, ok := c.eng.(interface{ SetZoneMode(int) }); ok {
		e.SetZoneMode(u.st.ZoneMode)
	}
	gen := c.eng.Snapshot().MaskGen
	c.mu.Lock()
	c.running, c.norm, c.single = u.st.Running, u.st.Norm, u.st.Single
	c.maskSetup, c.maskSetupGen = u.maskSetup, gen
	c.refs, c.auto = u.refs, u.auto
	c.refGen++
	for i := range c.refs { // a page loads the slot again
		if c.refs[i].has {
			c.refs[i].gen = c.refGen
		}
	}
	c.lastSetup, c.lastSetupPrint, c.lastSetupSt, c.setupSameAt = u.lastSetup, u.lastPrint, u.lastSt, time.Time{}
	if u.look {
		c.skin, c.typeface = u.skin, u.typeface
	}
	now := c.ui
	c.ui = u.ui
	c.ui.keyNow, c.ui.mute, c.ui.busStream = now.keyNow, now.mute, now.busStream
	c.ui.busy, c.ui.busyDone = now.busy, now.busyDone
	c.ui.edit, c.ui.sub, c.ui.wpick, c.ui.vlist, c.ui.confirm = false, subNone, false, false, confirmState{}
	c.mu.Unlock()
	c.pushShown()
	c.pushLEDs()
}

// dropAna forgets the per-frame analysis: another setup's readings.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) dropAna() {
	c.amu.Lock()
	c.ana = anaState{}
	c.amu.Unlock()
}

// defaultSetupKey is the Default Setup key: factory settings, in SCOPE with
// no menu open, the look kept; again: undo.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-211
func (c *Controller) defaultSetupKey(again string) error {
	return c.undoable(undoDefault, "Default Setup: factory settings, "+wsview.Names[wsview.Scope], again, func() error {
		c.defaultSetupUI()
		return nil
	})
}

// factoryResetKey is the SYS sheet's Factory reset: Default Setup and the
// look of a new instrument. The Default Setup key undoes it, the look too.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-322, REQ-DSO-324
func (c *Controller) factoryResetKey() error {
	return c.undoable(undoDefault, "Factory reset: settings and colours, "+wsview.Names[wsview.Scope], "Default Setup key", func() error {
		c.factoryReset()
		return nil
	})
}
