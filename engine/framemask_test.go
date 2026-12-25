package engine

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// maskFrame is a 12-bit frame of n samples on channel ch whose 8-bit view
// reads v everywhere but sample at, which reads spike; the trigger sits mid
// record.
func maskFrame(n, ch int, v, spike uint8, at int) *sample.Frame {
	f := sample.CodeFormat{Bits: 12, Storage: sample.U16, Shift: 4, Max: 0xFFF0, Mid: 0x8000}
	words := make([]uint16, n)
	for i := range words {
		c := v
		if i == at {
			c = spike
		}
		words[i] = uint16(c) << 8
	}
	return &sample.Frame{
		Traces:    []sample.Trace{{Ch: ch, Format: f, Codes16: words, Valid: n, Scale: sample.Scale{PerCode: 1}}},
		SampleS:   1e-9,
		WinPoints: n,
		TriggerAt: float64(n) / 2,
		Snapshot:  sample.Settings{TdivS: 1e-7},
	}
}

// The software mask passes a frame inside it, fails one that leaves it
// (keeping the failure, and stopping the run with stop-on-fail), and skips
// frames it cannot compare: another timebase, another vertical scale, an
// average, no trace of its channel.
// TRLC-LINKS: REQ-DSO-014
func TestFrameMask(t *testing.T) {
	const n = 1000
	x := NewFrameMask()
	lo, hi := make([]uint8, n), make([]uint8, n)
	for i := range lo {
		lo[i], hi[i] = 100, 140
	}
	x.SetMask(&Mask{Lo: lo, Hi: hi, WinCols: n, Ch: 2, TdivS: 1e-7, SampleS: 1e-9})
	if fail, _ := x.Test(maskFrame(n, 2, 120, 120, 0), .5, false, MaskBasis{}); fail {
		t.Fatal("mask off: tested")
	}
	x.SetMaskMode(MaskTest)
	if fail, stop := x.Test(maskFrame(n, 2, 120, 120, 0), .5, false, MaskBasis{}); fail || stop {
		t.Fatal("a frame inside fails")
	}
	if fail, stop := x.Test(maskFrame(n, 2, 120, 200, 600), .5, false, MaskBasis{}); !fail || stop {
		t.Fatalf("a frame outside: fail %v stop %v", fail, stop)
	}
	if fs := x.MaskFails(); len(fs) != 1 || fs[0].FailSample != 600 || fs[0].FailCode != 200 {
		t.Fatalf("failures %+v", fs)
	}
	other := maskFrame(n, 2, 120, 200, 600)
	other.Snapshot.TdivS = 2e-7
	x.Test(other, .5, false, MaskBasis{})
	scaled := maskFrame(n, 2, 120, 200, 600)
	scaled.Traces[0].Scale.PerCode = 2
	x.Test(scaled, .5, false, MaskBasis{})
	x.Test(maskFrame(n, 2, 120, 200, 600), .5, true, MaskBasis{})
	x.Test(maskFrame(n, 0, 120, 200, 600), .5, false, MaskBasis{})
	if k := x.Counts(); k.Pass != 1 || k.Fail != 1 || k.Skip != 4 || !k.Set || k.Ring != 1 {
		t.Fatalf("counts %+v", k)
	}
	x.SetMaskMode(MaskStopFail)
	if _, stop := x.Test(maskFrame(n, 2, 120, 200, 600), .5, false, MaskBasis{}); !stop || !x.Counts().Stopped {
		t.Fatal("stop on fail")
	}
	x.ClearMask()
	if k := x.Counts(); k.Set || k.Ring != 0 || k.Fail != 0 || k.Stopped {
		t.Fatalf("cleared: %+v", k)
	}
}

