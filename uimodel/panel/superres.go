// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/superres"
)

// Device super-res (spec: reference-locked stack-and-crunch), the ACQ tab's
// SUPER-RES rows: Super-res On locks the current frame as the match
// reference and stacks matching frames (freeze a frame you like with Single
// first); Off cancels. Show switches the live trace and the stacked review,
// the Gate rows set the stacked span. Stacking runs on its own goroutine,
// OFF the render lock — the crunch may lag the engine and that is fine: the
// bits/stacks stop targets are acquisition-rate independent (the device
// converges to the same stack as the web).

// srArm locks the CURRENT frame as the match reference and starts stacking.
// It fails (the status says why) when no usable frame is on screen.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srArm() error {
	c.mu.Lock()
	c.srFocus = 0                 // watch
	c.srManLo, c.srManHi = -1, -1 // auto gate
	fpga := c.srStopMode >= srStopFPGA
	c.mu.Unlock()
	if fpga { // Stop on an FPGA mode: the FPGA stacks, not the software stack with its depth limit
		return c.srFPGARun()
	}
	// the seed takes seconds off the panel goroutine: say so, not the last
	// session's "cancelled"
	c.srSetStatus(srFinding)
	if !c.srKick() {
		c.mu.Lock()
		why := c.srStatus
		c.mu.Unlock()
		return fmt.Errorf("super-res: %s", why)
	}
	c.pushLEDs()
	return nil
}

// srKick asks for a fresh stack from the current frame with the current
// channel, grid and gate. The period search and the seed take seconds on the
// ARM: on the panel goroutine they would hold every key 2-4 s (each gate
// edge's knob detent 1-2 s), so the panel loop hands them to a seeder
// goroutine, where the latest request
// wins; without the loop (tests) the seed runs here. It reports false when a
// seed run here failed.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srKick() bool {
	c.mu.Lock()
	c.srSeedGen++
	gen := c.srSeedGen
	c.srSeeding = true
	c.srRunAt = c.runReq.Load()
	start := !c.srSeederOn
	if c.looping.Load() && start {
		c.srSeederOn = true
	}
	c.mu.Unlock()
	if !c.looping.Load() {
		ok := c.srSeedAndStartGen(gen)
		c.mu.Lock()
		if c.srSeedGen == gen {
			c.srSeeding = false
		}
		c.mu.Unlock()
		return ok
	}
	if start && !c.job(c.srSeeder) {
		c.mu.Lock()
		c.srSeeding, c.srSeederOn = false, false
		c.mu.Unlock()
		return false
	}
	return true
}

// srSeeder seeds stacks until no newer request waits; a failed seed says why.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srSeeder() {
	defer c.failed(func() { // or no later stack would be seeded
		c.mu.Lock()
		c.srSeeding, c.srSeederOn, c.srStatus = false, false, errFault.Error()
		c.mu.Unlock()
	})
	for {
		c.mu.Lock()
		if !c.srSeeding { // Off came before this seed began: nothing to seed
			c.srSeederOn = false
			c.mu.Unlock()
			return
		}
		gen := c.srSeedGen
		c.mu.Unlock()
		ok := c.srSeedAndStartGen(gen)
		c.mu.Lock()
		if c.srSeedGen != gen && c.srSeeding {
			c.mu.Unlock()
			continue // a newer request (a gate edit, a new channel) came meanwhile
		}
		c.srSeeding, c.srSeederOn = false, false
		why, current := c.srStatus, c.srSeedGen == gen
		c.mu.Unlock()
		if !ok && current {
			c.toast("Super-res: "+why, 2400*time.Millisecond)
		}
		return
	}
}

// srAutoGate goes back to the automatic gate (the screen window).
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srAutoGate() error {
	c.mu.Lock()
	active := c.srActive && c.srStopMode < srStopFPGA // the FPGA's stack has no gate
	c.srManLo, c.srManHi = -1, -1
	c.mu.Unlock()
	if active {
		c.srKick()
	}
	return nil
}

