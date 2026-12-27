// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A page's knob event may carry any count. Each detent of the byte picker is a
// turn of a loop under the panel's lock, and a count of two milliards held the
// panel, the screen and the status for minutes; another knob's step overflowed
// 32 bits there and turned the other way.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-214
func TestAKnobsCountIsBounded(t *testing.T) {
	c, _, _ := newC(t)
	turn := func(name string, dir int) {
		t.Helper()
		if !c.InjectKnob(name, dir, math.MaxInt32) {
			t.Fatalf("%s: not taken", name)
		}
		(<-c.inject)()
	}
	c.mu.Lock()
	c.ui.wpick, c.ui.pick = true, pickState{toks: make([]wsview.PickTok, 40), start: 9}
	c.mu.Unlock()
	turn("adjust", -1)
	c.mu.Lock()
	at := c.ui.pick.start
	c.ui.wpick, c.ui.pick = false, pickState{}
	c.mu.Unlock()
	if at != 0 {
		t.Errorf("the picker stands at %d after a long turn back, want the first byte", at)
	}
	for _, x := range []struct {
		name string
		dir  int
		up   bool
	}{{"tdiv", 1, false}, {"tdiv", -1, true}} {
		before := c.tdivIdx
		turn(x.name, x.dir)
		if after := c.tdivIdx; after == before || (after > before) != x.up {
			t.Errorf("%s by %d: from step %d to %d", x.name, x.dir, before, after)
		}
	}
}
