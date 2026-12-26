package engine

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// commitBoard is the fake whose front end answers as the test says and keeps
// what it was last set to.
type commitBoard struct {
	*halfake.Board
	fe *answeringFrontEnd
}

type answeringFrontEnd struct {
	hal.FrontEnd
	mu     sync.Mutex
	answer func(c hal.Channel) error // of C1's settings; nil: taken
	sets   int
	vdiv   float64
}

func (b commitBoard) FrontEnd() hal.FrontEnd { return b.fe }

func (f *answeringFrontEnd) Set(ch int, c hal.Channel) (hal.Channel, error) {
	if ch != 0 {
		return f.FrontEnd.Set(ch, c)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets++
	if f.answer != nil {
		if err := f.answer(c); err != nil {
			return c, err
		}
	}
	got, err := f.FrontEnd.Set(ch, c)
	if err == nil {
		f.vdiv = got.VoltsDiv
	}
	return got, err
}

// Get is C1's V/div as last taken: the fake's own Get has it only once the plan
// is configured.
func (f *answeringFrontEnd) Get(ch int) hal.Channel {
	c := f.FrontEnd.Get(ch)
	f.mu.Lock()
	defer f.mu.Unlock()
	if ch == 0 && f.vdiv != 0 {
		c.VoltsDiv = f.vdiv
	}
	return c
}

func (f *answeringFrontEnd) state() (sets int, vdiv float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sets, f.vdiv
}

func (f *answeringFrontEnd) answers(fn func(c hal.Channel) error) {
	f.mu.Lock()
	f.answer, f.sets = fn, 0
	f.mu.Unlock()
}

func startCommitBoard(t *testing.T) (b commitBoard, inst *instrument.Model, c *collector, told func() []error) {
	t.Helper()
	fake := halfake.New(halfake.Config{})
	b = commitBoard{fake, &answeringFrontEnd{FrontEnd: fake.FrontEnd()}}
	inst = instrument.New(instrument.State{
		Channels: []hal.Channel{{On: true, VoltsDiv: 1}, {On: true, VoltsDiv: 1}}, TimeDivS: 1e-6, Running: true, Sweep: hal.Auto,
	}, nil)
	var mu sync.Mutex
	var errs []error
	inst.OnRefused(func(err error) { mu.Lock(); errs = append(errs, err); mu.Unlock() })
	c = startLoop(b, inst)
	t.Cleanup(func() { c.stop() })
	c.waitFor(t, 1)
	return b, inst, c, func() []error { mu.Lock(); defer mu.Unlock(); return append([]error(nil), errs...) }
}

func setVdiv(t *testing.T, inst *instrument.Model, v float64) {
	t.Helper()
	if err := inst.Change(func(s *instrument.State) error { s.Channels[0].VoltsDiv = v; return nil }); err != nil {
		t.Fatal(err)
	}
}

// A setting whose commit meets a bus error is committed again: it stays as the
// user set it, and nobody is told of a refusal.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func TestABusErrorDoesNotUndoASetting(t *testing.T) {
	b, inst, _, told := startCommitBoard(t)
	left := 2
	b.fe.answers(func(hal.Channel) error {
		if left--; left >= 0 {
			return errors.New("the bus did not answer")
		}
		return nil
	})
	setVdiv(t, inst, 5)
	waitUntil(t, "5 V/div on the board", func() bool { _, v := b.fe.state(); return v == 5 })
	time.Sleep(20 * time.Millisecond)
	if v := inst.State().Channels[0].VoltsDiv; v != 5 || len(told()) != 0 {
		t.Fatalf("%g V/div wanted after a bus error, refusals %v; want 5 V/div and none", v, told())
	}
}

// A setting that fails and whose last good state fails too is not taken for
// applied: the last good state is committed until the board takes it, nothing
// is captured meanwhile, and the user is told once.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func TestAFailedRestoreIsTriedAgain(t *testing.T) {
	b, inst, c, told := startCommitBoard(t)
	b.fe.answers(func(c hal.Channel) error {
		if c.VoltsDiv == 5 {
			return hal.Refuse("5 V/div", "not here")
		}
		return errors.New("the bus did not answer")
	})
	setVdiv(t, inst, 5)
	waitUntil(t, "the last state tried again", func() bool { n, _ := b.fe.state(); return n >= 5 })
	arms := len(b.ArmKinds())
	waitUntil(t, "and again", func() bool { n, _ := b.fe.state(); return n >= 7 })
	if n := len(b.ArmKinds()); n != arms {
		t.Errorf("%d captures armed in a state the board did not take", n-arms)
	}
	b.fe.answers(nil)
	waitUntil(t, "the last state on the board", func() bool { n, v := b.fe.state(); return n > 0 && v == 1 })
	c.mu.Lock()
	n := len(c.frames)
	c.mu.Unlock()
	c.waitFor(t, n+2)
	if v := inst.State().Channels[0].VoltsDiv; v != 1 || len(told()) != 1 {
		t.Fatalf("%g V/div wanted, refusals %v; want the last good 1 V/div and one refusal", v, told())
	}
}

