// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// patchyBoard triggers on every third capture; the others are forced by its AUTO.
type patchyBoard struct {
	*halfake.Board
	waits *atomic.Int32
	never *atomic.Bool // no capture triggers
	kinds *sync.Map    // record: triggered
}

type patchyAcquirer struct {
	hal.Acquirer
	b patchyBoard
}

// TRLC-LINKS: REQ-DSO-012
func (b patchyBoard) Acquirer() hal.Acquirer { return patchyAcquirer{b.Board.Acquirer(), b} }

// TRLC-LINKS: REQ-DSO-012
func (a patchyAcquirer) Wait(ctx context.Context, d time.Duration) (hal.Status, error) {
	st, err := a.Acquirer.Wait(ctx, d)
	if err == nil && (a.b.never.Load() || a.b.waits.Add(1)%3 != 0) {
		st.Triggered, st.Forced = false, true
	}
	if err == nil {
		a.b.kinds.Store(st.Record, st.Triggered)
	}
	return st, err
}

// averageState averages n captures in sweep.
// TRLC-LINKS: REQ-DSO-012
func averageState(sweep hal.Sweep, n int) instrument.State {
	s := loopState(sweep)
	s.Mode, s.Averages = hal.Average, n
	return s
}

// SINGLE in the average takes as many captures as it averages, of its own.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-012
func TestASingleAverageIsWhole(t *testing.T) {
	inst := instrument.New(averageState(hal.Single, 8), nil)
	c := startLoop(halfake.New(halfake.Config{}), inst)
	c.waitFor(t, 8)
	for end := time.Now().Add(20 * time.Second); inst.State().Running && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	got := c.stop()
	if inst.State().Running {
		t.Fatal("still running")
	}
	for i, f := range got {
		t.Log(i, f.Cond.Filter)
	}
	if len(got) != 8 || got[7].Cond.Filter != "average 8/8" {
		t.Fatalf("stopped after %d captures", len(got))
	}
}

// Captures AUTO forced neither join the average of the triggered ones nor take its
// place on the screen; without a trigger they are averaged on their own.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-012
func TestForcedCapturesStayOutOfTheAverage(t *testing.T) {
	b := patchyBoard{halfake.New(halfake.Config{}), new(atomic.Int32), new(atomic.Bool), new(sync.Map)}
	triggered := func(f *sample.Frame) bool { v, ok := b.kinds.Load(f.Status.Record); return ok && v == true }
	b.waits.Store(2) // the first one triggers
	inst := instrument.New(averageState(hal.Auto, 4), nil)
	c := startLoop(b, inst)
	defer c.stop()
	for i, f := range c.waitFor(t, 12)[:12] {
		if !triggered(f) || i >= 3 && f.Cond.Filter != "average 4/4" {
			t.Fatalf("picture %d: triggered %v, %q", i, triggered(f), f.Cond.Filter)
		}
	}
	b.never.Store(true)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		got := c.waitFor(t, 1)
		if f := got[len(got)-1]; !triggered(f) && f.Cond.Filter == "average 4/4" {
			return
		}
		if time.Now().After(end) {
			t.Fatal("no average without a trigger")
		}
	}
}

// A setting that changes what is captured starts the average again though the
// records are as long and as scaled as before.
// TRLC-LINKS: REQ-DSO-012
func TestASettingStartsTheAverageAgain(t *testing.T) {
	a := average{n: 8, on: true}
	now := time.Now()
	frame := func(v uint16) *sample.Frame { return averageFrame(-1, []uint16{v}, []uint16{v}) }
	for range 3 {
		a.take(frame(1000), 1, true, false, false, now)
	}
	f := frame(3000)
	if a.take(f, 2, true, false, false, now); a.k != 1 || f.Precision(0)[0] != 3000 {
		t.Errorf("%d captures of the settings before are in it", a.k-1)
	}
	if a.take(frame(1), 2, false, false, false, now.Add(averageAlone/2)); a.k != 1 {
		t.Error("an untriggered capture joined")
	}
	if a.take(frame(1), 2, false, true, false, now.Add(2*averageAlone)); a.k != 1 || a.trigAt.IsZero() {
		t.Error("NORMAL averages captures without a trigger")
	}
}

