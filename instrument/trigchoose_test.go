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
