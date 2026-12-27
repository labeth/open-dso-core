// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"testing"
)

// Of a signal timed on the decimated window over- and preshoot are not known,
// unless its edges were read at the full rate.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func TestNoShootFromTheTimingWindow(t *testing.T) {
	r := Result{HasTiming: true, WindowTiming: true}
	if v := r.Value("ovsh"); !math.IsNaN(v) {
		t.Errorf("overshoot %g %%, never measured", v)
	}
	r.EdgeShape, r.Overshoot = true, 7
	if v := r.Value("ovsh"); v != 7 {
		t.Errorf("overshoot %g %%, want 7", v)
	}
}
