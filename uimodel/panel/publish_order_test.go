// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// heldEng holds the first reader of its state just after the state was read.
type heldEng struct {
	*fakeEng
	first atomic.Bool
	in    chan struct{}
	letGo chan struct{}
}

// TRLC-LINKS: REQ-DSO-211
func (e *heldEng) MemDepth() int {
	if e.first.CompareAndSwap(true, false) {
		close(e.in)
		<-e.letGo
	}
	return 0
}

// Of two that publish the panel's status at once, a page that asks and a key,
// the one that read it last has the last word.
// TRLC-LINKS: REQ-DSO-211
func TestTheNewestStatusIsPublishedLast(t *testing.T) {
	e := &heldEng{fakeEng: newEng(), in: make(chan struct{}), letGo: make(chan struct{})}
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	c.publish()
	e.first.Store(true)
	var wg sync.WaitGroup
	wg.Go(c.publish) // a page asks: it has read a running scope
	<-e.in
	e.SetRunning(false)
	key := make(chan struct{})
	wg.Go(func() { c.publish(); close(key) })
	select {
	case <-key:
	case <-time.After(300 * time.Millisecond): // it waits for the first
	}
	close(e.letGo)
	wg.Wait()
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if c.remote.status.Lamps&ledStop == 0 {
		t.Errorf("the scope is stopped, the newest status shows the lamps %v", c.remote.status.LampsLit)
	}
}
