// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/render"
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
	return c, frame, func() []int { return m.State().Request().Channels }
}

// A channel switched off stops being sampled at once, whatever reads it:
// each reader ends, the notice says which, and with the channel on again the
// readers stay off.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-212
func TestAChannelSwitchedOffStopsItsReaders(t *testing.T) {
	mask, bode := &engine.FrameMask{}, engine.NewBode()
	for _, x := range []struct {
		name, said string
		on         func(c *Controller)
		reading    func(c *Controller) bool
	}{
		{
			"decoder", "bus decode off", func(c *Controller) { _ = c.setDecProto(framecalc.ProtoSPI) },
			func(c *Controller) bool { return c.decProto != framecalc.ProtoOff },
		},
		{"math", "math off", func(c *Controller) { _ = c.setMath(1) }, func(c *Controller) bool { return c.mathMode != 0 }},
		{"X-Y", "X-Y off", func(c *Controller) { tapKey(c, KeyF1) }, func(c *Controller) bool { return c.viewMode == viewXY }},
		{"FFT source", "FFT on CH1", func(c *Controller) {
			c.SheetSet("view.fft_source", nil, "CH2")
			tapKey(c, KeyF3)
		}, func(c *Controller) bool { return c.fftSrc == 1 }},
		{"super-res", "super-res off", func(c *Controller) {
			c.mu.Lock()
			c.srActive, c.srCh = true, 1
			c.mu.Unlock()
		}, func(c *Controller) bool { return c.srActive }},
		{"master", "master off", func(c *Controller) {
			c.mu.Lock()
			c.stack = &stackState{src: 1}
			c.mu.Unlock()
		}, func(c *Controller) bool { return c.stack != nil }},
		{"mask test", "mask test off", func(c *Controller) {
			mask.SetMask(engine.BuildMaskFromEnvelope(make([]uint8, 8), make([]uint8, 8), 8, 1, 0, 1))
			c.eng.SetMaskMode(engine.MaskTest)
		}, func(*Controller) bool { return mask.MaskMode() != 0 }},
		{
			"Bode", "Bode off", func(*Controller) { bode.SetBodeMode(true, 0, 1) },
			func(c *Controller) bool { return c.eng.Snapshot().BodeMode == engine.BodeOn },
		},
		{"sound", "sound off", func(c *Controller) {
			c.snd.update(func(s *SoundSettings) { s.Ch = 1 })
			_ = c.setView(viewSound)
		}, func(c *Controller) bool { return c.viewMode == viewSound }},
	} {
		t.Run(x.name, func(t *testing.T) {
			c, _, asked := hiddenRig(t)
			e, _ := c.eng.(halEngine)
			e.mask, e.bode = mask, bode
			c.eng = e
			x.on(c)
			c.SyncLEDs() // the panel's tick
			if !x.reading(c) || !slices.Equal(asked(), []int{0, 1}) {
				t.Fatalf("not reading CH2; sampled %v", asked())
			}
			c.chanKey(1)
			if n := c.View().Notice; !strings.HasPrefix(n, "CH2 off") || !strings.Contains(n, x.said) {
				t.Errorf("notice %q, want %q in it", n, x.said)
			}
			if x.reading(c) || !slices.Equal(asked(), []int{0}) || c.TraceOn(1) {
				t.Errorf("CH2 off: read still %v, sampled %v", x.reading(c), asked())
			}
			c.SyncLEDs()
			c.chanKey(1)
			c.SyncLEDs()
			if x.reading(c) || !c.TraceOn(1) {
				t.Errorf("CH2 on again: read again %v, on %v", x.reading(c), c.TraceOn(1))
			}
			if n := c.View().Notice; x.name == "decoder" && n != "CH2 on, bus decode stays off" {
				t.Errorf("notice %q", n)
			}
		})
	}
}

// The trigger's own channel switched off, with the decoder and a spectrum on it:
// one notice names all that stopped or moved, whoever switched it - the key, the
// sheet's row or another remote through the instrument.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-212
func TestTheNoticeNamesAllThatWent(t *testing.T) {
	for name, off := range map[string]func(c *Controller, m *instrument.Model){
		"key": func(c *Controller, _ *instrument.Model) { c.chanKey(1) },
		"row": func(c *Controller, _ *instrument.Model) { c.SheetSet("ch2.on", nil, "Off") },
		"SCPI": func(_ *Controller, m *instrument.Model) {
			_ = m.Change(func(st *instrument.State) error { st.Channels[1].On = false; return nil })
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, m, _ := halRig(t, 2)
			if err := m.Change(func(st *instrument.State) error {
				return st.Trigger.SetSource(hal.Source{Kind: hal.Analog, Index: 1}, len(st.Channels))
			}); err != nil {
				t.Fatal(err)
			}
			_ = c.setDecProto(framecalc.ProtoSPI)
			c.SheetSet("view.fft_source", nil, "CH2")
			tapKey(c, KeyF3)
			c.SyncLEDs()
			off(c, m)
			c.SyncLEDs()
			if n := c.View().Notice; n != "CH2 off, trigger on C1, bus decode off, FFT on CH1" {
				t.Errorf("notice %q", n)
			}
		})
	}
}

