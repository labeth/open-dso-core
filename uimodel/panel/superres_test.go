// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/superres"
)

// An FPGA stack reviews at the session's timebase: one screen of samples with
// the stack's edge at the trigger position, not its 32 samples stretched
// across a 100 ns/div screen.
// TRLC-LINKS: REQ-DSO-141, REQ-DSO-021
func TestFPGAReviewSpanIsTrueTimebase(t *testing.T) {
	if gate, screen := fpgaReviewSpan(32, 16, 100e-9, 2e-9, 0.5); screen != 500 || gate != 250-16 {
		t.Fatalf("gate %d screen %d, want 500 samples with the edge (16 in) at 250", gate, screen)
	}
	if gate, screen := fpgaReviewSpan(32, 16, 10e-9, 2e-9, 0.2); screen != 50 || gate != 10-16 {
		t.Fatalf("10 ns/div at 20%%: gate %d screen %d", gate, screen)
	}
}

// leaseEng counts raw-frame leases.
type leaseEng struct {
	*fakeEng
	n atomic.Int32
}

// TRLC-LINKS: REQ-DSO-141, REQ-DSO-021
func (e *leaseEng) LeaseDecodeView(time.Duration) { e.n.Add(1) }

// A final stack (here: the timebase changed under it) stops leasing raw
// frames: a renewed lease holds the live view at 1 fps at 200 us/div for as
// long as super-res stays armed.
// TRLC-LINKS: REQ-DSO-140
func TestSuperresFinalStackReleasesRawLease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, base, fe := newC(t)
		eng := &leaseEng{fakeEng: base}
		c := newCtl(eng, fe, testTdivs, 500e-6, t.Logf)
		var seq uint64
		c.frameFn = func(fn func(*sample.Frame)) {
			seq++
			w := make([]uint8, 256)
			fn(&sample.Frame{SampleS: 2e-9, Seq: seq, Traces: []sample.Trace{{Codes8: w, Valid: len(w)}, {Ch: 1, Codes8: w, Valid: len(w)}}})
		}
		st := superres.New(16, 4)
		st.SampleS = 1e-9 // stacked at another timebase
		stop := make(chan struct{})
		c.mu.Lock()
		c.srActive, c.srStack, c.srStop = true, st, stop
		c.mu.Unlock()
		go c.srLoop(stop, st, srSpan{}, 0, [2]int{0, 1})
		defer close(stop)
		time.Sleep(150 * time.Millisecond)
		settled := eng.n.Load()
		time.Sleep(200 * time.Millisecond)
		if more := eng.n.Load() - settled; more > 0 {
			t.Fatalf("final stack renewed the raw lease %d more times", more)
		}
	})
}

// Raw SRAM frames keep their pitch at every timebase: a timebase change
// freezes the stack (and its lease) by TdivS.
// TRLC-LINKS: REQ-DSO-140
func TestSuperresTimebaseChangeFreezesStack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, base, fe := newC(t)
		eng := &leaseEng{fakeEng: base}
		c := newCtl(eng, fe, testTdivs, 500e-6, t.Logf)
		var seq uint64
		c.frameFn = func(fn func(*sample.Frame)) {
			seq++
			w := make([]uint8, 256)
			fn(&sample.Frame{SampleS: 2e-9, Seq: seq, Snapshot: sample.Settings{TdivS: 200e-6}, Traces: []sample.Trace{{Codes8: w, Valid: len(w)}, {Ch: 1, Codes8: w, Valid: len(w)}}})
		}
		st := superres.New(16, 4)
		st.SampleS = 2e-9 // same pitch: only the timebase moved
		stop := make(chan struct{})
		c.mu.Lock()
		c.srActive, c.srStack, c.srStop = true, st, stop
		c.mu.Unlock()
		go c.srLoop(stop, st, srSpan{}, 100e-9, [2]int{0, 1})
		defer close(stop)
		time.Sleep(150 * time.Millisecond)
		settled := eng.n.Load()
		time.Sleep(200 * time.Millisecond)
		c.mu.Lock()
		status := c.srStatus
		c.mu.Unlock()
		if more := eng.n.Load() - settled; more > 0 || !strings.Contains(status, "timebase changed") {
			t.Fatalf("status %q, %d more leases after the timebase changed", status, more)
		}
	})
}

