// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// Every frame names the settings it was captured with: one that carries the
// wanted state's generation is at its time per division, one that does not is not.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-007
func TestFramesCarryTheirCaptureGeneration(t *testing.T) {
	inst := instrument.New(loopState(hal.Auto), nil)
	l := startLoop(halfake.New(halfake.Config{}), inst)
	defer l.stop()
	n := 0
	for _, tdiv := range []float64{2e-6, 5e-6, 1e-6} {
		_ = inst.Change(func(s *instrument.State) error { s.TimeDivS = tdiv; return nil })
		want := inst.Snapshot().CaptureGen
		for end := time.Now().Add(5 * time.Second); ; n++ {
			if time.Now().After(end) {
				t.Fatalf("no capture at %g s/div", tdiv)
			}
			f := l.waitFor(t, n+1)[n]
			if at := f.WinPoints > 0 && f.CaptureGen == want; at {
				if d := f.Snapshot.TdivS; d != 0 && d != tdiv {
					t.Fatalf("generation %d at %g s/div, want %g", want, d, tdiv)
				}
				break
			}
			if f.CaptureGen == 0 || f.CaptureGen > want {
				t.Fatalf("frame of generation %d, wanted %d", f.CaptureGen, want)
			}
		}
	}
}
