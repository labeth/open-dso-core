// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A stopped record's figures follow the settings at once: it is the only frame
// there is.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-217, REQ-DSO-218
func TestAStoppedRecordsFiguresFollowTheSettings(t *testing.T) {
	mean := func(a *anaState) string { return fmt.Sprintf("%.3g V", a.allVals[0][measIndex(measMean)]) }
	for name, x := range map[string]struct {
		ws     wsview.WS
		figure func(a *anaState) string
		change func(c *Controller, e *bodeEng)
	}{
		"MEASURE, Invert":     {wsview.Measure, mean, func(c *Controller, _ *bodeEng) { c.inverts().SetInverted(0, true) }},
		"MEASURE, coupling":   {wsview.Measure, mean, func(c *Controller, _ *bodeEng) { _ = c.fe.SetCoupling(0, dsp.CoupleGND) }},
		"MEASURE, All values": {wsview.Measure, func(a *anaState) string { return strconv.FormatBool(a.allOK[1]) }, func(c *Controller, _ *bodeEng) { c.ui.measAll = true }},
		"MEASURE, a cursor": {wsview.Measure, func(a *anaState) string { return fmt.Sprintf("%.3g V", a.curV[0][0]) }, func(c *Controller, _ *bodeEng) {
			c.curT[0] += .25e-3 // half a period of the tone
		}},
		"SPECTRUM, source": {wsview.Spectrum, func(a *anaState) string { return fmt.Sprintf("C%d, %.3g dBV", a.specCh+1, a.peaks[0].DB) }, func(c *Controller, _ *bodeEng) { c.fftSrc = 1 }},
		"SPECTRUM, window": {wsview.Spectrum, func(a *anaState) string { return fmt.Sprintf("%.3g Hz", a.spec.RBWHz) }, func(c *Controller, _ *bodeEng) { c.fftWin = (c.fftWin + 1) % 3 }},
		"COMPARE, trigger source": {wsview.Compare, func(a *anaState) string { return fmt.Sprintf("%.3g V", a.refDiff[0].max) }, func(_ *Controller, e *bodeEng) {
			e.set(func(st *instrument.Stats) { st.TrigSource = 1 })
		}},
		"COMPARE, time/div": {wsview.Compare, func(a *anaState) string { return a.refDiff[0].why }, func(_ *Controller, e *bodeEng) {
			e.set(func(st *instrument.Stats) { st.TdivS = 1e-3 })
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newViewRig(t)
			c := r.c
			r.eng.set(func(st *instrument.Stats) { st.Running, st.TrigPosFrac = false, .5 })
			f := toneFrame("")
			c.mu.Lock()
			c.ui.ws, c.viewMode, c.curOn, c.curType, c.curT = x.ws, choose(x.ws == wsview.Spectrum, viewFFT, viewYT), true, 0, [2]float64{.1e-3, 1e-3}
			c.meas = []measItem{{ch: 0, param: measIndex(measMean)}}
			c.mu.Unlock()
			r.show(f)
			c.captureRefFrom(f, 0)
			c.mu.Lock()
			ref := &c.refs[0] // C1's two divisions off
			ref.cs[0] = make([]uint8, RefCols)
			c.mu.Unlock()
			c.OnFrame(f)
			figure := func() string { c.amu.Lock(); defer c.amu.Unlock(); return x.figure(&c.ana) }
			was := figure()
			c.OnFrame(f)
			if again := figure(); again != was {
				t.Fatalf("%s, then %s with nothing changed", was, again)
			}
			x.change(c, r.eng)
			c.OnFrame(f)
			if now := figure(); now == was {
				t.Errorf("it reads %s as before", now)
			}
		})
	}
}

// The difference of a capture to a reference of itself is none, however it is
// zoomed, coupled or placed now, and its half division is the one shown.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-227
func TestAReferencesDifferenceIsOfTheSignal(t *testing.T) {
	place := func(c *Controller) { // and the engine's word of it
		fe, ok := c.fe.(interface {
			SetOffset(ch int, v float64) uint16
		})
		eng, isBode := c.eng.(*bodeEng)
		if !ok || !isBode {
			t.Fatal("no offset to set")
		}
		code := fe.SetOffset(0, -2)
		eng.set(func(st *instrument.Stats) { st.OffC1 = code })
	}
	for name, x := range map[string]struct {
		before func(c *Controller)
		now    func(s *sv)
	}{
		"as it was":        {},
		"zoomed":           {nil, func(s *sv) { s.zoom, s.zoomOff = 5, .1 }},
		"trigger moved":    {nil, func(s *sv) { s.st.TrigPosFrac = .2 }},
		"AC, placed":       {func(c *Controller) { _ = c.fe.SetCoupling(0, dsp.CoupleAC); place(c) }, nil},
		"grounded, placed": {func(c *Controller) { _ = c.fe.SetCoupling(0, dsp.CoupleGND); place(c) }, nil},
		"DC, placed":       {func(c *Controller) { place(c) }, nil},
	} {
		r := newViewRig(t)
		c := r.c
		r.eng.set(func(st *instrument.Stats) { st.TrigPosFrac = .5 })
		if x.before != nil {
			x.before(c)
		}
		f := toneFrame("")
		r.show(f)
		c.captureRefFrom(f, 0)
		s, a := c.snap(), &anaState{}
		if x.now != nil {
			x.now(s)
		}
		c.refDiffFrame(a, s, f)
		if d := a.refDiff[0]; !d.ok || d.max > 1e-6 || d.pct != 100 {
			t.Errorf("%s: %+v", name, d)
		}
	}

	r := newViewRig(t)
	c := r.c
	f := toneFrame("")
	r.show(f)
	c.captureRefFrom(f, 0)
	for i := range f.Traces[0].Codes8 {
		f.Traces[0].Codes8[i] += 10 // 0.4 of a division of the range
	}
	s, a := c.snap(), &anaState{}
	rng := s.vert[0].rng
	s.vert[0].zoom, s.vert[0].vdiv = 5, rng/5
	c.refDiffFrame(a, s, f)
	if d := a.refDiff[0]; !d.ok || d.pct != 0 || math.Abs(d.max-.4*rng*s.probe[0]) > 1e-6 {
		t.Errorf("two divisions off as shown: %+v, want %g V and none within half a division", d, .4*rng*s.probe[0])
	}
}