// srSetGate moves a gate edge to sample v and restacks on the new gate.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srSetGate(end bool, v int) error {
	c.mu.Lock()
	if !c.srActive || c.srStack == nil {
		c.mu.Unlock()
		return errors.New("super-res is off")
	}
	if c.srStopMode >= srStopFPGA {
		c.mu.Unlock()
		return errors.New("the gate is the software stack's: the FPGA stacks about the edge")
	}
	if c.srManLo < 0 { // first edit: seed the manual gate from the auto gate
		c.srManLo, c.srManHi, _ = c.srGate()
	}
	_, _, n := c.srGate()
	const minW = 8
	if end {
		c.srManHi = clampInt(v, minW, n)
		c.srManLo = min(c.srManLo, c.srManHi-minW)
	} else {
		c.srManLo = clampInt(v, 0, n-minW)
		c.srManHi = max(c.srManHi, c.srManLo+minW)
	}
	c.mu.Unlock()
	c.srKick() // rebuild the stack on the new gate
	return nil
}

// srRearm rebuilds the stack from the current frame with the current Channel/K —
// used when those config slots change mid-stack. Keeps the menu page + highlight.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srRearm() {
	c.mu.Lock()
	active := c.srActive
	c.srManLo, c.srManHi = -1, -1 // Channel/K change → auto gate for the new stack
	c.mu.Unlock()
	if active {
		c.srRestack()
	}
}

// srRestack starts the stack over on the settings of now, where Stop on has it
// stacked: in software or in the FPGA.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func (c *Controller) srRestack() {
	c.mu.Lock()
	fpga := c.srStopMode >= srStopFPGA
	c.mu.Unlock()
	if !fpga {
		c.srKick()
		return
	}
	c.srCancel("")
	if err := c.srFPGARun(); err != nil {
		c.toast(err.Error(), 2400*time.Millisecond)
	}
}

// srSetStop sets what ends the stacking, at its usual target. One under way in
// software that the FPGA is to do now, or the other way round, starts over there:
// the software's never meets a target in FPGA records.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-141
func (c *Controller) srSetStop(mode int) error {
	c.mu.Lock()
	was := c.srStopMode
	c.srStopMode = clampInt(mode, 0, srStopFPGAMatch)
	c.srStopVal = []float64{4, 500, 60, 20, 20}[c.srStopMode]
	crossed := (was >= srStopFPGA) != (c.srStopMode >= srStopFPGA)
	again := crossed && (c.srActive || c.srSeeding || c.srFPGABusy)
	c.mu.Unlock()
	if !again {
		return nil
	}
	c.srCancel("")
	if err := c.srArm(); err != nil {
		c.toast(err.Error(), 2400*time.Millisecond) // the choice stands
	}
	return nil
}

// srFinding is the status while the record is searched for what to stack.
const srFinding = "finding the reference..."

// srPeriodSpanMax bounds the span searched for a period when arming.
const srPeriodSpanMax = 16384

// srSoftBinsMax bounds the record a software stack is made of as it is: past it
// the search for each frame's place takes too long, and the record is cut
// (srRecord.place). The memory of the stack itself is the profile's to bound
// (StackBins), this where it does not.
const srSoftBinsMax = 1 << 18

// srSampled reports a frame a stack can start from: samples, no envelope,
// and on a running scope captured with the settings of now (st).
// TRLC-LINKS: REQ-DSO-140
func srSampled(st *instrument.Stats, f *sample.Frame) bool {
	return f != nil && !f.Flags.Has(sample.Envelope) && f.Content != sample.PeakPairs && (!st.Running || !otherCapture(st, f))
}

