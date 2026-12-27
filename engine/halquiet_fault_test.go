// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// faultyBoard shares its core with the display, and its record reads panic.
type faultyBoard struct{ *halfake.Board }

func (b faultyBoard) Profile() hal.Profile {
	p := b.Board.Profile()
	p.Budget.QuietAcquire = true
	return p
}

func (b faultyBoard) Readout() hal.Readout { return faultyReadout{b.Board.Readout()} }

type faultyReadout struct{ hal.Readout }

func (faultyReadout) Read(context.Context, hal.ReadRequest, []*sample.Frame, func()) error {
	panic("a fault")
}

// A fault in a record's read does not leave the display waiting for the owner:
// what it has is drawn, and the scope can end.
// TRLC-LINKS: REQ-DSO-001, REQ-DSO-168
func TestAFaultInAReadLetsTheDisplayIn(t *testing.T) {
	l, c := NewHALLoop(HALConfig{Board: faultyBoard{halfake.New(halfake.Config{})}, Instrument: instrument.New(loopState(hal.Auto), nil), IdleWait: time.Millisecond, WaitSlice: time.Millisecond})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); l.Run(ctx) }()
	waitUntil(t, "the fault", l.Wedged)
	in := make(chan struct{})
	go func() { c.QuietRLock(); c.QuietRUnlock(); close(in) }()
	select {
	case <-in:
	case <-time.After(10 * time.Second):
		t.Error("the display waits for a loop that has ended")
	}
	cancel()
	<-done
}
