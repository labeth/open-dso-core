// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
)

// The display limits the timebase on a trigger whose image records raw samples
// only, while the knob turns it: under the race detector neither reads the
// other's half-way.
// TRLC-LINKS: REQ-DSO-212
func TestTheTimebaseUnderTheKnobAndTheDisplay(t *testing.T) {
	c, _, _ := newC(t)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 200 {
			c.noteTdivCap(&sv{st: instrument.Stats{TdivMaxS: 1e-6}})
		}
	})
	for i := range 200 {
		if err := c.stepTdiv(1 - 2*(i%2)); err != nil {
			t.Error(err)
			break
		}
	}
	wg.Wait()
}
