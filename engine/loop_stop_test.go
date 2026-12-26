// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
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

// A STOP ends the capture it lands in within stopEnds at every time/div, in
// every sweep and whatever the capture waits for; a record that is about to be
// whole is finished, and one that triggered is not forced.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestAStopEndsEveryCaptureSoon(t *testing.T) {
	const slice = 50 * time.Millisecond
	for _, tdiv := range []time.Duration{time.Microsecond, 10 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond, time.Second, 10 * time.Second, 50 * time.Second} {
		for _, sweep := range []string{"auto", "normal"} { // a SINGLE waits as NORMAL does
			for _, share := range []float64{0, .5, 1} { // the trigger's place
				half := time.Duration(share * float64(10*tdiv))
				rest := 10*tdiv - half
				for _, st := range []struct {
					name       string
					trig, stop time.Duration
				}{
					{"filling before the trigger", -1, half / 2},
					{"waiting for a trigger", -1, half + 20*time.Millisecond},
					{"just triggered", half, half + 2*slice},
					{"half filled", half, half + 2*slice + rest/2},
					{"nearly whole", half, half + rest - rest/20},
				} {
					clk, now := fakeClock()
					acq := &fillAcq{now: now, pre: half, fill: rest, trig: st.trig}
					start := *now
					var log []string
					var stopAt time.Time
					c := &scriptCycle{log: &log, running: true, liveness: true, capture: Capture{Normal: true, Norm: sweep == "normal", AutoWait: 100*time.Millisecond + half, Pre: half, Fill: rest}}
					c.watch = func(bool) Interrupt {
						if now.Sub(start) < st.stop {
							return Continue
						}
						if stopAt.IsZero() {
							stopAt = *now
						}
						c.force = c.force || now.Sub(stopAt) >= stopWait && acq.forces == 0
						return Finish
					}
					l := NewLoop(LoopConfig{Acquirer: acq, Cycle: c, Clock: clk, WaitSlice: slice})
					l.pass(context.Background())
					name := fmt.Sprintf("%v/div %s, trigger at %g, %s", tdiv, sweep, share, st.name)
					if stopAt.IsZero() {
						continue // the record was whole before the stop
					}
					took := now.Sub(stopAt)
					shown := strings.Contains(strings.Join(log, "; "), "frame ")
					if took > stopEnds+slice {
						t.Errorf("%s: the stop took %v", name, took)
					}
					if at, _, ok := acq.at(); !shown && ok && at.Add(acq.fill).Sub(stopAt) < stopMost {
						t.Errorf("%s: given up %v before its record was whole", name, at.Add(acq.fill).Sub(*now))
					}
					if st.trig >= 0 && acq.forces != 0 {
						t.Errorf("%s: a capture that triggered was forced", name)
					}
					if most := int(now.Sub(start)/slice) + 10; acq.waits > most {
						t.Errorf("%s: %d looks at the capture in %v, want %d at most", name, acq.waits, now.Sub(start), most)
					}
				}
			}
		}
	}
}

// AUTO waits for a triggered slow record in whole slices: past its own wait it
// asked the board without a pause until the record was full, and nothing else
// on the scope's one core ran.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestAutoWaitsForASlowTriggeredRecordWithoutSpinning(t *testing.T) {
	clk, now := fakeClock()
	acq := &fillAcq{now: now, fill: 2 * time.Second, trig: 10 * time.Millisecond}
	var log []string
	c := &scriptCycle{log: &log, running: true, liveness: true, capture: Capture{Normal: true, AutoWait: 100 * time.Millisecond, Fill: 2 * time.Second}}
	NewLoop(LoopConfig{Acquirer: acq, Cycle: c, Clock: clk, WaitSlice: 50 * time.Millisecond}).pass(context.Background())
	if got := strings.Join(log, "; "); !strings.HasPrefix(got, "frame forced false") || acq.forces != 0 {
		t.Errorf("the pass: %s, %d forces", got, acq.forces)
	}
	if acq.waits > 60 {
		t.Errorf("%d looks at a record of 2 s", acq.waits)
	}
}

// slowAcquirer is a board's whose record is never whole in a test's time; it
// triggers at once when hit is set.
type slowAcquirer struct {
	hal.Acquirer
	board *slowBoard
}

type slowBoard struct {
	wholeBoard
	hit bool
}

func (b *slowBoard) Acquirer() hal.Acquirer {
	return slowAcquirer{b.Board.Acquirer(), b}
}

func (a slowAcquirer) Wait(ctx context.Context, d time.Duration) (hal.Status, error) {
	if err := ctx.Err(); err != nil {
		return hal.Status{}, err
	}
	time.Sleep(d)
	return hal.Status{Triggered: a.board.hit}, hal.ErrTimeout
}

func (a slowAcquirer) Force() error { return nil }

// A STOP of a slow capture stops the scope at once, in every sweep, whether the
// capture has triggered or not.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestHALStopsInASlowCapture(t *testing.T) {
	for _, hit := range []bool{false, true} {
		for _, sweep := range []hal.Sweep{hal.NormalSweep, hal.Single, hal.Auto} {
			s := loopState(sweep)
			s.TimeDivS = 50
			b := &slowBoard{newWholeBoard(true), hit}
			inst := instrument.New(s, nil)
			l, c := NewHALLoop(HALConfig{Board: b, Instrument: inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond})
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { defer close(done); l.Run(ctx) }()
			waitUntil(t, "a capture armed", func() bool { return b.Board.Acquirer().State() == hal.Armed })
			inst.SetRunning(false)
			// 500 s of record: only a capture given up ends the armed state
			waitUntil(t, "the capture's end", func() bool { return b.Board.Acquirer().State() == hal.Idle })
			cancel()
			<-done
			if c.Running() {
				t.Errorf("sweep %v, triggered %v: still running", sweep, hit)
			}
		}
	}
}
