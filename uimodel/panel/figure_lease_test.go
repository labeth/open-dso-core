// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/instrument"
)

// The math trace and the X-Y figure ask for samples while they are on the
// screen of a running scope, and give them back with the first frame after.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-010
func TestFigureLeasesSamples(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	show := func() []time.Duration {
		r.eng.figure = nil
		r.show(toneFrame(""))
		return r.eng.figure
	}
	set := func(view, math int) {
		c.mu.Lock()
		c.viewMode, c.mathMode = view, math
		c.mu.Unlock()
	}
	r.eng.set(func(st *instrument.Stats) { st.Running = true })
	if got := show(); len(got) != 0 {
		t.Fatalf("no math, no X-Y: %v", got)
	}
	for _, on := range [][2]int{{viewYT, 2}, {viewXY, 0}} {
		set(on[0], on[1])
		if got := show(); !slices.Contains(got, figureFor) {
			t.Errorf("view %d, math %d: leased %v", on[0], on[1], got)
		}
		set(viewYT, 0)
		if got := show(); !slices.Equal(got, []time.Duration{0}) {
			t.Errorf("off again: %v, want its end", got)
		}
		if got := show(); len(got) != 0 {
			t.Errorf("and after: %v", got)
		}
	}
	set(viewYT, 1)
	r.eng.set(func(st *instrument.Stats) { st.Running = false })
	if got := show(); len(got) != 0 {
		t.Errorf("stopped: %v", got)
	}
}