// srSeedAndStartGen is srSeedAndStart for request gen: a newer request or Off
// meanwhile discards it (its status, and the stack it built).
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srSeedAndStartGen(gen uint64) bool {
	say := func(what string) {
		c.mu.Lock()
		if c.srSeedGen == gen {
			c.srStatus = what
		}
		c.mu.Unlock()
	}
	fail := func(why string) bool {
		say(why)
		return false
	}
	if c.frameFn == nil {
		return fail("no frame source")
	}
	c.srWaitRaw(say)
	say(srFinding)
	c.mu.Lock()
	lanes, align := superres.Lanes(c.srCh)
	c.mu.Unlock()
	var c1, c2 []uint8
	var edgeX, sampleS, seedTdiv float64
	var cols, winCols int
	var seq uint64
	var taken [2]sample.Trace
	seeded := false
	grab := func() {
		c1, c2 = nil, nil
		st := c.eng.Snapshot()
		c.frameFn(func(f *sample.Frame) {
			if !srSampled(&st, f) {
				return
			}
			v := f.Len()
			if v < 1 || v > f.Codes8Len() {
				v = f.Codes8Len()
			}
			if v < 8 {
				return
			}
			if len(f.Codes8(lanes[align])) < v { // the aligned channel is switched off
				return
			}
			cols, edgeX, sampleS, winCols, seedTdiv, seq = v, f.TriggerAt, f.SampleS, f.WinPoints, f.Snapshot.TdivS, f.Seq
			c1, c2 = srFrameCopy(f, v, lanes, nil, nil)
			taken = srTaken(f, lanes)
		})
	}
	grab()
	c.mu.Lock()
	k, mlo, mhi := c.srK, c.srManLo, c.srManHi
	c.mu.Unlock()
	// A stopped scope shows its full record (a million samples on the SRAM
	// band), which the live ones it would be fed are not like: resume and
	// seed from the first of those, as a running arm does.
	if c1 != nil && cols*k > srSoftBinsMax && !c.eng.Snapshot().Running && c.srRunUntouched() {
		stale, ran := seq, c.runReq.Load()
		c.eng.SetRunning(true)
		defer func() { // no stack came of it: stopped, as the user had it
			if !seeded && c.runReq.Load() == ran {
				c.eng.SetRunning(false)
			}
		}()
		for n := 0; n < 60 && !c.ending(); n++ {
			c.srLeaseRaw()
			time.Sleep(50 * time.Millisecond)
			fresh := false
			c.frameFn(func(f *sample.Frame) {
				fresh = f != nil && f.Seq != stale && !f.Flags.Has(sample.Envelope) && f.Content != sample.PeakPairs
			})
			if fresh {
				break
			}
		}
		grab()
	}
	if c1 == nil {
		return fail("this record has no samples to stack: use a faster time/div")
	}
	// Default gate = the ON-SCREEN window (super-res exactly what's displayed),
	// so you never stack a random feature elsewhere in the deep record. A
	// manual gate-edit (ADJUST markers, srManLo≥0) overrides this with the
	// user's exact span. The REVIEW must show exactly the selected span (the
	// view is not changed). When the span holds multiple periods of the same
	// wave, CHEAT for speed: stack ONE period (small grid, every cycle is a hit
	// → converges fast) and let the renderer TILE the stacked period back
	// across the span.
	rec := srRecord{sig: c1, screen: winCols, edge: edgeX, pos: finiteOr(c.eng.Snapshot().TrigPosFrac), lo: mlo, hi: mhi, k: k, bins: srSoftBinsMax}
	if align == 1 {
		rec.sig = c2
	}
	if h, ok := c.eng.(interface{ StackBins() int }); ok && h.StackBins() > 0 {
		rec.bins = h.StackBins()
	}
	tdivS := choose(seedTdiv > 0, seedTdiv, c.eng.Snapshot().TdivS)
	span, ok := rec.place()
	if !ok {
		return fail(rec.tooLong(span.hi-span.lo, tdivS, c.tdivs))
	}
	at := edgeX
	if edgeX >= 0 {
		at -= float64(span.from)
	}
	st := superres.New(span.n, k)
	st.Align, st.Format, st.SampleS, st.MaxBins = align, taken[align].Format, sampleS, rec.bins
	gLo, gHi := span.lo, span.hi
	if gLo >= 0 {
		gLo -= span.from
		gHi -= span.from
		if span.period > 0 {
			gHi = gLo + span.period
		}
	}
	upto := span.from + span.n
	if !st.SeedRefGate(c1[span.from:upto], c2[span.from:upto], at, gLo, gHi) { // lo<0 → auto gate; else manual
		if st.TooLong {
			return fail(rec.tooLong(choose(rec.screen > 0, rec.screen, cols), tdivS, c.tdivs))
		}
		return fail("ref unusable (flat/clipped) - freeze a cleaner frame")
	}
	stop := make(chan struct{})
	c.mu.Lock()
	if c.srSeedGen != gen { // a newer request or Off came while this one seeded
		c.mu.Unlock()
		return false
	}
	if c.srStop != nil { // stop the previous stacker before swapping the Stack
		close(c.srStop)
	}
	c.srStack, c.srActive, c.srStop = st, true, stop // srFocus preserved (gate-edit)
	c.srT0, c.srStatus, c.srMean, c.srMean2, c.srBits, c.srResetReq = time.Now(), "stacking...", nil, nil, 0, false
	c.srTaken = [2]sample.Trace{taken[align], taken[1-align]}
	c.srFrames, c.srRejected = st.Hits, 0 // fresh counts (not stale from a prior arm)
	c.srSpan, c.srCols = span, cols
	c.srWinLo, c.srWinHi, c.srPeriod = span.lo, span.hi, span.period // review span + tile period
	// resume so matching frames flow in; a Run/Stop/Single pressed while the
	// seed ran off the panel goroutine stands (the seed's end must not put a
	// Stop pressed meanwhile back to Run)
	resume := c.runReq.Load() == c.srRunAt
	if resume {
		c.running, c.single = true, false
	}
	c.mu.Unlock()
	seeded = true
	if resume {
		c.eng.SetRunning(true)
	}
	if !c.job(func() { c.srLoop(stop, st, span, seedTdiv, lanes) }) { // pass the Stack in — the loop is its sole owner, no shared read
		c.mu.Lock()
		c.srActive, c.srFocus, c.srStop = false, 0, nil
		c.srClearStackLocked()
		c.mu.Unlock()
		return fail("the scope has stopped")
	}
	return true
}

