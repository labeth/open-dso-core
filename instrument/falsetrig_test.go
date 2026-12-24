// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"testing"
	"time"
)

// The share of triggers dropped as noise is of now: with none checked for a
// while (the signal is gone) it says nothing.
// TRLC-LINKS: REQ-DSO-011
func TestTheNoiseShareIsOfNow(t *testing.T) {
	h := trigHealth{share: 1, noted: time.Now()}
	if got := h.recentShare(1e-3); got != 1 {
		t.Errorf("just checked: %g", got)
	}
	h.noted = time.Now().Add(-10 * time.Second)
	if got := h.recentShare(1e-3); got != 0 {
		t.Errorf("none for ten seconds: %g", got)
	}
	if got := h.recentShare(1); got != 1 {
		t.Errorf("none for ten seconds of a ten-second screen: %g", got)
	}
}
