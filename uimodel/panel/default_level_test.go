// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"
	"time"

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

// Default setup leaves the level at 0 V until the captures of the settled inputs
// agree on the signal's middle for a while, or the last of a second has shown one. What is
// captured before that, while the relays switch and a clipped channel recovers,
// counts for nothing, and so does a clipped capture beside a whole one. With no
// signal it stays at 0 V, noise of a few codes is none, a level the user set
// meanwhile is theirs, and the key still takes the setup back once the level has
// moved.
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
		{"logic", [][2]uint8{{128, 203}, {128, 203}}, 1.5},
		{"below 0 V", [][2]uint8{{78, 128}, {78, 128}}, -1},
		{"one capture is no proof", [][2]uint8{{128, 203}}, 0},
		{"a capture off by itself", [][2]uint8{{90, 160}, {128, 203}, {128, 203}}, 1.5},
		{"clipped at first", [][2]uint8{{0, 255}, {0, 255}, {128, 203}, {128, 203}}, 1.5},
		{"clipped at last", [][2]uint8{{128, 128}, {128, 203}, {0, 255}, {0, 255}, {0, 255}}, 1.5},
		{"larger than the range", [][2]uint8{{128, 255}, {128, 255}, {128, 255}, {128, 255}, {128, 255}}, 2.54},
		{"idle at first", [][2]uint8{{128, 128}, {126, 130}, {128, 128}, {128, 128}, {128, 203}}, 1.5},
		{"noise", [][2]uint8{{126, 130}, {126, 130}, {126, 130}, {126, 130}, {126, 130}}, 0},
		{"a level of 2 V, no edges", [][2]uint8{{178, 178}, {178, 178}, {178, 178}, {178, 178}, {178, 178}, {128, 203}}, 0},
	} {
		t.Run(x.name, func(t *testing.T) {
			c, m, _ := halRig(t, 2)
			clk := withClock(c)
			c.lv.SetTrigLevel(.7, 0)
			_ = c.defaultSetupKey("press again")
			if v := level(m); v != 0 {
				t.Fatalf("before a capture: %g V", v)
			}
			for i := range 6 {
				c.OnFrame(levelFrame(uint64(100+i), 60, 180))
			}
			if v := level(m); v != 0 {
				t.Fatalf("before the inputs have settled: %g V", v)
			}
			clk.advance(midSettle)
			for i, f := range x.frames {
				clk.advance(200 * time.Millisecond)
				c.OnFrame(levelFrame(uint64(i+1), f[0], f[1]))
			}
			if v := level(m); math.Abs(v-x.want) > .05 {
				t.Errorf("the level is %g V, want %g", v, x.want)
			}
			if !c.undoOn(undoDefault) {
				t.Fatal("the key no longer takes the setup back")
			}
			_ = c.defaultSetupKey("press again")
			clk.advance(midSettle)
			for i := range 4 {
				c.OnFrame(levelFrame(uint64(99+i), 128, 203))
			}
			if v := level(m); math.Abs(v-.7) > .05 {
				t.Errorf("undone: %g V", v)
			}
		})
	}
	c, m, _ := halRig(t, 2)
	clk := withClock(c)
	c.DefaultSetup()
	c.lv.SetTrigLevel(.3, 0)
	clk.advance(midSettle)
	c.OnFrame(levelFrame(1, 128, 203))
	clk.advance(midApart)
	c.OnFrame(levelFrame(2, 128, 203))
	if v := level(m); math.Abs(v-.3) > .05 {
		t.Errorf("the user's level went to %g V", v)
	}
	// a trace on its way back from an offset, a capture every 40 ms, each near the
	// one before
	c, m, _ = halRig(t, 2)
	clk = withClock(c)
	c.DefaultSetup()
	clk.advance(midSettle)
	for i := range 30 {
		d := uint8(40 * math.Exp(-float64(i)/5))
		c.OnFrame(levelFrame(uint64(i+1), 128-d, 203-d))
		clk.advance(40 * time.Millisecond)
	}
	if v := level(m); math.Abs(v-1.5) > .1 {
		t.Errorf("the level of a trace that moved is %g V", v)
	}
}

