package engine_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// dearBoard is a reducedBoard whose read of samples takes takes, and of an
// envelope 50 ms.
type dearBoard struct {
	reducedBoard
	takes time.Duration
}

func (b dearBoard) Readout() hal.Readout {
	r, ok := b.reducedBoard.Readout().(loggedReadout)
	if !ok {
		return nil
	}
	return dearReadout{r, b.takes}
}

type dearReadout struct {
	loggedReadout
	takes time.Duration
}

func (r dearReadout) Read(ctx context.Context, q hal.ReadRequest, dst []*sample.Frame, yield func()) error {
	for _, w := range q.Windows {
		switch {
		case w.Role != hal.Main:
		case w.Want == sample.PeakPairs:
			time.Sleep(50 * time.Millisecond)
		default:
			time.Sleep(r.takes)
		}
	}
	return r.loggedReadout.Read(ctx, q, dst, yield)
}

// A tool that asks for one full-rate record at a time gets a dear one in turns:
// one for each time it asks, an eighth of the time, the scope's own pictures
// between and marked so; another reader's
// need holds between the turns; stopped, the record is the tool's at once. In a
// synctest bubble a read takes what dearBoard says, whatever the host.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010
func TestAToolsRecordsComeInTurns(t *testing.T) {
	const screen = 100_000 // a record of it is at the full rate
	tool := instrument.RecordNeed{FullRate: true, Turns: true}
	run := func(name string, test func(t *testing.T)) {
		t.Run(name, func(t *testing.T) { synctest.Test(t, test) })
	}
	start := func(t *testing.T, takes time.Duration) (*instrument.Model, *frameLog) {
		t.Helper()
		inst := instrument.New(reducedState(2, screen), nil)
		c := startLoop(dearBoard{newReducedBoard(t, 2, screen, 50_000), takes}, inst)
		t.Cleanup(func() { c.stop() })
		c.waitFor(t, 3)
		return inst, c
	}
	count := func(fs []*sample.Frame) (turns, between int) {
		for _, f := range fs {
			switch {
			case isSamples(f) && !f.Between:
				turns++
			case isEnvelope(f) && f.Between:
				between++
			}
		}
		return turns, between
	}

	run("dear", func(t *testing.T) {
		t.Helper()
		inst, c := start(t, 60*time.Millisecond)
		from := len(c.now())
		inst.Lease("web", tool, 10*time.Second)
		time.Sleep(time.Second)
		if turns, between := count(c.now()[from:]); turns != 1 || between < 15 {
			t.Errorf("asked once: %d records and %d pictures between, want 1 and 15 or more", turns, between)
		}
		from = len(c.now())
		t0 := time.Now()
		for time.Since(t0) < 2*time.Second {
			inst.Lease("web", tool, 10*time.Second)
			time.Sleep(5 * time.Millisecond)
		}
		// a turn each 8 x 60 ms and the picture under way
		if turns, between := count(c.now()[from:]); turns < 3 || turns > 4 || between < 7*turns {
			t.Errorf("asked again and again for 2 s: %d records and %d pictures between", turns, between)
		}
		inst.Lease("web", instrument.RecordNeed{}, 0)
		c.last(t, "the scope's own picture once the tool is gone", func(f *sample.Frame) bool { return isEnvelope(f) && !f.Between })
	})
	run("cheap", func(t *testing.T) {
		t.Helper()
		inst, c := start(t, 10*time.Millisecond)
		from := len(c.now())
		for range 10 {
			inst.Lease("web", tool, 10*time.Second)
			time.Sleep(200 * time.Millisecond) // long enough for a pass under way and the record's
		}
		if turns, _ := count(c.now()[from:]); turns < 9 || turns > 10 {
			t.Errorf("asked ten times: %d records", turns)
		}
	})
	run("beside another reader", func(t *testing.T) {
		t.Helper()
		inst, c := start(t, 60*time.Millisecond)
		inst.Lease("eye", instrument.RecordNeed{FullRate: true}, 10*time.Second)
		inst.Lease("web", tool, 10*time.Second)
		c.last(t, "samples", isSamples)
		from := len(c.now())
		c.waitFor(t, from+4)
		for _, f := range c.now()[from:] {
			if !isSamples(f) || f.Between {
				t.Errorf("a picture of %v, between %v: the other reader's records are the tool's too", f.Content, f.Between)
			}
		}
	})
	run("stopped", func(t *testing.T) {
		t.Helper()
		inst, c := start(t, 60*time.Millisecond)
		inst.Lease("web", tool, 10*time.Second)
		c.last(t, "a record", isSamples)
		c.last(t, "a picture between", isEnvelope)
		inst.SetRunning(false)
		inst.Lease("web", tool, 10*time.Second)
		c.last(t, "the stopped record's samples", func(f *sample.Frame) bool { return isSamples(f) && !f.Between })
	})
}
