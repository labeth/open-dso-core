// ENGMODEL-OWNER-UNIT: FU-DSO-SETTINGS

package settings

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// A setup saved with a pulse level in volts comes back at it, whatever share of
// the swing stood before the recall.
// TRLC-LINKS: REQ-DSO-072, REQ-DSO-011
func TestARecalledPulseLevelStaysInVolts(t *testing.T) {
	m := instrument.New(instrument.State{Channels: make([]hal.Channel, 2)}, nil)
	m.SetTrigType(int(instrument.TrigPulse))
	m.SetPulseParams(.3, 100, 1000, 0)
	_ = m.Change(func(s *instrument.State) error { return s.Trigger.SetPanelLevel(1.25, 2) })
	saved := Collect(m, nil, nil, ModelLevel{m})
	m.SetPulseParams(.6, 100, 1000, 0)
	Apply(saved, m, nil, nil, ModelLevel{m}, t.Logf)
	if s := m.State(); !m.PulseAtLevel() || s.Trigger.LevelV() != 1.25 || s.Qual.PulseLvl != .3 {
		t.Errorf("recalled: at its level %v, %g V, share %g", m.PulseAtLevel(), s.Trigger.LevelV(), s.Qual.PulseLvl)
	}
}

// A setup's writer holds the setup of when it was taken, not of when it is written.
// TRLC-LINKS: REQ-DSO-072
func TestASetupWriterKeepsTheSetupOfThePress(t *testing.T) {
	now := Settings{TdivS: 1e-3}
	s := Slots{KV: FileKV{Dir: t.TempDir()}, Key: SlotFile, Collect: func() Settings { return now }, Apply: func(Settings) {}}
	write := s.SetupWriter(3)
	now.TdivS = 2e-3
	if err := write(); err != nil {
		t.Fatal(err)
	}
	if st, ok := s.PeekSetup(3); !ok || st.TdivS != 1e-3 {
		t.Errorf("setup 3 holds %g s/div, %v", st.TdivS, ok)
	}
}
