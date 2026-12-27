// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// The trigger channel's frequency is in every screen's view, the focus view
// and a scope with that channel off included: of the hardware counter where
// it counts that channel, else of the record; a frame passed over by the
// pacing is measured when it stays.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-009
func TestTriggerFrequencyOnEveryScreen(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	if got := c.View().TrigFreq; got != "— Hz" {
		t.Errorf("before a frame: %q", got)
	}
	for i := range softkeys {
		tapKey(c, softkeys[i])
		r.clk.advance(time.Second)
		r.show(toneFrame(""))
		for _, focus := range []bool{false, true} {
			if focus {
				tapKey(c, KeyDisplay)
			}
			if v := c.View(); v.TrigFreq != "1.00 kHz" || v.TrigCh != 0 {
				t.Errorf("%s, focus %v: CH%d %q", wsview.Names[i], focus, v.TrigCh+1, v.TrigFreq)
			}
		}
	}
	r.eng.set(func(st *instrument.Stats) {
		st.Counter = &instrument.CounterReading{Source: 0, FreqHz: 2e6, Valid: true}
	})
	if got := c.View().TrigFreq; got != "2.00 MHz" {
		t.Errorf("the hardware counter: %q", got)
	}
	r.eng.set(func(st *instrument.Stats) { st.Counter = &instrument.CounterReading{Source: 1, FreqHz: 5, Valid: true} })
	if got := c.View().TrigFreq; got != "1.00 kHz" {
		t.Errorf("the counter on another channel: %q", got)
	}

	c.amu.Lock()
	c.ana.trig.hz = 0
	c.amu.Unlock()
	f := toneFrame("")
	r.show(f) // too soon after the last
	if got := c.View().TrigFreq; got != "— Hz" {
		t.Fatalf("not paced: %q", got)
	}
	r.clk.advance(trigFreqEvery)
	c.OnFrame(f)
	if got := c.View().TrigFreq; got != "1.00 kHz" {
		t.Errorf("a frame that stays: %q", got)
	}
}

// Readings are stale while the scope waits: at once with a Single armed, in
// NORMAL once a capture is overdue, never stopped or running freely.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-011
func TestReadingsStaleWhileWaiting(t *testing.T) {
	r := newViewRig(t)
	we := &waitEng{fakeEng: r.eng.fakeEng}
	c := r.c
	c.eng = we
	for _, x := range []struct {
		name              string
		run, single, norm bool
		since             time.Duration
		want              bool
	}{
		{"Auto", true, false, false, 9 * time.Second, false},
		{"Normal, triggering", true, false, true, time.Millisecond, false},
		{"Normal, waiting", true, false, true, 9 * time.Second, true},
		{"Single armed", true, true, true, time.Millisecond, true},
		{"stopped", false, false, true, 9 * time.Second, false},
	} {
		r.eng.set(func(st *instrument.Stats) { st.Running, st.Single, st.Norm = x.run, x.single, x.norm })
		we.since = x.since
		if got := c.View().Stale; got != x.want {
			t.Errorf("%s: stale %v", x.name, got)
		}
	}
	// nearly every trigger dropped: the notice stands and the scope waits, also
	// just after a good one
	r.eng.set(func(st *instrument.Stats) { st.Running, st.Norm, st.TrigRejected = true, true, true })
	we.since = time.Millisecond
	if v := c.View(); !v.Stale || v.Notice == "" {
		t.Errorf("triggers dropped: stale %v, notice %q", v.Stale, v.Notice)
	}
}

// A byte with a framing error marks its packet, in the strip and the list.
// TRLC-LINKS: REQ-DSO-214
func TestPacketWithABadByteIsMarked(t *testing.T) {
	q := Packet{Bytes: []byte{1, 2}, ByteErr: []bool{false, true}, Complete: true}
	marks, _ := (&anaState{}).packetMarks([]Packet{q, {Bytes: []byte{3}, ByteErr: []bool{false}}}, -1, busWant{addr: -1, rw: 2})
	if !marks[0].Err || marks[1].Err {
		t.Errorf("marks %+v", marks)
	}
	if bl := busLineOf(&busLineMem{}, busListLine{}, q, -1, false, busWant{addr: -1, rw: 2}, "uart"); !bl.Bad || bl.Fault != "" {
		t.Errorf("line %+v", bl)
	}
}

