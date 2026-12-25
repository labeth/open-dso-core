// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// denseUART is a record of n samples of packets of fourteen bytes 0x55, one
// every 900 samples from sample 100 on, five samples a bit.
// TRLC-LINKS: REQ-DSO-413
func denseUART(n int) *sample.Frame {
	c := slices.Repeat([]uint8{168}, n)
	for at := 100; at+900 <= n; at += 900 {
		for bit := range 140 {
			if b := bit % 10; b == 0 || b < 9 && 0x55>>(b-1)&1 == 0 {
				for x := range 5 {
					c[at+bit*5+x] = 88
				}
			}
		}
	}
	f := hdBusRecord(c, slices.Repeat([]uint8{128}, n), 2e-9)
	f.Snapshot.TdivS = 0 // it says no time/div: a record of the settings now
	return f
}

// On the touch layout the packets follow the window about the chosen one to
// the record's end, the chosen one and the trigger's stay in the list, and the
// list says what it is of.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-403, REQ-DSO-413
func TestHDDecodeFollowsTheWindow(t *testing.T) {
	const n = 2 << 20
	r := newBusHand(t)
	r.c.mu.Lock()
	r.c.decProto, r.c.decBaud, r.c.decChA = framecalc.ProtoUART, 100e6, 0
	r.c.mu.Unlock()
	_ = r.c.setRun(1)
	r.show(denseUART(n))
	paint := func() { // as the touch loop does
		r.c.OnFrame(r.f)
		r.draw()
	}
	paint()
	if b := &r.v.Bus; b.Total == 0 || !strings.Contains(b.Cut, "around the view") || !strings.Contains(b.Cut, "the record is 4.19") {
		t.Fatalf("%d packets, the list says %q", b.Total, b.Cut)
	}
	holds := func(from, to float64) bool {
		return slices.ContainsFunc(r.c.ana.live, func(p Packet) bool { return p.Complete && float64(p.I0) >= from && float64(p.I1) <= to })
	}
	r.turn(KnobAdjust, 1)
	r.turn(KnobTdiv, -4)
	paint()
	row := r.v.Bus.Rows[r.v.Bus.Chosen-1]
	for _, way := range []int{9, -9} {
		for k := 0; k < 2000 && (k < 9 || r.v.Window[0] > .001 && r.v.Window[1] < .999); k++ {
			r.turn(KnobHorizPos, way)
		}
		paint()
		w := r.v.Window
		if w[0] > .01 && w[1] < .99 {
			t.Fatalf("the window is not at an end: %v, %s", w, r.says())
		}
		if !holds(w[0]*n, w[1]*n) {
			t.Errorf("no packet is decoded in the window %v: %v, %q", w, r.c.ana.res.Parts, r.v.Bus.Cut)
		}
		if at := r.f.TriggerAt; !holds(at-2000, at+2000) {
			t.Errorf("window %v: the trigger's packet is not decoded: %v", w, r.c.ana.res.Parts)
		}
		if now := r.v.Bus.Rows[r.v.Bus.Chosen-1]; now.Part != row.Part {
			t.Errorf("window %v: the chosen packet was at %v, now %v", w, row.Part, now.Part)
		}
	}
	if touchui.Bus != r.v.State.Workspace {
		t.Error("the workspace changed")
	}
}
