// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES

package superres

import (
	"math"
	"reflect"
	"testing"
)

// A template from the stretch of a long record around its trigger is the one
// the whole record gives.
// TRLC-LINKS: REQ-DSO-141, REQ-DSO-295
func TestATemplateNeedsNoWholeRecord(t *testing.T) {
	sig := make([]float64, 1<<20)
	for i := range sig {
		sig[i] = 128 + 60*math.Sin(float64(i)*.02)
	}
	for _, edge := range []float64{400.3, 1 << 19, 1<<20 - 700} {
		want, err := BuildFPGATemplate(sig, FPGARawSampleS, edge, 128, false, 64, 0)
		if err != nil {
			t.Fatal(err)
		}
		a, b, at := TemplateStretch(len(sig), edge)
		got, err := BuildFPGATemplate(sig[a:b], FPGARawSampleS, at, 128, false, 64, 0)
		if err != nil || !reflect.DeepEqual(got, want) || b-a > 2*templateReach {
			t.Errorf("edge %g: %v from %d samples, %v from all; %v", edge, got, b-a, want, err)
		}
	}
	if a, b, at := TemplateStretch(1<<20, -1); a >= b || at < 0 || at > float64(b-a) {
		t.Errorf("no trigger: [%d, %d) at %g", a, b, at)
	}
}
