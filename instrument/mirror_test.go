// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// On a channel drawn upside down every trigger type is set in what the screen
// shows, and the board gets it in the record's volts and direction.
// TRLC-LINKS: REQ-DSO-011
func TestTheBoardGetsTheTriggerOfTheRecord(t *testing.T) {
	const lo, hi = -1.66, 0.4
	for typ, want := range map[TrigType]hal.Levels{
		TrigEdge:     {High: 1.66, Slope: hal.Falling},
		TrigPulse:    {High: 1.66, Slope: hal.Falling},
		TrigInterval: {High: 1.66, Slope: hal.Falling},
		TrigDropout:  {High: 1.66, Slope: hal.Falling},
		TrigNthEdge:  {High: 1.66, Slope: hal.Falling},
		TrigSlope:    {High: 1.66, Low: -hi, Slope: hal.Falling},
		TrigWindow:   {High: 1.66, Low: -hi, Slope: hal.Falling},
		TrigRunt:     {High: 1.66, Low: -hi, Slope: hal.Falling},
	} {
		m := New(State{Channels: make([]hal.Channel, 2)}, nil)
		m.SetMirrored(0, true, false)
		if err := m.Change(func(s *State) error {
			s.Trigger.Type = typ
			l := &s.Trigger.Configs[typ].Stages[0].Levels
			*l = hal.Levels{High: lo, Slope: hal.Rising}
			if want.Low != 0 {
				l.High, l.Low = hi, lo
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if got := m.State().TriggerSpec().Stages[0].Levels; got != want {
			t.Errorf("%v: the board gets %+v, want %+v", typ, got, want)
		}
		m.SetMirrored(0, false, false)
		m.SetMirrored(1, true, false)
		if got := m.State(); got.TriggerSpec().Stages[0].Levels != got.Trigger.Configs[typ].Stages[0].Levels {
			t.Errorf("%v on C1, C2 upside down: the board gets %+v", typ, got.TriggerSpec().Stages[0].Levels)
		}
	}
	p := hal.Pattern{Terms: []hal.PatternTerm{{Source: hal.Source{Kind: hal.Analog}, State: hal.High, Level: -1}, {Source: hal.Source{Kind: hal.Analog, Index: 1}, State: hal.High, Level: 2}}}
	g := hal.TrigStage{Node: hal.NodePattern, Pattern: &p, Levels: hal.Levels{Slope: hal.Rising}}
	Mirror{true}.turnStage(&g)
	if p.Terms[0].State != hal.Low || p.Terms[0].Level != 1 || p.Terms[1].State != hal.High || p.Terms[1].Level != 2 || g.Levels.Slope != hal.Rising {
		t.Errorf("a pattern on C1 upside down: %+v, slope %v", p.Terms, g.Levels.Slope)
	}
}

// The user's own invert takes the trigger with the trace: it fires where it
// did, on the capture there is, and a second invert has everything as it was. A
// setup's invert brought back leaves its trigger as set.
// TRLC-LINKS: REQ-DSO-011
func TestTheTriggerGoesWithTheTrace(t *testing.T) {
	m := New(State{Channels: make([]hal.Channel, 2), Qual: TrigQual{PulseLvl: .25, SlopeLo: .25, SlopeHi: .5, VideoNeg: true}}, nil)
	m.SetTrigLevel(1.5)
	m.SetTrigSlope(true)
	was := m.State()
	m.SetMirrored(0, true, true)
	s := m.State()
	if s.Trigger.LevelV() != -1.5 || s.Trigger.Slope() != hal.Falling || s.Qual.PulseLvl != .75 || s.Qual.SlopeLo != .5 || s.Qual.SlopeHi != .75 || s.Qual.VideoNeg {
		t.Errorf("inverted by hand: level %g, slope %v, %+v", s.Trigger.LevelV(), s.Trigger.Slope(), s.Qual)
	}
	if b, a := was.TriggerSpec().Stages[0].Levels, s.TriggerSpec().Stages[0].Levels; a != b || s.CaptureGen != was.CaptureGen {
		t.Errorf("the board's trigger went from %+v to %+v, capture %d to %d", b, a, was.CaptureGen, s.CaptureGen)
	}
	m.SetMirrored(0, true, true)
	if !m.State().Equal(s) {
		t.Error("inverted twice the same way: something changed")
	}
	m.SetMirrored(0, false, true)
	if !m.State().Equal(was) {
		t.Errorf("inverted back: %+v, was %+v", m.State(), was)
	}
	z := Zone{Ch: 0, VLo: .5, VHi: 1}
	if err := m.Change(func(s *State) error { s.Zones, s.ZoneMode = []Zone{z}, ZoneTrigger; return nil }); err != nil {
		t.Fatal(err)
	}
	m.SetMirrored(0, true, true) // a zone stays about the same part of the record
	if s := m.State(); s.Zones[0] != z || s.Unmirrored().Zones[0] != z {
		t.Errorf("a zone went from %+v to %+v", z, s.Zones[0])
	}
	m.SetMirrored(0, false, true)
	m.SetMirrored(0, true, false)
	if s := m.State(); s.Trigger.LevelV() != 1.5 || s.Trigger.Slope() != hal.Rising || s.CaptureGen == was.CaptureGen {
		t.Errorf("a setup's invert: level %g, slope %v, capture %d", s.Trigger.LevelV(), s.Trigger.Slope(), s.CaptureGen)
	}
}
