// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
)

// fillAcq is an acquirer on a fake clock whose record takes pre before its
// trigger can come and fill after it, as a fabric's does.
type fillAcq struct {
	hal.Acquirer
	now             *time.Time
	pre, fill, trig time.Duration // trig: when the signal triggers after the arm; negative: never
	armed, forced   time.Time
	waits, forces   int
}

func (a *fillAcq) Arm() error  { a.armed, a.forced = *a.now, time.Time{}; return nil }
func (a *fillAcq) Stop() error { return nil }

func (a *fillAcq) Force() error { a.forces++; a.forced = *a.now; return nil }

// at is when the capture triggered or will, by the signal or the force.
func (a *fillAcq) at() (at time.Time, hw, ok bool) {
	full := a.armed.Add(a.pre)
	later := func(t time.Time) time.Time {
		if t.Before(full) {
			return full
		}
		return t
	}
	if a.trig >= 0 {
		if t := later(a.armed.Add(a.trig)); a.forced.IsZero() || !later(a.forced).Before(t) {
			return t, true, true
		}
	}
	if a.forced.IsZero() {
		return time.Time{}, false, false
	}
	return later(a.forced), false, true
}

func (a *fillAcq) Wait(_ context.Context, d time.Duration) (hal.Status, error) {
	a.waits++
	at, hw, ok := a.at()
	if ready := at.Add(a.fill); ok && !ready.After(a.now.Add(d)) {
		if ready.After(*a.now) {
			*a.now = ready
		}
		return hal.Status{Triggered: hw, Forced: !hw, Done: true}, nil
	}
	*a.now = a.now.Add(max(d, 100*time.Microsecond)) // a look takes a moment too
	return hal.Status{Triggered: ok && hw && !at.After(*a.now)}, hal.ErrTimeout
}

// AUTO waits for a triggered slow record in whole slices: past its own wait it
// asked the board without a pause until the record was full, and nothing else
// on the scope's one core ran.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestAutoWaitsForASlowTriggeredRecordWithoutSpinning(t *testing.T) {
	clk, now := fakeClock()
	acq := &fillAcq{now: now, fill: 2 * time.Second, trig: 10 * time.Millisecond}
	var log []string
	c := &scriptCycle{log: &log, running: true, liveness: true, capture: Capture{Normal: true, AutoWait: 100 * time.Millisecond}}
	NewLoop(LoopConfig{Acquirer: acq, Cycle: c, Clock: clk, WaitSlice: 50 * time.Millisecond}).pass(context.Background())
	if got := strings.Join(log, "; "); !strings.HasPrefix(got, "frame forced false") || acq.forces != 0 {
		t.Errorf("the pass: %s, %d forces", got, acq.forces)
	}
	if acq.waits > 60 {
		t.Errorf("%d looks at a record of 2 s", acq.waits)
	}
}
