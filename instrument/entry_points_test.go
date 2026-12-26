// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// A setting obeys the same rule whoever sets it: the setters hold it.

// The pulse trigger's level as a share of the swing takes effect wherever it is
// set, after a level in volts too; an edit of the widths leaves that level.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-011
func TestAPulseShareEndsTheLevelInVolts(t *testing.T) {
	m := New(State{Channels: make([]hal.Channel, 2)}, nil)
	m.SetTrigType(int(TrigPulse))
	m.SetPulseParams(.5, 100, 1000, 0)
	if err := m.Change(func(s *State) error { return s.Trigger.SetPanelLevel(1.25, 2) }); err != nil {
		t.Fatal(err)
	}
	if !m.PulseAtLevel() {
		t.Fatal("a level in volts is not the one the pulse trigger runs at")
	}
	m.SetPulseParams(.07, 100, 1000, 0)
	if m.PulseAtLevel() {
		t.Error("a level of 7 % of the swing is ignored after one in volts")
	}
	_ = m.Change(func(s *State) error { return s.Trigger.SetPanelLevel(1.25, 2) })
	m.SetPulseParams(.07+1e-12, 200, 1000, 1)
	if !m.PulseAtLevel() || m.State().Trigger.LevelV() != 1.25 {
		t.Error("an edit of the widths moved the level set in volts")
	}
}

// Peak detect is refused where the records would hold picked samples in its
// place, and the mode that runs there is normal.
// TRLC-LINKS: REQ-DSO-012
func TestPeakDetectIsRefusedWhereThereIsNone(t *testing.T) {
	s := Stats{AcqMode: acqPeak, PeakWhy: "for 200 us/div and slower"}
	if s.AcqRefused(acqPeak) == nil || s.AcqRefused(1) != nil || s.AcqRuns() != 0 {
		t.Errorf("none here: %v, average %v, runs %d", s.AcqRefused(acqPeak), s.AcqRefused(1), s.AcqRuns())
	}
	s.PeakWhy = ""
	if s.AcqRefused(acqPeak) != nil || s.AcqRuns() != acqPeak {
		t.Errorf("to be had: %v, runs %d", s.AcqRefused(acqPeak), s.AcqRuns())
	}
}
