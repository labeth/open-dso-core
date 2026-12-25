// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"slices"

	"github.com/labeth/open-dso-core/hal"
)

// Zone is one qualification rectangle of the zone trigger. Times are
// seconds relative to the trigger (portable across timebases), levels are
// volts at the probe tip: a zone stays on the signal it was drawn on when the
// channel's V/div, offset or probe factor changes (ScaleZones).
// TRLC-LINKS: REQ-DSO-014
type Zone struct {
	DtLoS, DtHiS float64
	VLo, VHi     float64
	Avoid        bool // true: the frame must NOT enter the zone
	Ch           int  // 0 = C1, 1 = C2
}

// The zone trigger's modes (State.ZoneMode).
const (
	ZoneOff     = 0
	ZoneTrigger = 1
)

// SetZones installs the zone rectangles (none: nothing to test; the mode
// stays).
// TRLC-LINKS: REQ-DSO-014
func (m *Model) SetZones(z []Zone) {
	z = slices.Clone(z)
	m.set(func(s *State) { s.Zones = z })
}

// SetZoneMode arms the zone trigger (ZoneTrigger) or turns it off; any
// other mode is off.
// TRLC-LINKS: REQ-DSO-014
func (m *Model) SetZoneMode(mode int) {
	if mode != ZoneTrigger {
		mode = ZoneOff
	}
	m.set(func(s *State) { s.ZoneMode = mode })
}

// Zones is a copy of the installed zones.
// TRLC-LINKS: REQ-DSO-014
func (m *Model) Zones() []Zone { return m.State().Zones }

// ZonesArmed reports a zone trigger with zones to test in state s.
// TRLC-LINKS: REQ-DSO-014
func (s State) ZonesArmed() bool { return s.ZoneMode == ZoneTrigger && len(s.Zones) > 0 }

// ScaleZones multiplies the levels of channel ch's zones by k, for a probe
// factor changed by k: the signal under them reads k times the volts.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-015
func (s *State) ScaleZones(ch int, k float64) {
	s.Zones = slices.Clone(s.Zones)
	for i := range s.Zones {
		if z := &s.Zones[i]; z.Ch == ch {
			z.VLo, z.VHi = z.VLo*k, z.VHi*k
		}
	}
}

// HALZones is state s's zones in the HAL's terms. A zone on a channel the
// state has not is left out.
// TRLC-LINKS: REQ-DSO-014
func (s State) HALZones() []hal.Zone {
	out := make([]hal.Zone, 0, len(s.Zones))
	for _, z := range s.Zones {
		if z.Ch < 0 || z.Ch >= len(s.Channels) {
			continue
		}
		out = append(out, hal.Zone{
			Source: hal.Source{Kind: hal.Analog, Index: z.Ch}, FromS: z.DtLoS, ToS: z.DtHiS,
			Low: z.VLo, High: z.VHi, Avoid: z.Avoid,
		})
	}
	return out
}
