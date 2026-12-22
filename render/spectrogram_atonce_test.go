// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"sync"
	"testing"
)

// A screen grab blits the waterfall while the display pushes rows and
// clears it: under the race detector, no row is read while it is painted.
// TRLC-LINKS: REQ-DSO-068
func TestSpectrogramPushBesideAGrab(t *testing.T) {
	sg := NewSpectrogram()
	a, b := sgSine(4096, 25e6, 2e-9), sgSine(16384, 60e6, 2e-9)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			sf := NewImage565(m800)
			for range 20 {
				drawSpectrogramMark(sf, fullPlot, sg, false, nil)
			}
		})
	}
	for i := range 40 {
		sg.Push(a, 0, 0.5/2e-9)
		sg.Push(b, 1, 0.5/2e-9)
		if i%16 == 15 {
			sg.Clear()
		}
	}
	wg.Wait()
	if sg.rows == 0 {
		t.Fatal("no rows pushed")
	}
}
