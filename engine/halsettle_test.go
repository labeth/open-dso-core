// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// settleBoard is a board whose input has not settled while moving is set:
// ArmSettled waits until it has, or, with restless, for nothing.
type settleBoard struct {
	wholeBoard
	moving, restless *atomic.Bool
	waits            *atomic.Int32
	unsettled        *atomic.Bool // the capture armed
}

func newSettleBoard() settleBoard {
	return settleBoard{newWholeBoard(false), new(atomic.Bool), new(atomic.Bool), new(atomic.Int32), new(atomic.Bool)}
}

func (b settleBoard) Acquirer() hal.Acquirer { return settleAcquirer{b.wholeBoard.Acquirer(), b} }

type settleAcquirer struct {
	hal.Acquirer
	b settleBoard
}

func (a settleAcquirer) Arm() error {
	a.b.unsettled.Store(a.b.moving.Load())
	return a.Acquirer.Arm()
}

func (a settleAcquirer) ArmSettled() error {
	a.b.waits.Add(1)
	if !a.b.restless.Load() {
		a.b.moving.Store(false)
	}
	return a.Arm()
}

func (a settleAcquirer) Wait(ctx context.Context, d time.Duration) (hal.Status, error) {
	st, err := a.Acquirer.Wait(ctx, d)
	st.Unsettled = a.b.unsettled.Load()
	return st, err
}

// lastOf waits until the run has ended and n frames have come since, or none for
// a while, and is the last one.
func (c *collector) lastOf(t *testing.T, inst *instrument.Model) *sample.Frame {
	t.Helper()
	n := 0
	for quiet := time.Now(); time.Since(quiet) < 100*time.Millisecond; time.Sleep(time.Millisecond) {
		c.mu.Lock()
		if len(c.frames) != n || inst.State().Running {
			n, quiet = len(c.frames), time.Now()
		}
		c.mu.Unlock()
	}
	return c.waitFor(t, n)[n-1]
}

// While the input settles a running scope waits for nothing: every capture is
// shown, marked, and none is averaged or measured.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-012, REQ-DSO-311
func TestCapturesGoOnWhileTheInputSettles(t *testing.T) {
	b := newSettleBoard()
	b.moving.Store(true)
	s := loopState(hal.Auto)
	s.Mode, s.Averages = hal.Average, 8
	inst := instrument.New(s, nil)
	c := startLoop(b, inst)
	defer c.stop()
	for i, f := range c.waitFor(t, 20) {
		if !f.Status.Unsettled || f.Cond.Filter != "" || f.Reads(true, f.ScaleGen) {
			t.Fatalf("frame %d: unsettled %v, filter %q", i, f.Status.Unsettled, f.Cond.Filter)
		}
	}
	if n := b.waits.Load(); n != 0 {
		t.Errorf("%d captures of a running scope waited", n)
	}
	b.moving.Store(false)
	for n := len(c.waitFor(t, 1)); ; n++ {
		if f := c.waitFor(t, n+1)[n]; !f.Status.Unsettled {
			if f.Cond.Filter == "" || !f.Reads(true, inst.State().ScaleGen) {
				t.Errorf("settled: filter %q, reads %v", f.Cond.Filter, f.Reads(true, inst.State().ScaleGen))
			}
			break
		}
	}
}

// A SINGLE and a STOP pressed while the input settles leave a settled record on
// the screen; a STOP of an average leaves a settled picture.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestTheRecordKeptIsASettledOne(t *testing.T) {
	for _, mode := range []hal.AcqMode{hal.Normal, hal.Average} {
		for name, press := range map[string]func(*instrument.State){
			"single": func(s *instrument.State) { s.Single = true },
			"stop":   func(s *instrument.State) { s.Running = false },
			"stop with a setting": func(s *instrument.State) {
				s.Running, s.Channels[0].VoltsDiv = false, 2*s.Channels[0].VoltsDiv
			},
		} {
			b := newSettleBoard()
			b.moving.Store(true)
			s := loopState(hal.Auto)
			s.Mode, s.Averages = mode, 2
			inst := instrument.New(s, nil)
			c := startLoop(b, inst)
			c.waitFor(t, 3)
			if err := inst.Change(func(s *instrument.State) error { press(s); return nil }); err != nil {
				t.Fatal(err)
			}
			f := c.lastOf(t, inst)
			c.stop()
			if f.Status.Unsettled || b.waits.Load() == 0 || mode == hal.Normal && f.Len() != recordSpan {
				t.Errorf("%s in mode %v: %d samples, unsettled %v, %d captures waited", name, mode, f.Len(), f.Status.Unsettled, b.waits.Load())
			}
		}
	}
}

// An input that never comes to rest does not keep a scope from stopping.
// TRLC-LINKS: REQ-DSO-008
func TestAStopEndsOnARestlessInput(t *testing.T) {
	b := newSettleBoard()
	b.moving.Store(true)
	b.restless.Store(true)
	inst := instrument.New(loopState(hal.Auto), nil)
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 3)
	_ = inst.Change(func(s *instrument.State) error { s.Running = false; return nil })
	if f := c.lastOf(t, inst); f.Len() != recordSpan || b.waits.Load() != settleTries {
		t.Errorf("the record a stop left: %d samples after %d waits, want %d after %d", f.Len(), b.waits.Load(), recordSpan, settleTries)
	}
}

// A STOP whose capture took a record while the input settled keeps that record, one
// too long to be taken again, and its readings say that they are not to be read.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011, REQ-DSO-311
func TestAStoppedRecordOfAnUnsettledInputIsMarked(t *testing.T) {
	b := newSettleBoard()
	b.moving.Store(true)
	b.restless.Store(true)
	inst := instrument.New(loopState(hal.Auto), nil)
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 3)
	_ = inst.Change(func(s *instrument.State) error { s.Running = false; return nil })
	f := c.lastOf(t, inst)
	if f.Len() != recordSpan {
		t.Fatalf("%d samples: not the record whole", f.Len())
	}
	if !f.Status.Unsettled || f.Reads(false, f.ScaleGen) {
		t.Errorf("unsettled %v, its readings shown %v", f.Status.Unsettled, f.Reads(false, f.ScaleGen))
	}
}
