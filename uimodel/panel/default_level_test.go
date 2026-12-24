// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// levelFrame is record seq of a square between codes lo and hi on CH1.
// TRLC-LINKS: REQ-DSO-136
func levelFrame(seq uint64, lo, hi uint8) *sample.Frame {
	f := toneFrame("")
	f.Seq, f.ContentID = seq, seq
	for i := range f.Traces[0].Codes8 {
		f.Traces[0].Codes8[i] = []uint8{lo, hi}[i/500%2]
	}
	return f
}

// Default setup leaves the level at 0 V until a capture shows the signal, then
// at its middle: the first of four captures with one. With none it stays at
// 0 V, noise of a few codes is none, a level the user set meanwhile is theirs, and
// the key still takes the setup back once the level has moved.
// TRLC-LINKS: REQ-DSO-136
func TestDefaultSetupLevelIsTheSignalsMiddle(t *testing.T) {
	level := func(m *instrument.Model) (v float64) {
		_ = m.Change(func(s *instrument.State) error { v = s.Trigger.LevelV(); return nil })
		return v
	}
	for _, x := range []struct {
		name   string
		frames [][2]uint8
		want   float64
	}{
		{"logic", [][2]uint8{{128, 203}}, 1.5},
		{"below 0 V", [][2]uint8{{78, 128}}, -1},
		{"idle at first", [][2]uint8{{128, 128}, {126, 130}, {128, 128}, {128, 203}}, 1.5},
		{"noise", [][2]uint8{{126, 130}, {126, 130}, {126, 130}, {126, 130}}, 0},
		{"a level of 2 V, no edges", [][2]uint8{{178, 178}, {178, 178}, {178, 178}, {178, 178}, {128, 203}}, 0},
	} {
		t.Run(x.name, func(t *testing.T) {
			c, m, _ := halRig(t, 2)
			c.lv.SetTrigLevel(.7, 0)
			_ = c.defaultSetupKey("press again")
			if v := level(m); v != 0 {
				t.Fatalf("before a capture: %g V", v)
			}
			for i, f := range x.frames {
				c.OnFrame(levelFrame(uint64(i+1), f[0], f[1]))
			}
			if v := level(m); math.Abs(v-x.want) > .05 {
				t.Errorf("the level is %g V, want %g", v, x.want)
			}
			if !c.undoOn(undoDefault) {
				t.Fatal("the key no longer takes the setup back")
			}
			_ = c.defaultSetupKey("press again")
			c.OnFrame(levelFrame(99, 128, 203))
			if v := level(m); math.Abs(v-.7) > .05 {
				t.Errorf("undone: %g V", v)
			}
		})
	}
	c, m, _ := halRig(t, 2)
	c.DefaultSetup()
	c.lv.SetTrigLevel(.3, 0)
	c.OnFrame(levelFrame(1, 128, 203))
	if v := level(m); math.Abs(v-.3) > .05 {
		t.Errorf("the user's level went to %g V", v)
	}
}

// Undo on the touch scope takes Default setup's level still to come with it.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-407
func TestUndoneDefaultSetupPlacesNoLevel(t *testing.T) {
	h := newHDHand(t).h
	was := h.settings()
	h.c.DefaultSetup()
	if h.c.mid.Load() == nil {
		t.Fatal("no level is to come")
	}
	h.restore(h.settings(), was)
	if h.c.mid.Load() != nil {
		t.Error("the level would still move")
	}
}
