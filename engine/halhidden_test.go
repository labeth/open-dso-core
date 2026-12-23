// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// swingOf is the span of channel ch's codes in f, 0 for a flat line.
// TRLC-LINKS: REQ-DSO-008
func swingOf(f *sample.Frame, ch int) int {
	for i := range f.Traces {
		if t := &f.Traces[i]; t.Ch == ch && len(t.Codes8) > 0 {
			return int(slices.Max(t.Codes8)) - int(slices.Min(t.Codes8))
		}
	}
	return 0
}

// A channel switched off is not sampled, whatever the trigger is set on,
// but for a bus trigger that decodes two lines with one of them on it.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-013, REQ-DSO-300
func TestAnOffChannelIsSampledOnlyForATwoLineBusTrigger(t *testing.T) {
	base := loopState(hal.Auto)
	base.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	base.Channels[1].On = false
	serial := func(p SerialParams) func(*instrument.State) {
		return func(s *instrument.State) { s.SerialMode, s.Serial = SerialTrigger, p }
	}
	for _, c := range []struct {
		name string
		set  func(*instrument.State)
		kept bool
	}{
		{"nothing", func(*instrument.State) {}, false},
		{"edge trigger", func(s *instrument.State) {
			s.Trigger.Configs[instrument.TrigEdge].Stages[0].Source = hal.Source{Kind: hal.Analog, Index: 1}
		}, false},
		{"zone", func(s *instrument.State) {
			s.ZoneMode, s.Zones = instrument.ZoneTrigger, []instrument.Zone{{Ch: 1}}
		}, false},
		{"SPI set, not armed", func(s *instrument.State) { s.Serial = SerialParams{Proto: SerSPI, ChA: 1} }, false},
		{"SPI trigger", serial(SerialParams{Proto: SerSPI, ChA: 1, ChB: 0}), true},
		{"I2C trigger", serial(SerialParams{Proto: SerI2C, ChA: 0, ChB: 1}), true},
		{"quadrature trigger", serial(SerialParams{Proto: SerQuad, ChA: 0, ChB: 1}), true},
		{"UART trigger on C1", serial(SerialParams{Proto: SerUART, ChA: 0, ChB: 1}), false},
	} {
		st := base.Clone()
		c.set(&st)
		want, note := []int{0}, ""
		if c.kept {
			want, note = []int{0, 1}, "bus trigger"
		}
		if got := st.Request().Channels; !slices.Equal(got, want) || hiddenUse(st) != note {
			t.Errorf("%s: channels %v note %q, want %v %q", c.name, got, hiddenUse(st), want, note)
		}
		// with both channels off as well
		st.Channels[0].On = false
		if got := st.Request().Channels; !c.kept && len(got) != 0 || c.kept && !slices.Equal(got, want) {
			t.Errorf("%s, every channel off: channels %v", c.name, got)
		}
	}

	// the record holds the hidden line's samples while the trigger decodes
	// it, a flat stand-in once it does not
	st := base.Clone()
	serial(SerialParams{Proto: SerSPI, ChA: 1, ChB: 0})(&st)
	inst := instrument.New(st, nil)
	l := startLoop(halfake.New(halfake.Config{}), inst)
	defer l.stop()
	fs := l.waitFor(t, 3)
	if a, b := swingOf(fs[2], 0), swingOf(fs[2], 1); b == 0 || a != b {
		t.Fatalf("C2 off under an SPI trigger: swings %d and %d codes", a, b)
	}
	if n := inst.Snapshot().RateNote; n != "bus trigger" {
		t.Fatalf("note %q", n)
	}
	_ = inst.Change(func(s *instrument.State) error { s.SerialMode = 0; return nil })
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		fs = l.waitFor(t, 1)
		if swingOf(fs[len(fs)-1], 1) == 0 && inst.Snapshot().RateNote == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("C2 is sampled still under an edge trigger")
		}
	}
}