// A capture that is not compared says why, and the reason goes with the next
// one that is: a verdict before it is no verdict of now.
// TRLC-LINKS: REQ-DSO-014
func TestFrameMaskSaysWhyItDoesNotTest(t *testing.T) {
	const n = 1000
	x := NewFrameMask()
	lo, hi := make([]uint8, n), make([]uint8, n)
	for i := range lo {
		lo[i], hi[i] = 100, 140
	}
	x.SetMask(&Mask{Lo: lo, Hi: hi, WinCols: n, Ch: 2, TdivS: 1e-7, SampleS: 1e-9})
	x.SetMaskMode(MaskTest)
	good := func() *sample.Frame { return maskFrame(n, 2, 120, 120, 0) }
	for _, c := range []struct {
		why      MaskSkip
		averaged bool
		basis    MaskBasis
		change   func(f *sample.Frame)
	}{
		{why: MaskSkipScale, change: func(f *sample.Frame) { f.Traces[0].Scale.PerCode = 2 }},
		{why: MaskSkipPosition, change: func(f *sample.Frame) { f.Traces[0].Scale.OffsetV = .2 }},
		{why: MaskSkipTimebase, change: func(f *sample.Frame) { f.Snapshot.TdivS = 2e-7 }},
		{why: MaskSkipNoTrig, change: func(f *sample.Frame) { f.TriggerAt = -1 }},
		{why: MaskSkipRoll, change: func(f *sample.Frame) { f.Flags.Set(sample.Roll, true) }},
		{why: MaskSkipChannel, change: func(f *sample.Frame) { f.Traces[0].Ch = 1 }},
		{why: MaskSkipAverage, averaged: true},
		{why: MaskSkipCoupling, basis: MaskBasis{Coupling: hal.AC}},
		{why: MaskSkipTrigger, basis: MaskBasis{Type: instrument.TrigPulse}},
	} {
		x.Test(good(), .5, false, MaskBasis{})
		if k := x.Counts(); k.Why != "" {
			t.Fatalf("before %s: a compared capture says %q", c.why, k.Why)
		}
		f := good()
		if c.change != nil {
			c.change(f)
		}
		was := x.Counts()
		x.Test(f, .5, c.averaged, c.basis)
		if k := x.Counts(); k.Why != c.why || k.Skip != was.Skip+1 || k.Pass != was.Pass {
			t.Errorf("%s: %+v after %+v", c.why, k, was)
		}
	}
	x.SetMaskMode(MaskOff)
	if k := x.Counts(); k.Why != "" {
		t.Errorf("paused, it says %q", k.Why)
	}
}

// Through the HAL cycle: every frame read is tested; a mask the signal
// leaves fails it, and stop-on-fail stops the run with the failure shown.
// TRLC-LINKS: REQ-DSO-014
func TestFrameMaskStopsTheHALLoop(t *testing.T) {
	b := halfake.New(halfake.Config{})
	inst := instrument.New(loopState(hal.Auto), nil)
	first := runLoop(t, b, inst, 1)
	if len(first) == 0 {
		t.Fatal("no frame")
	}
	w := first[0].WinPoints
	if w <= 0 {
		w = first[0].Len()
	}
	x := NewFrameMask()
	zero := make([]uint8, w) // every sample above code 0 leaves it
	x.SetMask(&Mask{
		Lo: zero, Hi: zero, WinCols: w, Ch: 0, TdivS: first[0].Snapshot.TdivS, SampleS: first[0].SampleS,
		PeakDetect: first[0].Content == sample.PeakPairs,
	})
	x.SetMaskMode(MaskStopFail)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	l, _ := NewHALLoop(HALConfig{Board: b, Instrument: inst, Mask: x, IdleWait: time.Millisecond, WaitSlice: time.Millisecond})
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	for inst.State().Running && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if k := x.Counts(); k.Fail == 0 || !k.Stopped || inst.State().Running {
		t.Fatalf("counts %+v, running %v", k, inst.State().Running)
	}
	// A SINGLE leaves the stop shown; RUN releases it.
	x.SetMaskMode(MaskOff)
	x.SetMaskMode(MaskStopFail)
	x.stopped.Store(true)
	for _, c := range []struct {
		press   func()
		stopped bool
	}{{inst.SetSingle, true}, {func() { inst.SetRunning(false); inst.SetRunning(true) }, false}} {
		inst.SetRunning(false)
		_, cy := NewHALLoop(HALConfig{Board: b, Instrument: inst, Mask: x, IdleWait: time.Millisecond, WaitSlice: time.Millisecond})
		cy.Plan(context.Background()) // stopped: committed
		c.press()
		cy.Plan(context.Background()) // the press committed
		if x.Counts().Stopped != c.stopped {
			t.Fatalf("stop-on-fail mark %v, want %v", x.Counts().Stopped, c.stopped)
		}
	}
}

