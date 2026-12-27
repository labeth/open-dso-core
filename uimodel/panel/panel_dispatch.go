// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"time"

	"github.com/labeth/open-dso-core/hal"

	"github.com/labeth/open-dso-core/instrument"
)

// Input is where the panel's keys, knobs and touches come from and where
// its lamps go: the board's front panel (hal.Input). Its events are taken
// on the panel goroutine; SetLamps is called there when the lit lamps
// change.
type Input interface {
	Events() <-chan hal.InputEvent
	SetLamps(on []string) error
}

// Run is the panel event loop: the board's key, knob and touch events, the
// remote's and the API's injected actions, and the 40 ms tick on which the
// lamps follow changes made elsewhere. in may be nil: no front panel's
// events, the lamps going where SetInput sent them.
// Blocks; run as a goroutine.
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) Run(stop <-chan struct{}, in Input) {
	// Adopt the engine's restored setup; starting the panel must not overwrite it.
	st := c.eng.Snapshot()
	c.mu.Lock()
	c.adoptQual(&st)
	if in != nil {
		c.input, c.ledSet = in, false
	}
	c.mu.Unlock()
	c.looping.Store(true)               // the remote's changes now run on this goroutine
	c.job(func() { c.soundKept(stop) }) // SOUND reads the audio stream while something needs it
	defer c.looping.Store(false)

	var events <-chan hal.InputEvent
	if in != nil {
		events = in.Events()
	}
	c.pushLEDs()
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	hdTick, hdStopTicks := c.hdTicks()
	defer hdStopTicks()
	hdContacts := c.hdContacts()
	// A fault in a key or a tick costs that one: the panel goes on with the next.
	c.keeper().Again("the panel", stop, func() {
		for {
			select {
			case <-stop:
				return
			case fn := <-c.inject:
				c.noteInput(false) // a remote input wakes the screen and still does its job
				fn()               // API-injected button/knob, run on the panel goroutine
				c.inputs.Add(1)
			case ev, ok := <-events:
				if !ok {
					events = nil
					continue
				}
				c.Input(ev)
				c.inputs.Add(1)
			case <-hdContacts:
				c.hd.Load().takeContacts()
			case <-hdTick:
				c.hd.Load().Tick()
			case <-tick.C:
				// Lamps follow engine-side changes (a SINGLE self-stopping, web/SCPI
				// run toggles) within a tick, whatever the LCD render costs.
				c.SyncLEDs()
				c.checkPageStream()
				c.checkStream()
			}
		}
	})
}

// soundKept is SOUND's service until stop closes, begun again after a fault.
// TRLC-LINKS: REQ-DSO-265, REQ-DSO-1101
func (c *Controller) soundKept(stop <-chan struct{}) {
	c.keeper().Again("the sound analysis", stop, func() { c.snd.run(stop) })
}

// InputsDone counts the inputs Run has carried out: when it moved, the next
// picture shows something new without a new frame. It is safe from any
// goroutine.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-168
func (c *Controller) InputsDone() uint64 { return c.inputs.Load() }

// Input runs one event of the scope's own front panel: a key pressed, a
// knob turned or the screen touched. An input that wakes the screen does
// nothing else; a key or a knob ends an AUTO or search for a bus first (leave).
// Call it on the panel goroutine (Run does).
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) Input(ev hal.InputEvent) {
	if h := c.hd.Load(); h != nil {
		h.Input(ev)
		return
	}
	switch ev.Kind {
	case hal.KeyEvent:
		key, _ := KeyName(ev.Key)
		if !ev.Down {
			c.keyUp(key) // a review the key opened is armed; its presses count again
			return
		}
		if !c.hasKey(key) {
			return
		}
		if !c.noteInput(true) { // a key that wakes the screen does nothing else
			c.lcdButton(key)
		}
	case hal.KnobEvent:
		if ev.Steps == 0 || !knobNames[ev.Knob] || !c.hasKey(ev.Knob) {
			return
		}
		c.resync() // but while AUTO sweeps, which owns the shadows (leaveKnob does then)
		if c.noteInput(true) {
			return // it woke the screen: nothing else
		}
		dir, steps := 1, ev.Steps
		if steps < 0 {
			dir, steps = -1, -steps
		}
		c.lcdKnob(ev.Knob, dir, steps)
	case hal.TouchEvent:
		// the touch layout takes its fingers itself (HDOptions.Contacts, HD.Input)
	case hal.Overload: // an input's protection tripped: the board's own alarm, no notice of the UI model's yet
	}
}

