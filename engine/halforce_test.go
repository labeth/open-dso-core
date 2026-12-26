// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"context"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// FORCE pressed while a triggered record fills is taken with that record, which
// stays the trigger's; one whose trigger does not stand is shown for the press.
// TRLC-LINKS: REQ-DSO-011
func TestForceLeavesATriggeredRecordTriggered(t *testing.T) {
	for _, level := range []float64{0, 3} { // the square crosses 0 V, never 3 V
		b := coarseBoard{halfake.New(halfake.Config{})}
		inst := instrument.New(edgeState(hal.NormalSweep, level), nil)
		_, c := NewHALLoop(HALConfig{Board: b, Instrument: inst})
		ctx := context.Background()
		cp, ok := c.Plan(ctx)
		if !ok || b.Acquirer().Arm() != nil {
			t.Fatal("no capture armed")
		}
		st, err := b.Acquirer().Wait(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		_ = inst.Force()
		now := time.Now()
		f, v, ok := c.Frame(ctx, cp, Armed{ArmAt: now, ArmedAt: now, Status: st})
		if !ok || inst.ForcePending() {
			t.Fatalf("level %g V: frame %v, the press pending %v", level, ok, inst.ForcePending())
		}
		if stands := level == 0; v.Qualified != stands || f.Status.Triggered != stands || v.UserForced == stands {
			t.Errorf("level %g V: qualified %v, triggered %v, forced by the user %v", level, v.Qualified, f.Status.Triggered, v.UserForced)
		}
	}
}
