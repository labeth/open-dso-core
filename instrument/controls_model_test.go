package instrument

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
)

// runOf is the run control of m: running, the trigger mode and a shot armed.
func runOf(m *Model) (running bool, sweep hal.Sweep, single bool) {
	s := m.State()
	return s.Running, s.Sweep, s.Single
}

// The run control keeps the rules the SDS1000CML+'s engine has always had
// (ADR-RUN-CONTROL): SINGLE arms a shot in NORMAL and the next RUN brings
// back the mode it replaced; AUTO or NORMAL picked during the shot keeps it
// armed and is the user's own (RUN brings nothing back); STOP and RUN cancel
// the shot; a second SINGLE keeps the mode the first replaced.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestRunControlRules(t *testing.T) {
	m := New(twoChannels(), nil) // running, AUTO
	m.SetSingle()
	if r, sw, one := runOf(m); !r || sw != hal.NormalSweep || !one {
		t.Fatalf("SINGLE: running %v sweep %v single %v", r, sw, one)
	}
	if st := m.Snapshot(); !st.Single || !st.Norm || !st.Running {
		t.Fatalf("SINGLE's snapshot: %+v", st)
	}
	m.SetSingle() // again: the mode to bring back is still AUTO
	m.SetRunning(true)
	if r, sw, one := runOf(m); !r || sw != hal.Auto || one {
		t.Fatalf("RUN after SINGLE: running %v sweep %v single %v", r, sw, one)
	}

	m.SetSingle()
	m.SetNorm(false) // AUTO during the shot: still armed, waits in AUTO
	if r, sw, one := runOf(m); !r || sw != hal.Auto || !one {
		t.Fatalf("AUTO during SINGLE: running %v sweep %v single %v", r, sw, one)
	}
	if got := m.State().BoardSweep(); got != hal.Auto {
		t.Fatalf("a shot armed in AUTO runs the board in %v", got)
	}
	m.SetNorm(true)
	if got := m.State().BoardSweep(); got != hal.Single {
		t.Fatalf("a shot armed in NORMAL runs the board in %v", got)
	}
	m.SetRunning(true)
	if r, sw, one := runOf(m); !r || sw != hal.NormalSweep || one {
		t.Fatalf("RUN after a mode picked during SINGLE: running %v sweep %v single %v", r, sw, one)
	}

	m.SetNorm(false)
	m.SetSingle()
	m.SetRunning(false)
	if r, _, one := runOf(m); r || one {
		t.Fatalf("STOP cancels the shot: running %v single %v", r, one)
	}
	m.SetRunning(true)
	if _, sw, _ := runOf(m); sw != hal.Auto {
		t.Fatalf("RUN after STOP brings back the mode the shot replaced: %v", sw)
	}
}

