// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"time"
)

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
	gap           time.Duration
	loadEnd       time.Time // sweepPatience: how long an FPGA image load may hold the captures
}

// patientFor is a look's patience of at least d.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-137
func (c *Controller) patientFor(d time.Duration) *patience {
	now, seq := time.Now(), c.frameSeq()
	return &patience{c: c, end: now.Add(d), first: seq, newest: seq, at: now, gap: captureGap}
}

// AUTO forces its captures and asks for short ones: one takes the screen it
// shows, and a few pictures' work. sweepScreens screens of the time/div it looks
// at and sweepGap without any are no capture to come; on the CML+ the longest
// between two of a sweep was 1.1 s.
const (
	sweepGap     = 4 * time.Second
	sweepScreens = 4
)

// sweepPatience is patientFor for one of AUTO's waits, which ends sooner without
// captures, but not while the FPGA image they need is being loaded.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-223
func (c *Controller) sweepPatience(d time.Duration) *patience {
	p := c.patientFor(d)
	screens := time.Duration(sweepScreens * divX * c.eng.Snapshot().TdivSet() * float64(time.Second))
	p.gap, p.loadEnd = sweepGap+screens, p.at.Add(imageWait)
	return p
}

// dry reports that the look ended for want of any capture.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-137
func (p *patience) dry() bool { return time.Since(p.at) >= p.gap }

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
	if now.Before(p.loadEnd) && strings.HasPrefix(s.st.Busy, "loading") {
		p.at = now
	}
	return seq == 0 || p.c.detectSync || seq >= p.first+patientCaptures || now.Sub(p.at) >= p.gap || !s.st.Running || p.c.waitingForTrigger(s)
}
