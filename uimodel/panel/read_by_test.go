// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package panel

import (
	"regexp"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/webclient"
)

// The scope's statistics begin anew with every setting a reading depends on: the
// web page's list (READ_BY) is the one list, and a setting added there fails this
// test until statKey, or the instrument's ScaleGen in it, moves with it.
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-312
func TestStatisticsBeginAnewWithEverySettingAReadingDependsOn(t *testing.T) {
	src, err := webclient.FS.ReadFile("app_core.js")
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?s)const READ_BY = \[.*?\n\];`).Find(src)
	names := regexp.MustCompile(`set: "(\w+)"`).FindAllSubmatch(list, -1)
	if len(names) < 11 {
		t.Fatalf("READ_BY read as %q", names)
	}
	set := map[string]func(*instrument.State){
		"probe":     func(s *instrument.State) { s.Channels[0].Probe = 10 },
		"invert":    func(s *instrument.State) { s.Channels[0].Invert = true },
		"coupling":  func(s *instrument.State) { s.Channels[0].Coupling = hal.AC },
		"vdiv":      func(s *instrument.State) { s.Channels[0].VoltsDiv = 2 },
		"offset":    func(s *instrument.State) { s.Channels[0].OffsetV = 1 },
		"impedance": func(s *instrument.State) { s.Channels[0].Impedance = 50 },
		"skew":      func(s *instrument.State) { s.Channels[0].SkewS = 1e-9 },
		"bwlimit":   func(s *instrument.State) { s.Channels[0].BWLimit = 20e6 },
		"tdiv":      func(s *instrument.State) { s.TimeDivS = 2e-6 },
		"acqmode":   func(s *instrument.State) { s.Mode = hal.PeakDetect },
		"eres":      func(s *instrument.State) { s.EresLen = 4 },
	}
	key := func(m *instrument.Model) statK {
		st, x := m.State(), sv{nch: 1}
		c := st.Channels[0]
		x.st.ScaleGen, x.probe[0], x.inv[0], x.cpl[0] = st.ScaleGen, c.Probe, c.Invert, int(c.Coupling)
		return statKey(&x)
	}
	for _, n := range names {
		name := string(n[1])
		change := set[name]
		if change == nil {
			t.Errorf("%s: in READ_BY, and unknown here", name)
			continue
		}
		m := instrument.New(instrument.State{Running: true, TimeDivS: 1e-6, Channels: []hal.Channel{{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6}}}, nil)
		was := key(m)
		if err := m.Change(func(s *instrument.State) error { change(s); return nil }); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if key(m) == was {
			t.Errorf("%s: the statistics go on over a change of it", name)
		}
	}
}
