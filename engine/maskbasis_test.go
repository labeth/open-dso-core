// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// A mask's basis moves with everything that changes what the trigger fires
// on, and with nothing the running trigger does not use: between the serial
// trigger and an edge captures failed that were not comparable, and a slope
// set while the serial trigger ran skipped captures that were.
// TRLC-LINKS: REQ-DSO-014
func TestMaskBasisIsTheRunningTrigger(t *testing.T) {
	base := loopState(hal.Auto)
	for ty := range instrument.NumTrigTypes {
		base.Trigger.Configs[ty] = instrument.DefaultTrigConfig(ty, 2)
	}
	base.Serial = SerialParams{Proto: SerSPI, ChA: 1, MSB: true, Pattern: []PatternElem{{Kind: PatternStart}, {Kind: PatternData}}}
	as := func(set ...func(*instrument.State)) instrument.State {
		s := base.Clone()
		for _, f := range set {
			f(&s)
		}
		return s
	}
	serial := func(s *instrument.State) { s.SerialMode = SerialTrigger }
	typ := func(ty instrument.TrigType) func(*instrument.State) {
		return func(s *instrument.State) { s.Trigger.Type = ty }
	}
	placed := func(s *instrument.State) { s.Trigger.Running().Placed = true }
	slope := func(s *instrument.State) {
		for i := range s.Trigger.Running().Stages {
			s.Trigger.Running().Stages[i].Levels.Slope = hal.Falling
		}
	}
	source := func(s *instrument.State) { _ = s.Trigger.SetSource(hal.Source{Kind: hal.Analog, Index: 1}, 2) }
	level := func(s *instrument.State) { _ = s.Trigger.SetLevel(.3, 2) }
	match := func(s *instrument.State) {
		s.Serial.Pattern[1] = PatternElem{Kind: PatternData, Value: 0x48, Mask: 0xff}
	}
	// TRLC-LINKS: REQ-DSO-014
	zone := func(s *instrument.State) {
		s.ZoneMode, s.Zones = instrument.ZoneTrigger, []instrument.Zone{{VLo: -.3, VHi: 1.7}}
	}
	for _, x := range []struct {
		name string
		a, b instrument.State
		same bool
	}{
		{"serial to edge", as(serial), as(), false},
		{"edge to serial", as(), as(serial), false},
		{"slope on serial", as(serial), as(serial, slope), true},
		{"source on serial", as(serial), as(serial, source), true},
		{"type under serial", as(serial), as(serial, typ(instrument.TrigPulse)), true},
		{"level on serial", as(serial), as(serial, level), true},
		{"match on serial", as(serial), as(serial, match), false},
		{"match on edge", as(), as(match), true},
		{"bus line on serial", as(serial), as(serial, func(s *instrument.State) { s.Serial.ChB = 1 }), false},
		{"serial threshold learned", as(serial), as(serial, func(s *instrument.State) { s.Serial.Threshold, s.Serial.HaveThr = 99, true }), true},
		{"slope on edge", as(), as(slope), false},
		{"source on edge", as(), as(source), false},
		{"level on edge", as(), as(level), true},
		{"edge to pulse", as(), as(typ(instrument.TrigPulse)), false},
		{"pulse width, placed", as(typ(instrument.TrigPulse), placed), as(typ(instrument.TrigPulse), placed, func(s *instrument.State) { s.Qual.PulseMinNs = 5 }), false},
		{"pulse width on edge", as(), as(func(s *instrument.State) { s.Qual.PulseMinNs = 5 }), true},
		{"slope on video", as(typ(instrument.TrigVideo)), as(typ(instrument.TrigVideo), slope), true},
		{"coupling of the tested channel", as(), as(func(s *instrument.State) { s.Channels[0].Coupling = hal.AC }), false},
		{"coupling of the other", as(), as(func(s *instrument.State) { s.Channels[1].Coupling = hal.AC }), true},
		{"zones not armed", as(), as(func(s *instrument.State) { s.Zones = []instrument.Zone{{Ch: 0}} }), true},
		{"zones armed", as(), as(func(s *instrument.State) { s.ZoneMode, s.Zones = instrument.ZoneTrigger, []instrument.Zone{{Ch: 0}} }), false},
		{"zones armed, another probe factor", as(zone), as(zone, func(s *instrument.State) {
			s.Channels[0].Probe = 10
			s.ScaleZones(0, 10)
		}), true},
		{"a zone moved", as(zone), as(zone, func(s *instrument.State) { s.ScaleZones(0, 2) }), false},
		{"a run stopped", as(), as(func(s *instrument.State) { s.Running = false }), true},
	} {
		if got := maskBasisOf(x.a, 0).Equal(maskBasisOf(x.b, 0)); got != x.same {
			t.Errorf("%s: the same trigger %v, want %v", x.name, got, x.same)
		}
	}
}
