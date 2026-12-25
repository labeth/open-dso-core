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