// A reader put on a channel that is off switches it on, and says so.
// TRLC-LINKS: REQ-DSO-300
func TestAReaderSwitchesItsChannelOn(t *testing.T) {
	c, _, asked := hiddenRig(t)
	c.chanKey(1)
	c.SyncLEDs()
	c.SheetSet("bus.protocol", nil, "SPI")
	c.SyncLEDs()
	if n := c.View().Notice; !c.TraceOn(1) || !slices.Equal(asked(), []int{0, 1}) || n != "CH2 on for bus decode" {
		t.Errorf("SPI chosen with CH2 off: CH2 on %v, sampled %v, notice %q", c.TraceOn(1), asked(), n)
	}
}

// The last channel goes off as well, and stays off: a source kept on it is
// no reader put there.
// TRLC-LINKS: REQ-DSO-300
func TestEveryChannelCanBeOff(t *testing.T) {
	c, _, asked := hiddenRig(t)
	for _, ch := range []int{1, 0} {
		c.chanKey(ch)
		c.SyncLEDs()
		c.SyncLEDs()
	}
	if c.TraceOn(0) || c.TraceOn(1) || len(asked()) != 0 {
		t.Errorf("both off: C1 on %v, C2 on %v, sampled %v", c.TraceOn(0), c.TraceOn(1), asked())
	}
}

// The one exception: a bus trigger that decodes two lines keeps both
// sampled with one of them off, its decoder goes on, and the notice and
// the note say why. Another trigger picked then ends both.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-013
func TestATwoLineBusTriggerKeepsAnOffChannel(t *testing.T) {
	c, frame, asked := hiddenRig(t)
	c.SheetSet("bus.protocol", nil, "SPI")
	arm, _ := c.eng.(interface{ SetSerialMode(int) })
	arm.SetSerialMode(engine.SerialTrigger)
	c.syncSerialBus()
	c.chanKey(1)
	c.SyncLEDs()
	if n := c.View().Notice; n != "CH2 off, still sampled: bus trigger" {
		t.Errorf("notice %q", n)
	}
	frame(true)
	frame(true)
	if n := c.eng.Snapshot().RateNote; c.decProto != framecalc.ProtoSPI || !slices.Equal(asked(), []int{0, 1}) || n != "bus trigger" {
		t.Errorf("decoder %d, sampled %v, note %q", c.decProto, asked(), n)
	}
	if s := c.snap(); !s.captured[1] {
		t.Error("CH2 does not count as captured")
	}
	arm.SetSerialMode(0)
	c.SyncLEDs()
	if c.decProto != framecalc.ProtoOff || !slices.Equal(asked(), []int{0}) || !strings.Contains(c.View().Notice, "bus decode off") {
		t.Errorf("Edge with CH2 off: decoder %d, sampled %v, notice %q", c.decProto, asked(), c.View().Notice)
	}
}

// Undo brings back the channel and the decoder that went off with it.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-136
func TestUndoOfAChannelSwitchedOff(t *testing.T) {
	c, _, asked := hiddenRig(t)
	c.SheetSet("bus.protocol", nil, "SPI")
	c.SyncLEDs()
	set := c.saveState()
	c.chanKey(1)
	c.SyncLEDs()
	if c.decProto != framecalc.ProtoOff {
		t.Fatal("CH2 off left the decoder on")
	}
	c.restoreState(set)
	c.SyncLEDs()
	if c.decProto != framecalc.ProtoSPI || !c.TraceOn(1) || !slices.Equal(asked(), []int{0, 1}) {
		t.Errorf("undone: decoder %d, CH2 on %v, sampled %v", c.decProto, c.TraceOn(1), asked())
	}
}

// The state is read for every picture: with a channel off that costs no
// allocation, nor does the tick's look at the readers.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-416
func TestReadingTheStateWithAChannelOffAllocatesNothing(t *testing.T) {
	c, _, _ := halRig(t, 4)
	c.chanKey(1)
	c.ReadState()
	if n := LeastAllocs(c.ReadState); n != 0 {
		t.Errorf("reading the state with CH2 off allocates %g times", n)
	}
	if s := c.snap(); s.captured[1] {
		t.Error("CH2 is off, yet it counts as captured")
	}
}

// Why an off channel is still sampled is in the foot of every workspace,
// whatever its tools and scales leave room for.
// TRLC-LINKS: REQ-DSO-300, REQ-DSO-211
func TestTheFootSaysWhyInEveryWorkspace(t *testing.T) {
	c, m, _ := halRig(t, 2)
	c.SheetSet("bus.protocol", nil, "SPI")
	arm, _ := c.eng.(interface{ SetSerialMode(int) })
	arm.SetSerialMode(engine.SerialTrigger)
	c.syncSerialBus()
	c.chanKey(1)
	for ch := range 2 { // the longest scales
		_ = c.setProbe(ch, 10)
	}
	m.SetRateNote("bus trigger")
	for ws, key := range []string{KeyF1, KeyF2, KeyF3, KeyF4, KeyF5} {
		if ws > 0 { // the scope starts in the first
			tapKey(c, key)
		}
		foot := func(note string) *render.Image565 {
			hud := c.HUD(2)
			hud.RateNote, hud.Notice = note, ""
			sf := render.NewImage565(&render.Metrics800x480)
			render.Render(sf, nil, hud)
			return sf
		}
		with, without := foot("bus trigger"), foot("")
		differ := 0
		for y := 460; y < 480; y++ {
			for x := range 400 {
				if with.At(x, y) != without.At(x, y) {
					differ++
				}
			}
		}
		if differ < 100 {
			t.Errorf("%s: %d pixels of the foot tell why CH2 is sampled", wsview.Names[ws], differ)
		}
	}
}
