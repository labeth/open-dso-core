// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// Switching the trigger's channel off moves a one-channel trigger to the
// channel still shown, keeping its level; a trigger set on an off channel
// on purpose, the last channel switched off, and a protocol trigger stay.
// TRLC-LINKS: REQ-DSO-300
func TestTriggerFollowsTheShownChannel(t *testing.T) {
	src := func(m *Model) hal.Source { return m.State().Trigger.Source() }
	set := func(m *Model, fn func(*State) error) {
		t.Helper()
		if err := m.Change(fn); err != nil {
			t.Fatal(err)
		}
	}
	on := func(ch int, v bool) func(*State) error {
		return func(s *State) error { s.Channels[ch].On = v; return nil }
	}
	trigOn := func(ch int) func(*State) error {
		return func(s *State) error {
			return s.Trigger.SetSource(hal.Source{Kind: hal.Analog, Index: ch}, len(s.Channels))
		}
	}

	for _, tt := range []TrigType{TrigEdge, TrigPulse, TrigRunt} {
		m := New(twoChannels(), nil)
		set(m, func(s *State) error { s.Trigger.Type = tt; return nil })
		set(m, trigOn(0))
		set(m, func(s *State) error { return s.Trigger.SetLevel(0.7, len(s.Channels)) })
		set(m, on(0, false))
		if got := src(m); got.Index != 1 || m.State().Trigger.LevelV() != 0.7 {
			t.Fatalf("%v, C1 off: source %+v level %g, want C2 at 0.7 V", tt, got, m.State().Trigger.LevelV())
		}
		set(m, on(0, true)) // C1 on again: the trigger stays on C2
		if got := src(m); got.Index != 1 {
			t.Fatalf("%v, C1 on again: source %+v", tt, got)
		}
	}

	m := New(twoChannels(), nil)
	set(m, on(1, false))
	set(m, trigOn(1)) // on purpose: on C2 while C2 is off
	if got := src(m); got.Index != 1 {
		t.Fatalf("a trigger set on an off channel: moved to %+v", got)
	}
	set(m, on(0, false)) // the last channel off: nowhere to go
	set(m, on(1, true))
	set(m, trigOn(1))
	set(m, on(1, false))
	if got := src(m); got.Index != 1 {
		t.Fatalf("every channel off: the trigger moved to %+v", got)
	}

	m = New(twoChannels(), nil)
	set(m, func(s *State) error { s.Trigger.Type = TrigUART; return nil })
	before := src(m)
	set(m, on(before.Index, false))
	if got := src(m); got != before {
		t.Fatalf("UART: the data line moved from %+v to %+v", before, got)
	}
}