// button handles a front-panel key press.
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) button(key string) {
	if !c.hasKey(key) {
		return
	}
	// A key pressed while AUTO runs ends it and then does its own job, on the
	// settings from before; AUTO's own is to end it (runAuto).
	if key != KeyAuto && c.leave(key) {
		return
	}
	defer c.afterInput()
	if !c.keyDown(key) || c.confirmKey(key) {
		return // a held key's auto-repeat, or the open review's key
	}
	switch key {
	case KeyRunStop:
		_, _ = c.runControl(RunToggle) // cannot fail; the bus stream, where BUS shows it
	case KeySingle:
		if err := c.single1(); err != nil { // Normal + one triggered capture, then stop
			c.toast("Single: "+err.Error(), noticeFor)
		}
	case KeyAuto:
		c.runAuto()
	case KeyDefaultSetup:
		_ = c.defaultSetupKey("press again") // cannot fail
	case KeySet50, KeyTrigLvlPush: // the 50 % key and the Level knob's push do one thing
		c.setTrigMid()
	case KeyTrigAuto, KeyTrigNormal:
		_ = c.setNorm(key == KeyTrigNormal) // cannot fail
	case KeyForce:
		if err := c.force(); err != nil {
			c.toast("Force: "+err.Error(), noticeFor)
		}
	case KeyPrint:
		c.printScreen()
	case KeyCh1VdivPush, KeyCh2VdivPush, KeyCh3VdivPush, KeyCh4VdivPush:
		ch, _, _ := keyChan(key)
		c.chanMenu(ch)
	case KeyCh1PosPush, KeyCh2PosPush, KeyCh3PosPush, KeyCh4PosPush:
		ch, _, _ := keyChan(key)
		if c.fe != nil {
			_ = c.setOffsetTip(ch, 0) // Zero: the trace back to 0 V
			c.toast(fmt.Sprintf("CH%d offset 0 V", ch+1), 900*time.Millisecond)
		}
	case KeyTdivPush:
		c.tdivPush()
	case KeyHorizPosPush:
		c.trigCentre()
	case KeyAdjustPush:
		c.adjustPush()
	case KeyMenu:
		c.menuKey()
	case KeyDisplay:
		c.displayKey()
	case KeyHelp:
		c.helpKey()
	case KeyCh1, KeyCh2, KeyCh3, KeyCh4:
		ch, _, _ := keyChan(key)
		c.chanKey(ch)
	default:
		for i, sk := range softkeys {
			if key == sk {
				c.fKey(i)
				return
			}
		}
		if tabKeys[key] {
			c.mu.Lock()
			c.closePickLocked()
			c.mu.Unlock()
			c.keyTab(key)
		}
		// anything else is claimed and ignored, so it cannot cross-drive a control
	}
}

// resync refreshes the knob shadows from authoritative state before a step,
// so a step lands relative to whatever the web UI / SCPI last set — not a
// stale panel-local value (which would snap the setting on the first click).
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) resync() {
	var st instrument.Stats
	c.resyncInto(&st)
}

// resyncInto is resync, leaving the engine stats it read in st and
// returning the channels' V/div at the BNC; ok false when it read nothing
// (Autoset sweeping).
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) resyncInto(st *instrument.Stats) (vdiv [maxChans]float64, ok bool) {
	// Autoset owns the shadows while it sweeps (it writes them under mu on its own
	// goroutine). Skip here so the injected-knob path can't race it either.
	c.mu.Lock()
	busy := c.autosetBusy
	c.mu.Unlock()
	if busy {
		return vdiv, false
	}
	*st = c.eng.Snapshot()
	c.mu.Lock()
	c.running, c.norm, c.single = st.Running, st.Norm, st.Single // guarded — pushLEDs reads these
	// the timebase asked for: one waiting for the next capture counts
	for i, t := range c.tdivs {
		if ts := st.TdivSet(); ts > 0 && math.Abs(t-ts) <= t*1e-6 {
			c.tdivIdx = i // guarded: the display's noteTdivCap writes it
			break
		}
	}
	c.mu.Unlock()
	if c.fe != nil {
		for ch := range c.nch {
			vdiv[ch] = c.fe.VdivV(ch)
		}
	}
	return vdiv, true
}