// srRunUntouched reports that no Run, Stop or Single came since the seed was
// asked for: only then does a seed change Run/Stop for its frames.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srRunUntouched() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.runReq.Load() == c.srRunAt
}

// srClearStackLocked drops the stack and its review, progress and gate state
// (c.mu held). Configuration (srCh, srK, srStopMode, srStopVal) and in-flight
// coordination (srSeedGen, srSeederOn, srFPGAGen, srRunAt) stay.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srClearStackLocked() {
	c.srStack = nil
	c.srMean, c.srMean2 = nil, nil
	c.srTaken = [2]sample.Trace{}
	c.srBits, c.srFrames, c.srRejected = 0, 0, 0
	c.srResetReq, c.srT0 = false, time.Time{}
	c.srSpan, c.srCols = srSpan{}, 0
	c.srWinLo, c.srWinHi, c.srPeriod = 0, 0, 0
	c.srManLo, c.srManHi = -1, -1
}

// srCancel stops the stacker and leaves the mode (Super-res Off). The stack
// and its state are dropped; why is the status shown (empty clears it).
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srCancel(why string) {
	c.mu.Lock()
	if c.srFPGACancel != nil {
		c.srFPGACancel()
		c.srFPGACancel, c.srFPGABusy = nil, false // the session itself ends later: one begun meanwhile is another
		c.srFPGAGen++
	}
	if c.srStop != nil {
		close(c.srStop)
		c.srStop = nil
	}
	c.srSeedGen++ // a seed in flight is discarded
	c.srActive, c.srFocus, c.srSeeding = false, 0, false
	c.srClearStackLocked()
	c.srStatus = why
	c.mu.Unlock()
	c.pushLEDs()
}

// srReqReset (Reset softkey) asks the stacker to start the accumulation over,
// keeping the same locked reference. srLoop performs it so only that goroutine
// ever mutates the Stack.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srReqReset() {
	c.mu.Lock()
	if c.srActive {
		c.srResetReq = true
	}
	c.mu.Unlock()
}

// srSetStatus sets the super-res status line.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srSetStatus(s string) {
	c.mu.Lock()
	c.srStatus = s
	c.mu.Unlock()
}

// srReachReview crunches the final mean and switches to the review view. Called
// from srLoop when a stop target is hit or the geometry changes.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srReachReview(st *superres.Stack, status string) {
	c.mu.Lock()
	current := c.srActive && !c.srFPGABusy && c.srStack == st
	c.mu.Unlock()
	if !current {
		return
	}
	full := st.Result(false, 1)
	mean, mean2 := full.Mean, full.Mean2
	c.mu.Lock()
	if !c.srActive || c.srFPGABusy || c.srStack != st {
		c.mu.Unlock()
		return
	}
	c.srMean, c.srMean2 = mean, mean2
	c.srBits, c.srFocus, c.srStatus = full.BitsGained, 3, status // 3=review
	c.srFrames, c.srRejected = st.Hits, st.Rejected
	c.mu.Unlock()
}

// SuperresStatus is the read-only device super-res snapshot for /api/status.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) SuperresStatus() (active, review bool, bits float64, frames, rejected int, status string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.srActive, c.srFocus == 3, c.srBits, c.srFrames, c.srRejected, c.srStatus
}

