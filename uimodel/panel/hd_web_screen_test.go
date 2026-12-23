// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL
package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/uimodel"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What only a finger did on the screen a page does as well, and with the same
// outcome: the tabs, the scope's own Undo and Redo, the packets' keys, the
// divider. What cannot be is refused with the screen's reason.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413, REQ-DSO-418
func TestTouchPageWorksTheScreen(t *testing.T) {
	r := newBusHand(t)
	w := &webRig{t: t, c: r.c, p: NewTouchPage(r.c, r.h)}
	w.d = w.p.Drawers(0)
	press := func(row string, n int) uimodel.DrawerResult {
		t.Helper()
		call, ct := w.find(hdDrawScreen, row, "")
		call.Op, call.N = uimodel.DrawerOpPress, n
		if ct.Kind == uimodel.DrawerChoice {
			call.Op = uimodel.DrawerOpChoose
		}
		res := w.p.Use(call)
		w.d = res.Drawers
		r.draw()
		return res
	}
	ok := func(row string, n int) {
		t.Helper()
		if res := press(row, n); !res.OK {
			t.Fatalf("%s %d: %s", row, n, res.Error)
		}
	}

	// The packets, as TestHDNextLikeThis has them by finger.
	r.turn(KnobAdjust, -40)
	for _, x := range []struct{ button, want int }{{3, 6}, {3, 11}, {2, 12}, {1, 11}} {
		if ok(hdRowPacket, x.button); r.chosen() != x.want {
			t.Fatalf("button %d: packet %d, want %d", x.button, r.chosen(), x.want)
		}
	}
	if res := press(hdRowPacket, 5); res.OK || !strings.Contains(res.Error, "No error") {
		t.Errorf("a trigger on the error of a good packet: %+v %q", res.OK, res.Error)
	}
	ok(hdRowErrors, 2)
	if len(r.v.Bus.Rows) != 4 {
		t.Errorf("errors only: %d rows", len(r.v.Bus.Rows))
	}
	ok(hdRowErrors, 1)
	if len(r.v.Bus.Rows) != 20 {
		t.Errorf("all: %d rows", len(r.v.Bus.Rows))
	}
	was := touchui.LayoutOf(r.v.State).List.Min.Y
	ok(hdRowDivider, 2)
	up := touchui.LayoutOf(r.v.State).List.Min.Y
	ok(hdRowDivider, 1)
	if back := touchui.LayoutOf(r.v.State).List.Min.Y; up >= was || back <= up {
		t.Errorf("the divider: %d, up %d, down again %d", was, up, back)
	}

	// Every workspace.
	for ws := range touchui.Mask + 1 {
		if ok(hdRowWorkspace, int(ws)+1); r.v.State.Workspace != ws {
			t.Errorf("workspace %d, want %d", r.v.State.Workspace, ws)
		}
	}
	if res := press(hdRowPacket, 2); res.OK || res.Error != "Only in Bus" {
		t.Errorf("a packet in Mask: %v %q", res.OK, res.Error)
	}

	// A step made at the scope.
	ok(hdRowWorkspace, 1)
	before := r.c.snap().st.TdivSet()
	r.turn(KnobTdiv, 1)
	set := r.c.snap().st.TdivSet()
	ok(hdRowSteps, 1)
	if got := r.c.snap().st.TdivSet(); got != before || set == before {
		t.Errorf("Undo: %g, before %g, set %g", got, before, set)
	}
	ok(hdRowSteps, 2)
	if got := r.c.snap().st.TdivSet(); got != set {
		t.Errorf("Redo: %g, want %g", got, set)
	}
	if res := press(hdRowSteps, 2); res.OK || !strings.Contains(res.Error, "Nothing to redo") {
		t.Errorf("one more: %v %q", res.OK, res.Error)
	}
}