// A frame sampled otherwise than the mask's (the finer record SPECTRUM asks
// for) passes with the same signal wherever its edges stand, at the screen's
// ends too, where the mask's columns saw one side of the edge only; a fault
// inside the screen still fails.
// TRLC-LINKS: REQ-DSO-014
func TestTheMaskReadsNoTimeItNeverSaw(t *testing.T) {
	const cols, span = 1000, 1e-3
	at := func(n int, shift float64) *sample.Frame { // a square of ten periods a screen
		c := make([]uint8, n)
		for i := range c {
			p := math.Mod((float64(i)-float64(n)/2)/float64(n)*10+shift+100, 1)
			c[i] = 60
			if p < 0.5 {
				c[i] = 190
			}
		}
		return &sample.Frame{
			WinPoints: n, TriggerAt: float64(n) / 2, SampleS: span / float64(n), Snapshot: sample.Settings{TdivS: span / 10},
			Traces: []sample.Trace{{Codes8: c, Valid: n, CodesPerDiv: 25, Format: sample.Format8}},
		}
	}
	for k := -30; k <= 30; k++ {
		shift := float64(k) / 1000 // a tenth of a mask column a step
		x := NewFrameMask()
		x.SetMask(MaskFromFrame(at(cols, shift), 0, 0.5, 0.03, 0.2, 10))
		x.SetMaskMode(MaskTest)
		for _, n := range []int{317, 700, cols, 1300, 3200, 3271, 8000} {
			if fail, _ := x.Test(at(n, shift), 0.5, false, MaskBasis{}); fail {
				t.Errorf("shift %g: the mask's own signal in %d samples fails at sample %d", shift, n, x.MaskFails()[len(x.MaskFails())-1].FailSample)
			}
			late := at(n, shift+0.4*10/float64(max(n, cols))) // placed four tenths of a sample off
			if fail, _ := x.Test(late, 0.5, false, MaskBasis{}); fail {
				t.Errorf("shift %g: the signal in %d samples fails for its placement at sample %d", shift, n, x.MaskFails()[len(x.MaskFails())-1].FailSample)
			}
			bad := at(n, shift)
			bad.Traces[0].Codes8[n*43/100] = 5
			if fail, _ := x.Test(bad, 0.5, false, MaskBasis{}); !fail {
				t.Errorf("shift %g: a fault in %d samples passes", shift, n)
			}
		}
		if c := x.Counts(); c.Skip != 0 {
			t.Errorf("shift %g: %d frames skipped", shift, c.Skip)
		}
	}
}

