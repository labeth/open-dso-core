// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
)

// A label's number (holdoff, pulse width) has no scientific notation where it
// rounds up to the next prefix: 999.9 ns is 1 us, not 1e+03 ns.
// TRLC-LINKS: REQ-DSO-136
func TestLabelsHaveNoScientificNotation(t *testing.T) {
	for _, v := range []float64{999.9e-9, 1e-6, 999.6e-6, 0.9999, 999.9e-3, 100e-9, 2e-3, 1, 999.9, 99.96} {
		for _, s := range []string{si(v, "s"), qty(v, "s", 3)} {
			if strings.Contains(s, "e+") || strings.Contains(s, "e-") || strings.HasPrefix(s, "1000") {
				t.Errorf("%g s is written %q", v, s)
			}
		}
	}
	if got := si(999.9e-9, "s"); got != "1us" {
		t.Errorf("999.9 ns: %q, want 1us", got)
	}
}
