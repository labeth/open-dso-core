// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/siggen"
	"github.com/labeth/open-dso-core/streamwire"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// levelStream is a stream that reads the bus where the threshold it was
// started with lies inside the lines as they are now (lo to hi, codes), as
// the hardware's comparators do, and holds the acquisition as it runs.
type levelStream struct {
	viewStream
	m      *instrument.Model
	lo, hi atomic.Int64
	thr    []float64
	at     time.Time
}

// TRLC-LINKS: REQ-DSO-018
func (s *levelStream) Start(p engine.SerialParams, trig engine.StreamTrigger, value int, label string) error {
	s.mu.Lock()
	s.thr, s.at = append(s.thr, p.Threshold), time.Now()
	s.mu.Unlock()
	_ = s.m.Change(func(st *instrument.State) error { st.Running = false; return nil })
	return s.viewStream.Start(p, trig, value, label)
}

// TRLC-LINKS: REQ-DSO-018
func (s *levelStream) Snapshot() streamwire.View {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := streamwire.View{State: s.state, TriggerLine: -1}
	if n := len(s.thr); n > 0 && s.active {
		v.Elapsed = time.Since(s.at)
		if t := s.thr[n-1]; t > float64(s.lo.Load()) && t < float64(s.hi.Load()) {
			v.Units = 1 + uint64(v.Elapsed.Microseconds())
		}
	}
	return v
}

// TRLC-LINKS: REQ-DSO-018
func (s *levelStream) threshold() (float64, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.thr) == 0 {
		return 0, 0
	}
	return s.thr[len(s.thr)-1], len(s.thr)
}