// NORMAL with nothing new to show says why where it knows: the board's
// triggers all dropped as noise, for the level only touches the signal, or a
// level off the screen. Not in AUTO, and a tool's
// notice shows first.
// TRLC-LINKS: REQ-DSO-211, REQ-DSO-011
func TestNormalSaysWhyTheLevelShowsNothing(t *testing.T) {
	r := newViewRig(t)
	we := &waitEng{fakeEng: r.eng.fakeEng, since: 9 * time.Second}
	c := r.c
	c.eng = we
	const edge = "Trigger level at the signal's edge: move it into the signal"
	r.eng.set(func(st *instrument.Stats) { st.Running, st.Norm, st.TrigRejected = true, true, true })
	if got := c.View().Notice; got != edge {
		t.Errorf("every trigger dropped: %q", got)
	}
	r.eng.set(func(st *instrument.Stats) { st.Norm = false })
	if got := c.View().Notice; got != "" {
		t.Errorf("AUTO: %q", got)
	}
	r.eng.set(func(st *instrument.Stats) { st.Norm = true })
	we.since = time.Millisecond
	if got := c.View().Notice; got != edge {
		t.Errorf("a good capture between the dropped ones: %q", got)
	}
	we.since = 9 * time.Second
	r.eng.set(func(st *instrument.Stats) { st.TrigRejected = false })
	if got := c.View().Notice; got != "" {
		t.Errorf("a level inside the screen and no trigger: %q", got)
	}
	s := c.snapLent()
	vdiv := s.vert[0].vdiv * s.probe[0]
	s.release()
	c.lv.SetTrigLevel(7*vdiv, 0)
	if got := c.View().Notice; !strings.HasPrefix(got, "Trigger level ") || !strings.HasSuffix(got, " is off the screen") {
		t.Errorf("a level seven divisions up: %q", got)
	}
	c.toast("Saved", time.Second)
	if got := c.View().Notice; got != "Saved" {
		t.Errorf("a tool's notice: %q", got)
	}
}

// noisyBoard is a board whose edge trigger names its place to a record word
// of two samples, its screen a raw window about the trigger, and that fires at
// whatever level: a comparator on raw codes at a signal's rail.
type noisyBoard struct{ *halfake.Board }

type noisyReadout struct{ hal.Readout }

// TRLC-LINKS: REQ-DSO-011
func (noisyReadout) ScreenWindow(hal.ScreenRequest) (hal.Window, error) {
	return hal.Window{Role: hal.Main, StartSample: -500, Span: 1000, Want: sample.RawFullRate}, nil
}

// TRLC-LINKS: REQ-DSO-011
func (b noisyBoard) Readout() hal.Readout { return noisyReadout{b.Board.Readout()} }

// TRLC-LINKS: REQ-DSO-011
func (b noisyBoard) Profile() hal.Profile {
	p := b.Board.Profile()
	p.TriggerIndex = 2
	return p
}

// The capture loop itself, on a steady signal with the level just over its
// top: the board fires, every capture is dropped, NORMAL shows nothing new,
// and the screen says why; the level moved into the signal, the captures come
// and the notice goes.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016, REQ-DSO-211
func TestALevelAtTheSignalsEdgeIsSaidInNormal(t *testing.T) {
	ch := hal.Channel{On: true, VoltsDiv: 1, Probe: 1, Impedance: 1e6}
	s := instrument.State{Channels: []hal.Channel{ch, ch}, TimeDivS: 1e-6, Sweep: hal.Auto, Running: true}
	s.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	m := instrument.New(s, nil)
	b := noisyBoard{halfake.New(halfake.Config{Channels: 2})}
	loop, cycle := engine.NewHALLoop(engine.HALConfig{Board: b, Instrument: m, IdleWait: time.Millisecond, WaitSlice: time.Millisecond, Publish: func(*sample.Frame) {}})
	scope := NewHALScope(m, b, "test").WithCycle(cycle)
	c := New(scope.Engine(), scope.Analog(), scope.Levels(), scope.Hardware(), scope.Tdivs(), 1e-6, t.Logf)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { loop.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	const edge = "Trigger level at the signal's edge: move it into the signal"
	says := func(want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if got = c.View().Notice; got == want && m.Snapshot().Published > 0 {
				return
			}
		}
		t.Fatalf("notice %q, want %q; %+v", got, want, m.Snapshot())
	}
	says("")
	m.SetTrigLevel(2.5) // the square's top is two divisions up
	m.SetNorm(true)
	says(edge)
	m.SetTrigLevel(0)
	says("")
}

// BUS lists the packet the record cuts beside the whole ones, marked, and says
// that a trace it reads is clipped in place of an OK on every packet.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-214
func TestBusListMarksCutAndClipped(t *testing.T) {
	r := newViewRig(t)
	c := r.c
	press(t, c, "f2")
	c.mu.Lock()
	c.decProto, c.decBaud, c.decChA = framecalc.ProtoUART, 115200, 0
	c.mu.Unlock()
	said := func(f *sample.Frame) (string, string) {
		r.show(f)
		b := c.View().Bus
		var s strings.Builder
		for _, ln := range b.Lines {
			fmt.Fprintf(&s, "%d %s %s; ", ln.Num, strings.Join(ln.Hex, " "), ln.Doubt)
		}
		return s.String(), b.Caption
	}
	const listed = "1 48 69 21 ; 2 48 69 21 ; 3 48 Cut; "
	if s, over := said(uartFrame([]string{"Hi!"}, 115200, 150e-6, 100e-9, 11500)); s != listed || over != "3 packets, 1 cut" {
		t.Errorf("listed %q, caption %q", s, over)
	}
	f := uartFrame([]string{"Hi!"}, 115200, 150e-6, 100e-9, 11500)
	for i, x := range f.Traces[0].Codes8 {
		if x > 128 {
			f.Traces[0].Codes8[i] = 255
		}
	}
	if s, over := said(f); !strings.HasPrefix(s, "1 48 69 21 Clipped; ") || over != "3 packets, 1 cut, CH1 clipped" {
		t.Errorf("clipped: listed %q, caption %q", s, over)
	}
}
