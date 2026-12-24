// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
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
}

// midLevelDue has the next captures give the level its place.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) midLevelDue() {
	st := c.eng.Snapshot()
	c.mid.Store(&midLevel{seq: c.frameSeq(), left: midCaptures, level: c.lv.SaveTrigLevelIn(st), src: st.TrigSource, kind: st.TrigType})
}

// placeMidLevel puts Default setup's level at the middle of frame f's signal on
// the trigger source.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) placeMidLevel(f *sample.Frame) {
	p := c.mid.Load()
	if p == nil || f.Seq == p.seq {
		return
	}
	st := c.eng.Snapshot()
	if st.TrigSource != p.src || st.TrigType != p.kind || c.lv.SaveTrigLevelIn(st) != p.level {
		c.mid.CompareAndSwap(p, nil)
		return
	}
	if otherCapture(&st, f) || f.Flags.Has(sample.Envelope) {
		return // captured before the reset, or without its samples
	}
	src := c.chOf(p.src)
	if m := c.measureFrame(f, &st)[src]; m != nil && m.Vpp >= midSwingDiv*defaultVdivV {
		if c.mid.CompareAndSwap(p, nil) { // a screenshot reads the frame too
			c.setMidLevel((m.Vmax+m.Vmin)/2, src)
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

// setMidLevel sets the trigger level to v volts on channel src as a part of what
// Default setup did: its key still takes all of it back.
// TRLC-LINKS: REQ-DSO-136
func (c *Controller) setMidLevel(v float64, src int) {
	c.mu.Lock()
	u := c.undo
	c.mu.Unlock()
	offered := u.key == undoDefault && c.setupMarkNow() == u.after
	c.lv.SetTrigLevel(v, src)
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
