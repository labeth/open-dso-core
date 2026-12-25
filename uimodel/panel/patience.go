// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "time"

// A look at the signal ends when it has seen enough captures, not when a time
// is over: a scope whose captures come slowly (long records, a busy or slow
// processor, a simulated one) shows in ten seconds what another shows in one,
// and a search that gave up by the clock named other buses there, or none.
const (
	// patientCaptures is how many captures a look waits for past its time: the
	// one under way as it began, the one that takes its lease on, and two of
	// its own.
	patientCaptures = 4
	// captureGap is the longest a running scope is waited for with no capture
	// at all.
	captureGap = 20 * time.Second
)

// patience is how long a look waits for its record: at least until end, and
// then until patientCaptures captures have come since it began, unless none
// is to come. Its time is the real one: captures come by no panel clock.
type patience struct {
	c             *Controller
	end           time.Time
	first, newest uint64    // the publish numbers as it began and last seen
	at            time.Time // when newest was first seen
}

// patientFor is a look's patience of at least d.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-137
func (c *Controller) patientFor(d time.Duration) *patience {
	now, seq := time.Now(), c.frameSeq()
	return &patience{c: c, end: now.Add(d), first: seq, newest: seq, at: now}
}

// dry reports that the look ended for want of any capture.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-137
func (p *patience) dry() bool { return time.Since(p.at) >= captureGap }

// out reports that the look has waited long enough.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-137
func (p *patience) out() bool {
	now, seq := time.Now(), p.c.frameSeq()
	if seq != p.newest {
		p.newest, p.at = seq, now
	}
	if now.Before(p.end) {
		return false
	}
	s := p.c.snap()
	return seq == 0 || p.c.detectSync || seq >= p.first+patientCaptures || now.Sub(p.at) >= captureGap || !s.st.Running || p.c.waitingForTrigger(s)
}
