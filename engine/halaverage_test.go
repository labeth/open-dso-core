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
		a.take(frame(1000), 1, true, false, now)
	}
	f := frame(3000)
	if a.take(f, 2, true, false, now); a.k != 1 || f.Precision(0)[0] != 3000 {
		t.Errorf("%d captures of the settings before are in it", a.k-1)
	}
	if a.take(frame(1), 2, false, false, now.Add(averageAlone/2)); a.k != 1 {
		t.Error("an untriggered capture joined")
	}
	if a.take(frame(1), 2, false, true, now.Add(2*averageAlone)); a.k != 1 || a.trigAt.IsZero() {
		t.Error("NORMAL averages captures without a trigger")
	}
}
