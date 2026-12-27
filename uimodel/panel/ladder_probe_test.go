// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// Every step of the V/div ladder is found again behind any probe: with some
// the V/div at the input is a rounding off the step it is, and one click of the
// knob went to the lowest range.
// TRLC-LINKS: REQ-DSO-212
func TestEveryLadderStepIsFoundBehindAnyProbe(t *testing.T) {
	fe := &fakeFE{idx: [2]int{8, 8}}
	c := newCtl(newEng(), fe, testTdivs, 500e-6, t.Logf)
	for probe := 1; probe <= 100; probe++ {
		c.fe.SetProbe(0, float64(probe))
		for i := range detents {
			fe.idx[0] = i
			if at := c.vpos(0); at != i {
				t.Fatalf("probe %dx, %g V/div at the input: step %d, want %d", probe, c.fe.VdivV(0), at, i)
			}
		}
	}
	l := c.ladder(0)
	for i, s := range l {
		if v := s.vdiv * 3 / 3 * (1 + 1e-15); ladderPos(l, v) != i {
			t.Errorf("%g V/div: step %d, want %d", v, ladderPos(l, v), i)
		}
	}
	if at := ladderPos(l, 0); at != 0 {
		t.Errorf("no V/div: step %d, want the first", at)
	}
}
