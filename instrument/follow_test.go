// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// Switching the trigger's channel off moves a one-channel trigger to the
// channel still shown, keeping its level; one set on an off channel switches
// it on; with the last channel off, and for a protocol trigger, it stays.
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
	if got := src(m); got.Index != 1 || !m.State().Channels[1].On {
		t.Fatalf("a trigger set on an off channel: source %+v, C2 on %v", got, m.State().Channels[1].On)
	}
	set(m, on(0, false))
	set(m, on(1, false)) // the last channel off: nowhere to go
	if got := src(m); got.Index != 1 || m.State().Channels[0].On || m.State().Channels[1].On {
		t.Fatalf("every channel off: source %+v", got)
	}
	set(m, on(0, true)) // C1 back alone: the trigger comes to it
	if got := src(m); got.Index != 0 {
		t.Fatalf("C1 alone on: source %+v", got)
	}

	m = New(twoChannels(), nil)
	set(m, func(s *State) error { s.Trigger.Type = TrigUART; return nil })
	before := src(m)
	set(m, on(before.Index, false))
	if got := src(m); got != before {
		t.Fatalf("UART: the data line moved from %+v to %+v", before, got)
	}
}

// A channel switched off under a serial trigger: one line on it turns the
// serial trigger off and leaves the edge under it on a channel that is on;
// two lines keep the trigger, and both channels sampled, until another
// trigger is picked, which has its source on a channel that is on. A serial
// trigger of one line armed on an off channel switches it on.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-013
func TestSerialTriggerAndTheChannelsOn(t *testing.T) {
	const uart, spi = 1, 3
	arm := func(proto, a, b int) *Model {
		m := New(twoChannels(), nil)
		if err := m.Change(func(s *State) error {
			s.SerialMode, s.Serial.Proto, s.Serial.ChA, s.Serial.ChB = 1, proto, a, b
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return m
	}
	off := func(m *Model, ch int) State {
		_ = m.Change(func(s *State) error { s.Channels[ch].On = false; return nil })
		return m.State()
	}
	if s := off(arm(uart, 0, 1), 0); s.SerialMode != 0 || s.Trigger.Source().Index != 1 || len(s.Request().Channels) != 1 {
		t.Errorf("UART on C1, C1 off: serial %d, edge on C%d, sampled %v", s.SerialMode, s.Trigger.Source().Index+1, s.Request().Channels)
	}
	if s := off(arm(uart, 0, 1), 1); s.SerialMode == 0 || s.Sampled(1) {
		t.Errorf("UART on C1, C2 off: serial %d, C2 sampled %v", s.SerialMode, s.Sampled(1))
	}
	m := arm(spi, 1, 0)
	if s := off(m, 0); s.SerialMode == 0 || !s.Sampled(0) {
		t.Errorf("SPI, C1 off: serial %d, C1 sampled %v", s.SerialMode, s.Sampled(0))
	}
	_ = m.Change(func(s *State) error { s.SerialMode = 0; return nil })
	if s := m.State(); s.Sampled(0) || s.Trigger.Source().Index != 1 {
		t.Errorf("Edge after SPI with C1 off: C1 sampled %v, edge on C%d", s.Sampled(0), s.Trigger.Source().Index+1)
	}
	_ = m.Change(func(s *State) error { s.SerialMode, s.Serial.Proto, s.Serial.ChA = 1, uart, 0; return nil })
	if s := m.State(); s.SerialMode == 0 || !s.Channels[0].On {
		t.Errorf("UART armed on C1, which was off: serial %d, C1 on %v", s.SerialMode, s.Channels[0].On)
	}
}
