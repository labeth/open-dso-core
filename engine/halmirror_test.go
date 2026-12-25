// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
)

// A pulse, slope or video trigger at shares of the swing is placed where the
// inverted trace has them: a quarter up the screen is three quarters up the
// record. The level it says is the screen's.
// TRLC-LINKS: REQ-DSO-011
func TestSharesOfAnInvertedSwing(t *testing.T) {
	var mu sync.Mutex
	var specs []hal.TriggerSpec
	b := recBoard{halfake.New(halfake.Config{}), &mu, &specs}
	s := loopState(hal.NormalSweep)
	s.Trigger.Fill(2)
	s.Qual = instrument.TrigQual{PulseLvl: .25, PulseMinNs: 100, PulseMaxNs: 1000, SlopeLo: .25, SlopeHi: .5, SlopeMinNs: 100, SlopeMaxNs: 1000, VideoNeg: true}
	s.Mirrored[0] = true
	inst := instrument.New(s, nil)
	_, c := NewHALLoop(HALConfig{Board: b, Instrument: inst})
	c.ext[0] = extent{lo: 0, hi: 4, have: true, vdiv: 1} // the record's; 0 to -4 V on the screen
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: %g V, want %g", what, got, want)
		}
	}
	for _, typ := range []instrument.TrigType{instrument.TrigPulse, instrument.TrigSlope, instrument.TrigVideo} {
		s.Trigger.Type = typ
		specs = nil
		_ = c.programTrigger(s)
		if len(specs) == 0 {
			t.Fatalf("%v: nothing programmed", typ)
		}
		g := specs[0].Stages[0]
		if typ != instrument.TrigVideo && g.Levels.Slope != hal.Falling {
			t.Errorf("%v: rising on the screen is %v in the record", typ, g.Levels.Slope)
		}
		switch typ { //nolint:exhaustive // the three set in shares of the swing
		case instrument.TrigPulse:
			near("pulse", g.Levels.High, 3)
			if v, ok := inst.PlacedLevel(); ok {
				near("pulse, as said", v, -3)
			}
		case instrument.TrigSlope:
			near("slope's low", g.Levels.Low, 2)
			near("slope's high", g.Levels.High, 3)
		case instrument.TrigVideo:
			near("video", g.Levels.High, 2.8)
			if !g.Video.Positive {
				t.Error("video: negative sync on the screen is positive in the record")
			}
		}
	}
}
