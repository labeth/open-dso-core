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

// A channel switched off is captured while something reads it, whatever
// reads it, and the state says what; nothing reading it, only the channel
// shown is asked for. The trigger's own lines count without being named.
// TRLC-LINKS: REQ-DSO-008, REQ-DSO-013
func TestHiddenChannelIsCapturedWhileRead(t *testing.T) {
	base := loopState(hal.Auto)
	base.Trigger.Configs[instrument.TrigEdge] = instrument.DefaultTrigConfig(instrument.TrigEdge, 2)
	base.Channels[1].On = false
	edgeOn2 := func(s *instrument.State) {
		s.Trigger.Configs[instrument.TrigEdge].Stages[0].Source = hal.Source{Kind: hal.Analog, Index: 1}
	}
	for _, c := range []struct {
		name string
		set  func(*instrument.State)
		note string // "" the channel is not read
	}{
		{"nothing", func(*instrument.State) {}, ""},
		{"decoder", func(s *instrument.State) { s.Uses = []string{"", "bus decode"} }, "bus decode"},
		{"shown channel read too", func(s *instrument.State) { s.Uses = []string{"measured", ""} }, ""},
		{"edge trigger", edgeOn2, "trigger"},
		{"decoder and serial trigger", func(s *instrument.State) {
			s.Uses = []string{"bus decode", "bus decode"}
			s.SerialMode, s.Serial = SerialTrigger, SerialParams{Proto: SerSPI, ChA: 1, ChB: 0}
		}, "bus decode, trigger"},
		{"serial trigger alone", func(s *instrument.State) {
			s.SerialMode, s.Serial = SerialTrigger, SerialParams{Proto: SerUART, ChA: 1}
		}, "bus trigger"},
		{"measured and edge trigger", func(s *instrument.State) { edgeOn2(s); s.Uses = []string{"", "measured"} }, "measured, trigger"},
		{"zone", func(s *instrument.State) {
			s.ZoneMode, s.Zones = instrument.ZoneTrigger, []instrument.Zone{{Ch: 1}}
		}, "trigger"},
	} {
		st := base.Clone()
		c.set(&st)
		want := []int{0}
		if c.note != "" {
			want = []int{0, 1}
		}
		if got := StateRequest(st).Channels; !slices.Equal(got, want) || hiddenUse(st) != c.note {
			t.Errorf("%s: channels %v note %q, want %v %q", c.name, got, hiddenUse(st), want, c.note)
		}
	}
	// every channel off: only a reader besides the trigger captures
	off := base.Clone()
	off.Channels[0].On = false
	if got := StateRequest(off).Channels; len(got) != 0 {
		t.Errorf("all off: channels %v", got)
	}
	off.Uses = []string{"", "math"}
	if got := StateRequest(off).Channels; !slices.Contains(got, 1) {
		t.Errorf("all off, C2 read by math: channels %v", got)
	}

	// the record holds the hidden line's samples while it is read, a flat
	// stand-in once it is not
	st := base.Clone()
	st.Uses = []string{"", "bus decode"}
	inst := instrument.New(st, nil)
	l := startLoop(halfake.New(halfake.Config{}), inst)
	defer l.stop()
	fs := l.waitFor(t, 3)
	if a, b := swingOf(fs[2], 0), swingOf(fs[2], 1); b == 0 || a != b {
		t.Fatalf("C2 hidden and decoded: swings %d and %d codes", a, b)
	}
	if n := inst.Snapshot().RateNote; n != "bus decode" {
		t.Fatalf("note %q", n)
	}
	_ = inst.Change(func(s *instrument.State) error { s.Uses = nil; return nil })
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		fs = l.waitFor(t, 1)
		if swingOf(fs[len(fs)-1], 1) == 0 && inst.Snapshot().RateNote == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("C2 is captured still, with nothing reading it")
		}
	}
}
