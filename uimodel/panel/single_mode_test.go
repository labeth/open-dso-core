// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import "testing"

// Run after a Single goes on in the trigger mode of before it, also one that a
// page or SCPI has set a moment ago.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-135
func TestRunAfterSingleKeepsAModeJustSet(t *testing.T) {
	for _, norm := range []bool{true, false} {
		c, eng, _ := newC(t)
		eng.SetNorm(!norm)
		c.resync()
		eng.SetNorm(norm) // from a page: the panel has not looked yet
		if err := c.setRun(2); err != nil {
			t.Fatal(err)
		}
		if err := c.setRun(0); err != nil {
			t.Fatal(err)
		}
		if got := eng.Snapshot().Norm; got != norm {
			t.Errorf("Normal %v before Single, %v after Run", norm, got)
		}
	}
}
