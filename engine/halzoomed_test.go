// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// zoomedBoard is the fake whose finest steps are a coarser range drawn larger.
type zoomedBoard struct{ *halfake.Board }

func (b zoomedBoard) FrontEnd() hal.FrontEnd { return zoomedFE{b.Board.FrontEnd()} }

type zoomedFE struct{ hal.FrontEnd }

func (zoomedFE) Ladder(int) []hal.Step {
	return []hal.Step{{VoltsDiv: .002, Zoom: 5}, {VoltsDiv: .005, Zoom: 2}, {VoltsDiv: .01, Zoom: 1}, {VoltsDiv: .02, Zoom: 1}}
}

// On a V/div step that is a display zoom, the volts of a zone, of a roll's and
// the sound's codes and of the frequency response's gain are of the range the
// converter runs: the picture is larger, the signal is not.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-015
func TestZoomedStepsAreOfTheirRange(t *testing.T) {
	for _, tc := range []struct{ vdiv, runs float64 }{{.002, .01}, {.005, .01}, {.01, .01}, {.02, .02}} {
		s := loopState(hal.Auto)
		s.Channels[0].VoltsDiv, s.Channels[0].OffsetV = tc.vdiv, 0
		s.Zones = []instrument.Zone{{Ch: 0, CodeLo: instrument.ZoneCodeMid + 10, CodeHi: instrument.ZoneCodeMid + 20}}
		_, c := NewHALLoop(HALConfig{Board: zoomedBoard{halfake.New(halfake.Config{})}, Instrument: instrument.New(s, nil)})
		c.cur = s
		near := func(what string, got, want float64) {
			t.Helper()
			if math.Abs(got-want) > 1e-9 {
				t.Errorf("%g mV/div: %s %g V, want %g", tc.vdiv*1e3, what, got, want)
			}
		}
		near("the response's range", c.voltsDiv(0), tc.runs)
		z := c.zonesOf(s)
		near("a zone's low end", z[0].Low, tc.runs*10/25)
		near("a zone's high end", z[0].High, tc.runs*20/25)
		near("the state's own V/div after it", s.Channels[0].VoltsDiv, tc.vdiv)
		f := &sample.Frame{Traces: []sample.Trace{{Ch: 0, Format: sample.Format8, CodesPerDiv: 25}}}
		c.snd.last = f
		sc, _ := c.rollScale(0, sample.Format8)
		near("a roll's code", sc.PerCode, tc.runs/25)
	}
}
