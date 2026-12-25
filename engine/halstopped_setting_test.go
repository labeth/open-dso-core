package engine_test

import (
	"context"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// A setting changed as the stopped record comes up, before the stop itself is
// committed, shows the record again: it was committed with the stop and taken
// for the stop alone, and the record stayed at the old setting.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestASettingChangedAsTheRunStopsIsShown(t *testing.T) {
	const screen = 300_000
	b := newReducedBoard(t, 2, screen, 100_000)
	inst := instrument.New(reducedState(2, screen), nil)
	shown := make(chan uint64, 100)
	live, stopped := make(chan struct{}, 1), false
	l, _ := engine.NewHALLoop(engine.HALConfig{Board: b, Instrument: inst, IdleWait: time.Millisecond, WaitSlice: time.Millisecond, Publish: func(f *sample.Frame) {
		if inst.State().Running {
			select {
			case live <- struct{}{}:
			default:
			}
			return
		}
		if !f.Lasting {
			return
		}
		if !stopped { // the owner publishes: it commits the stop after this
			stopped = true
			_ = inst.Change(func(s *instrument.State) error { s.Channels[0].OffsetV = 1; return nil })
		}
		shown <- f.Seq
	}})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	<-live
	inst.SetRunning(false)
	for i := range 2 {
		select {
		case <-shown:
		case <-time.After(20 * time.Second):
			t.Fatalf("the stopped record was shown %d times, want it again at the new setting", i)
		}
	}
}
