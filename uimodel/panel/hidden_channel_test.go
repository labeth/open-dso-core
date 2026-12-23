// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// hiddenRig is a HAL scope with its capture loop running, and the frame it
// captured last.
// TRLC-LINKS: REQ-DSO-300
func hiddenRig(t *testing.T) (*Controller, func(newer bool) *sample.Frame, func() []int) {
	t.Helper()
	c, m, b := halRig(t, 2)
	var last atomic.Pointer[sample.Frame]
	loop, _ := engine.NewHALLoop(engine.HALConfig{
		Board: b, Instrument: m, IdleWait: time.Millisecond, WaitSlice: time.Millisecond,
		Publish: func(f *sample.Frame) { last.Store(f) },
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { loop.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	frame := func(newer bool) *sample.Frame {
		t.Helper()
		old := last.Load()
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if f := last.Load(); f != nil && (!newer || f != old) {
				return f
			}
		}
		t.Fatal("no capture")
		return nil
	}
	return c, frame, func() []int { return engine.StateRequest(m.State()).Channels }
}

// Each reader of a channel keeps it captured while it is switched off, and
// what it reads there is what it was: the record holds the line's samples,
// the measurement its value. The key's notice and the bottom bar's note name
// the reader. With the reader gone only the channel shown is captured, the
// one line a board's faster one-channel mode needs.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-008
func TestHiddenChannelStaysCapturedForItsReaders(t *testing.T) {
	for _, x := range []struct {
		name, note string
		on, off    func(c *Controller)
	}{
		{"decoder", "bus decode", func(c *Controller) {
			_ = c.setDecProto(framecalc.ProtoSPI)
		}, func(c *Controller) { _ = c.setDecProto(framecalc.ProtoOff) }},
		{"measurement", "measured", func(c *Controller) {
			c.mu.Lock()
			c.meas, c.showMeas = []measItem{{ch: 1, param: mPkpk}}, true
			c.mu.Unlock()
		}, func(c *Controller) { c.clearMeas() }},
		{"math", "math", func(c *Controller) { _ = c.setMath(1) }, func(c *Controller) { _ = c.setMath(0) }},
		{"X-Y", "X-Y", func(c *Controller) { tapKey(c, KeyF1) }, func(c *Controller) { tapKey(c, KeyF1) }},
		{"FFT source", "FFT", func(c *Controller) {
			c.SheetSet("view.fft_source", nil, "CH2")
			tapKey(c, KeyF3)
		}, func(c *Controller) { tapKey(c, KeyF1) }},
		{"super-res", "super-res", func(c *Controller) {
			c.mu.Lock()
			c.srActive, c.srCh = true, 1
			c.mu.Unlock()
		}, func(c *Controller) {
			c.mu.Lock()
			c.srActive = false
			c.mu.Unlock()
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			c, frame, asked := hiddenRig(t)
			ptp := func(f *sample.Frame) int {
				tr := f.Traces[1]
				return int(slices.Max(tr.Codes8)) - int(slices.Min(tr.Codes8))
			}
			vpp := func(f *sample.Frame) float64 {
				s := c.snap()
				a := &anaState{}
				a.g = geom{valid: framecalc.Valid(f), winCols: f.WinPoints, edgeX: f.TriggerAt, sampleS: f.SampleS, tdivS: f.Snapshot.TdivS}
				measVals(a, s, f, [maxChans]bool{false, true})
				if !a.allOK[1] {
					return math.NaN()
				}
				return a.allVals[1][mPkpk]
			}
			f := frame(true)
			swing, volts := ptp(f), vpp(f)
			if swing == 0 || !(volts > 0) {
				t.Fatalf("CH2 shown: %d codes, %g V", swing, volts)
			}
			x.on(c)
			c.chanKey(1)
			if c.TraceOn(1) {
				t.Fatal("the key left CH2 on")
			}
			if n := c.View().Notice; !strings.HasPrefix(n, "CH2 off") || !strings.HasSuffix(n, "still sampled: "+x.note) {
				t.Errorf("notice %q", n)
			}
			frame(true) // the capture the key landed in
			frame(true)
			f = frame(true)
			if got := ptp(f); got != swing || math.Abs(vpp(f)-volts) > 1e-9 {
				t.Errorf("CH2 off and read: %d codes %g V, was %d and %g", got, vpp(f), swing, volts)
			}
			if n := c.eng.Snapshot().RateNote; n != x.note || !slices.Equal(asked(), []int{0, 1}) {
				t.Errorf("note %q, captured %v", n, asked())
			}
			x.off(c)
			c.SyncLEDs() // the panel's tick
			if got := asked(); !slices.Equal(got, []int{0}) {
				t.Errorf("nothing reads CH2: captured %v", got)
			}
			for end := time.Now().Add(20 * time.Second); ptp(frame(true)) != 0 || c.eng.Snapshot().RateNote != ""; {
				if time.Now().After(end) {
					t.Fatal("CH2 is captured still")
				}
			}
		})
	}
}

// The readers that need a signal or a stored trace to set up name their
// channel too: the mask test, Bode, SOUND, a master being stacked and a
// reference compared with the trigger source.
// TRLC-LINKS: REQ-DSO-300
func TestChannelUsesNamesEveryReader(t *testing.T) {
	c, m, _ := halRig(t, 2)
	mask, bode := &engine.FrameMask{}, engine.NewBode()
	e, _ := c.eng.(halEngine)
	e.mask, e.bode = mask, bode
	c.eng = e
	_ = m.Change(func(st *instrument.State) error {
		return st.Trigger.SetSource(hal.Source{Kind: hal.Analog, Index: 1}, 2)
	})
	if u := c.channelUses(); u != ([maxChans]string{}) {
		t.Fatalf("at the start: %q", u)
	}
	for _, x := range []struct {
		want string
		set  func()
	}{
		{"compared", func() { c.ui.ws, c.refs[0].has = wsview.Compare, true }},
		{"master", func() { c.stack = &stackState{} }},
		{"mask test", func() {
			mask.SetMask(engine.BuildMaskFromEnvelope(make([]uint8, 8), make([]uint8, 8), 8, 0, 0, 1))
			mask.SetMaskMode(engine.MaskTest)
		}},
		{"Bode", func() { bode.SetBodeMode(true, 0, 1) }},
		{"sound", func() { c.viewMode = viewSound; c.snd.update(func(s *SoundSettings) { s.Ch = 1 }) }},
	} {
		x.set()
		if u := c.channelUses(); u[1] != x.want {
			t.Errorf("C2 read by %q, want %q", u[1], x.want)
		}
	}
}

// notKeeping is an engine over a board that captures only what is shown.
type notKeeping struct{ Engine }

// TRLC-LINKS: REQ-DSO-300
func (e notKeeping) ChannelUse(ch int) (string, bool) {
	why, _ := e.Engine.ChannelUse(ch)
	return why, false
}

// On a board that does not capture a hidden channel the key's notice says
// what stops with it, and the readers know that it is not captured.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-212
func TestHiddenChannelNotKeptIsSaid(t *testing.T) {
	c, _, _ := halRig(t, 2)
	c.eng = notKeeping{c.eng}
	_ = c.setDecProto(framecalc.ProtoSPI)
	c.chanKey(1)
	if n := c.View().Notice; n != "CH2 off, bus decode stops" {
		t.Errorf("notice %q", n)
	}
	if s := c.snap(); s.captured[1] || !s.captured[0] {
		t.Errorf("captured %v", s.captured)
	}
}

// The state is read for every picture, a hidden channel's use with it: that
// is worked out once for a state, and follows the next change.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-416
func TestChannelUseIsWorkedOutOnceAState(t *testing.T) {
	c, m, _ := halRig(t, 4)
	c.chanKey(1)
	c.ReadState()
	if n := LeastAllocs(c.ReadState); n != 0 {
		t.Errorf("reading the state with CH2 off allocates %g times", n)
	}
	if s := c.snap(); s.captured[1] {
		t.Error("CH2 is off and nothing reads it, yet it counts as captured")
	}
	_ = c.setDecProto(framecalc.ProtoSPI)
	c.syncUses()
	if s := c.snap(); !s.captured[1] {
		t.Error("the decoder reads CH2, which does not count as captured")
	}
	_ = m.Change(func(st *instrument.State) error { st.Uses = nil; return nil })
	if why, on := c.eng.ChannelUse(1); why != "" || on {
		t.Errorf("no reader left: %q, %v", why, on)
	}
	if why, on := c.eng.ChannelUse(4); why != "" || on {
		t.Errorf("a channel the scope has not: %q, %v", why, on)
	}
}
