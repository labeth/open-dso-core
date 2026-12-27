// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/superres"
)

// slowFPGA is a stacker whose sessions end some time after they are cancelled,
// as a board's does in the middle of a record.
type slowFPGA struct {
	*fpgaFakeEng
	sessions atomic.Int32
}

// TRLC-LINKS: REQ-DSO-141
func (f *slowFPGA) FPGAStack(ctx context.Context, req superres.StackRequest) (superres.StackResult, error) {
	n := f.sessions.Add(1)
	select {
	case <-ctx.Done():
		time.Sleep(time.Second)
		return superres.StackResult{}, ctx.Err()
	case <-time.After(time.Duration(n) * 3 * time.Second):
	}
	return f.fpgaFakeEng.FPGAStack(ctx, req)
}

// stackRig is a scope over slowFPGA that shows f, each time as a new capture.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func stackRig(t *testing.T, f *sample.Frame) (*Controller, *slowFPGA) {
	t.Helper()
	_, base, fe := newC(t)
	eng := &slowFPGA{fpgaFakeEng: &fpgaFakeEng{fakeEng: base, requests: make(chan superres.StackRequest, 8)}}
	c := newCtl(eng, fe, testTdivs, 500e-6, t.Logf)
	var seq atomic.Uint64
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		g := *f
		g.Seq = seq.Add(1)
		fn(&g)
	})
	return c, eng
}

// Stop on changed while super-resolution stacks: from the software's stack to the
// FPGA's and back, the stack starts over where it is stacked now, and so do a
// change of the grid and of the channel. It stacked on without an end.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func TestAStackFollowsWhereStopOnHasItStacked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, eng := stackRig(t, smallFrame())
		defer c.srCancel("")
		set(t, c, "acq.superres", "On")
		time.Sleep(time.Second)
		runs := func(n int32, what string) {
			t.Helper()
			time.Sleep(time.Minute)
			if got, v := eng.sessions.Load(), c.SuperresView(); got != n || v.Focus != 3 || !strings.HasPrefix(v.Status, "FPGA 20 rec") {
				t.Fatalf("%s: %d sessions, want %d; focus %d, %q", what, got, n, v.Focus, v.Status)
			}
		}
		set(t, c, "acq.sr_stop", "FPGA rec")
		runs(1, "Stop on FPGA rec")
		set(t, c, "acq.sr_grid", "x16")
		runs(2, "another grid")
		set(t, c, "acq.sr_channel", "C2")
		runs(3, "another channel")
		if err := c.srSetGate(true, 100); err == nil {
			t.Error("the FPGA's stack took a gate")
		}
		set(t, c, "acq.sr_stop", "Stacks")
		time.Sleep(time.Second)
		if v := c.SuperresView(); eng.sessions.Load() != 3 || !v.Active || strings.Contains(v.Status, "FPGA") || c.srStop == nil {
			t.Errorf("Stop on Stacks: %d sessions, %+v", eng.sessions.Load(), v)
		}
	})
}

// Super-resolution off and on again at once, in the middle of an FPGA session:
// another session runs, and the end of the first says nothing about it.
// TRLC-LINKS: REQ-DSO-141
func TestAnFPGASessionRunsRightAfterACancelledOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, eng := stackRig(t, smallFrame())
		set(t, c, "acq.sr_stop", "FPGA rec")
		set(t, c, "acq.superres", "On")
		time.Sleep(100 * time.Millisecond)
		set(t, c, "acq.superres", "Off")
		set(t, c, "acq.superres", "On")
		time.Sleep(2 * time.Second) // the first has ended, the second runs
		c.mu.Lock()
		busy, on := c.srFPGABusy, c.srActive
		c.mu.Unlock()
		if !busy || !on || eng.sessions.Load() != 2 {
			t.Errorf("busy %v, on %v, %d sessions", busy, on, eng.sessions.Load())
		}
		time.Sleep(time.Minute)
		if v := c.SuperresView(); v.Focus != 3 {
			t.Errorf("no review: %+v", v)
		}
	})
}

// A session begun while the software's stack is being seeded is not written
// over by it.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func TestASeedDoesNotWriteOverAnFPGASession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _ := stackRig(t, smallFrame())
		defer c.srCancel("")
		fast := c.frameFn
		var begun atomic.Bool
		c.frameFn = func(fn func(*sample.Frame)) {
			if !begun.Swap(true) {
				time.Sleep(time.Second) // the seed takes its time
			}
			fast(fn)
		}
		c.looping.Store(true)
		c.srKick()
		c.looping.Store(false)
		synctest.Wait()
		c.srStopMode, c.srStopVal = srStopFPGA, 20
		if err := c.srFPGARun(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second) // the seed has ended, the session runs
		c.mu.Lock()
		if c.srStop != nil || c.srStack != nil || !strings.HasPrefix(c.srStatus, "FPGA") {
			t.Errorf("the software stacks beside the session: %q", c.srStatus)
		}
		c.mu.Unlock()
		time.Sleep(time.Minute)
		if v := c.SuperresView(); v.Focus != 3 || !strings.HasPrefix(v.Status, "FPGA 20 rec") {
			t.Errorf("focus %d, %q", v.Focus, v.Status)
		}
	})
}

// A stopped scope is stopped again after a stack that could not begin.
// TRLC-LINKS: REQ-DSO-140
func TestAFailedStackLeavesTheScopeStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const n = 156378
		sig := make([]uint8, n)
		for i := range sig {
			sig[i] = aperiodic(i)
		}
		c, eng := stackRig(t, &sample.Frame{TriggerAt: 32, SampleS: 32e-9, Traces: []sample.Trace{{Codes8: sig, Valid: n}, {Ch: 1, Codes8: sig, Valid: n}}})
		eng.set(func(st *instrument.Stats) { st.Running = false })
		if err := c.srArm(); err == nil {
			t.Fatal("a window too deep was stacked")
		}
		if eng.Snapshot().Running {
			t.Error("the scope runs on")
		}
	})
}
