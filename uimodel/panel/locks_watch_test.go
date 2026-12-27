// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"sync/atomic"
	"testing"
	"time"
)

// watchFor runs the watch on c's locks, and returns how to end it.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func watchFor(c *Controller, w lockWatch) (done chan struct{}, end func()) {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { defer close(done); c.watchLocks(stop, w) }()
	return done, func() { close(stop); <-done }
}

// A lock that work holds long is no fault, however long lockMost is past: the scope is
// not started again under a long analysis. Nor is it for a fault that was over
// when the watch last got the locks.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func TestALockHeldByLongWorkIsNoFault(t *testing.T) {
	c, _, _ := newC(t)
	var faults, asked, freed atomic.Uint64
	faults.Store(3) // before the watch began
	w := lockWatch{look: time.Millisecond, most: time.Millisecond, ever: time.Hour}
	w.heard = func() uint64 { asked.Add(1); return faults.Load() }
	w.free = func() { freed.Add(1) }
	_, end := watchFor(c, w)
	more := func(n *atomic.Uint64, by uint64) {
		for to := n.Load() + by; n.Load() < to && !c.Stuck(); { // a stuck panel ends the watch
			time.Sleep(time.Millisecond)
		}
	}
	for _, l := range c.locks() {
		faults.Add(1)   // kept, with nothing left held
		more(&freed, 2) // the second look began after it
		l.Lock()
		more(&asked, 20) // one at the look, the others past most
		l.Unlock()
	}
	end()
	if c.Stuck() || !c.SettingsOwn() {
		t.Fatal("a lock that work holds long passes for a stuck panel")
	}
}

// A lock that a fault left held is found, and so is one whose fault nobody hears of,
// later. The scope can end then: its settings are not read again.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-293, REQ-DSO-294
func TestALockNobodyLetsGoOfIsFound(t *testing.T) {
	for _, tc := range []struct {
		name string
		n    uint64 // the faults heard of
		ever time.Duration
	}{{"heard of", 1, time.Hour}, {"not heard of", 0, 20 * time.Millisecond}} {
		c, _, _ := newC(t)
		var faults, asked atomic.Uint64
		c.amu.Lock()
		done, _ := watchFor(c, lockWatch{look: time.Millisecond, most: 5 * time.Millisecond, ever: tc.ever, heard: func() uint64 {
			defer asked.Add(1)
			return faults.Load()
		}})
		for asked.Load() == 0 { // the watch counts from here
			time.Sleep(time.Millisecond)
		}
		faults.Add(tc.n)
		<-done // it found the lock, and looks no more
		if !c.Stuck() || c.SettingsOwn() {
			t.Errorf("a fault %s: stuck %v, the settings can be read %v", tc.name, c.Stuck(), c.SettingsOwn())
		}
		<-c.End() // with the lock held
		c.amu.Unlock()
	}
}
