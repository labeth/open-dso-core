// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/engine"
)

// The mode reads Normal and Peak "not here" where the scope has no peak detect
// at its settings, and a turn goes past it.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-412
func TestPeakNotHere(t *testing.T) {
	r := rowByID["acq.mode"]
	s := &sv{}
	s.st.AcqMode, s.st.BandKind = engine.AcqPeak, "sram"
	if r.get(s) != engine.AcqPeak || r.options(s)[3].t != "Peak" {
		t.Fatalf("with peak detect: %d of %v", r.get(s), r.options(s))
	}
	s.st.PeakWhy = "not available"
	if r.get(s) != engine.AcqNormal || r.options(s)[3].t != noPeakHere {
		t.Errorf("without: %d of %v", r.get(s), r.options(s))
	}
	if o := hdChoices(s, r); o.unfit != 1<<3 || !strings.Contains(o.labels[3], "not here") {
		t.Errorf("the touch layout offers %v, unfit %b", o.labels, o.unfit)
	}
	unfit := func(k int) bool { return k == 3 }
	for _, c := range [][3]int{{3, 1, 4}, {3, -1, 2}, {2, 1, 2}} {
		if got := pastUnfit(c[0], c[1], 5, unfit); got != c[2] {
			t.Errorf("a turn %d to %d stops at %d", c[1], c[0], got)
		}
	}
	if got := pastUnfit(3, 1, 4, unfit); got != 2 {
		t.Errorf("at the end the turn stops at %d", got)
	}
}
