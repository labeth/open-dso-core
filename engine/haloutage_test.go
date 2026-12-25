// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/hal"
)

// One failure is no outage however long the work after it takes; failures are one
// from the first to the last, less the other work between; what ended well since
// ends it, a wait only that of the arm or, much later, of the wait.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-294
func TestAnOutageIsFromTheFirstFailureToTheLast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &HALCycle{}
		is := func(when string, n int, long time.Duration) {
			t.Helper()
			if gn, gl := c.Failing(); gn != n || gl != long {
				t.Errorf("%s: %d failures over %v, want %d over %v", when, gn, gl, n, long)
			}
		}
		c.out.fail(failRead, time.Now())
		time.Sleep(20 * time.Second)
		is("one failure, 20 s ago", 1, 0)
		c.out.leaveOut(time.Now().Add(-19 * time.Second))
		c.out.fail(failRead, time.Now())
		is("a second one, 19 s of the time a stack's", 2, time.Second)
		c.out.waiting(time.Now().Add(time.Hour))
		is("a wait does not show that a record can be read", 2, time.Second)
		c.out.good()
		is("a good capture", 0, 0)
		c.out.fail(failArm, time.Now())
		c.out.waiting(time.Now().Add(500 * time.Millisecond))
		is("armed a moment ago", 1, 0)
		c.out.waiting(time.Now().Add(armedAfter))
		is("armed, and it waits", 0, 0)
		c.out.fail(failWait, time.Now())
		c.out.waiting(time.Now().Add(20 * time.Second))
		is("a wait that has failed and lasts", 1, 0)
		c.out.waiting(time.Now().Add(waitsAfter))
		is("a wait of a minute", 0, 0)
	})
}

// A board's own deadline that passed is a fault, the loop's end is none.
// TRLC-LINKS: REQ-DSO-008
func TestABoardsDeadlineIsAFault(t *testing.T) {
	c := &HALCycle{}
	c.cfg.Logf = t.Logf
	c.Fault(context.Canceled, nil)
	if n, _ := c.Failing(); n != 0 {
		t.Error("the loop's end counts as a fault")
	}
	c.Fault(errors.Join(errors.New("force"), context.DeadlineExceeded), nil)
	if n, _ := c.Failing(); n != 1 {
		t.Error("a force the board did not take in time is no fault")
	}
}

// deadAcq takes the arm and the force and never has a record.
type deadAcq struct{ stubAcq }

// TRLC-LINKS: REQ-DSO-008
func (a *deadAcq) Wait(context.Context, time.Duration) (hal.Status, error) {
	return hal.Status{}, hal.ErrTimeout
}

// A forced capture that never has its record ends as a fault; a wait for a
// trigger goes on.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-009, REQ-DSO-294
func TestAForcedCaptureWithoutARecordIsAFault(t *testing.T) {
	for _, norm := range []bool{false, true} {
		var log []string
		clk, now := fakeClock()
		from := *now
		c := &scriptCycle{log: &log, running: true, capture: Capture{Normal: true, Norm: norm, AutoWait: 100 * time.Millisecond, ForcedMost: 12 * time.Second}}
		l := NewLoop(LoopConfig{Acquirer: &deadAcq{stubAcq{log: &log}}, Cycle: c, Clock: clk})
		c.watch = func(bool) Interrupt {
			if now.Sub(from) > time.Minute {
				l.Stop()
			}
			return Continue
		}
		_, ok := l.armAndWait(context.Background(), c.capture, clk.Now())
		took := now.Sub(from)
		if ok || norm && took < time.Minute || !norm && (took < 12*time.Second || took > 13*time.Second) {
			t.Errorf("normal %v: record %v after %v; %q", norm, ok, took, log)
		}
	}
}