// AUTO pressed right after Default setup has the level to itself: Default setup's
// does not come in the middle of the sweep, only after an AUTO that placed none.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-137
func TestDefaultSetupPlacesNoLevelWhileAutoRuns(t *testing.T) {
	c, m, _ := halRig(t, 2)
	clk := withClock(c)
	_ = c.defaultSetupKey("press again")
	busy := func(on bool) { c.mu.Lock(); c.autosetBusy = on; c.mu.Unlock() }
	clk.advance(midSettle)
	seq := uint64(0)
	see := func() float64 {
		for range 3 {
			seq++
			clk.advance(200 * time.Millisecond)
			c.OnFrame(levelFrame(seq, 128, 203))
		}
		st := m.State()
		return st.Trigger.LevelV()
	}
	busy(true)
	if v := see(); v != 0 {
		t.Errorf("the level moved to %g V while AUTO ran", v)
	}
	busy(false)
	if v := see(); math.Abs(v-1.5) > .05 {
		t.Errorf("the level is %g V after AUTO ended without one, want 1.5", v)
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

// On the touch scope the level comes between two inputs and is a part of the
// Default setup's step: Undo takes both back, Redo gives the middle, also when
// the setup was undone before a capture had shown the signal, and another
// step's Undo does not stop the level from coming.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-407
func TestHDDefaultSetupStepHoldsTheMiddle(t *testing.T) {
	r := newHDHand(t)
	h, c := r.h, r.c
	level := func() float64 { return h.settings().Inst.Trigger.LevelV() }
	seq := uint64(100)
	shown := func() {
		r.clk.advance(midSettle)
		for range 2 {
			seq++
			r.clk.advance(midApart)
			c.OnFrame(levelFrame(seq, 128, 203))
		}
	}
	see := func() {
		shown()
		h.Tick()
	}
	is := func(when string, want float64) {
		t.Helper()
		if v := level(); math.Abs(v-want) > .05 {
			t.Errorf("%s: the level is %g V, want %g", when, v, want)
		}
	}
	for _, orig := range []float64{.7, 0} { // 0 V: the reset itself does not change it
		c.lv.SetTrigLevel(orig, 0)
		h.done()
		was, n := h.settings(), r.done()
		r.key(KeyDefaultSetup)
		is("reset", 0)
		h.undo()
		r.same(was, "Undo before a capture")
		see()
		is("undone before a capture", orig)
		h.redo(1)
		r.turn("ch1pos", 1)
		h.undo()
		shown()
		is("until the panel's own turn", 0)
		see()
		is("done again, with a capture", 1.5)
		if r.done() != n+1 {
			t.Errorf("%d steps", r.done()-n)
		}
		h.undo()
		r.same(was, "Undo of Default setup and its level")
		see()
		is("undone", orig)
		h.redo(1)
		is("done again", 1.5)
		h.undo()
	}
}

// The same on the list of the web pages.
// TRLC-LINKS: REQ-DSO-136, REQ-DSO-407, REQ-DSO-418
func TestPageDefaultSetupStepHoldsTheMiddle(t *testing.T) {
	w := newWebRig(t)
	clk := withClock(w.c)
	seq := uint64(100)
	see := func() {
		clk.advance(midSettle)
		for range 2 {
			seq++
			clk.advance(midApart)
			w.c.OnFrame(levelFrame(seq, 128, 203))
		}
	}
	level := func() float64 { return w.c.snap().trigV }
	see()
	for _, orig := range []float64{.7, 0} {
		w.c.lv.SetTrigLevel(orig, 0)
		w.c.eng.SetHoldoff(1e-3)
		was := w.values()
		w.use("setups", "sys.default", "", "press", 1, "")
		if err := w.p.travel(true, 1); err != nil {
			t.Fatal(err)
		}
		see()
		if d := differ(was, w.values()); len(d) > 0 {
			t.Errorf("undone before a capture: %v", d)
		}
		if err := w.p.travel(false, 1); err != nil {
			t.Fatal(err)
		}
		see()
		if v := level(); math.Abs(v-1.5) > .05 {
			t.Errorf("done again, with a capture: %g V", v)
		}
		if err := w.p.travel(true, 1); err != nil {
			t.Fatal(err)
		}
		see()
		if d := differ(was, w.values()); len(d) > 0 {
			t.Errorf("undone with its level: %v", d)
		}
		if err := w.p.travel(false, 1); err != nil {
			t.Fatal(err)
		}
		if v := level(); math.Abs(v-1.5) > .05 {
			t.Errorf("done again: %g V", v)
		}
	}
}
