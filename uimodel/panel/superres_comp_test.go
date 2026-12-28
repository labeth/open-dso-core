// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/superres"
)

// Native review must show the accumulated mean without implicit deconvolution.
// Bandwidth compensation is an explicit browser option, not a default filter.
// TRLC-LINKS: REQ-DSO-140
func TestNativeStackReviewPreservesAccumulatedMean(t *testing.T) {
	c, _, _ := newC(t)
	st := superres.New(32, 8)
	st.SampleS = 2e-9
	sig := make([]uint8, 32)
	for i := range sig {
		sig[i] = uint8(60 + i*4)
	}
	for i := range 20 {
		st.Feed(sig, sig, 16+float64(i)*.02)
	}
	want := st.Result(false, 1)
	c.srStack, c.srActive = st, true
	c.srReachReview(st, "done")
	if len(want.Mean) == 0 || !reflect.DeepEqual(c.srMean, want.Mean) || !reflect.DeepEqual(c.srMean2, want.Mean2) {
		t.Fatal("native review altered accumulated means")
	}
}

// TRLC-LINKS: REQ-DSO-140
func TestCancelledOrReplacedStackCannotRestoreReview(t *testing.T) {
	c, _, _ := newC(t)
	old := superres.New(32, 8)
	c.srStack, c.srActive, c.srStop = old, true, make(chan struct{})
	c.srCancel("cancelled")
	c.srReachReview(old, "late result")
	if c.srFocus != 0 || c.srStatus != "cancelled" {
		t.Fatal("cancelled stack restored review")
	}
	c.srStack, c.srActive, c.srFocus = superres.New(32, 8), true, 1
	c.srReachReview(old, "old stack result")
	if c.srFocus != 1 || c.srStatus != "cancelled" {
		t.Fatal("old stack overwrote replacement")
	}
}

