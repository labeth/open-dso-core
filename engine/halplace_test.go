package engine

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// coarseBoard is the fake whose edge trigger names its place to a record
// word of two samples; its screen is a raw window about the trigger.
type coarseBoard struct{ *halfake.Board }

func (b coarseBoard) Readout() hal.Readout { return rawScreen{b.Board.Readout()} }

type rawScreen struct{ hal.Readout }

func (rawScreen) ScreenWindow(hal.ScreenRequest) (hal.Window, error) {
	return hal.Window{Role: hal.Main, StartSample: -500, Span: 1000, Want: sample.RawFullRate}, nil
}

func (b coarseBoard) Profile() hal.Profile {
	p := b.Board.Profile()
	p.TriggerIndex = 2
	return p
}

// edgeState is an edge trigger on C1 at level volts, sweep sw.
func edgeState(sw hal.Sweep, level float64) instrument.State {
	s := loopState(sw)
	s.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	s.Trigger.Configs[instrument.TrigEdge].Stages[0].Levels.High = level
	return s
}

// On a board whose trigger index is coarse the edge trigger is placed on
// its level crossing in the record; one whose record has no crossing at the
// index is no trigger (AUTO shows it untriggered) and is counted. A board
// whose index is exact keeps it.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func TestHALPlacesCoarseEdgeTriggers(t *testing.T) {
	fake := halfake.New(halfake.Config{})
	inst := instrument.New(edgeState(hal.NormalSweep, 0), nil)
	c := startLoop(coarseBoard{fake}, inst)
	f := c.waitFor(t, 1)[0]
	c.stop()
	if !f.Status.Triggered || f.TriggerAt-math.Floor(f.TriggerAt) != .5 {
		t.Fatalf("trigger at %g (triggered %v), want on the crossing half a sample before the board's index", f.TriggerAt, f.Status.Triggered)
	}
	inst = instrument.New(edgeState(hal.Auto, 3), nil) // above the square's high: never crossed
	c = startLoop(coarseBoard{halfake.New(halfake.Config{})}, inst)
	f = c.waitFor(t, 2)[1]
	c.stop()
	if f.Status.Triggered || f.TrigKind != sample.Forced || f.TriggerAt != -1 {
		t.Fatalf("a trigger with no crossing: triggered %v kind %v at %g", f.Status.Triggered, f.TrigKind, f.TriggerAt)
	}
	if st := inst.Snapshot(); st.FalseTriggers == 0 || !(st.NoiseTriggers > 0) {
		t.Fatalf("false triggers %d share %g", st.FalseTriggers, st.NoiseTriggers)
	}
	inst = instrument.New(edgeState(hal.NormalSweep, 3), nil)
	c = startLoop(exactBoard{coarseBoard{halfake.New(halfake.Config{})}}, inst)
	f = c.waitFor(t, 1)[0]
	c.stop()
	if !f.Status.Triggered || f.TriggerAt != math.Floor(f.TriggerAt) {
		t.Fatalf("exact index: trigger at %g triggered %v, want the board's", f.TriggerAt, f.Status.Triggered)
	}
}

// An edge trigger on a channel that is off is the board's: the frame holds
// no samples of the channel (placeChannels' flat stand-in), so it is
// neither placed nor dropped, and nothing is counted as noise.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func TestHALKeepsTheTriggerOfAnOffChannel(t *testing.T) {
	s := edgeState(hal.NormalSweep, 0)
	s.Trigger.Configs[instrument.TrigEdge].Stages[0].Source.Index = 1
	s.Channels[1].On = false
	inst := instrument.New(s, nil)
	c := startLoop(coarseBoard{halfake.New(halfake.Config{})}, inst)
	fs := c.waitFor(t, 3)
	c.stop()
	for _, f := range fs {
		if !f.Status.Triggered || f.TrigKind != sample.HardwareNode {
			t.Fatalf("a trigger on C2, off: triggered %v kind %v", f.Status.Triggered, f.TrigKind)
		}
	}
	if st := inst.Snapshot(); st.FalseTriggers != 0 {
		t.Fatalf("%d false triggers counted on an off channel", st.FalseTriggers)
	}
}

// exactBoard is coarseBoard with an exact trigger index.
type exactBoard struct{ coarseBoard }

func (b exactBoard) Profile() hal.Profile { return b.Board.Profile() }

// A level beyond the converters' range is held at its end by the board's
// comparator, and the trigger that fires there stays a trigger: no record can
// show the crossing of the level itself. NORMAL showed nothing at all, and
// every capture of AUTO was counted false.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func TestHALKeepsTheTriggerOfALevelBeyondTheRange(t *testing.T) {
	for _, level := range []float64{6, -6} { // five divisions up and down are the range
		for _, slope := range []hal.Slope{hal.Rising, hal.Falling} {
			for _, sweep := range []hal.Sweep{hal.NormalSweep, hal.Auto} {
				s := edgeState(sweep, level)
				s.Trigger.Configs[instrument.TrigEdge].Stages[0].Levels.Slope = slope
				inst := instrument.New(s, nil)
				c := startLoop(coarseBoard{halfake.New(halfake.Config{})}, inst)
				fs := c.waitFor(t, 3)
				c.stop()
				for _, f := range fs {
					if !f.Status.Triggered || f.TrigKind != sample.HardwareNode || f.TriggerAt < 0 {
						t.Errorf("level %g V %v %v: triggered %v kind %v at %g", level, slope, sweep, f.Status.Triggered, f.TrigKind, f.TriggerAt)
					}
				}
				if st := inst.Snapshot(); st.FalseTriggers != 0 {
					t.Errorf("level %g V %v %v: %d counted false", level, slope, sweep, st.FalseTriggers)
				}
			}
		}
	}
}