// A setting the board never takes, whatever its reason, is given up in the
// end: the last good one runs on.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func TestASettingThatNeverCommitsIsGivenUp(t *testing.T) {
	b, inst, _, told := startCommitBoard(t)
	b.fe.answers(func(c hal.Channel) error {
		if c.VoltsDiv == 5 {
			return errors.New("no such relay")
		}
		return nil
	})
	setVdiv(t, inst, 5)
	waitUntil(t, "the setting given up", func() bool { return len(told()) == 1 })
	waitUntil(t, "the last state wanted", func() bool { return inst.State().Channels[0].VoltsDiv == 1 })
	if n, v := b.fe.state(); n != commitTries+1 || v != 1 {
		t.Fatalf("%d commits, %g V/div; want %d tries and the last state's 1 V/div", n, v, commitTries)
	}
}

// lostFrontEnd is an acquirer that goes on without the front end once lost is set.
type lostFrontEnd struct {
	hal.Acquirer
	lost *atomic.Pointer[hal.Refusal]
}

// TRLC-LINKS: REQ-DSO-008
func (a lostFrontEnd) TakeFault() error {
	if r := a.lost.Swap(nil); r != nil {
		return r
	}
	return nil
}

type lostFrontEndBoard struct {
	commitBoard
	lost *atomic.Pointer[hal.Refusal]
}

// TRLC-LINKS: REQ-DSO-008
func (b lostFrontEndBoard) Acquirer() hal.Acquirer {
	return lostFrontEnd{b.commitBoard.Acquirer(), b.lost}
}

// A board that goes on without its front end is told of once, and the V/div is
// the one the hardware has, not the one asked for; captures go on.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-1001
func TestAFrontEndThatIsLostIsToldAndTheScaleIsItsOwn(t *testing.T) {
	cb := commitBoard{Board: halfake.New(halfake.Config{})}
	cb.fe = &answeringFrontEnd{FrontEnd: cb.Board.FrontEnd()}
	b := lostFrontEndBoard{cb, &atomic.Pointer[hal.Refusal]{}}
	inst := instrument.New(loopState(hal.Auto), nil)
	var mu sync.Mutex
	var told []error
	inst.OnRefused(func(err error) { mu.Lock(); told = append(told, err); mu.Unlock() })
	c := startLoop(b, inst)
	defer c.stop()
	c.waitFor(t, 1) // the first pass may commit twice, and would undo what the hardware did itself
	setVdiv(t, inst, 5)
	waitUntil(t, "5 V/div on the board", func() bool { _, v := b.fe.state(); return v == 5 })
	b.fe.mu.Lock()
	b.fe.vdiv = 2 // the hardware's own
	b.fe.mu.Unlock()
	b.lost.Store(&hal.Refusal{Feature: "the front end", Reason: "it does not answer"})
	waitUntil(t, "the hardware's V/div wanted", func() bool { return inst.State().Channels[0].VoltsDiv == 2 })
	c.mu.Lock()
	n := len(c.frames)
	c.mu.Unlock()
	c.waitFor(t, n+3)
	mu.Lock()
	defer mu.Unlock()
	if len(told) != 1 || inst.State().Channels[0].VoltsDiv != 2 {
		t.Errorf("told %v, %g V/div wanted", told, inst.State().Channels[0].VoltsDiv)
	}
}

// A board whose waits fail at once leaves the core to the display and the web:
// the loop pauses between its captures.
// TRLC-LINKS: REQ-DSO-008
func TestAFailingWaitDoesNotSpin(t *testing.T) {
	b := halfake.New(halfake.Config{})
	b.SetWaitError(errors.New("the bus did not answer"))
	inst := instrument.New(loopState(hal.Auto), nil)
	l, _ := NewHALLoop(HALConfig{Board: b, Instrument: inst, IdleWait: 10 * time.Millisecond, WaitSlice: time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	l.Run(ctx)
	if n := len(b.ArmKinds()); n < 1 || n > 31 {
		t.Fatalf("%d captures armed in 300 ms with a pause of 10 ms, want 1 to 31", n)
	}
	b.SetWaitError(nil)
}