// settleRig is a scope on the simulated board with an SPI bus (data CH1,
// clock CH2) whose lines sit off volts high until the returned settle.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-136
func settleRig(t *testing.T, off float64) (c *Controller, s *levelStream, settle func(off float64)) {
	t.Helper()
	bank := siggen.NewBank(2)
	settle = func(off float64) {
		if err := bank.SetBus(siggen.Bus{
			Kind: "spi", Lines: map[string]int{"clk": 1, "mosi": 0}, Rate: 1e6, Vpp: 3, Offset: 1.5 + off,
			Opts: map[string]string{"data": "a53c"},
		}); err != nil {
			t.Error(err)
		}
	}
	settle(off)
	b, err := simboard.New(simboard.Config{Signals: bank, CodesPerDiv: 25, FrameInterval: 5 * time.Millisecond, Profile: hal.Profile{
		Channels: 2, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
		Rates: []hal.Rate{{SamplesPerS: 1e9, MaxChannels: 2}}, MaxDepth: 100000,
		Display:  hal.DisplaySpec{W: 800, H: 480, Format: hal.RGB565, DivsH: 10, DivsV: 8},
		Timebase: hal.TimebaseSpec{TdivS: []float64{1e-6, 2e-6, 5e-6, 1e-5, 2e-5, 5e-5, 1e-4}},
		Inputs:   hal.InputSpec{Keys: []string{"run"}, Knobs: []string{"tdiv"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ch := hal.Channel{On: true, VoltsDiv: 1, OffsetV: -1.5, Probe: 1, Impedance: 1e6}
	m := instrument.New(instrument.State{TimeDivS: 5e-6, Running: true, Channels: []hal.Channel{ch, ch}}, nil)
	h := NewHALScope(m, b, "open-dso test scope")
	m.SetTimebases(h.Tdivs())
	c = New(h.Engine(), h.Analog(), h.Levels(), h.Hardware(), h.Tdivs(), 5e-6, t.Logf)
	var last atomic.Pointer[sample.Frame]
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(last.Load()) })
	loop, _ := engine.NewHALLoop(engine.HALConfig{
		Board: b, Instrument: m, IdleWait: time.Millisecond, WaitSlice: time.Millisecond,
		Publish: func(f *sample.Frame) { last.Store(f) },
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { loop.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	s = &levelStream{m: m}
	s.lo.Store(0)
	s.hi.Store(0)
	c.SetDecodeStream(s)
	c.mu.Lock()
	c.decProto, c.decChA, c.decChB = framecalc.ProtoSPI, 1, 0
	c.mu.Unlock()
	return c, s, settle
}

// waitFor polls ok for up to d.
// TRLC-LINKS: REQ-DSO-018
func waitFor(d time.Duration, ok func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return false
}

// settledCodes are the clock line's levels with nothing off.
// TRLC-LINKS: REQ-DSO-018
func settledCodes(t *testing.T, c *Controller) (lo, hi int64) {
	t.Helper()
	if !waitFor(10*time.Second, func() bool {
		lo, hi = 0, 0
		c.frameFn(func(f *sample.Frame) {
			if f != nil && len(f.Codes8(1)) > 0 {
				lo, hi = 255, 0
				for _, v := range f.Codes8(1)[:f.Len()] {
					lo, hi = min(lo, int64(v)), max(hi, int64(v))
				}
			}
		})
		return hi-lo > 20
	}) {
		t.Fatal("no clock captured")
	}
	return lo + 2, hi - 2
}

// A Stream view restored as the scope starts reads its bus though the first
// captures show the lines off their place: their offset settles a moment
// after the scope does. Its threshold was read off the first capture there
// was, above the settled clock, and the stream read nothing for a minute.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-136, REQ-DSO-228
func TestRestoredStreamWaitsForTheLinesToSettle(t *testing.T) {
	c, _, _ := settleRig(t, 0)
	lo, hi := settledCodes(t, c)

	c, s, settle := settleRig(t, 2.9)
	s.lo.Store(lo)
	s.hi.Store(hi)
	if l, _ := settledCodes(t, c); l <= hi-30 { // the rig's own proof: a threshold of now is no use later
		t.Fatalf("the unsettled clock is at %d, the settled one %d to %d", l, lo, hi)
	}
	time.AfterFunc(120*time.Millisecond, func() { settle(0) })
	c.mu.Lock()
	c.ui.ws, c.ui.busStream = wsview.Bus, true // as applyUILocked leaves it
	c.mu.Unlock()
	c.syncStreamView()
	if !waitFor(10*time.Second, func() bool { return s.Snapshot().Units > 0 }) {
		thr, n := s.threshold()
		t.Fatalf("the stream reads nothing: %d starts, threshold %.0f, the clock from %d to %d", n, thr, lo, hi)
	}
	if _, n := s.threshold(); n != 1 {
		t.Errorf("%d starts, want 1", n)
	}
}

// A stream that reads nothing, its lines moved since it started, reads its
// levels again after a few seconds; one whose captures hold nothing of the
// bus goes on with the levels it had, and says what it waits for.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestStreamThatReadsNothingReadsItsLevelsAgain(t *testing.T) {
	was := streamQuietAfter
	streamQuietAfter = [...]time.Duration{300 * time.Millisecond, 600 * time.Millisecond, time.Second}
	defer func() { streamQuietAfter = was }()
	c, _, _ := settleRig(t, 0)
	lo, hi := settledCodes(t, c)

	c, s, settle := settleRig(t, 2.9)
	s.lo.Store(lo)
	s.hi.Store(hi)
	settledCodes(t, c)
	c.mu.Lock()
	c.ui.ws, c.ui.busStream = wsview.Bus, true
	c.mu.Unlock()
	c.syncStreamView()
	if !waitFor(10*time.Second, s.Active) {
		t.Fatal("no stream")
	}
	settle(0) // only now
	tick := func(ok func() bool) bool {
		return waitFor(20*time.Second, func() bool { c.checkStream(); return ok() })
	}
	if !tick(func() bool { return s.Snapshot().Units > 0 }) {
		thr, n := s.threshold()
		t.Fatalf("still nothing: %d starts, threshold %.0f, the clock from %d to %d", n, thr, lo, hi)
	}
	_, n := s.threshold()
	for range 50 {
		c.checkStream()
	}
	if _, now := s.threshold(); now != n {
		t.Error("a stream that reads was started again")
	}

	// the bus gone quiet, a stream that has read nothing yet waits on the
	// levels it had
	thr, _ := s.threshold()
	s.lo.Store(0)
	s.hi.Store(0)
	settle(40) // far off the converter's range: no edge
	if !tick(func() bool {
		v, _ := c.StreamStatus()
		return strings.Contains(v.Note, "waits for the bus") && s.Active()
	}) {
		v, _ := c.StreamStatus()
		t.Fatalf("a quiet bus: %+v", v)
	}
	if now, _ := s.threshold(); now != thr {
		t.Errorf("a quiet bus: threshold %.0f, was %.0f", now, thr)
	}
}

// A capture that waited in the pipeline while the lines moved does not vouch
// for the one before it: both are of the moment the scope started.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-222
func TestSettledDecodeWantsALaterCapture(t *testing.T) {
	eng := newEng()
	c := newCtl(eng, &fakeFE{idx: [2]int{8, 8}}, testTdivs, 50e-6, t.Logf)
	eng.SetRunning(true)
	t0 := time.Now()
	seq := func() uint64 { // the second capture comes just before the wait ends, the settled ones after it
		switch d := time.Since(t0); {
		case d < streamSettle-10*time.Millisecond:
			return 1
		case d < streamSettle+60*time.Millisecond:
			return 2
		default:
			return 3 + uint64((d-streamSettle)/(20*time.Millisecond)) //nolint:gosec // G115: past the case above, positive
		}
	}
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(&sample.Frame{Seq: seq()}) })
	read := func() (decode.Result, float64, bool) {
		if seq() <= 2 {
			return decode.Result{OK: true, Thr: 202}, 1e-6, true
		}
		return decode.Result{OK: true, Thr: 128}, 1e-6, true
	}
	r, dt, _ := read()
	if r, _ = c.settledDecode(r, dt, read, func() bool { return true }); r.Thr != 128 {
		t.Fatalf("threshold %.0f, of the captures before the lines settled", r.Thr)
	}
}