// SINGLE then UTILITY: the stopped full record is far too deep to stack in
// software, so the arm resumes and seeds from a live raw frame instead of
// failing with "window too deep" on the SRAM band.
// TRLC-LINKS: REQ-DSO-140
func TestSuperresArmFromStoppedDeepRecord(t *testing.T) {
	c, eng, _ := newC(t)
	eng.SetRunning(false)
	wave := func(n int) []uint8 {
		w := make([]uint8, n)
		for i := range w {
			w[i] = 60
			if (i/64)%2 == 1 {
				w[i] = 190
			}
		}
		return w
	}
	deep, live := wave(1<<16), wave(1024)
	c.frameFn = func(fn func(*sample.Frame)) {
		if !eng.Snapshot().Running {
			fn(&sample.Frame{TriggerAt: 32768, SampleS: 2e-9, Seq: 1, Traces: []sample.Trace{{Codes8: deep, Valid: len(deep)}, {Ch: 1, Codes8: deep, Valid: len(deep)}}})
			return
		}
		fn(&sample.Frame{TriggerAt: 512, SampleS: 2e-9, Seq: 2, Traces: []sample.Trace{{Codes8: live, Valid: len(live)}, {Ch: 1, Codes8: live, Valid: len(live)}}})
	}
	if err := c.srArm(); err != nil {
		t.Fatal(err)
	}
	defer c.srCancel("")
	c.mu.Lock()
	active, status, n := c.srActive, c.srStatus, 0
	if c.srStack != nil {
		n = c.srStack.N
	}
	c.mu.Unlock()
	if !active || n != len(live) {
		t.Fatalf("arm from a stopped deep record: active=%v N=%d status %q", active, n, status)
	}
}

// With the panel loop running, Super-res seeds off it: On returns at once with
// the mode reading On, the stack lands when the seed is done, and Off while it
// seeds discards it (a seed on the panel loop holds every key 2-4 s, each gate
// edge's knob detent 1-2 s).
// TRLC-LINKS: REQ-DSO-140
func TestSuperresSeedsOffThePanelLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, eng, _ := newC(t)
		eng.SetRunning(true)
		fr := smallFrame()
		fr.SampleS = 1e-9
		hold := make(chan struct{})
		var calls atomic.Int32
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			if calls.Add(1) == 2 { // the seed's first look waits here
				<-hold
			}
			fn(fr)
		})
		c.looping.Store(true)
		defer c.looping.Store(false)
		idle := func() bool { c.mu.Lock(); defer c.mu.Unlock(); return !c.srSeederOn }
		wait := func(ok func() bool) {
			for deadline := time.Now().Add(3 * time.Second); !ok(); {
				if time.Now().After(deadline) {
					t.Fatal("the seeder did not finish")
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
		start := time.Now()
		if err := c.srArm(); err != nil || time.Since(start) > 200*time.Millisecond || rowText(c, "acq.superres") != "On" {
			t.Fatalf("On: %v after %v, the row %q", err, time.Since(start), rowText(c, "acq.superres"))
		}
		if s := c.SuperresView().Status; s != "finding the reference..." { // not the last session's status
			t.Fatalf("status while the seed runs: %q", s)
		}
		c.srCancel("cancelled") // Off while the seed waits
		close(hold)
		wait(idle)
		if c.SuperresView().Active || rowText(c, "acq.superres") != "Off" {
			t.Fatalf("a seed cancelled in flight armed super-res: active %v row %q", c.SuperresView().Active, rowText(c, "acq.superres"))
		}
		if err := c.srArm(); err != nil {
			t.Fatal(err)
		}
		defer c.srCancel("")
		wait(func() bool { return idle() && c.SuperresView().Active })
	})
}

// A Stop pressed while a seed runs off the panel goroutine stands (the seed's
// end must not resume RUN over it); with no press meanwhile it resumes.
// TRLC-LINKS: REQ-DSO-140
func TestSuperresSeedKeepsAStopPressedMeanwhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, press := range []bool{true, false} {
			c, eng, _ := newC(t)
			eng.SetRunning(true)
			fr := smallFrame()
			fr.SampleS = 1e-9
			hold := make(chan struct{})
			var calls atomic.Int32
			c.SetFrameSource(func(fn func(*sample.Frame)) {
				if calls.Add(1) == 2 { // the seed's first look waits here
					<-hold
				}
				fn(fr)
			})
			c.looping.Store(true)
			if err := c.srArm(); err != nil {
				t.Fatal(err)
			}
			if press {
				if err := c.setRun(1); err != nil { // Stop while the seed runs
					t.Fatal(err)
				}
			} else {
				eng.SetRunning(false) // stopped, but not by a press since On
			}
			close(hold)
			for deadline := time.Now().Add(3 * time.Second); !c.SuperresView().Active; {
				if time.Now().After(deadline) {
					t.Fatal("the seed did not finish")
				}
				time.Sleep(5 * time.Millisecond)
			}
			if running := eng.Snapshot().Running; running == press {
				t.Fatalf("Stop pressed meanwhile %v: running %v after the seed", press, running)
			}
			c.srCancel("")
			c.looping.Store(false)
		}
	})
}

