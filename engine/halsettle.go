// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// A front end's relays, gains and offsets take a while to settle after a write
// (hal.SettledArmer), longer than a knob takes from one detent to the next. So
// the captures go on: one made meanwhile is drawn, for the trace to follow the
// knob, and nothing else. It is not measured, averaged, learned from or tested
// against a mask, and is never the record a SINGLE or a STOP leaves on the
// screen: those take one the input has settled for.

// settleTries is how many captures a STOP waits for a settled one, for stopEnds
// at most: an offset turned on while it waits unsettles the capture again.
const settleTries = 10

// settling is what the cycle knows of the captures made while the input settled.
type settling struct {
	last  bool      // the last capture was one
	tries int       // the captures made for a STOP that found one
	since time.Time // when the first of them was asked for; zero: none was
}

// spent reports a STOP that waits for a settled capture no longer.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (s *settling) spent() bool {
	return s.tries >= settleTries || !s.since.IsZero() && time.Since(s.since) >= stopEnds
}

// slow reports a record too long to take another for a STOP.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) slow() bool {
	pre, fill := c.recordTimes()
	return pre+fill > stopMost
}

// settles reports a board that can be asked for a settled capture.
// TRLC-LINKS: REQ-DSO-008
func (c *HALCycle) settles() bool {
	_, ok := c.b.Acquirer().(hal.SettledArmer)
	return ok
}

// stopUnsettled reports that the wanted state s stops a run whose last capture
// was made while the input settled: one more is made, once it has.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) stopUnsettled(s instrument.State) bool {
	if !c.running || !c.stops(s) || !c.settle.last || c.settle.spent() || c.slow() || !c.settles() {
		c.settle.tries, c.settle.since = 0, time.Time{}
		return false
	}
	if c.settle.since.IsZero() {
		c.settle.since = time.Now()
	}
	c.settle.tries++
	return true
}

// passUnsettled notes whether the capture of status st was made while the input
// settled, and reports that it is left out: a STOP landed in it, or it is a
// SINGLE's.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func (c *HALCycle) passUnsettled(st hal.Status) bool {
	c.settle.last = st.Unsettled
	if !st.Unsettled || !c.settles() {
		return false
	}
	s, _ := c.wanted()
	return c.cur.Single || c.stops(s) && !c.settle.spent() && !c.slow()
}
