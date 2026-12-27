// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/siggen"
	"github.com/labeth/open-dso-core/streamview"
	"github.com/labeth/open-dso-core/streamwire"
)

// tdivRigs counts the rigs made: each samples a little faster than the one before,
// for the decodes framecalc keeps go by a frame's number, sample time and settings,
// and are of the one scope a process has.
var tdivRigs atomic.Int64

// tdivRig is a scope on the simulated board, its record too short for a bus at
// the slow time/divs, with bus on its inputs and a stream of src.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func tdivRig(t *testing.T, bus siggen.Bus, tdiv float64) (*Controller, *instrument.Model, Stream) {
	t.Helper()
	bank := siggen.NewBank(2)
	if err := bank.SetBus(bus); err != nil {
		t.Fatal(err)
	}
	b, err := simboard.New(simboard.Config{Signals: bank, CodesPerDiv: 25, FrameInterval: 5 * time.Millisecond, Profile: hal.Profile{
		Channels: 2, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
		Rates: []hal.Rate{{SamplesPerS: 1e9 + 1e4*float64(tdivRigs.Add(1)), MaxChannels: 2}}, MaxDepth: 100000,
		Display:  hal.DisplaySpec{W: 800, H: 480, Format: hal.RGB565, DivsH: 10, DivsV: 8},
		Timebase: hal.TimebaseSpec{TdivS: []float64{1e-6, 1e-5, 2e-5, 5e-5, 1e-4, 2e-4, 5e-4, 1e-3, 1e-2, .1, .2, 1, 5}},
		Inputs:   hal.InputSpec{Keys: []string{"run"}, Knobs: []string{"tdiv"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ch := hal.Channel{On: true, VoltsDiv: 1, OffsetV: -1.5, Probe: 1, Impedance: 1e6}
	m := instrument.New(instrument.State{TimeDivS: tdiv, Running: true, Channels: []hal.Channel{ch, ch}}, nil)
	h := NewHALScope(m, b, "open-dso test scope")
	m.SetTimebases(h.Tdivs())
	var last atomic.Pointer[sample.Frame]
	loop, cycle := engine.NewHALLoop(engine.HALConfig{
		Board: b, Instrument: m, IdleWait: time.Millisecond, WaitSlice: time.Millisecond,
		Publish: func(f *sample.Frame) { last.Store(f) },
	})
	h.WithCycle(cycle)
	c := New(h.Engine(), h.Analog(), h.Levels(), h.Hardware(), h.Tdivs(), tdiv, t.Logf)
	c.SetFrameSource(func(fn func(*sample.Frame)) { fn(last.Load()) })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { loop.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	s := streamview.New(&shortSource{eng: c.eng}, t.Logf)
	t.Cleanup(s.Stop)
	c.SetDecodeStream(s)
	return c, m, s
}

// uartBus is a line of UART characters on CH1.
// TRLC-LINKS: REQ-DSO-018
func uartBus(rate float64) siggen.Bus {
	return siggen.Bus{Kind: "uart", Lines: map[string]int{"tx": 0}, Rate: rate, Vpp: 3, Offset: 1.5, Opts: map[string]string{"data": "48692055aa0ff00a"}}
}

// streamState polls the stream's checks until it is in state w.
// TRLC-LINKS: REQ-DSO-018
func streamState(c *Controller, s Stream, w streamwire.State) func() bool {
	return func() bool { c.checkStream(); return s.Snapshot().State == w }
}

// A bus's stream starts at every time/div the scope offers: the captures its
// levels are read from are taken at one that shows the bus, and the time/div the
// user set is back when it streams. (On the CML+ at 200 ms/div, 2.1 samples a bit,
// it waited for ever: "no captures come to read the levels of UART 115200 8N1
// on C1".)
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-222, REQ-DSO-228
func TestAStreamStartsAtAnyTimePerDivision(t *testing.T) {
	uart := func(c *Controller) { c.decProto, c.decBaud, c.decChA = framecalc.ProtoUART, 115200, 0 }
	slow := func(c *Controller) { c.decProto, c.decBaud, c.decChA = framecalc.ProtoUART, 9600, 0 }
	i2c := func(c *Controller) { c.decProto, c.decChA, c.decChB = framecalc.ProtoI2C, 0, 1 }
	i2cBus := siggen.Bus{Kind: "i2c", Lines: map[string]int{"scl": 0, "sda": 1}, Rate: 4e5, Vpp: 3, Offset: 1.5, Opts: map[string]string{"data": "a53c"}}
	for name, tc := range map[string]struct {
		bus  siggen.Bus
		set  func(*Controller)
		tdiv float64
	}{
		"UART 115200 at 200 ms": {uartBus(115200), uart, .2},
		"UART 115200 at 5 s":    {uartBus(115200), uart, 5},
		"UART 115200 at 1 us":   {uartBus(115200), uart, 1e-6},
		"UART 9600 at 1 us":     {uartBus(9600), slow, 1e-6},
		"I2C 400k at 200 ms":    {i2cBus, i2c, .2},
		"I2C 400k at 1 us":      {i2cBus, i2c, 1e-6},
	} {
		t.Run(name, func(t *testing.T) {
			c, m, s := tdivRig(t, tc.bus, tc.tdiv)
			c.mu.Lock()
			tc.set(c)
			c.mu.Unlock()
			showStream(c)
			if !waitFor(2*time.Minute, streamState(c, s, streamwire.Streaming)) {
				t.Fatalf("no stream: %+v", s.Snapshot())
			}
			if got := m.State().TimeDivS; math.Abs(got-tc.tdiv) > 1e-6*tc.tdiv {
				t.Errorf("the scope is left at %g s/div, the user set %g", got, tc.tdiv)
			}
		})
	}
}

// Where the bus is not on the line a stream asked for at a slow time/div is
// refused in the end and says so; it does not wait for captures that come.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestAStreamAtASlowTimePerDivisionSaysThatTheBusIsNotThere(t *testing.T) {
	c, m, s := tdivRig(t, siggen.Bus{Kind: "spi", Lines: map[string]int{"clk": 1, "mosi": 0}, Rate: 1e6, Vpp: .01, Offset: 0, Opts: map[string]string{"data": "a53c"}}, .2)
	c.mu.Lock()
	c.decProto, c.decBaud, c.decChA = framecalc.ProtoUART, 115200, 0
	c.mu.Unlock()
	showStream(c)
	if !waitFor(3*time.Minute, func() bool { c.checkStream(); v := s.Snapshot(); return v.State == streamwire.Failed && !v.Waits }) {
		t.Fatalf("still not said: %+v", s.Snapshot())
	}
	if v := s.Snapshot(); !strings.Contains(v.Err, "no UART 115200 8N1 on C1 decoded") {
		t.Errorf("it says %q", v.Err)
	}
	if got := m.State().TimeDivS; got != .2 {
		t.Errorf("the scope is left at %g s/div", got)
	}
}

// A scope in Normal whose trigger does not come sends no captures: the stream
// says that, waits, and starts once they come.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-228
func TestAStreamThatWaitsForTheTriggerSaysSo(t *testing.T) {
	c, m, s := tdivRig(t, uartBus(115200), .2)
	if !waitFor(time.Minute, func() bool { return c.frameSeq() > 0 }) {
		t.Fatal("no capture")
	}
	c.eng.SetNorm(true)
	c.lv.SetTrigLevel(3.9, 0) // over the line
	c.mu.Lock()
	c.decProto, c.decBaud, c.decChA = framecalc.ProtoUART, 115200, 0
	c.mu.Unlock()
	showStream(c)
	if !waitFor(2*time.Minute, streamState(c, s, streamwire.Failed)) {
		t.Fatalf("not refused: %+v", s.Snapshot())
	}
	waits(t, c, "the scope waits for its trigger")
	if got := m.State().TimeDivS; got != .2 {
		t.Errorf("the scope waits at %g s/div", got)
	}
	c.lv.SetTrigLevel(1.5, 0)
	if !waitFor(2*time.Minute, streamState(c, s, streamwire.Streaming)) {
		t.Fatalf("the trigger comes: %+v", s.Snapshot())
	}
}

// A setting made while the levels are read is made on the user's time/div, not
// on the one they are read at, and the stream starts all the same.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-212, REQ-DSO-228
func TestATimePerDivisionSetWhileTheLevelsAreReadStays(t *testing.T) {
	c, m, s := tdivRig(t, uartBus(115200), .2)
	c.mu.Lock()
	c.decProto, c.decBaud, c.decChA = framecalc.ProtoUART, 115200, 0
	c.mu.Unlock()
	showStream(c)
	if !waitFor(time.Minute, func() bool { return m.State().TimeDivS < .1 }) {
		t.Fatal("the levels are read at the time/div set")
	}
	if c.leaveKnob(KnobTdiv) {
		t.Fatal("the knob does not turn")
	}
	if err := c.stepTdiv(1); err != nil {
		t.Fatal(err)
	}
	if got := m.State().TimeDivS; got != 1 {
		t.Fatalf("a step slower than 200 ms/div is %g s/div", got)
	}
	if !waitFor(2*time.Minute, streamState(c, s, streamwire.Streaming)) {
		t.Fatalf("no stream: %+v", s.Snapshot())
	}
	if got := m.State().TimeDivS; got != 1 {
		t.Errorf("the scope is left at %g s/div", got)
	}
}