// The mask stands at the trigger: moved across the screen, the same signal
// passes. A frame of another trigger event or coupling is not comparable, and
// what the mask was built with is known before its test is turned on.
// TRLC-LINKS: REQ-DSO-014
func TestTheMaskGoesWithTheTrigger(t *testing.T) {
	const n = 1000
	c := make([]uint8, 3*n) // a record of three screens, the trigger in its middle
	for i := range c {
		c[i] = 60
		if i >= 3*n/2 && i < 3*n/2+130 || i%270 < 40 {
			c[i] = 190
		}
	}
	f := &sample.Frame{
		WinPoints: n, TriggerAt: 1.5 * n, SampleS: 1e-6, Snapshot: sample.Settings{TdivS: 1e-4},
		Traces: []sample.Trace{{Codes8: c, Valid: 3 * n, CodesPerDiv: 25, Format: sample.Format8}},
	}
	on := func(sl hal.Slope) MaskBasis {
		return MaskBasis{Stages: []hal.TrigStage{{Node: hal.NodeEdge, Levels: hal.Levels{Slope: sl}}}}
	}
	rise := on(hal.Rising)
	ac := on(hal.Rising)
	ac.Coupling = hal.AC
	for _, named := range []bool{true, false} { // the build's own place, or the first frame's (a mask that names none)
		x := NewFrameMask()
		m := MaskFromFrame(f, 0, .5, .03, .2, 10)
		m.PosOK = named
		x.SetMask(m)
		x.Test(f, .5, false, rise) // off: noted, not counted
		x.SetMaskMode(MaskTest)
		for _, pos := range []float64{.5, .4, .1, 0, .77, 1} {
			if fail, _ := x.Test(f, pos, false, rise); fail {
				t.Errorf("trigger at %g of the screen: the mask's own signal fails", pos)
			}
		}
		if e := x.MaskEnvelope(); !e.PosOK || e.PosFrac != .5 {
			t.Errorf("the mask stands at %g, %v", e.PosFrac, e.PosOK)
		}
		x.Test(f, .5, false, on(hal.Falling))
		x.Test(f, .5, false, ac)
		if k := x.Counts(); k.Pass != 6 || k.Fail != 0 || k.Skip != 2 {
			t.Errorf("counts %+v, want 6 passes and 2 skips", k)
		}
	}
}

// A failure keeps the screen it is on and a margin, not the whole capture,
// however deep; the ring lets go of the failures it drops.
// TRLC-LINKS: REQ-DSO-014
func TestAMaskFailureKeepsItsScreen(t *testing.T) {
	const n, w = 400000, 1000
	x := NewFrameMask()
	lo, hi := make([]uint8, w), make([]uint8, w)
	for i := range lo {
		lo[i], hi[i] = 100, 140
	}
	x.SetMask(&Mask{Lo: lo, Hi: hi, WinCols: w, TdivS: 1e-7, SampleS: 1e-9})
	x.SetMaskMode(MaskTest)
	const at = n/2 + 100
	for range 3 * MaskRingCap {
		f := maskFrame(n, 0, 120, 200, at)
		f.WinPoints = w
		if fail, _ := x.Test(f, .5, false, MaskBasis{}); !fail {
			t.Fatalf("the spike passed: %+v", x.Counts())
		}
	}
	fails := x.MaskFails()
	if len(fails) != MaskRingCap || cap(x.ring) > 2*MaskRingCap {
		t.Fatalf("%d failures kept in room for %d", len(fails), cap(x.ring))
	}
	for i, m := range fails {
		if m.Seq != uint64(2*MaskRingCap+i+1) {
			t.Errorf("failure %d is capture %d", i, m.Seq)
		}
		if len(m.C1) != 2*w || m.Valid != 2*w || m.First+m.FailSample != at || m.C1[m.FailSample] != 200 || float64(m.First)+m.EdgeX != n/2 {
			t.Fatalf("kept %d samples (valid %d) from %d on, the failure at %d, the trigger at %v", len(m.C1), m.Valid, m.First, m.FailSample, m.EdgeX)
		}
	}
	for _, c := range [][4]int{{0, 300000, 300000, 299999}, {0, 300000, 300000, 0}, {-50, 100, 60, 10}, {1000, 200000, 400000, 150000}} {
		from, to := failStretch(c[0], c[1], c[2], c[3])
		if from < 0 || to > c[2] || to-from > maskFailMost || c[3] < from || c[3] >= to {
			t.Errorf("%v: keeps [%d, %d)", c, from, to)
		}
	}
}