// dispatch turns knob name dir (+1 clockwise) by steps detents. Every
// detent counts: a read that came late carries several, and a list, a
// ladder or a tab moves as many places as the knob clicked. It is where every
// turn comes in, the panel's, a page's and a remote's, so the count is bounded
// here.
// TRLC-LINKS: REQ-DSO-135
func (c *Controller) dispatch(name string, dir, steps int) {
	steps = clampInt(steps, 1, maxKnobSteps)
	if !c.hasKey(name) {
		return
	}
	if c.leaveKnob(name) {
		return
	}
	defer c.afterInput()
	if c.reviewHolds(name) {
		return
	}
	switch name {
	case "tdiv":
		// CW (+1) → faster timebase, toward "nS" on the knob's printed arc
		// ("S ... nS"); a sheet turns its tab instead, a zoom its factor.
		c.tdivTurn(dir * steps)
	case KnobCh1Vdiv, KnobCh2Vdiv, KnobCh3Vdiv, KnobCh4Vdiv:
		ch, _, _ := keyChan(name)
		if c.fe == nil {
			return // claim-and-ignore without an analog front end
		}
		// CW (+1) → smaller V/div, toward "mV" on the knob's printed arc
		// ("V ... mV"); the detents are ascending. It turned the other way,
		// against the marking.
		if err := c.setVpos(ch, clampInt(c.vpos(ch)-dir*steps, 0, len(c.ladder(ch))-1)); err != nil {
			c.logf("panel: SetVdiv: %v", err)
		}
		c.sayHiddenKnob(ch)
	case KnobCh1Pos, KnobCh2Pos, KnobCh3Pos, KnobCh4Pos:
		ch, _, _ := keyChan(name)
		if c.fe == nil {
			return // no analog front end: offset knob claim-and-ignore
		}
		// Offset step is 0.2 displayed div per accel-step on every detent;
		// positive steps raise the trace. A fixed 20 DAC codes was 0.2 div at
		// 1 V/div but 2 div at 2 mV/div and 0.02 div at 10 V/div. The offset
		// is the input's: of a trace shown upside down it goes the other way.
		if c.upsideDown(ch) {
			dir = -dir
		}
		v := c.fe.OffsetReqV(ch) + float64(dir*steps)*panelOffsetStepDiv*c.fe.VdivV(ch)
		c.lv.SetOffset(ch, v)
		c.sayHiddenKnob(ch)
	case "triglevel":
		_ = c.stepTrigLevel(dir * steps) // CW raises the level; cannot fail
	case "adjust":
		// The workspace's tool, the sheet's row, or the picker's byte.
		c.adjustTurn(dir, steps)
	case "horizpos":
		// The workspace's tool, the sheet's value, or a stopped stream's list.
		c.positionTurn(dir, steps)
	}
}

// maxKnobSteps bounds a knob's turn: more steps than any knob's range (65535
// trigger codes at a code a step), and few enough that the steps times a
// step's size cannot overflow.
const maxKnobSteps = 1 << 16

// panelOffsetStepDiv is the position knob's step in displayed divisions.
const panelOffsetStepDiv = 0.2

// setTrigMid is SET TO 50 % and the Level knob's push: the trigger level at
// the midpoint of the source channel's latest frame, said with the level it
// gave. Without a signal there it says so and leaves the level as it is.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-213
func (c *Controller) setTrigMid() {
	m, ok := c.measureChans()
	src := c.chOf(c.eng.Snapshot().TrigSource)
	if !ok || !has(m[src]) {
		c.toast(fmt.Sprintf("Set to 50 %%: no signal on C%d", src+1), 1500*time.Millisecond)
		return
	}
	v := c.lv.SetTrigLevel(c.shownV(src, (m[src].Vmax+m[src].Vmin)/2), src)
	c.toast("Trigger level 50 %"+sepDot+qty(v, "V", 3), 1500*time.Millisecond)
}
