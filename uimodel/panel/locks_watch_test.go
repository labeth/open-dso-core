// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"
	"time"
)

// A lock of the panel's that a page's request left held is found, and the scope can
// end: its settings are then not read again.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-293, REQ-DSO-294
func TestALockNobodyLetsGoOfIsFound(t *testing.T) {
	c, _, _ := newC(t)
	stop, done := make(chan struct{}), make(chan struct{})
	most := time.Hour
	watch := func() { defer close(done); c.watchLocks(stop, time.Millisecond, most) }
	go watch()
	c.mu.Lock() // busy, which is no fault
	time.Sleep(20 * time.Millisecond)
	c.mu.Unlock()
	close(stop)
	<-done
	if c.Stuck() || !c.SettingsOwn() {
		t.Fatal("a lock that is let go passes for a stuck panel")
	}
	stop, done, most = make(chan struct{}), make(chan struct{}), 20*time.Millisecond
	c.mu.Lock()
	go watch()
	<-done // it found the lock, and looks no more
	if !c.Stuck() || c.SettingsOwn() {
		t.Errorf("stuck %v, the settings can be read %v", c.Stuck(), c.SettingsOwn())
	}
	<-c.End() // with the lock held
	c.mu.Unlock()
}
