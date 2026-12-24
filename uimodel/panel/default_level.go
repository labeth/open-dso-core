// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"sync/atomic"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// Default setup's trigger level is the middle of the signal on CH1. The signal
// is known only once the settings have been captured with, so the level starts
// at 0 V, where AUTO shows a picture at once, and goes to the middle of the
// first capture that shows a signal: a logic line from 0 to 3 V is not left
// with its level on the low side's noise. Nothing waits for it.
const (
	// midSwingDiv is the swing in divisions that counts as a signal: at 1 V/div
	// a code is 40 mV and noise a few of them.
	midSwingDiv = 0.3
	// midCaptures is how many captures are looked at; with a signal in none the
	// level stays at 0 V.
	midCaptures = patientCaptures
)

// midLevel is Default setup's level still to be placed.
type midLevel struct {
	seq   uint64                    // the last frame seen
	left  int                       // the captures still to look at
	level instrument.TrigLevelSaved // the level and trigger it left: changed since, they are the user's
	src   int
	kind  int
	v     *float64 // the middle found: the touch scope's own goroutine sets it (HD.Tick)
	to    *midPlaced
}

// midPlaced tells the step of a Default setup, on a list of undo steps, of the
// level that came after it.
type midPlaced struct{ move atomic.Pointer[midMove] }

// midMove is the trigger before and after the level was placed.
type midMove struct {
	was, now       instrument.Trigger
	rowWas, rowNow rowState // the level as a page's step keeps it
}

// moved is the level's move, nil while there is none.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-407
func (p *midPlaced) moved() *midMove {
	if p == nil {
		return nil
	}
	return p.move.Load()
}

// midLevelDue has the next captures give the level its place.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) midLevelDue() {
	st := c.eng.Snapshot()
	to := &midPlaced{}
	c.midTo.Store(to)
	c.mid.Store(&midLevel{seq: c.frameSeq(), left: midCaptures, level: c.lv.SaveTrigLevelIn(st), src: st.TrigSource, kind: st.TrigType, to: to})
}

// placeMidLevel puts Default setup's level at the middle of frame f's signal on
// the trigger source.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) placeMidLevel(f *sample.Frame) {
	p := c.mid.Load()
	if p == nil || p.v != nil || f.Seq == p.seq {
		return
	}
	st := c.eng.Snapshot()
	if !c.midStands(p, &st) {
		c.mid.CompareAndSwap(p, nil)
		return
	}
	if otherCapture(&st, f) || f.Flags.Has(sample.Envelope) {
		return // captured before the reset, or without its samples
	}
	src := c.chOf(p.src)
	if m := c.measureFrame(f, &st)[src]; m != nil && m.Vpp >= midSwingDiv*defaultVdivV {
		v, found := (m.Vmax+m.Vmin)/2, *p
		found.v = &v
		if c.hd.Load() != nil {
			c.mid.CompareAndSwap(p, &found) // not in the middle of an input: it would be a part of that step
		} else if c.mid.CompareAndSwap(p, nil) { // a screenshot reads the frame too
			c.setMidLevel(&found)
		}
		return
	}
	next := *p
	next.seq, next.left = f.Seq, p.left-1
	if next.left == 0 {
		c.mid.CompareAndSwap(p, nil)
		return
	}
	c.mid.CompareAndSwap(p, &next)
}

// midStands reports that nobody changed the level or the trigger it is of since
// Default setup.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) midStands(p *midLevel, st *instrument.Stats) bool {
	return st.TrigSource == p.src && st.TrigType == p.kind && c.lv.SaveTrigLevelIn(*st) == p.level
}

// placeFoundLevel sets the level that a capture has shown, between two inputs,
// and reports whether it did.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-407
func (c *Controller) placeFoundLevel() bool {
	p := c.mid.Load()
	if p == nil || p.v == nil || !c.mid.CompareAndSwap(p, nil) {
		return false
	}
	st := c.eng.Snapshot()
	if !c.midStands(p, &st) {
		return false
	}
	c.setMidLevel(p)
	return true
}

// triggerNow is the trigger as the two lists of undo steps keep it.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-407
func (c *Controller) triggerNow() (t instrument.Trigger, level rowState) {
	if e, ok := c.eng.(interface{ State() instrument.State }); ok {
		t = e.State().Trigger
	}
	return t, stateOf(c.snap(), rowByID[hdRowLevel])
}

// setMidLevel sets the trigger level found as a part of what Default setup did:
// its key, and its step on a list, still take all of it back.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-407
func (c *Controller) setMidLevel(p *midLevel) {
	var m midMove
	m.was, m.rowWas = c.triggerNow()
	c.mu.Lock()
	u := c.undo
	c.mu.Unlock()
	offered := u.key == undoDefault && c.setupMarkNow() == u.after
	c.lv.SetTrigLevel(*p.v, c.chOf(p.src))
	m.now, m.rowNow = c.triggerNow()
	p.to.move.Store(&m)
	if !offered {
		return
	}
	mark := c.setupMarkNow()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.undo.key == u.key && c.undo.after == u.after {
		c.undo.after = mark
	}
}
