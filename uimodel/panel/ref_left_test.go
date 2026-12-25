// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// The trigger may stand at the screen's left edge (0 %), and then a reference
// is the screen from the trigger on.
// TRLC-LINKS: REQ-DSO-138
func TestRefWithTheTriggerAtTheLeftEdge(t *testing.T) {
	c, eng, _ := newC(t)
	for _, pos := range []float64{0, .02} {
		eng.stats.TrigPosFrac = pos
		const n, win, at = 40000, 8000, 10000
		f := &sample.Frame{WinPoints: win, TriggerAt: at, Traces: []sample.Trace{{Codes8: make([]uint8, n), Valid: n}, {Ch: 1, Codes8: make([]uint8, n), Valid: n}}}
		for i := range n {
			f.Codes8(0)[i], f.Codes8(1)[i] = 128, 128
			if i >= at {
				f.Codes8(0)[i] = 200
			}
		}
		c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
		if err := c.captureRef(0); err != nil {
			t.Fatal(err)
		}
		r, edge := c.RefView()[0], -1
		for x, v := range r.Ch[0] {
			if v == 200 {
				edge = x
				break
			}
		}
		if want := int(pos * RefCols); edge < want-1 || edge > want+1 || r.PosFrac != pos {
			t.Errorf("trigger at %g: the reference has its edge at column %d of %d and says the trigger stood at %g", pos, edge, RefCols, r.PosFrac)
		}
	}
}