// Fewer captures asked for than the average holds: it is right from the next one on.
// TRLC-LINKS: REQ-DSO-012
func TestAnAverageOfFewerCaptures(t *testing.T) {
	a := average{n: 128, on: true}
	flat := func() *sample.Frame {
		return averageFrame(-1, []uint16{100 << 8, 100 << 8}, []uint16{50 << 8, 50 << 8})
	}
	for range 128 {
		a.take(flat(), 1, true, false, false, time.Now())
	}
	a.n = 16
	for i := range 40 {
		f := flat()
		if a.take(f, 1, true, false, false, time.Now()); f.Precision(0)[0] != 100<<8 || f.Precision(1)[1] != 50<<8 {
			t.Fatalf("capture %d after the change: %#x, %#x", i, f.Precision(0)[0], f.Precision(1)[1])
		}
	}
}

// An average that began with a capture whose trigger has no place starts again at
// the first that has one: the others are laid on it.
// TRLC-LINKS: REQ-DSO-012
func TestAnAverageIsLaidOnTheFirstTrigger(t *testing.T) {
	a := average{n: 16, on: true}
	a.take(averageFrame(-1, make([]uint16, 100), make([]uint16, 100)), 1, true, false, false, time.Now())
	for i := range 20 {
		at := 50 + float64(i%7)
		q := make([]uint16, 100)
		for j := range q {
			if q[j] = 50 << 8; float64(j) >= at {
				q[j] = 200 << 8
			}
		}
		f := averageFrame(at, q, make([]uint16, 100))
		a.take(f, 1, true, false, false, time.Now())
		if w := f.Precision(0); f.TriggerAt != 50 || w[49] != 50<<8 || w[50] != 200<<8 {
			t.Fatalf("capture %d: trigger at %g, %d then %d", i, f.TriggerAt, w[49]>>8, w[50]>>8)
		}
	}
}

// A tool's record of its own rate is no part of the average and does not end it; a
// channel that was not read ends it when it is.
// TRLC-LINKS: REQ-DSO-012
func TestTheAverageAndAToolsRecord(t *testing.T) {
	a := average{n: 16, on: true}
	frame := func(sampleS float64, unread bool) *sample.Frame {
		f := averageFrame(-1, []uint16{200 << 8}, []uint16{200 << 8})
		f.SampleS, f.Traces[1].Unread = sampleS, unread
		return f
	}
	for i := range 40 {
		a.take(frame(1e-9, true), 1, true, false, false, time.Now())
		f := frame(16e-9, true)
		if a.take(f, 1, true, false, true, time.Now()); a.k != min(i+1, 16) || f.Cond.Filter != "" {
			t.Fatalf("after %d pictures and as many records it holds %d; the record says %q", i+1, a.k, f.Cond.Filter)
		}
	}
	if a.take(frame(1e-9, false), 1, true, false, false, time.Now()); a.k != 1 {
		t.Error("a channel that is switched on fades in")
	}
}

// Whatever a capture is made with starts the average again; what is only shown
// otherwise, and a stop, does not.
// TRLC-LINKS: REQ-DSO-012
func TestWhatStartsTheAverageAgain(t *testing.T) {
	for name, set := range map[string]func(*instrument.State){
		"slope":     func(s *instrument.State) { s.Trigger.Running().Stages[0].Levels.Slope = hal.Falling },
		"level":     func(s *instrument.State) { s.Trigger.Running().Stages[0].Levels.High += .5 },
		"source":    func(s *instrument.State) { s.Trigger.Running().Stages[0].Source.Index = 1 },
		"type":      func(s *instrument.State) { s.Trigger.Type = instrument.TrigPulse },
		"coupling":  func(s *instrument.State) { s.Channels[0].Coupling = hal.AC },
		"bandwidth": func(s *instrument.State) { s.Channels[0].BWLimit = 20e6 },
		"position":  func(s *instrument.State) { s.DelayS += s.TimeDivS / 2 },
		"averages":  func(s *instrument.State) { s.Averages = 4 },
	} {
		inst := instrument.New(averageState(hal.Auto, 8), nil)
		was := inst.State().CaptureGen
		if err := inst.Change(func(s *instrument.State) error { set(s); return nil }); err != nil {
			t.Fatal(name, err)
		}
		if inst.State().CaptureGen == was {
			t.Errorf("%s: the captures before and after are averaged together", name)
		}
	}
}