// stackBinsEng is a scope whose profile bounds a stack's memory.
type stackBinsEng struct {
	*fakeEng
	bins int
}

// StackBins is the bound.
// TRLC-LINKS: REQ-DSO-140
func (e stackBinsEng) StackBins() int { return e.bins }

// A gate of more fine bins than the scope has memory for is refused, in words
// that say what fits; one that fits is stacked, with memory for the gate alone.
// TRLC-LINKS: REQ-DSO-140
func TestSuperresWithinTheScopesMemory(t *testing.T) {
	for _, fits := range []bool{false, true} {
		c, eng, _ := newC(t)
		eng.SetRunning(true)
		w := make([]uint8, 2048)
		for i := range w { // one slow step: no period to stack instead
			w[i] = uint8(min(60+max(0, i-900), 190))
		}
		f := &sample.Frame{TriggerAt: 1000, SampleS: 2e-9, Seq: 1, Traces: []sample.Trace{{Codes8: w, Valid: len(w)}, {Ch: 1, Codes8: w, Valid: len(w)}}}
		c.SetFrameSource(func(fn func(*sample.Frame)) { fn(f) })
		c.eng = stackBinsEng{fakeEng: eng, bins: 500 * c.srK}
		c.srManLo, c.srManHi = 700, 1400
		if fits {
			c.srManHi = 1150
		}
		lo, hi := c.srManLo, c.srManHi
		c.mu.Lock()
		c.srSeedGen++
		gen := c.srSeedGen
		c.mu.Unlock()
		if ok := c.srSeedAndStartGen(gen); ok != fits {
			t.Errorf("a gate of %d samples, 500 fit: stacked %v, %q", hi-lo, ok, c.srStatus)
		}
		if !fits && !strings.Contains(c.srStatus, "is too fine for this screen: x16 fits") {
			t.Errorf("refused with %q", c.srStatus)
		}
		if fits && c.srStack.Nbins != (hi-lo)*c.srK {
			t.Errorf("%d bins for a gate of %d samples at x%d", c.srStack.Nbins, hi-lo, c.srK)
		}
		c.srCancel("")
	}
}

// superresScene is a controller on a scope with memory for the fine bins of the
// SDS1000CML+, whose record of n samples shows screen of them, triggered at the
// middle, a sample or two about it from frame to frame.
// TRLC-LINKS: REQ-DSO-140
func superresScene(t *testing.T, n, screen int, tdivS float64, at func(i int) uint8) *Controller {
	t.Helper()
	c, eng, _ := newC(t)
	eng.SetRunning(true)
	c.eng = stackBinsEng{fakeEng: eng, bins: 163840}
	seq := uint64(0)
	c.SetFrameSource(func(fn func(*sample.Frame)) {
		seq++
		off := int(seq%5) - 2
		w := make([]uint8, n)
		for i := range w {
			w[i] = at(i - n/2 - off)
		}
		f := &sample.Frame{TriggerAt: float64(n/2 + off), WinPoints: screen, SampleS: 2e-9, Seq: seq, Traces: []sample.Trace{{Codes8: w, Valid: n}, {Ch: 1, Codes8: w, Valid: n}}}
		f.Snapshot.TdivS = tdivS
		fn(f)
	})
	return c
}

// aperiodic is a signal that does not repeat.
// TRLC-LINKS: REQ-DSO-140
func aperiodic(i int) uint8 {
	h := uint32((i+1<<24)/64) * 2654435761
	h = (h ^ h>>15) * 2246822519
	h = (h ^ h>>13) * 3266489917
	return uint8(60 + 130*((h^h>>16)>>31))
}

// superresOn switches super-resolution on at grid factor k and waits for it to
// stack or to say why not.
// TRLC-LINKS: REQ-DSO-140
func superresOn(t *testing.T, c *Controller, k int) (on bool, status string) {
	t.Helper()
	c.srK = k
	_ = c.srArm()
	for end := time.Now().Add(time.Minute); ; time.Sleep(5 * time.Millisecond) {
		c.mu.Lock()
		seeding, active, hits, s := c.srSeeding, c.srActive, c.srFrames, c.srStatus
		c.mu.Unlock()
		if !seeding && (!active || hits > 8) {
			return active, s
		}
		if time.Now().After(end) {
			t.Fatalf("neither stacked nor refused: %q", s)
		}
	}
}

