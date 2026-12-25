// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// A motor's steps change their rate a little at a time, up to speed, back
// and the other way after a rest; a serial line's rises jump about.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-250
func TestStepRateJumps(t *testing.T) {
	const pulse = 20e-6 // the driver's timer
	for _, slowest := range []float64{1, 1.5, 4} {
		l := synth.NewPair(1e6)
		for _, dir := range []byte{1, 0} {
			for k := range 24 { // from the slowest step down to 100 us and back
				per := 100e-6 * (1 + (slowest-1)*float64(max(0, 12-min(k, 23-k)))/12)
				l.Add(0, dir, per-pulse)
				l.Add(1, dir, pulse)
			}
			l.Add(0, dir, 2e-3)
		}
		if stepRateJumps(samplesIn(l.A.Codes()).slice(0, false)) {
			t.Errorf("a motion ramped %g to 1 jumps", slowest)
		}
	}
	w := synth.NewLine(1e6)
	w.Idle(1e-3)
	for _, c := range []byte("Hello") {
		w.Add(0, 104e-6)
		for k := range 8 {
			w.Add(c>>k&1, 104e-6)
		}
		w.Add(1, 104e-6)
	}
	if !stepRateJumps(samplesIn(w.Codes()).slice(0, false)) {
		t.Error("a UART's rises come at a motor's rate")
	}
}
