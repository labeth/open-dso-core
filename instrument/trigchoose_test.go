// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// A type whose settings no board can run gets what it lacks when it is chosen,
// from the channel the trigger watched, and only that; what can run stays, and
// a type that is not chosen is left alone.
// TRLC-LINKS: REQ-DSO-011
func TestATypeIsChosenSoThatItRuns(t *testing.T) {
	poor := func(chans int) *Model {
		m := New(State{Channels: make([]hal.Channel, chans)}, nil)
		if err := m.Change(func(s *State) error {
			for _, x := range []struct {
				t        TrigType
				id, text string
			}{
				{TrigEdge, "source", SourceName(hal.Source{Kind: hal.Analog, Index: chans - 1})},
				{TrigPattern, "states", "X"},
				{TrigDelay, "states", "X"},
				{TrigQualified, "source", "C1"},
				{TrigQualified, "gate_source", "C1"},
			} {
				if err := s.SetTrigParam(x.t, x.id, ParamValue{Text: x.text}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return m
	}
	has := func(m *Model, typ TrigType, id string) string {
		v, err := m.State().TrigParam(typ, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		return v.Text
	}
	for _, x := range []struct {
		chans    int
		typ      TrigType
		id, want string
	}{
		{4, TrigPattern, "states", "X,X,X,H"},
		{4, TrigDelay, "states", "X,X,X,H"},
		{4, TrigQualified, "gate_source", "C4"},
		{2, TrigPattern, "states", "X,H"},
		{2, TrigQualified, "gate_source", "C2"},
		{1, TrigPattern, "states", "H"},
		{1, TrigQualified, "gate_source", "C1"}, // there is no other: the board says so
	} {
		m := poor(x.chans)
		if err := m.SetTrigTypeOf(x.typ); err != nil {
			t.Errorf("%v: %v", x.typ, err)
		}
		if got := has(m, x.typ, x.id); got != x.want {
			t.Errorf("%d channels, %v: %s is %q, want %q", x.chans, x.typ, x.id, got, x.want)
		}
		if x.typ != TrigDelay && has(m, TrigDelay, "states") == x.want {
			t.Errorf("%v chosen changes Delay", x.typ)
		}
	}
	// the edge's own channel was the trigger's: the next one qualifies it
	m := poor(4)
	m.SetTrigSource(0)
	_ = m.SetTrigTypeOf(TrigQualified)
	if got := has(m, TrigQualified, "gate_source"); got != "C2" {
		t.Errorf("the qualifier is %s", got)
	}
	// what can run is not touched, however often it is chosen
	if err := m.Change(func(s *State) error { return s.SetTrigParam(TrigPattern, "states", ParamValue{Text: "L,X,X,H"}) }); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		_ = m.SetTrigTypeOf(TrigPattern)
		_ = m.SetTrigTypeOf(TrigEdge)
	}
	if got := has(m, TrigPattern, "states"); got != "L,X,X,H" {
		t.Errorf("a pattern that runs became %s", got)
	}
}

// A type chosen for the first time watches the signal that the one before it
// did, at its level and slope; so does going back. Two levels stand about it,
// and those that were set stay.
// TRLC-LINKS: REQ-DSO-011
func TestATypeTakesTheTriggerOver(t *testing.T) {
	m := New(State{Channels: make([]hal.Channel, 4)}, nil)
	if err := m.Change(func(s *State) error {
		for ty := range NumTrigTypes {
			s.Trigger.Configs[ty] = DefaultTrigConfig(ty, 4)
		}
		return s.Trigger.SetSource(hal.Source{Kind: hal.Analog, Index: 2}, 4)
	}); err != nil {
		t.Fatal(err)
	}
	m.OnTrigType(CarryTrigger)
	m.SetTrigSlope(false)
	m.SetTrigLevel(1.5)
	choose := func(typ TrigType) Trigger {
		t.Helper()
		if err := m.SetTrigTypeOf(typ); err != nil {
			t.Fatal(err)
		}
		return m.State().Trigger
	}
	for _, typ := range []TrigType{TrigPulse, TrigInterval, TrigDropout, TrigEdge} {
		if got := choose(typ); got.LevelV() != 1.5 || got.Source().Index != 2 || got.Active().Placed && !got.Active().AtLevel {
			t.Errorf("%s: at %g V on C%d, placed %v", typ, got.LevelV(), got.Source().Index+1, got.Active().Placed)
		}
	}
	if got := m.State().Trigger; got.Slope() != hal.Falling {
		t.Errorf("back on edge its slope is %v", got.Slope())
	}
	if c := m.State().Trigger.Configs[TrigPulse]; !c.Placed || !c.AtLevel {
		t.Errorf("the level taken over loses the pulse's width: %+v", c)
	}
	m.PlacePulse() // now a share of the swing, whose volts nobody knows here
	choose(TrigPulse)
	if got := choose(TrigEdge); got.LevelV() != 1.5 {
		t.Errorf("a share of the swing is taken over as %g V", got.LevelV())
	}
	m.SetVideoParams(0, 0, true) // the sync slice on the swing, not the edge's level
	if got := choose(TrigVideo); !got.Active().Placed {
		t.Error("the level taken over drops the video trigger's sync slice")
	}
	choose(TrigEdge)
	levels := func(tr Trigger) hal.Levels { return tr.Active().Stages[0].Levels }
	if l := levels(choose(TrigRunt)); l.High != 1.6 || l.Low != 1.4 {
		t.Errorf("a runt's levels are %g and %g V, not about 1.5 V", l.High, l.Low)
	}
	choose(TrigEdge)
	m.SetTrigLevel(.5)
	if l := levels(choose(TrigRunt)); l.High != 1.6 || l.Low != 1.4 {
		t.Errorf("a runt's own levels became %g and %g V", l.High, l.Low)
	}
	if got := choose(TrigSlope).Active(); !got.Placed || got.Stages[0].Levels.High != .1 {
		t.Errorf("a slope trigger, placed on the swing, has %+v", got)
	}
}