// With the trigger at the left edge the time cursors read from there.
// TRLC-LINKS: REQ-DSO-217
func TestTimeCursorsWithTheTriggerAtTheEdge(t *testing.T) {
	for _, pos := range []float64{0, .3, 1} {
		c, eng, _ := newC(t)
		eng.set(func(st *instrument.Stats) { st.TrigPosFrac = pos })
		s := c.snap()
		if at := cursorTimeAt(s, pos); at != 0 {
			t.Errorf("trigger at %g of the screen: a cursor on it reads %g s", pos, at)
		}
	}
}

// The BODE view on the display leaves a sweep that a page armed under way.
// TRLC-LINKS: REQ-DSO-168, REQ-DSO-224
func TestLeavingBodeKeepsAPagesSweep(t *testing.T) {
	for _, page := range []bool{true, false} {
		r := newViewRig(t)
		if page {
			r.eng.SetBodeMode(true, 0, 1)
		}
		for _, mode := range []int{bodeView, bodeView, viewYT} {
			st := r.eng.Snapshot()
			r.c.fillHUDBode(&render.HUD{ViewMode: mode}, &st)
			if on := r.eng.Snapshot().BodeMode != 0; mode == bodeView && !on || mode == viewYT && on != page {
				t.Errorf("armed by the page %v, view %d: armed %v", page, mode, on)
			}
		}
	}
}

// setupEng calls between as COMPARE's averaging is being set up.
type setupEng struct {
	*fakeEng
	between func()
}

// TRLC-LINKS: REQ-DSO-218
func (e *setupEng) SetAvgCount(n int) {
	e.fakeEng.SetAvgCount(n)
	if do := e.between; do != nil {
		e.between = nil
		do()
	}
}

// A frame that comes as a master is started does not end it, and a cancel then
// leaves the acquisition as it was.
// TRLC-LINKS: REQ-DSO-218
func TestAMasterIsStartedOrCancelledWhole(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		e := &setupEng{fakeEng: newEng()}
		c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
		e.SetAvgCount(16)
		f := smallFrame()
		f.Seq = 3
		e.between = func() {
			if cancel {
				c.stackCancel("", false)
			} else {
				c.OnFrame(f)
			}
		}
		if err := c.stackStart(); err != nil {
			t.Fatal(err)
		}
		_, _, _, on := c.stackStatus()
		st := e.Snapshot()
		if on == cancel || (st.AcqMode == engine.AcqAverage) == cancel || cancel && st.AvgCount != 16 {
			t.Errorf("cancelled %v: stacking %v, mode %d, %d captures", cancel, on, st.AcqMode, st.AvgCount)
		}
	}
}

// A cancel, or Clear mask, as a master's last capture is in leaves one of the
// two, and never a mask after the clear.
// TRLC-LINKS: REQ-DSO-218, REQ-DSO-139
func TestAMasterThatEndsAsItIsCancelled(t *testing.T) {
	e := &setupEng{fakeEng: newEng()}
	c := newCtl(e, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 500e-6, t.Logf)
	c.SetFrameSource(stepFrames(func(uint64) uint64 { return 0 }))
	e.SetAcqMode(engine.AcqAverage)
	e.SetAvgCount(1)
	c.mu.Lock()
	c.stack = &stackState{n: 1, prevAvg: 16, ended: make(chan struct{})}
	c.mu.Unlock()
	cleared := make(chan struct{})
	e.between = func() { // the finish puts the acquisition back
		go func() { c.clearMask(); close(cleared) }()
		time.Sleep(50 * time.Millisecond) // it is at the finish, or through before it
	}
	f := smallFrame()
	f.Seq = 7
	c.OnFrame(f)
	<-cleared
	<-c.End() // the build under way ends
	c.mu.Lock()
	has, stack := c.ui.hasMaster, c.stack
	c.mu.Unlock()
	if st := e.Snapshot(); !has || stack != nil || st.MaskSet || st.AcqMode != 0 || st.AvgCount != 16 {
		t.Errorf("master %v, stack %v, mask %v, mode %d, %d captures", has, stack, st.MaskSet, st.AcqMode, st.AvgCount)
	}
}
