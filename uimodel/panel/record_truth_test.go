// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/engine"
)

// A channel switched on over a stopped record it is not in reads nothing: its
// flat stand-in measured 0 V peak to peak.
// TRLC-LINKS: REQ-DSO-403
func TestAChannelNotInTheRecordReadsNothing(t *testing.T) {
	r := newHDHand(t)
	f := toneFrame("")
	r.show(f)
	if v := r.draw().Channels[1].Readings[0].V; math.IsNaN(v) {
		t.Fatal("channel 2 is in this record and reads nothing")
	}
	g := toneFrame("")
	g.Traces[1].Unread = true
	r.show(g)
	v := r.draw()
	for _, x := range v.Channels[1].Readings {
		if x.ID != "" && !math.IsNaN(x.V) {
			t.Errorf("%s reads %g on a channel nobody sampled", x.ID, x.V)
		}
	}
	if math.IsNaN(v.Channels[0].Readings[0].V) {
		t.Error("channel 1 lost its readings")
	}
}

// A stored reference tells the display the time/div its record was taken at,
// which a stopped record keeps whatever is set, and the trigger's place it was
// stored at.
// TRLC-LINKS: REQ-DSO-138
func TestTheReferenceCarriesItsTimebase(t *testing.T) {
	r := newHDHand(t)
	f := toneFrame("")
	r.show(f)
	if !r.c.SheetAction("cmp.store_a", "store").OK {
		t.Fatal("not stored")
	}
	st := r.c.eng.Snapshot()
	if st.TdivS == f.Snapshot.TdivS {
		t.Fatal("the scope is set as the record was taken")
	}
	_ = r.c.setTdivIdx(1)
	if now := r.c.eng.Snapshot().TdivS; now == st.TdivS {
		t.Fatal("the time/div did not change")
	}
	if hud := r.c.HUD(4); hud.RefTdivS[0] != f.Snapshot.TdivS || hud.RefPosFrac[0] != st.TrigPosFrac {
		t.Errorf("reference A of %g s/div, trigger at %g; stored at %g, %g", hud.RefTdivS[0], hud.RefPosFrac[0], f.Snapshot.TdivS, st.TrigPosFrac)
	}
}

// The acquisition mode is told where it is not the plain one.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-401
func TestTheAcquisitionModeIsTold(t *testing.T) {
	r := newHDHand(t)
	r.c.eng.SetAcqMode(engine.AcqAverage)
	r.c.eng.SetAvgCount(64)
	r.show(toneFrame(""))
	if got := r.draw().Memory.Mode; got != "Avg 64" {
		t.Errorf("the head says %q while averaging", got)
	}
}
