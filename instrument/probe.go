// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import "github.com/labeth/open-dso-core/hal"

// PickProbe sets channel ch's probe factor as every way in does that picks a
// probe at a running scope (the panel, the page, a host): the scope measures
// the same volts at its input as before, so the V/div, the offset and the
// level of a trigger that watches ch follow the factor at the tip. A
// restored setup, which carries its own level, sets the factor by itself. A
// level the trigger refuses stays.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-015, REQ-DSO-318
func (s *State) PickProbe(ch int, x float64) {
	k := s.SetProbe(ch, x)
	if src := s.Trigger.Source(); k != 1 && src.Kind == hal.Analog && src.Index == ch {
		_ = s.Trigger.ScaleLevel(k, len(s.Channels))
	}
}

// SetProbe sets channel ch's probe factor with the V/div, the offset and
// the zones at the input kept, and is the ratio it changed by.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-015
func (s *State) SetProbe(ch int, x float64) (k float64) {
	if ch < 0 || ch >= len(s.Channels) || !(x > 0) {
		return 1
	}
	c := &s.Channels[ch]
	k = x / hal.ProbeFactor(c.Probe)
	c.Probe, c.VoltsDiv, c.OffsetV = x, c.VoltsDiv*k, c.OffsetV*k
	if k != 1 {
		s.ScaleZones(ch, k) // volts at the tip too
	}
	return k
}
