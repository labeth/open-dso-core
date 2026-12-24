// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// A board that samples in real time only refuses equivalent time with the
// reason: it was taken, and off again at the next commit.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-135
func TestETSIsRefusedWhereThereIsNone(t *testing.T) {
	r := newUndoRig(t, 4)
	if res := r.c.SheetSet("acq.ets", 1.0, ""); res.OK || res.Error == "" {
		t.Errorf("set: %+v", res)
	}
	if r.m.State().ETS {
		t.Error("it is staged")
	}
	if res := r.c.SheetSet("acq.ets", 0.0, ""); !res.OK {
		t.Errorf("off: %+v", res)
	}
}
