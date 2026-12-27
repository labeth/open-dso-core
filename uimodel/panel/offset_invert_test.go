// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// The Position knob moves the trace the way it is turned, also one that is
// shown upside down.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-212
func TestPositionKnobFollowsTheTrace(t *testing.T) {
	for _, inv := range []bool{false, true} {
		c, _, _ := newC(t)
		c.SetInverter(&flips{inv})
		drawn := func() float64 { return c.shownV(0, c.fe.OffsetReqV(0)) }
		before := drawn()
		c.dispatch(KnobCh1Pos, 1, 3)
		if after := drawn(); after <= before {
			t.Errorf("inverted %v: turned up, the zero went from %g V to %g V", inv, before, after)
		}
	}
}