// srLoop feeds the stacker: pull the latest raw frame (deduped by Seq), copy it
// out under the render lock, feed OFF-lock, refresh status/bits, check the stop
// target, and keep the review mean fresh when review is on. Only THIS goroutine
// touches srStack, so there is no data race with the renderer (which reads the
// guarded srMean/srStatus/srBits snapshot).
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srLoop(stop chan struct{}, st *superres.Stack, span srSpan, seedTdiv float64, lanes [2]int) {
	var lastSeq uint64
	var lastMean time.Time
	reached := false // stop target hit (or geometry changed): stack is final, idle
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	var buf1, buf2 []uint8 // the frame copies' storage, reused (srFrameCopy)
	defer c.failed(func() {
		c.mu.Lock()
		mine := c.srActive && !c.srFPGABusy && c.srStack == st
		c.mu.Unlock()
		if mine {
			c.srCancel(errFault.Error())
		}
	})
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		// Reset request (Reset softkey) — done here so only this goroutine touches
		// the Stack. Clears the accumulation, keeps the locked reference.
		c.mu.Lock()
		if !c.srActive || c.srFPGABusy || c.srStack != st {
			c.mu.Unlock()
			return
		}
		if c.srResetReq {
			c.srResetReq = false
			st.ResetKeepRef()
			reached, lastSeq = false, 0
			c.srT0, c.srMean, c.srMean2, c.srBits = time.Now(), nil, nil, 0
			if c.srFocus == 3 { // leave review on reset; keep gate-edit foci
				c.srFocus = 0
			}
			c.srFrames, c.srRejected = st.Hits, 0
			c.srStatus = "reset - stacking..."
		}
		idle := reached
		c.mu.Unlock()
		if idle {
			continue // stacked result is final; wait for Reset or UTILITY-cancel
		}
		// Full-rate raw live frames only while stacking: renewed for a final
		// stack, the lease would read 500 k words a frame at 200 us/div and
		// hold the live view at 1 fps for as long as super-res stays armed.
		c.srLeaseRaw()
		fr := c.srTakeFrame(lastSeq, lanes, &buf1, &buf2)
		if fr.envelope {
			c.srReachReview(st, "sampled frame required - stack kept")
			reached = true
			continue
		}
		if fr.c1 == nil {
			continue // no new frame yet
		}
		lastSeq = fr.seq
		if why := srFrameChange(st, fr, seedTdiv, c.srSeedScales(st)); why != "" {
			c.srReachReview(st, why)
			reached = true
			continue
		}
		if fr.cols < st.N {
			continue // short frame: can't fill the n·K grid this time, skip it
		}
		from, ok := span.of(st, fr)
		if !ok {
			continue // the trigger lies too near the record's end for the stretch
		}
		if fr.edgeX >= 0 {
			fr.edgeX -= float64(from)
		}
		st.Feed(fr.c1[from:], fr.c2[from:], fr.edgeX)
		res := st.Result(true, 0) // stats-only: cheap, for status + stop
		c.mu.Lock()
		if !c.srActive || c.srFPGABusy || c.srStack != st {
			c.mu.Unlock()
			return
		}
		mode, val, t0, review := c.srStopMode, c.srStopVal, c.srT0, c.srFocus == 3
		// Hits (occurrences) is the meaningful stack count — one frame contributes
		// many on a repetitive signal — so status + the "stacks" target key off it.
		c.srBits, c.srFrames, c.srRejected = res.BitsGained, st.Hits, st.Rejected
		if st.Hits <= 1 && st.Rejected >= 12 {
			// Honest no-repeat feedback: the gated content does not recur as a
			// whole — tell the user to move/narrow the gate, don't spin silently.
			c.srStatus = fmt.Sprintf("gate not repeating (%d rej) - adjust gate", st.Rejected)
		} else {
			c.srStatus = fmt.Sprintf("%d stk / %df / %d rej  +%.1fb",
				st.Hits, st.Frames, st.Rejected, res.BitsGained)
		}
		c.mu.Unlock()
		if review && time.Since(lastMean) > 400*time.Millisecond {
			full := st.Result(false, 1)
			mean, mean2 := full.Mean, full.Mean2 // raw mean, matching the browser default
			c.mu.Lock()
			if !c.srActive || c.srFPGABusy || c.srStack != st {
				c.mu.Unlock()
				return
			}
			c.srMean, c.srMean2 = mean, mean2
			c.mu.Unlock()
			lastMean = time.Now()
		}
		done := false
		switch mode {
		case 0: // bits (acquisition-rate independent)
			done = val > 0 && res.SigmaStack > 0 && res.BitsGained >= val
		case 1: // stacks = occurrences (exact)
			done = val > 0 && float64(st.Hits) >= val
		case 2: // time (wall clock)
			done = val > 0 && time.Since(t0).Seconds() >= val
		default: // an FPGA mode came with a setup or an undo: no target of this stack's
			done = true
		}
		if done {
			c.srReachReview(st, fmt.Sprintf("done: %d stacked", st.Hits))
			reached = true
		}
	}
}

