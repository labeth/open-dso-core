// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// A probe factor below 1 counts: a record taken behind 0.1x is drawn and read at
// the volts it was taken with, after a change of the factor too.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-403
func TestAProbeFactorBelowOneIsDrawn(t *testing.T) {
	tr := &sample.Trace{Codes8: []uint8{128}, Valid: 1, Format: sample.Format8, CodesPerDiv: 25, Scale: sample.Scale{PerCode: .1 / 25, Zero: 128}, Probe: .1}
	k := &touchui.Channel{Coupling: "DC", Probed: 1}
	k.Scale.V = .1
	if z, s := HDPlaced(tr, k); z != 1 || s != 0 {
		t.Errorf("a record of 0.1x at its own scale is drawn %g times as tall, %g div away", z, s)
	}
	c := Channel{VdivV: 1, Probe: .1} // 1 V/div at the input
	if vpc, _ := c.scale(25); vpc != 1.0/25*hal.ProbeFactor(.1) {
		t.Errorf("%g V a code", vpc)
	}
	for p, want := range map[float64]string{.1: "0.1", .001: "0.001", 1: "1", 2.5: "2.5", 10: "10", 1000: "1000"} {
		if got := string(appendProbe(nil, p)); got != want {
			t.Errorf("the foot writes a factor of %g as %q", p, got)
		}
	}
}
