// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"sync/atomic"
	"time"
)

// failStep is the part of a capture that failed.
type failStep int

const (
	failArm  failStep = iota
	failWait          // the wait for the record, or the force
	failRead          // the record's read, or a roll stream's block
)

// outage counts the captures that failed since the last good one, and how long
// that went on: from the first failure to the last, for only another failure says
// that the board still does not answer. Work of another kind in between (posted
// LONG work, an image load) is no part of it. OWNER, but for Failing.
type outage struct {
	n    atomic.Int32
	long atomic.Int64 // ns

	step        failStep // of the last failure
	first, last time.Time
	other       time.Duration // the other work since first
}

// The waits that end an outage without a good capture: one that arms, and then
// waits so long, shows that the arm works, or the wait. That a record can be read
// again only a read shows.
const (
	armedAfter = time.Second
	waitsAfter = time.Minute // above the time a forced capture has (forcedRoom)
)

// fail counts a failure at step and is how many there were.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-294
func (o *outage) fail(step failStep, now time.Time) int {
	if o.n.Load() == 0 {
		o.first, o.other = now, 0
	}
	o.step, o.last = step, now
	o.long.Store(int64(now.Sub(o.first) - o.other))
	return int(o.n.Add(1))
}

// good ends the outage.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-294
func (o *outage) good() {
	if o.n.Load() != 0 {
		o.n.Store(0)
		o.long.Store(0)
	}
}

// leaveOut takes work of another kind that began at from out of the outage.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-294
func (o *outage) leaveOut(from time.Time) {
	if o.n.Load() != 0 {
		o.other += time.Since(from)
	}
}

// waiting sees a capture armed at armed that still waits, without a fault.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-294
func (o *outage) waiting(now time.Time) {
	if o.n.Load() == 0 {
		return
	}
	since := now.Sub(o.last)
	if o.step == failArm && since >= armedAfter || o.step == failWait && since >= waitsAfter {
		o.good()
	}
}

// Failing is how many captures failed since the last good one, and how long that
// has gone on, from the first to the last of them; zeros while they come, wait for
// a trigger or are not wanted. ANY.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-294
func (c *HALCycle) Failing() (n int, long time.Duration) {
	return int(c.out.n.Load()), time.Duration(c.out.long.Load())
}
