// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// The FPGA's stack is drawn in the volts its record was taken at, whatever V/div
// is set after; and its shape is not taken from a capture of min/max pairs.
// TRLC-LINKS: REQ-DSO-141
func TestTheFPGAStackKeepsItsVolts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := smallFrame()
		f.Traces[0].Scale.PerCode, f.Traces[1].Scale.PerCode = 0.5, 2
		c, _ := stackRig(t, f)
		set(t, c, "acq.sr_stop", "FPGA rec")
		set(t, c, "acq.superres", "On")
		time.Sleep(time.Minute)
		if v := c.SuperresView(); v.Focus != 3 || v.Taken[0].Scale.PerCode != 0.5 || v.Taken[1].Scale.PerCode != 2 {
			t.Errorf("focus %d, taken at %g and %g V a code", v.Focus, v.Taken[0].Scale.PerCode, v.Taken[1].Scale.PerCode)
		}
		set(t, c, "acq.superres", "Off")
		f.Content = sample.PeakPairs
		c.srStopMode = srStopFPGAMatch
		if err := c.srFPGARun(); err == nil || !strings.Contains(err.Error(), "min/max") {
			t.Errorf("a shape of min/max pairs: %v", err)
		}
	})
}