// SuperresView is the render snapshot (safe from the render goroutine).
// TRLC-LINKS: REQ-DSO-140
type SuperresView struct {
	Active         bool
	Focus          int // 0=watch, 1=gate-start, 2=gate-end, 3=review
	Status         string
	Bits           float64
	Mean           []float32       // align-channel crunched trace (review only, Focus==3); nil otherwise
	Mean2          []float32       // the OTHER channel's crunched trace (stacked X-Y / dual FFT)
	Taken          [2]sample.Trace // how Mean's and Mean2's codes were taken (no words)
	Align          int             // which scope channel Mean is; Mean2 is superres.Other's
	K              int
	SampleS        float64
	GateLo, GateHi int // stack gate on the frame (samples) — the live-view overlay
	N              int // frame width (samples)
	WinLo, WinHi   int // the selected span the review renders (= the frozen view)
	Period         int // >0: the stack is one period; the review tiles it over the span
}

// srFrame is a live frame the super-res loop took: both channels' samples
// (copied), the frame's sequence, its valid columns, trigger edge, sample
// interval and timebase, or envelope for a frame it cannot stack.
type srFrame struct {
	c1, c2        []uint8
	edgeX         float64
	seq           uint64
	cols          int
	sampleS, tdiv float64
	taken         [2]sample.Trace // the lanes' scales
	envelope      bool
}

// srTakeFrame copies the newest frame after lastSeq into buf1 and buf2, the
// stack's lanes from channels lanes (srFrameCopy; c1 nil for none yet, or a
// frame under 8 samples).
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srTakeFrame(lastSeq uint64, lanes [2]int, buf1, buf2 *[]uint8) srFrame {
	var fr srFrame
	st := c.eng.Snapshot()
	c.frameFn(func(f *sample.Frame) {
		if f != nil && st.Running && otherCapture(&st, f) {
			return
		}
		if f != nil && (f.Flags.Has(sample.Envelope) || f.Content == sample.PeakPairs) {
			fr.envelope = true
			return
		}
		if f == nil || f.Seq == lastSeq {
			return
		}
		v := f.Len()
		if v < 1 || v > f.Codes8Len() {
			v = f.Codes8Len()
		}
		if v < 8 {
			return
		}
		fr.seq, fr.cols, fr.edgeX, fr.sampleS, fr.tdiv = f.Seq, v, f.TriggerAt, f.SampleS, f.Snapshot.TdivS
		fr.taken = srTaken(f, lanes)
		fr.c1, fr.c2 = srFrameCopy(f, v, lanes, *buf1, *buf2)
		if fr.c1 == nil {
			fr.seq = 0 // neither lane has a trace (switched off): no frame
			return
		}
		*buf1 = fr.c1
		if len(f.Codes8(lanes[0])) >= v && len(f.Codes8(lanes[1])) >= v {
			*buf2 = fr.c2
		}
	})
	return fr
}

// srFrameChange is why frame fr ends the stack st (seeded at seedTdiv), ""
// for none. A real band/tdiv change (SampleS) rescales the whole record —
// freeze the stack for review. Per-frame Valid jitter (drain timing
// routinely varies the drained count by a chunk) is NOT a scale change: a
// frame too short to cover the grid is simply skipped, no penalty, no
// cancel. Raw SRAM frames keep their 2 ns pitch at every timebase, so a
// timebase change shows only as TdivS (else the stack keeps feeding 500 k
// sample frames at 200 us/div).
// TRLC-LINKS: REQ-DSO-140
func srFrameChange(st *superres.Stack, fr srFrame, seedTdiv float64, seed [2]sample.Trace) string {
	if st.SampleS != 0 && fr.sampleS != 0 && fr.sampleS != st.SampleS {
		return "scale changed - stack kept"
	}
	if seedTdiv > 0 && fr.tdiv > 0 && math.Abs(fr.tdiv-seedTdiv) > seedTdiv*1e-6 {
		return "timebase changed - stack kept"
	}
	for i := range seed { // its codes are other volts: they do not average
		if a, b := &seed[i], &fr.taken[i]; !a.Unread && !b.Unread && (a.Scale.PerCode != b.Scale.PerCode || a.Scale.OffsetV != b.Scale.OffsetV || a.Probe != b.Probe) {
			return "V/div or position changed - stack kept"
		}
	}
	return ""
}

