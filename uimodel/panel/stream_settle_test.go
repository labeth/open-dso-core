// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
	most, fresh := streamSettleMax, streamFresh
	streamSettleMax, streamFresh = time.Minute, time.Minute // the captures decide, not the PC's load
	defer func() { streamSettleMax, streamFresh = most, fresh }()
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
	if !waitFor(2*time.Minute, func() bool { return s.Snapshot().Units > 0 }) {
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
	synctest.Test(t, func(t *testing.T) {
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
				return 3 + uint64((d-streamSettle)/(20*time.Millisecond))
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
	})
}

// runningStream is settleRig with its Stream view reading the bus.
// TRLC-LINKS: REQ-DSO-018
func runningStream(t *testing.T) (*Controller, *levelStream, func(func() bool) bool) {
	t.Helper()
	c, s, _ := settleRig(t, 0)
	lo, hi := settledCodes(t, c)
	s.lo.Store(lo)
	s.hi.Store(hi)
	c.mu.Lock()
	c.ui.ws, c.ui.busStream = wsview.Bus, true
	c.mu.Unlock()
	c.syncStreamView()
	tick := func(ok func() bool) bool {
		return waitFor(20*time.Second, func() bool { c.checkStream(); return ok() })
	}
	if !tick(func() bool { return s.Snapshot().Units > 0 }) {
		t.Fatal("the stream reads nothing")
	}
	for range 5 {
		c.checkStream()
	}
	return c, s, tick
}

// A stream that reads and then has a line's offset or volts per division
// changed has a threshold of codes that mean other volts: it reads its levels again on the
// settings there are now, once, and says so. It did so only while it had read nothing at
// all.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestStreamReadsItsLevelsAgainAfterItsLineMoved(t *testing.T) {
	c, s, tick := runningStream(t)
	thr, n := s.threshold()
	c.fe.SetProbe(1, 1) // no change
	for range 20 {
		c.checkStream()
		time.Sleep(20 * time.Millisecond)
	}
	if _, now := s.threshold(); now != n {
		t.Fatal("started again with nothing changed")
	}
	c.lv.SetOffset(1, -.5) // the line a division higher
	if !tick(func() bool { now, k := s.threshold(); return k == n+1 && math.Abs(now-thr) > 5 }) {
		now, k := s.threshold()
		t.Fatalf("%d starts (were %d), threshold %.0f, was %.0f", k, n, now, thr)
	}
	said := func() bool { v, _ := c.StreamStatus(); return strings.Contains(v.Note, "levels read again") }
	if !tick(said) { // the panel's note follows the instrument's start
		v, _ := c.StreamStatus()
		t.Errorf("the pane says %q", v.Note)
	}
	for range 50 {
		c.checkStream()
		time.Sleep(20 * time.Millisecond)
	}
	if _, k := s.threshold(); k != n+1 {
		t.Errorf("%d starts, want %d", k, n+1)
	}
}

// errorEnds ends the stream as the hardware ends one on a decode error.
// TRLC-LINKS: REQ-DSO-018
func (s *levelStream) errorEnds() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active, s.state = false, streamwire.Triggered
}

// A stream set to stop on an error survives a change of its line's V/div: the
// error the switching relays make is not the bus's, and it starts again. One
// that ended on an error of the bus keeps its record through any change.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestStopOnErrorOutlivesAVdivChange(t *testing.T) {
	for _, own := range []bool{false, true} {
		t.Run(choose(own, "the bus's own error", "the relays'"), func(t *testing.T) {
			c, s, tick := runningStream(t)
			c.mu.Lock()
			c.decTrig = 2
			c.mu.Unlock()
			_, n := s.threshold()
			if own {
				s.errorEnds()
				c.checkStream()
			}
			c.setVdivV(1, 2)
			if !own {
				s.errorEnds()
			}
			if own {
				for range 60 {
					c.checkStream()
					time.Sleep(20 * time.Millisecond)
				}
				if _, k := s.threshold(); k != n || s.Active() {
					t.Fatalf("%d starts, were %d: the record of the bus's error is gone", k, n)
				}
				return
			}
			if !tick(func() bool { _, k := s.threshold(); return k == n+1 && s.Active() }) {
				_, k := s.threshold()
				t.Fatalf("%d starts, were %d: the change ended the stream", k, n)
			}
		})
	}
}

// What a stream's counts say of its levels: units that came and turn to
// errors, or stop while the counter still finds edges on the line, lost
// them; a bus that rests, one with some errors, and one that never read well
// did not.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestStreamHealth(t *testing.T) {
	type obs struct{ units, errs uint64 }
	for name, c := range map[string]struct {
		obs   []obs
		edges bool
		want  int // the observation that says lost, -1 none
	}{
		"turns to errors":       {[]obs{{100, 0}, {200, 1}, {300, 90}}, false, 2},
		"stops, the line lives": {[]obs{{100, 0}, {100, 0}}, true, 1},
		"rests":                 {[]obs{{100, 0}, {100, 0}, {100, 0}}, false, -1},
		"some errors":           {[]obs{{100, 0}, {200, 20}, {300, 45}}, true, -1},
		"wrong from the start":  {[]obs{{100, 90}, {200, 180}, {300, 270}}, true, -1},
		"a few units":           {[]obs{{100, 0}, {103, 3}}, true, -1},
	} {
		var h streamHealth
		got := -1
		for i, o := range c.obs {
			if h.lost(o.units, o.errs, c.edges, time.Duration(i+1)*streamHealthEvery) && got < 0 {
				got = i
			}
		}
		if got != c.want {
			t.Errorf("%s: lost at %d, want %d", name, got, c.want)
		}
	}
}
