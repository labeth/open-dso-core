// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/settings"
)

// A saved setup's line names every channel that is on, C3 and C4 too.
// TRLC-LINKS: REQ-DSO-136
func TestSetupSummaryNamesFourChannels(t *testing.T) {
	c, _, _ := newC(t)
	var st settings.Settings
	st.TdivS = 1e-3
	st.Ch[0].VdivV, st.Ch[1].VdivV = 1, 1
	st.ChMore[0], st.ChMore[1] = settings.Channel{VdivV: 2}, settings.Channel{VdivV: 0.5, Probe: 10}
	st.Display.Hidden[1] = true
	if got := setupSummary(st, c.lv); !strings.Contains(got, "C1 1V C3 2V C4 5V") {
		t.Errorf("%q", got)
	}
	st.Display.HiddenMore[0] = true
	if got := setupSummary(st, c.lv); strings.Contains(got, "C3") || !strings.Contains(got, "C1 1V C4 5V") {
		t.Errorf("C3 off: %q", got)
	}
}

// A saved setup's line has the trigger level the scope showed: at the probe
// tip, and none for a setup saved before one was set.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-311
func TestSetupSummaryTellsTheLevelShown(t *testing.T) {
	c, eng, _ := newC(t)
	c.fe.SetProbe(0, 10)
	c.lv.SetTrigLevel(1.5, 0)
	var st settings.Settings
	st.TdivS = 1e-3
	st.Ch[0] = settings.Channel{VdivV: 1, Probe: 10}
	st.Trigger.Rising, st.Trigger.LevelCode = true, int(eng.Snapshot().TrigCode)
	if got := setupSummary(st, c.lv); !strings.Contains(got, "C1^ 15V") {
		t.Errorf("a level of 15 V behind a 10x probe: %q", got)
	}
	st.Trigger.LevelCode = 0
	if got := setupSummary(st, c.lv); !strings.Contains(got, "C1^ ---") {
		t.Errorf("no level was set yet: %q", got)
	}
}
