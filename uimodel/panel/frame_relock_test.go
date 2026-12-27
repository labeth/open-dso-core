// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/sample"
)

// busyFrames lends f as the scope's fan-out does while the next snapshot
// waits to be published: under a read lock, with a writer that waits behind
// it. A reader that asks again under the lock waits for good.
type busyFrames struct {
	mu sync.RWMutex
	f  *sample.Frame
}

// TRLC-LINKS: REQ-DSO-020
func (b *busyFrames) WithFrame(fn func(*sample.Frame)) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	go func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		f := *b.f
		b.f = &f
	}()
	for b.mu.TryRLock() { // until the writer waits
		b.mu.RUnlock()
		runtime.Gosched()
	}
	fn(b.f)
}

// returns fails the test when fn does not come back: it waits for a lock that
// it holds itself.
// TRLC-LINKS: REQ-DSO-020
func returns(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("%s waits for good: it reads a frame under the frame source's lock", what)
	}
}

// COMPARE's master ends inside OnFrame, whose caller holds the frame source's
// lock: its mask is started without another look at the frame. It looked, and
// with a snapshot waiting to be published the display, the publisher and every
// reader of frames stood still for good.
// TRLC-LINKS: REQ-DSO-020, REQ-DSO-218
func TestAMasterEndsWhileASnapshotWaits(t *testing.T) {
	c, eng, _ := newC(t)
	eng.SetRunning(true)
	f := smallFrame()
	f.Seq = 7
	src := &busyFrames{f: f}
	c.SetFrameSource(src.WithFrame)
	eng.SetAcqMode(engine.AcqAverage)
	eng.SetAvgCount(1)
	c.mu.Lock()
	c.stack = &stackState{n: 1, src: 0, prevAvg: 16}
	c.mu.Unlock()
	returns(t, "a finished master", func() { src.WithFrame(c.OnFrame) })
	c.mu.Lock()
	master, building := c.ui.hasMaster, c.maskBuilding
	c.mu.Unlock()
	if !master || !building {
		t.Errorf("master %v, its mask building %v: want both", master, building)
	}
	c.clearMask()
	returns(t, "the mask's build", func() { <-c.End() })
}
