// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The tests run on a clock of their own (synctest), which stands while anything is
// under way: a slow machine changes nothing. They act between two looks.

// noticeOf is the notice on the screen.
// TRLC-LINKS: REQ-DSO-1101
func noticeOf(c *Controller) string { return c.snap().ui.notice }

// watched runs the watch on c's locks half a look before now's next one, and returns
// the faults it hears of and how to end it.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func watched(c *Controller) (faults *atomic.Uint64, end func()) {
	faults = new(atomic.Uint64)
	faults.Store(3) // before the watch began
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { defer close(done); c.watchLocks(stop, faults.Load) }()
	time.Sleep(lockLook / 2)
	return faults, func() { close(stop); <-done }
}

// A lock that work holds long is no fault: how long it was held before a fault does
// not count, and the scope is not started again when one comes late in a long
// analysis. Nor is it for a fault that was over when the watch last found it free.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func TestALockHeldByLongWorkIsNoFault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newC(t)
		faults, end := watched(c)
		for _, l := range c.locks() {
			faults.Add(1) // kept, with nothing left held
			time.Sleep(2 * lockLook)
			l.Lock()
			time.Sleep(5 * lockMost * lockLook) // and no fault since
			faults.Add(1)
			time.Sleep((lockMost - 1) * lockLook)
			l.Unlock()
		}
		end()
		if c.Stuck() || !c.SettingsOwn() {
			t.Fatal("a lock that work holds long passes for a stuck panel")
		}
	})
}

// A lock that every look finds held, but by another each time, is let go: a busy lock
// is no fault, to the watch and to Fault.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-294
func TestABusyLockIsNoFault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newC(t)
		faults, end := watched(c)
		c.amu.Lock()
		faults.Add(1)
		c.Fault()
		for range 3 * lockMost {
			time.Sleep(lockLook)
			c.amu.Unlock() // no look comes between the two
			c.amu.Lock()
		}
		c.amu.Unlock()
		end()
		if c.Stuck() {
			t.Fatal("a busy lock passes for a stuck panel")
		}
	})
}

// A harmless fault while work holds a lock long does not start the scope again, and
// Fault holds up nobody: it returns at once, and the screen says the fault once its
// lock is free.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135
func TestAFaultDuringLongWorkIsOnlySaid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newC(t)
		for i, l := range c.locks() {
			c.toast("", 0)
			l.Lock()
			from := time.Now()
			for range 3 { // one that comes again
				c.Fault()
			}
			if took := time.Since(from); took != 0 {
				t.Errorf("lock %d: Fault held its goroutine up for %v", i, took)
			}
			time.Sleep((lockMost - 1) * lockLook)
			l.Unlock()
			if n := noticeOf(c); n != "A fault in the scope's program ended this" {
				t.Errorf("lock %d: the screen says %q", i, n)
			}
			time.Sleep(3 * lockMost * lockLook)
			if c.Stuck() {
				t.Fatalf("lock %d: a fault beside long work passes for a stuck panel", i)
			}
		}
	})
}

// A lock that a fault left held is found, by the watch and by Fault without it, and so
// is one whose fault nobody hears of, later; neither sooner than the rule says. The
// scope can end then: its settings are not read again.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-293, REQ-DSO-294
func TestALockNobodyLetsGoOfIsFound(t *testing.T) {
	for _, tc := range []struct {
		name  string
		watch bool
		fault func(c *Controller, heard *atomic.Uint64)
		looks int
	}{
		{"heard of by the watch", true, func(_ *Controller, heard *atomic.Uint64) { heard.Add(1) }, lockMost},
		{"told to Fault alone", false, func(c *Controller, _ *atomic.Uint64) { c.Fault() }, lockMost},
		{"not heard of", true, func(*Controller, *atomic.Uint64) {}, lockEver},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, _, _ := newC(t)
				faults, end := new(atomic.Uint64), func() {}
				if tc.watch {
					faults, end = watched(c)
				}
				c.amu.Lock()
				tc.fault(c, faults)
				time.Sleep(time.Duration(tc.looks)*lockLook - lockLook/4)
				if c.Stuck() {
					t.Error("found too soon")
				}
				time.Sleep(lockLook)
				if !c.Stuck() || c.SettingsOwn() {
					t.Errorf("stuck %v, the settings can be read %v", c.Stuck(), c.SettingsOwn())
				}
				<-c.End() // with the lock held
				end()
				c.amu.Unlock()
			})
		})
	}
}

// The decode of a record is worked out before the analysis takes its lock: on a slow
// scope a long one's takes seconds, and the screen's readers and the watch on the
// locks wait for that lock.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-1101
func TestADecodeHoldsNoLock(t *testing.T) {
	c, _, _ := newC(t)
	c.decProto, c.ui.ws = framecalc.ProtoUART, wsview.Bus
	const n = 1 << 20
	codes := make([]uint8, n)
	for i := range codes {
		codes[i] = uint8(60 + 140*(i/5*7919>>3&1))
	}
	f := &sample.Frame{WinPoints: n, SampleS: 1e-8, AcqDecim: 1, Content: sample.RawFullRate, Seq: 1 << 40, Traces: []sample.Trace{{Codes8: codes, Valid: n}}}
	f.Snapshot.TdivS = n * 1e-9
	var held atomic.Bool
	defer func(was func(*sample.Frame, framecalc.DecodeParams, framecalc.Focus)) { decodeAhead = was }(decodeAhead)
	decodeAhead = func(f *sample.Frame, p framecalc.DecodeParams, at framecalc.Focus) {
		if c.amu.TryLock() {
			c.amu.Unlock()
		} else {
			held.Store(true)
		}
		res := framecalc.DecodeAt(f, p, at)
		f.Traces = []sample.Trace{{Codes8: make([]uint8, n), Valid: n}} // a second decode finds a line at rest
		if !res.OK {
			t.Error("the record holds no bus")
		}
	}
	c.OnFrame(f)
	if held.Load() || !c.ana.res.OK {
		t.Errorf("the lock is held %v, the analysis has the decode %v", held.Load(), c.ana.res.OK)
	}
}
