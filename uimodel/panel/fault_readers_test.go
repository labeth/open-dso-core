// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"
)

// A fault as the readers and the channels are brought in step does not end that for
// good.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-1101
func TestAFaultInTheReadersIsNotForGood(t *testing.T) {
	c, _, _ := newC(t)
	eng := c.eng
	func() {
		defer func() {
			if recover() == nil {
				t.Error("no fault: it proves nothing")
			}
		}()
		c.eng = nil
		c.sayReaders()
	}()
	c.eng = eng
	if !c.settling.TryLock() {
		t.Error("the next change finds it under way")
	}
}