// Cancelling super-resolution (Super-res Off or Default Setup) drops the stack
// and its review, progress and gate state so no old numbers remain in the ACQ
// sheet or status and no stack memory stays held; Super-res Off keeps the user's
// channel, grid and stop settings.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-136
func TestSuperresCancelDropsStackAndStatus(t *testing.T) {
	c, _, _ := newC(t)
	const n = 64
	st := superres.New(n, 8)
	st.SampleS = 2e-9
	base := make([]uint8, n)
	for i := range base {
		base[i] = 60
		if i >= n/2 {
			base[i] = 190
		}
	}
	if !st.SeedRefGate(base, base, float64(n/2), 8, 56) {
		t.Fatal("SeedRefGate failed")
	}
	noisy := make([]uint8, n)
	for i := range 20 {
		for j := range noisy {
			noisy[j] = uint8(int(base[j]) + (i*7+j*3)%5 - 2)
		}
		st.Feed(noisy, noisy, float64(n/2))
	}
	st.Rejected = 3
	seed := func(manLo, manHi int) {
		c.mu.Lock()
		c.srCh, c.srK, c.srStopMode, c.srStopVal = 1, 16, 1, 500
		c.srStack, c.srActive = st, true
		c.srSpan, c.srCols = srSpan{from: 2, n: n, lo: 8, hi: 56, period: 16}, n+4
		c.srWinLo, c.srWinHi, c.srPeriod = 8, 56, 16
		c.srManLo, c.srManHi = manLo, manHi
		c.srTaken = [2]sample.Trace{{Ch: 1, Scale: sample.Scale{PerCode: 0.5}}, {Ch: 0, Scale: sample.Scale{PerCode: 1}}}
		c.srT0, c.srResetReq = time.Now(), true
		c.mu.Unlock()
		c.srReachReview(st, "done: 20 stacked")
	}

	// Super-res Off drops a stack with a manual gate, keeps user settings
	seed(12, 48)
	if active, review, bits, frames, rej, status := c.SuperresStatus(); !active || !review || bits <= 0 || frames == 0 || rej != 3 || status != "done: 20 stacked" {
		t.Fatalf("before Off: active=%v review=%v bits=%g frames=%d rej=%d status=%q", active, review, bits, frames, rej, status)
	}
	if lo, hi := rowText(c, "acq.sr_gate_start"), rowText(c, "acq.sr_gate_end"); lo != "12" || hi != "48" {
		t.Fatalf("gate before Off: %q..%q", lo, hi)
	}
	if res := c.SheetSet("acq.superres", nil, "Off"); !res.OK {
		t.Fatalf("Super-res Off: %+v", res)
	}
	if active, review, bits, frames, rej, status := c.SuperresStatus(); active || review || bits != 0 || frames != 0 || rej != 0 || status != "cancelled" {
		t.Fatalf("after Off: active=%v review=%v bits=%g frames=%d rej=%d status=%q", active, review, bits, frames, rej, status)
	}
	if lo, hi := rowText(c, "acq.sr_gate_start"), rowText(c, "acq.sr_gate_end"); lo != "0" || hi != "0" {
		t.Fatalf("gate after Off: %q..%q, want 0..0", lo, hi)
	}
	if sv := c.SuperresView(); sv.Active || sv.Focus != 0 || sv.Bits != 0 || sv.Mean != nil || sv.Mean2 != nil || sv.GateLo != 0 || sv.GateHi != 0 || sv.N != 0 || sv.WinLo != 0 || sv.WinHi != 0 || sv.Period != 0 {
		t.Fatalf("view after Off: %+v", sv)
	}
	c.mu.Lock()
	if c.srStack != nil || c.srMean != nil || c.srMean2 != nil || !reflect.DeepEqual(c.srTaken, [2]sample.Trace{}) ||
		c.srSpan != (srSpan{}) || c.srCols != 0 || c.srWinLo != 0 || c.srWinHi != 0 || c.srPeriod != 0 ||
		c.srResetReq || !c.srT0.IsZero() || c.srManLo != -1 || c.srManHi != -1 {
		c.mu.Unlock()
		t.Fatal("Off left stale stack state on controller")
	}
	if c.srCh != 1 || c.srK != 16 || c.srStopMode != 1 || c.srStopVal != 500 {
		c.mu.Unlock()
		t.Fatal("Off wiped super-res configuration")
	}
	c.mu.Unlock()

	// Default Setup drops a stack with an auto gate and clears the status line too
	seed(-1, -1)
	if lo, hi := rowText(c, "acq.sr_gate_start"), rowText(c, "acq.sr_gate_end"); lo != "10" || hi != "58" {
		t.Fatalf("auto gate before Default Setup: %q..%q", lo, hi)
	}
	c.DefaultSetup()
	if active, review, bits, frames, rej, status := c.SuperresStatus(); active || review || bits != 0 || frames != 0 || rej != 0 || status != "" {
		t.Fatalf("after Default Setup: active=%v review=%v bits=%g frames=%d rej=%d status=%q", active, review, bits, frames, rej, status)
	}
	if lo, hi := rowText(c, "acq.sr_gate_start"), rowText(c, "acq.sr_gate_end"); lo != "0" || hi != "0" {
		t.Fatalf("gate after Default Setup: %q..%q, want 0..0", lo, hi)
	}
	c.mu.Lock()
	held := c.srStack != nil || c.srMean != nil || c.srMean2 != nil
	c.mu.Unlock()
	if held {
		t.Fatal("Default Setup left stack memory held")
	}
}

// TRLC-LINKS: REQ-DSO-141
func TestSoftwareReviewCannotOverwriteFPGAProgress(t *testing.T) {
	c, _, _ := newC(t)
	st := superres.New(32, 8)
	c.srStack, c.srActive, c.srFPGABusy = st, true, true
	c.srStatus = "FPGA: stacking 20 records..."
	c.srReachReview(st, "stale software result")
	if c.srStatus != "FPGA: stacking 20 records..." || c.srFocus != 0 {
		t.Fatalf("FPGA progress overwritten: %s", c.srStatus)
	}
}

// TRLC-LINKS: REQ-DSO-140
func TestNativeStackRefusesPeakEnvelopeSeed(t *testing.T) {
	synctest.Test(t, testNativeStackRefusesPeakEnvelopeSeed)
}

// testNativeStackRefusesPeakEnvelopeSeed is TestNativeStackRefusesPeakEnvelopeSeed in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-140
func testNativeStackRefusesPeakEnvelopeSeed(t *testing.T) {
	c, _, _ := newC(t)
	c.frameFn = func(fn func(*sample.Frame)) {
		fn(&sample.Frame{Content: sample.PeakPairs, Traces: []sample.Trace{{Codes8: []uint8{50, 200, 50, 200, 50, 200, 50, 200}, Valid: 8}, {Ch: 1, Valid: 8}}})
	}
	if c.srSeedAndStart() || c.srActive || c.srStack != nil {
		t.Fatal("min/max envelope became a chronological stack reference")
	}
}
