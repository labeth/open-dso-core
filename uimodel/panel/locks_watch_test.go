// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"sync/atomic"
	"testing"
	"time"
)

// Looks a stepped watch waits through after a fault, and with none heard of.
const (
	stepMost = 10
	stepEver = 100
)

// steppedWatch is the watch on a panel's locks that looks when the test says so: no
// clock runs in it, so a slow machine changes nothing.
type steppedWatch struct {
	look   chan time.Time
	got    chan int // how many locks the look under way has had
	done   chan struct{}
	stop   chan struct{}
	faults atomic.Uint64
}

// stepWatch runs the watch on c's locks.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func stepWatch(c *Controller) *steppedWatch {
	s := &steppedWatch{look: make(chan time.Time), got: make(chan int, 8), done: make(chan struct{}), stop: make(chan struct{})}
	s.faults.Store(3) // before the watch began
	began := make(chan struct{}, 1)
	w := lockWatch{look: s.look, most: stepMost, ever: stepEver, got: func(n int) { s.got <- n }, heard: func() uint64 {
		defer func() {
			select {
			case began <- struct{}{}:
			default:
			}
		}()
		return s.faults.Load()
	}}
	go func() { defer close(s.done); c.watchLocks(s.stop, w) }()
	<-began // a fault from here on is a new one
	return s
}

// looks has the watch look up to n times, and returns how often it did before it
// found a lock that is never let go. A look may still be under way then: it can count
// a fault that comes right after.
func (s *steppedWatch) looks(n int) int {
	for i := range n {
		select {
		case s.look <- time.Time{}:
		case <-s.done:
			return i
		}
	}
	return n
}

// until waits until the look under way has had n locks.
func (s *steppedWatch) until(t *testing.T, n int) {
	t.Helper()
	for {
		select {
		case had := <-s.got:
			if had == n {
				return
			}
		case <-s.done:
			t.Fatal("a lock that is let go passes for a stuck panel")
		}
	}
}

// end ends the watch, and fails the test if it found a stuck panel.
func (s *steppedWatch) end(t *testing.T, c *Controller) {
	t.Helper()
	close(s.stop)
	<-s.done
	if c.Stuck() || !c.SettingsOwn() {
		t.Fatal("a lock that work holds long passes for a stuck panel")
	}
}

// A lock that work holds long is no fault: how long it was held before a fault does
// not count, and the scope is not started again when one comes late in a long
// analysis. Nor is it for a fault that was over when the watch last got the locks.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func TestALockHeldByLongWorkIsNoFault(t *testing.T) {
	c, _, _ := newC(t)
	s := stepWatch(c)
	all := len(c.locks())
	for i, l := range c.locks() {
		s.faults.Add(1) // kept, with nothing left held
		s.looks(1)
		s.until(t, all)
		l.Lock()
		s.looks(1)
		if i > 0 {
			s.until(t, i) // it waits for l now
		}
		s.looks(5 * stepMost) // far past most, and no fault since
		s.faults.Add(1)
		s.looks(stepMost - 2)
		l.Unlock()
		s.until(t, all)
	}
	s.end(t, c)
}

// The waits for two locks are not one: each is let go in time after a fault, both
// together take longer.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func TestLocksHeldOneAfterTheOtherAreNoFault(t *testing.T) {
	c, _, _ := newC(t)
	s := stepWatch(c)
	locks := c.locks()
	for _, l := range locks {
		l.Lock()
	}
	s.faults.Add(1)
	s.looks(1)
	for i, l := range locks {
		s.looks(stepMost - 2)
		l.Unlock()
		s.until(t, i+1)
	}
	s.end(t, c)
}

// A lock that a fault left held is found, and so is one whose fault nobody hears of,
// later; neither sooner than the rule says. The scope can end then: its settings are
// not read again.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-293, REQ-DSO-294
func TestALockNobodyLetsGoOfIsFound(t *testing.T) {
	for _, tc := range []struct {
		name  string
		n     uint64 // the faults heard of
		looks int
	}{{"heard of", 1, stepMost}, {"not heard of", 0, stepEver}} {
		t.Run(tc.name, func(t *testing.T) {
			c, _, _ := newC(t)
			c.amu.Lock()
			s := stepWatch(c)
			s.faults.Add(tc.n)
			if n := s.looks(2 * stepEver); n != 1+tc.looks { // the first begins to wait
				t.Errorf("found after %d looks, not %d", n, 1+tc.looks)
			}
			if !c.Stuck() || c.SettingsOwn() {
				t.Errorf("stuck %v, the settings can be read %v", c.Stuck(), c.SettingsOwn())
			}
			<-c.End() // with the lock held
			c.amu.Unlock()
		})
	}
}
