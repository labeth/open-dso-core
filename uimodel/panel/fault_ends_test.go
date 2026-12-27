// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/superres"
)

// faultyFPGA is an engine whose FPGA session fails in the program.
type faultyFPGA struct{ *fakeEng }

// TRLC-LINKS: REQ-DSO-141
func (faultyFPGA) FPGAStack(context.Context, superres.StackRequest) (superres.StackResult, error) {
	panic("a fault in the session")
}

// faultyBoot fails in the program, once.
type faultyBoot struct {
	fakeBoot
	failed bool
}

// TRLC-LINKS: REQ-DSO-297
func (b *faultyBoot) Set(target, why string) error {
	if !b.failed {
		b.failed = true
		panic("a fault in the boot target")
	}
	return b.fakeBoot.Set(target, why)
}

// faultySlots fail in the program.
type faultySlots struct{ memSlots }

// TRLC-LINKS: REQ-DSO-136
func (*faultySlots) SaveSetup(int) error { panic("a fault in the store") }

// What a fault ends beside the panel has ended: it does not stand as under way,
// which would refuse the next one until the scope is started again.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-136, REQ-DSO-139, REQ-DSO-140, REQ-DSO-141, REQ-DSO-297
func TestAFaultLeavesNothingUnderWay(t *testing.T) {
	slots := &faultySlots{memSlots{saved: map[int]bool{}}}
	boot := &faultyBoot{fakeBoot: fakeBoot{next: hal.BootOpen}}
	for _, x := range []struct {
		name    string
		begin   func(c *Controller, fail *atomic.Bool)
		running func(*Controller) bool
	}{
		{"a mask", func(c *Controller, fail *atomic.Bool) { c.maskBuildStart(); fail.Store(true) }, func(c *Controller) bool { return c.maskBuilding }},
		{"a stack's seed", func(c *Controller, fail *atomic.Bool) { fail.Store(true); c.srKick() }, func(c *Controller) bool { return c.srSeeding || c.srSeederOn }},
		{"a stack", func(c *Controller, fail *atomic.Bool) {
			st, stop := superres.New(16, 4), make(chan struct{})
			c.mu.Lock()
			c.srActive, c.srStack, c.srStop = true, st, stop
			c.mu.Unlock()
			fail.Store(true)
			c.job(func() { c.srLoop(stop, st, srSpan{}, 0, [2]int{0, 1}) })
		}, func(c *Controller) bool { return c.srActive || c.srStop != nil }},
		{"the FPGA's stack", func(c *Controller, _ *atomic.Bool) { _ = c.srFPGARun() }, func(c *Controller) bool { return c.srActive || c.srFPGABusy || c.srFPGACancel != nil }},
		{"a setup's saving", func(c *Controller, _ *atomic.Bool) { c.SetSetupMemory(slots); _ = c.saveSlot(3) }, func(c *Controller) bool { return c.setupSaving != 0 }},
		{"the next boot's writing", func(c *Controller, _ *atomic.Bool) {
			c.SetBootTarget(boot)
			_ = bootRow().set(c, bootVendor)
		}, func(c *Controller) bool { return c.bootWriting || c.bootWant != "" }},
	} {
		t.Run(x.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, base, fe := newC(t)
				c := newCtl(faultyFPGA{base}, fe, testTdivs, 500e-6, t.Logf)
				f := smallFrame()
				var fail atomic.Bool
				c.SetFrameSource(func(fn func(*sample.Frame)) {
					if fail.Load() {
						panic("a fault in the frames")
					}
					fn(f)
				})
				c.looping.Store(true)
				x.begin(c, &fail)
				time.Sleep(10 * time.Second)
				c.mu.Lock()
				if x.running(c) {
					t.Errorf("it is still under way: mask %q, stack %q", c.maskMsg, c.srStatus)
				}
				c.mu.Unlock()
				c.looping.Store(false)
				<-c.End()
			})
		})
	}
}

// A setup whose saving a fault ended is told as not saved.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-1101
func TestAFaultInASaveIsNoSavedSetup(t *testing.T) {
	c, _, _ := newC(t)
	c.SetSetupMemory(&faultySlots{memSlots{saved: map[int]bool{}}})
	if err := c.saveSlot(3); err == nil || !strings.Contains(err.Error(), "not saved") {
		t.Errorf("the save says %v", err)
	}
}

// A fault in a remote's action ends that action, which is answered at once, and the
// scope's own keys stay its own: they are not taken for a remote's from then on.
// TRLC-LINKS: REQ-DSO-1101, REQ-DSO-135, REQ-DSO-212
func TestAFaultInARemotesActionIsNotForGood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _, _ := newC(t)
		c.SetSetupMemory(&faultyRecall{memSlots{saved: map[int]bool{2: true}}})
		stop, done := make(chan struct{}), make(chan struct{})
		go func() { defer close(done); c.Run(stop, nil) }()
		synctest.Wait()
		at := time.Now()
		if err := c.SharedSetups().RecallSetup(2); err == nil || time.Since(at) > time.Second {
			t.Errorf("the recall says %v after %v", err, time.Since(at))
		}
		c.inject <- func() { _ = c.runApart(func(*Controller) error { panic("a fault in an action") }) }
		time.Sleep(time.Second)
		c.mu.Lock()
		if c.apiDepth != 0 || c.autoFor != 0 {
			t.Errorf("%d actions of a remote are under way, AUTO for %d", c.apiDepth, c.autoFor)
		}
		c.mu.Unlock()
		close(stop)
		<-done
		<-c.End()
	})
}

// faultyRecall fails as a setup is recalled.
type faultyRecall struct{ memSlots }

// TRLC-LINKS: REQ-DSO-136
func (*faultyRecall) RecallSetup(int) error { panic("a fault in the recall") }

// A save that the scope's end refuses is told as not saved.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-135
func TestASaveAtTheEndIsTold(t *testing.T) {
	c, _, _ := newC(t)
	c.SetSetupMemory(&memSlots{saved: map[int]bool{}})
	<-c.End()
	c.looping.Store(true)
	var told error
	if err := c.saveSlotThen(3, func(err error) { told = err }); err != nil || told == nil {
		t.Errorf("the save says %v, and how it ended %v", err, told)
	}
}