// A screen that is too long at a factor says which one fits, and that one does:
// 1 us/div at x32 for a signal that does not repeat.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func TestSuperresSaysWhatFits(t *testing.T) {
	c := superresScene(t, 6000, 5000, 1e-6, aperiodic)
	defer c.srCancel("")
	if on, s := superresOn(t, c, 64); on || s != "x64 is too fine for this screen: x32 fits" {
		t.Errorf("x64: on %v, %q", on, s)
	}
	if on, s := superresOn(t, c, 32); !on {
		t.Errorf("x32: %q", s)
	}
	c = superresScene(t, 251000, 250000, 50e-6, aperiodic)
	if on, s := superresOn(t, c, 64); on || !strings.HasPrefix(s, "too long, and no repeating signal: x8 fits up to 2us/div") {
		t.Errorf("50 us/div: on %v, %q", on, s)
	}
}

// On a long screen a signal that repeats is stacked as one period, shown across
// the whole screen, whatever part of the record it was cut from.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func TestSuperresStacksAPeriodOfALongScreen(t *testing.T) {
	const n, screen, period = 251000, 250000, 740
	c := superresScene(t, n, screen, 50e-6, func(i int) uint8 { return uint8(128 + 60*math.Sin(2*math.Pi*float64(i)/period)) })
	defer c.srCancel("")
	if on, s := superresOn(t, c, 64); !on {
		t.Fatalf("not stacked: %q", s)
	}
	v := c.SuperresView()
	if v.N != n || v.WinHi-v.WinLo != screen || max(v.Period-period, period-v.Period) > 2 || v.GateLo != v.WinLo {
		t.Errorf("the view: %d samples, the screen %d to %d, the gate from %d, period %d", v.N, v.WinLo, v.WinHi, v.GateLo, v.Period)
	}
	if v.Bits < .5 && !strings.Contains(v.Status, " 0 rej") {
		t.Errorf("frames were rejected: %q", v.Status)
	}
	c.mu.Lock()
	st := c.srStack
	c.mu.Unlock()
	c.srCancel("") // the stack is this test's now
	time.Sleep(60 * time.Millisecond)
	for b, m := range st.Result(false, 1).Mean {
		at := float64(v.GateLo-n/2) + float64(b)/64
		if want := 128 + 60*math.Sin(2*math.Pi*at/period); math.Abs(float64(m)-want) > 3 {
			t.Fatalf("bin %d reads %.1f, the signal is %.1f there", b, m, want)
		}
	}
}

// Whatever the record, a stretch placed lies in it and holds its gate.
// TRLC-LINKS: REQ-DSO-140
func TestSuperresSpanLiesInTheRecord(t *testing.T) {
	sig := make([]uint8, 40000)
	for i := range sig {
		sig[i] = aperiodic(i)
	}
	for _, n := range []int{8, 100, 4096, 9000, 40000} {
		for _, screen := range []int{0, 7, 1000, n, n + 5} {
			for _, edge := range []float64{-1, 0, 3, float64(n) / 2, float64(n - 1)} {
				for _, k := range []int{8, 64} {
					r := srRecord{sig: sig[:n], screen: screen, edge: edge, pos: .3, lo: -1, hi: -1, k: k, bins: 163840}
					p, ok := r.place()
					if ok && (p.from < 0 || p.n < 1 || p.from+p.n > n || p.lo >= 0 && (p.lo < p.from || p.hi < p.lo || p.period == 0 && p.hi > p.from+p.n)) {
						t.Errorf("%d samples, screen %d, edge %g, x%d: %+v", n, screen, edge, k, p)
					}
				}
			}
		}
	}
}

// At a slow time/div a record takes a while to come: the status says that the
// seed waits for it, then what it does with it, and nothing after Off.
// TRLC-LINKS: REQ-DSO-140
func TestSuperresSaysItWaitsForARecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, eng, _ := newC(t)
		eng.SetRunning(true)
		envelope, fr := smallFrame(), smallFrame()
		envelope.Flags |= sample.Envelope
		fr.SampleS = 1e-9
		var there atomic.Bool
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			if there.Load() {
				fn(fr)
			} else {
				fn(envelope)
			}
		})
		c.looping.Store(true)
		defer c.looping.Store(false)
		if err := c.srArm(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if s := c.SuperresView().Status; !strings.Contains(s, "waiting for a record") {
			t.Errorf("status after a second without samples: %q", s)
		}
		there.Store(true)
		time.Sleep(time.Second)
		if v := c.SuperresView(); !v.Active || strings.Contains(v.Status, "waiting") {
			t.Errorf("with a record there: active %v, %q", v.Active, v.Status)
		}
		c.srCancel("cancelled")
		time.Sleep(time.Second)
		if s := c.SuperresView().Status; s != "cancelled" {
			t.Errorf("after Off: %q", s)
		}
	})
}