// A controller that edits the state (SCPI, the web) gets the same rules:
// writing the single sweep arms a shot, and a stop or start cancels it.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestRunControlThroughChange(t *testing.T) {
	m := New(twoChannels(), nil)
	if err := m.Change(func(s *State) error { s.Sweep, s.Running = hal.Single, true; return nil }); err != nil {
		t.Fatal(err)
	}
	if r, sw, one := runOf(m); !r || sw != hal.NormalSweep || !one {
		t.Fatalf("a single sweep written: running %v sweep %v single %v", r, sw, one)
	}
	if err := m.Change(func(s *State) error { s.Running = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := m.Change(func(s *State) error { s.Running = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if r, sw, one := runOf(m); !r || sw != hal.Auto || one {
		t.Fatalf("STOP then RUN written: running %v sweep %v single %v", r, sw, one)
	}
	if m := New(State{Sweep: hal.Single, Running: true}, nil); !m.State().Single || m.State().Sweep != hal.NormalSweep {
		t.Fatalf("a model made armed: %+v", m.State())
	}
}

// The setters stage what the snapshot then reports, the timebase snaps to
// the ladder, keeps the trigger's place across the screen and refuses a
// timebase off it.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-010, REQ-DSO-011, REQ-DSO-012
func TestModelControls(t *testing.T) {
	m := New(twoChannels(), nil)
	m.SetTimebases([]float64{1e-6, 2e-6, 5e-6})
	m.SetTdiv(1e-6)
	m.SetTrigPosFrac(.25)
	// a trigger left of the centre: the screen centre comes after it
	if d := m.State().DelayS; !(d > 0) {
		t.Fatalf("trigger at a quarter of the screen: delay %g, want the centre after the trigger", d)
	}
	if tb, ok := m.SetTdiv(2e-6 * (1 + 1e-9)); !ok || tb.TdivS != 2e-6 {
		t.Fatalf("SetTdiv: %+v %v", tb, ok)
	}
	if _, ok := m.SetTdiv(3e-6); ok {
		t.Fatal("a timebase off the ladder")
	}
	m.SetTrigType(2) // each type keeps its own source and slope
	m.SetTrigSource(1)
	m.SetTrigSource(7) // no such channel: kept
	m.SetTrigSlope(false)
	m.SetSlopeParams(.2, .8, 10, 20, 1)
	m.SetAcqMode(1)
	m.SetAvgCount(64)
	m.SetEresLen(3)
	if got := m.SetHoldoff(-1); got != 0 {
		t.Fatalf("a negative holdoff: %g", got)
	}
	m.SetMemDepth(10000)
	st := m.Snapshot()
	if st.TdivS != 2e-6 || st.TrigPosFrac < .2499 || st.TrigPosFrac > .2501 || st.TrigSource != 1 || st.TrigRising ||
		st.TrigType != 2 || math.Abs(st.TrigQual.SlopeHi-.8) > 1e-12 || st.AcqMode != 1 || st.AvgCount != 64 || st.EresLen != 3 ||
		st.MemDepth != 10000 {
		t.Fatalf("snapshot %+v", st)
	}
}

// Every SINGLE press is a fresh shot (Shots), also while one is armed; the
// owner's stop changes only the run control, a spent shot disarmed, a
// failed mask test's stop leaving it armed; the mode a shot replaced is
// kept for RUN until the user picks one.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-014
func TestShotsAndOwnerStop(t *testing.T) {
	m := New(State{Channels: make([]hal.Channel, 2), Running: true, Sweep: hal.Auto}, nil)
	m.SetSingle()
	n, gen := m.Shots(), m.Generation()
	m.SetSingle()
	if m.Shots() != n+1 || m.Generation() != gen {
		t.Fatalf("a second press: shots %d (was %d), generation %d (was %d)", m.Shots(), n, m.Generation(), gen)
	}
	if sw, set := m.SingleReplaced(); !set || sw != hal.Auto {
		t.Fatalf("replaced %v %v", sw, set)
	}
	m.SetTdiv(1e-3)
	m.OwnerStop(false)
	if s := m.State(); s.Running || !s.Single || s.TimeDivS != 1e-3 {
		t.Fatalf("a mask stop: %+v", s)
	}
	m.OwnerStop(true)
	if s := m.State(); s.Running || s.Single {
		t.Fatalf("a spent shot: %+v", s)
	}
	m.SetNorm(true)
	if _, set := m.SingleReplaced(); set {
		t.Fatal("the user's mode kept the replaced one")
	}
}

// A RUN pressed as the shot's capture completes stands: the shot it cancelled
// stops the scope no more. AUTO and Default setup right after SINGLE found it
// stopped, and AUTO fitted an old record.
// TRLC-LINKS: REQ-DSO-011
func TestARunOutlivesTheShotItEnded(t *testing.T) {
	m := New(State{Channels: make([]hal.Channel, 2), Running: true, Sweep: hal.Auto}, nil)
	m.SetSingle()
	m.SetRunning(true)
	m.OwnerStop(true) // the owner publishes the shot's capture
	if s := m.State(); !s.Running || s.Single {
		t.Errorf("running %v, a shot armed %v", s.Running, s.Single)
	}
}

// ERES and precision are both HighRes in the state, told apart by the
// precision flag, and each reads back as its own mode; the precision rate
// is kept whatever the mode.
// TRLC-LINKS: REQ-DSO-012
func TestPrecisionIsNotERES(t *testing.T) {
	m := New(twoChannels(), nil)
	for md := range acqModes {
		m.SetAcqMode(md)
		if got := m.Snapshot().AcqMode; got != md {
			t.Errorf("mode %d reads back as %d", md, got)
		}
		if s := m.State(); s.Precision != (md == acqPrecision) {
			t.Errorf("mode %d: precision %v", md, s.Precision)
		}
	}
	if got := m.SetPrecisionRate(31.25e6); got != 31.25e6 || m.Snapshot().PrecisionRateHz != 31.25e6 {
		t.Fatalf("precision rate %g", got)
	}
	if got := m.SetPrecisionRate(math.NaN()); got != 31.25e6 {
		t.Fatalf("a rate that is not a number moved it to %g", got)
	}
}

// The trigger level is unset until a level is written (a board keeps its
// power-on level until then) and set from then on.
// TRLC-LINKS: REQ-DSO-011
func TestTriggerLevelSet(t *testing.T) {
	m := New(twoChannels(), nil)
	if m.State().LevelSet {
		t.Fatal("a level set from the start")
	}
	g := m.Generation()
	m.SetTrigLevel(.25)
	if s := m.State(); !s.LevelSet || s.Trigger.LevelV() != .25 || m.Generation() == g {
		t.Fatalf("level %v set %v", s.Trigger.LevelV(), s.LevelSet)
	}
}

// The snapshot keeps the wanted state's part between its changes and
// follows every write of it: a controller's change, the owner's Applied
// and the owner stopping the run; the stage times follow each pass.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-127
func TestSnapshotFollowsEveryWrite(t *testing.T) {
	m := New(twoChannels(), nil)
	if st := m.Snapshot(); !st.Running || st.TrigSource != 0 || st.TdivS != 1e-3 {
		t.Fatalf("first snapshot: %+v", st)
	}
	m.SetTrigSource(1)
	if st := m.Snapshot(); st.TrigSource != 1 {
		t.Fatalf("a changed source: %d", st.TrigSource)
	}
	s, gen := m.Wanted()
	s.TimeDivS = 2e-3 // the board snapped the timebase
	m.Applied(s, gen)
	if st := m.Snapshot(); st.TdivS != 2e-3 || st.TrigSource != 1 {
		t.Fatalf("after Applied: tdiv %g source %d", st.TdivS, st.TrigSource)
	}
	m.OwnerStop(false)
	if st := m.Snapshot(); st.Running {
		t.Fatal("the owner's stop never reached the snapshot")
	}
	m.SetFrameStages(FrameStages{Arm: 2 * time.Millisecond})
	if st := m.Snapshot(); st.FrameStages != (FrameStages{Arm: 2 * time.Millisecond}).String() {
		t.Fatalf("stages: %q", st.FrameStages)
	}
	m.SetFrameStages(FrameStages{Wait: 7 * time.Millisecond})
	if st := m.Snapshot(); st.FrameStages != (FrameStages{Wait: 7 * time.Millisecond}).String() {
		t.Fatalf("the next pass's stages: %q", st.FrameStages)
	}
}

// Picking a trigger type ends the serial trigger, the type it has too: the
// scope then triggers on what was picked.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-013
func TestPickingATypeEndsTheSerialTrigger(t *testing.T) {
	m := New(twoChannels(), nil)
	for _, tt := range []TrigType{TrigPulse, TrigPulse, TrigEdge} {
		m.SetSerialMode(1)
		m.SetTrigType(int(tt))
		if st := m.Snapshot(); st.SerialMode != 0 || st.TrigType != int(tt) {
			t.Fatalf("%v picked: serial %d, type %v", tt, st.SerialMode, st.TrigType)
		}
	}
}

// The video line is one the standard has, whoever sets it, and follows a
// change of the standard: a trigger on line 600 of NTSC's 525 never fires.
// TRLC-LINKS: REQ-DSO-011
func TestTheVideoLineIsOneOfTheStandard(t *testing.T) {
	m := New(twoChannels(), nil)
	for _, x := range []struct{ std, line, want int }{{0, 600, 600}, {0, 700, 625}, {1, 600, 525}, {1, 525, 525}, {1, 0, 0}, {0, -3, 0}} {
		m.SetVideoParams(x.std, x.line, true)
		if q := m.State().Qual; q.VideoStd != x.std || q.VideoLine != x.want {
			t.Errorf("standard %d line %d: standard %d line %d, want line %d", x.std, x.line, q.VideoStd, q.VideoLine, x.want)
		}
	}
}
