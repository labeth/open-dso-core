// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"
)

// AUTO's scan for a trigger level goes over the levels the screen shows, on an
// inverted channel with an offset too: they lay beside the screen, all of them.
// TRLC-LINKS: REQ-DSO-137
func TestTheLevelScanIsOnTheScreen(t *testing.T) {
	for _, inv := range []bool{false, true} {
		c, _, fe := newC(t)
		c.SetInverter(&flips{inv})
		fe.offReqV[0] = -2.5 // the screen's centre is 2.5 V at the input
		c.setVdiv(0, nearestLadderStep(testLadder, 0.2))
		centre := map[bool]float64{false: 2.5, true: -2.5}[inv] // as displayed, which SetTrigLevel takes
		for _, v := range c.trigScanLevels() {
			if math.Abs(v-centre) > 5*fe.VdivV(0) {
				t.Errorf("inverted %v: level %g is off the screen about %g V", inv, v, centre)
			}
		}
	}
}