// srTaken is how the traces of lanes were taken, without their words; a lane
// that is switched off is Unread.
// TRLC-LINKS: REQ-DSO-140, REQ-DSO-015
func srTaken(f *sample.Frame, lanes [2]int) (out [2]sample.Trace) {
	for i, ch := range lanes {
		if out[i].Unread = true; ch < len(f.Traces) {
			t := &f.Traces[ch]
			out[i] = sample.Trace{Ch: t.Ch, Format: t.Format, Scale: t.Scale, Probe: t.Probe, Unread: t.Unread || len(f.Codes8(ch)) == 0}
		}
	}
	return out
}

// srSeedScales is how the lanes of the stack st were taken when it was seeded.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srSeedScales(st *superres.Stack) [2]sample.Trace {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := st.Align & 1
	return [2]sample.Trace{c.srTaken[a], c.srTaken[1-a]}
}

// srFrameCopy copies a frame's first v samples of the stack's two lanes
// (channels lanes) into b1 and b2, the loop's buffers from frame to frame
// (Feed reads them, keeps none): a raw frame is half a million samples a
// channel, a fresh copy each frame. A lane whose channel is short (switched
// off) shares the other's copy; nil when both are.
// TRLC-LINKS: REQ-DSO-140
func srFrameCopy(f *sample.Frame, v int, lanes [2]int, b1, b2 []uint8) (c1, c2 []uint8) {
	a, b := f.Codes8(lanes[0]), f.Codes8(lanes[1])
	switch {
	case len(a) >= v && len(b) >= v:
		return append(b1[:0], a[:v]...), append(b2[:0], b[:v]...)
	case len(a) >= v:
		c1 = append(b1[:0], a[:v]...) //nolint:gocritic // appendAssign: b1 is the caller's reused buffer, its copy returned as c1
		return c1, c1
	case len(b) >= v:
		c1 = append(b1[:0], b[:v]...) //nolint:gocritic // appendAssign: b1 is the caller's reused buffer, its copy returned as c1
		return c1, c1
	}
	return nil, nil
}

// SuperresView returns the current super-res state for the LCD overlay/review.
// GateLo/GateHi/N/K/SampleS come off the Stack; they are set once at seed and not
// mutated by Feed, so reading them from the render goroutine is race-free.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) SuperresView() SuperresView {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := SuperresView{Active: c.srActive, Focus: c.srFocus, Status: c.srStatus, Bits: c.srBits, K: c.srK}
	if c.srStack != nil {
		v.GateLo, v.GateHi, v.N = c.srGate()
		lanes, _ := superres.Lanes(c.srCh)
		v.SampleS, v.K, v.Align = c.srStack.SampleS, c.srStack.K, lanes[c.srStack.Align&1]
		v.WinLo, v.WinHi, v.Period = c.srWinLo, c.srWinHi, c.srPeriod
		if v.WinLo < 0 { // auto gate (no on-screen window): review the gate itself
			v.WinLo, v.WinHi = v.GateLo, v.GateHi
		}
	}
	if c.srFocus == 3 {
		v.Mean, v.Mean2, v.Taken = c.srMean, c.srMean2, c.srTaken
	}
	return v
}

// srLeaseRaw asks the engine for full-rate raw live frames for a few seconds:
// stacking needs every sample, not the live display envelope.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srLeaseRaw() {
	c.leaseRaw(rawForSuperres, 3*time.Second)
}

// srWaitRaw leases raw frames and waits (bounded) until a raw one is
// published (say has it told when that takes a while), so the stack seeds from samples rather than an envelope.
// TRLC-LINKS: REQ-DSO-140
func (c *Controller) srWaitRaw(say func(string)) {
	c.srLeaseRaw()
	for n := 0; n < 60 && !c.ending(); n++ {
		raw, st := false, c.eng.Snapshot()
		c.frameFn(func(f *sample.Frame) { // of the settings now: a seed of the ones before is another signal
			raw = srSampled(&st, f)
		})
		if raw {
			return
		}
		if n == 4 { // a slow time/div: seconds a record
			say("waiting for a record's samples...")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
