// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/instrument"
)

// A fault in what a key or a remote asks costs that alone: the panel says so and
// takes the next one. One that leaves the panel locked is told as stuck, for the
// scope to be started again; neither ends the program.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func TestAFaultInAKeyLeavesThePanel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, eng, _ := newC(t)
		stop, done := make(chan struct{}), make(chan struct{})
		go func() { defer close(done); c.Run(stop, nil) }()
		synctest.Wait()
		c.inject <- func() { panic("a fault in a key") }
		time.Sleep(time.Second)
		if n := c.snap().ui.notice; !strings.HasPrefix(n, "A fault in the scope's program") {
			t.Errorf("the screen says %q", n)
		}
		was := eng.Snapshot().Running
		if !c.InjectButtonWait(KeyRunStop, time.Second) || eng.Snapshot().Running == was {
			t.Error("the next key does nothing")
		}
		if c.Stuck() {
			t.Error("stuck")
		}
		c.inject <- func() { c.amu.Lock(); panic("a fault with a lock held") }
		time.Sleep((lockMost + 1) * lockLook)
		if !c.Stuck() {
			t.Error("a panel left locked is not told")
		}
		c.amu.Unlock()
		eng.set(func(st *instrument.Stats) { st.Running = true })
		close(stop)
		<-done
		<-c.End()
	})
}
