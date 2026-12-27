// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// A number a row does not offer is refused, not taken for its first choice; a
// bit rate is any number in its range.
// TRLC-LINKS: REQ-DSO-212
func TestANumberNotOfferedIsRefused(t *testing.T) {
	c, eng, _ := newC(t)
	eng.SetAcqMode(1)
	for _, v := range []float64{99, -1, 5} {
		if res := c.SheetSet("acq.mode", v, ""); res.OK || eng.Snapshot().AcqMode != 1 {
			t.Errorf("acquisition mode %g: %+v, the mode is now %d", v, res, eng.Snapshot().AcqMode)
		}
	}
	set(t, c, "bus.protocol", "UART")
	if res := c.SheetSet("bus.baud", 12345.0, ""); !res.OK || c.snap().decBaud != 12345 {
		t.Errorf("12345 baud: %+v, now %d", res, c.snap().decBaud)
	}
	if res := c.SheetSet("bus.baud", 3.0, ""); res.OK {
		t.Errorf("3 baud: %+v", res)
	}
}
