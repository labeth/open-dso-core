// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// A spectrum that moved to another channel when its own went off takes its own
// again: chosen at once after, the channel comes on.
// TRLC-LINKS: REQ-DSO-300
func TestASourceChosenRightAfterItMoved(t *testing.T) {
	c, _, _ := newC(t)
	c.sayReaders()
	c.showChan(0, false)
	c.sayReaders()
	if got := rowText(c, "view.fft_source"); got != "CH2" && got != "C2" {
		t.Fatalf("the spectrum is of %q", got)
	}
	c.mu.Lock()
	c.fftSrc = 0 // the row's own setter, before the panel looks again
	c.mu.Unlock()
	c.sayReaders()
	if on, _ := c.sampledNow(); !on[0] {
		t.Error("the spectrum's channel is off")
	}
}
