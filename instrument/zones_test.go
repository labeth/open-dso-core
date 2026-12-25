package instrument

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// The zones are volts, given to the board as they are whatever the V/div and
// the offset are; another probe factor scales those of its channel. The mode is
// off or trigger.
// TRLC-LINKS: REQ-DSO-014
func TestZonesInTheState(t *testing.T) {
	m := New(State{Channels: []hal.Channel{{VoltsDiv: 0.5, OffsetV: 0.25}, {VoltsDiv: 1}}}, nil)
	m.SetZones([]Zone{{DtLoS: -1e-6, DtHiS: 2e-6, VLo: -0.75, VHi: 0.25, Ch: 0}, {Ch: 5}})
	m.SetZoneMode(7)
	if s := m.State(); s.ZoneMode != ZoneOff || s.ZonesArmed() {
		t.Fatalf("mode %d", s.ZoneMode)
	}
	m.SetZoneMode(ZoneTrigger)
	s := m.State()
	if !s.ZonesArmed() || len(m.Zones()) != 2 {
		t.Fatal("zones not armed")
	}
	s.Channels[0].VoltsDiv, s.Channels[0].OffsetV = 2, 1
	z := s.HALZones()
	if len(z) != 1 || z[0].Low != -0.75 || z[0].High != 0.25 || z[0].FromS != -1e-6 || z[0].ToS != 2e-6 || z[0].Source.Index != 0 {
		t.Fatalf("%+v", z)
	}
	s.ScaleZones(1, 10)
	s.ScaleZones(0, 10)
	if z = s.HALZones(); z[0].Low != -7.5 || z[0].High != 2.5 || m.Zones()[0].VLo != -.75 {
		t.Fatalf("behind 10 times the probe factor: %+v, the state's %+v", z, m.Zones())
	}
	if st := m.Snapshot(); st.ZoneMode != ZoneTrigger || st.ZoneCount != 2 {
		t.Fatalf("%+v", st)
	}
}
