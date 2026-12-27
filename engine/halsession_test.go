package engine

import (
	"context"
	"fmt"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// fakeSession is a board session the test starts and ends by hand.
type fakeSession struct {
	host          hal.SessionHost
	active        bool
	starting      bool // it holds its image, not the acquisition yet
	record        bool
	serves, steps int
	closed        bool
	start         func() // a request Serve takes; nil: none
}

func (s *fakeSession) Attach(h hal.SessionHost) { s.host = h }
func (s *fakeSession) Serve() {
	s.serves++
	if s.start != nil {
		s.start()
	}
}
func (s *fakeSession) Step(context.Context) bool { s.steps++; return s.active }
func (s *fakeSession) Active() bool              { return s.active }
func (s *fakeSession) Close()                    { s.closed = true }
func (s *fakeSession) HoldsImage() bool          { return s.starting }
func (s *fakeSession) TakeRecord() bool {
	taken := s.record
	s.record = false
	return taken
}

// sessionBoard is the fake board with a session of its own.
type sessionBoard struct {
	*halfake.Board
	s *fakeSession
}

func (b sessionBoard) Session() (hal.Session, bool) { return b.s, true }

// A board's session runs on the HAL cycle's owner: attached at the open,
// served at each commit point, given the pass while it holds the
// acquisition (a waiting capture leaves it), with the settings made
// meanwhile committed as they come and the whole state again once it ends;
// its stop goes through the instrument; the record it ended on is read
// whole, its image kept while it is shown; the cycle's close ends it.
// TRLC-LINKS: REQ-DSO-013, REQ-DSO-018
func TestHALCycleRunsTheBoardsSession(t *testing.T) {
	fs := &fakeSession{}
	b := sessionBoard{halfake.New(halfake.Config{}), fs}
	m := instrument.New(loopState(hal.Auto), nil)
	_, c := NewHALLoop(HALConfig{Board: b, Instrument: m})
	c.Open()
	if fs.host == nil {
		t.Fatal("the cycle did not attach itself to the session")
	}
	ctx := context.Background()
	c.Serve()
	if fs.serves != 1 {
		t.Fatalf("serves %d after one commit point", fs.serves)
	}
	if c.Claim(ctx) || c.Watch(false) == Leave {
		t.Fatal("an idle session took the pass")
	}
	if _, ok := c.Plan(ctx); !ok {
		t.Fatal("no capture planned")
	}
	fs.active = true
	if c.Watch(false) != Leave {
		t.Fatal("a waiting capture did not leave the acquisition to the session")
	}
	fs.host.SetRunning(false) // a session is not RUN
	if !c.Claim(ctx) || fs.steps != 1 {
		t.Fatal("the active session did not take the pass")
	}
	if m.State().Running || c.Running() {
		t.Fatal("the session's stop was not committed while it runs")
	}
	if err := m.Change(func(s *instrument.State) error { s.TimeDivS *= 2; return nil }); err != nil {
		t.Fatal(err)
	}
	c.Claim(ctx)
	if c.cur.TimeDivS != m.State().TimeDivS {
		t.Fatalf("a setting made while the session runs was not committed (tdiv %g)", c.cur.TimeDivS)
	}
	fs.active, fs.record = false, true
	if c.Claim(ctx) {
		t.Fatal("the ended session still takes the pass")
	}
	if c.gen != 0 || !c.stopped.due {
		t.Fatalf("after the session: gen %d (want a fresh commit), stopped record due %v", c.gen, c.stopped.due)
	}
	if !c.sessionHoldsImage() {
		t.Fatal("stopped on the session's record, the cycle would load another image over it")
	}
	c.Close()
	if !fs.closed {
		t.Fatal("the cycle's close did not end the session")
	}
}

// A record whose read is due when a session takes the acquisition is not in the
// board any more: once the session ends without a record of its own, none is read
// and nothing is told as a fault. (After a stream the scope logged "stopped record:
// record is not frozen" three times and said that the memory did not give it.)
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-018
func TestASessionTakesTheStoppedRecordsMemory(t *testing.T) {
	fs := &fakeSession{}
	m := instrument.New(loopState(hal.Auto), nil)
	_, c := NewHALLoop(HALConfig{Board: sessionBoard{halfake.New(halfake.Config{}), fs}, Instrument: m})
	c.Open()
	ctx := context.Background()
	if _, ok := c.Plan(ctx); !ok {
		t.Fatal("no capture planned")
	}
	c.stopped.due = true
	fs.active = true
	fs.host.SetRunning(false)
	c.Claim(ctx)
	fs.active = false
	if c.Claim(ctx) {
		t.Fatal("the ended session still takes the pass")
	}
	if p, ok := c.Plan(ctx); ok || c.stopped.due {
		t.Fatalf("a stopped record is read after the session: %+v", p)
	}
}

// An arm refused for what passes by itself, an image loaded between the plan and
// the arm, is planned again without a word; refused again, it is logged.
// TRLC-LINKS: REQ-DSO-008
func TestAPassingArmRefusalIsPlannedAgainQuietly(t *testing.T) {
	var log []string
	_, c := NewHALLoop(HALConfig{
		Board: halfake.New(halfake.Config{}), Instrument: instrument.New(loopState(hal.Auto), nil), IdleWait: 1,
		Logf: func(f string, a ...any) { log = append(log, fmt.Sprintf(f, a...)) },
	})
	c.Open()
	if _, ok := c.Plan(context.Background()); !ok || c.gen == 0 {
		t.Fatal("no capture planned")
	}
	log = nil
	c.ArmFailed(hal.RefuseNow("the trigger", "another image was loaded"))
	if len(log) != 0 || c.gen != 0 {
		t.Fatalf("refused once: log %q, plan kept %v", log, c.gen != 0)
	}
	if c.ArmFailed(hal.RefuseNow("the trigger", "another image was loaded")); len(log) != 1 {
		t.Errorf("refused again: log %q", log)
	}
}

// Work posted while a session runs leaves the acquisition with the session:
// its pass goes on, a setting made with it is committed at once, and the
// record held from before is not shown again in the middle of the stream.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-018
func TestPostedWorkLeavesTheSessionItsPass(t *testing.T) {
	fs := &fakeSession{}
	m := instrument.New(loopState(hal.Auto), nil)
	_, c := NewHALLoop(HALConfig{Board: sessionBoard{halfake.New(halfake.Config{}), fs}, Instrument: m})
	c.Open()
	ctx := context.Background()
	if _, ok := c.Plan(ctx); !ok {
		t.Fatal("no capture planned")
	}
	fs.active = true
	fs.host.SetRunning(false)
	c.Claim(ctx)
	ran, steps := false, fs.steps
	m.Post(func(context.Context) { ran = true })
	if err := m.Change(func(s *instrument.State) error { s.TimeDivS *= 2; return nil }); err != nil {
		t.Fatal(err)
	}
	if !c.Claim(ctx) || !ran || fs.steps != steps+1 {
		t.Fatalf("work run %v, session steps %d (were %d): the pass left the session", ran, fs.steps, steps)
	}
	if c.cur.TimeDivS != m.State().TimeDivS {
		t.Fatalf("the setting made with the work waits (tdiv %g)", c.cur.TimeDivS)
	}
	if err := m.Change(func(s *instrument.State) error { s.TimeDivS *= 2; return nil }); err != nil {
		t.Fatal(err)
	}
	if c.Claim(ctx); c.cur.TimeDivS != m.State().TimeDivS {
		t.Fatalf("the setting after it waits (tdiv %g)", c.cur.TimeDivS)
	}
}

// A session that starts while the view rolls has the stream path to itself: the
// roll ended before the session started its capture, and no stop came after,
// which would have halted it.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-013, REQ-DSO-018
func TestASessionStartedFromTheRollIsNotHalted(t *testing.T) {
	st, fs := &fakeStream{}, &fakeSession{}
	s := loopState(hal.Auto)
	s.TimeDivS = 200e-3
	b := rollSessionBoard{rollBoard{streamBoard{halfake.New(halfake.Config{}), st}}, fs}
	_, c := NewHALLoop(HALConfig{Board: b, Instrument: instrument.New(s, nil)})
	c.Open()
	ctx := context.Background()
	for range 5 {
		c.Serve()
		if !c.Claim(ctx) {
			c.Plan(ctx)
		}
	}
	if !c.roll.running {
		t.Fatal("the view does not roll")
	}
	fs.start = func() {
		fs.start = nil
		fs.host.YieldStreams()
		if c.roll.running || st.stops.Load() != 1 {
			t.Errorf("the roll goes on under the session's start (%d stops)", st.stops.Load())
		}
		fs.starting = true // its image is loaded; the capture starts at a later request
	}
	for range 5 {
		c.Serve()
		if !c.Claim(ctx) {
			c.Plan(ctx)
		}
	}
	if n := st.starts.Load(); n != 1 {
		t.Errorf("the roll started again on the starting session's image (%d starts)", n)
	}
	fs.starting, fs.active = false, true
	c.Serve()
	if !c.Claim(ctx) || fs.steps != 1 {
		t.Fatal("the session did not take the pass")
	}
	if n := st.stops.Load(); n != 1 {
		t.Errorf("%d stops: the session's capture was halted", n)
	}
}

// rollSessionBoard rolls, and has a session of its own.
type rollSessionBoard struct {
	rollBoard
	s *fakeSession
}

func (b rollSessionBoard) Session() (hal.Session, bool) { return b.s, true }
