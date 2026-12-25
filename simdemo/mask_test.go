// ENGMODEL-OWNER-UNIT: FU-DSO-SIMDEMO

package simdemo_test

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
)

// A mask built from a signal passes that signal whatever the user looks at:
// every view of every workspace (SPECTRUM asks for another record), another
// skin, a moved trigger position, another V/div or position (the mask is a
// shape in volts; the probe factor is not walked, for the simulated generator
// stands at the probe tip and another factor is another signal at the input).
// Changes that leave nothing to compare count as skipped. The signal's edges
// stand at the screen's very ends, where a finer record sees an edge the mask's
// columns did not.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-139
func TestTheMaskFailsNothingNobodyCaused(t *testing.T) {
	s := startDemo(t)
	ui, mask := s.env.UI, s.env.Mask
	waitFor(t, "frames", func() bool { return s.num(t, "seq") > 3 })
	key := func(names ...string) {
		for _, n := range names {
			if !ui.InjectButtonWait(n, 10*time.Second) {
				t.Fatalf("the %s key does not run", n)
			}
		}
	}
	set := func(row string, v float64) {
		if r := ui.SheetSet(row, v, ""); !r.OK {
			t.Fatalf("%s to %g: %s", row, v, r.Error)
		}
	}
	key("f1")
	set("time.tdiv", 500e-6)
	set("ch1.vdiv", 1)
	if r := s.post(t, "/api/sim/signal", `{"ch":"C1","spec":"square,1e3,3,1.5"}`); r["ok"] != true {
		t.Fatalf("signal: %v", r)
	}
	set("trig.level", 1.5)
	time.Sleep(500 * time.Millisecond) // the last captures of the signal before
	if r := s.post(t, "/api/sheets/action", `{"row":"cmp.build_mask","action":"build"}`); r["ok"] != true {
		t.Fatalf("build: %v", r)
	}
	for deadline := time.Now().Add(time.Minute); !mask.Counts().Set; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no mask")
		}
	}
	set("cmp.mask", engine.MaskTest)
	// more waits for n more captures of the count, none of them a fail
	more := func(what string, count func(engine.MaskCounts) uint64) {
		t.Helper()
		from := mask.Counts()
		waitFor(t, "captures counted: "+what, func() bool { return count(mask.Counts()) >= count(from)+5 })
		if n := mask.Counts().Fail; n != from.Fail {
			f := mask.MaskFails()
			t.Errorf("%s: %d fails, the last at sample %d of %d, %g s each", what, n-from.Fail, f[len(f)-1].FailSample, f[len(f)-1].WinCols, f[len(f)-1].SampleS)
		}
	}
	pass := func(c engine.MaskCounts) uint64 { return c.Pass }
	skip := func(c engine.MaskCounts) uint64 { return c.Skip }
	more("built", pass)
	for _, ws := range []string{"f1", "f2", "f3", "f4", "f5"} {
		key(ws)
		more(ws, pass)
		for _, view := range []string{"f1", "f2", "f3", "f4"} {
			if ws == "f2" || ws == "f3" {
				key(ws, view)
				more(ws+" "+view, pass)
			}
		}
	}
	key("f1")
	for _, row := range []struct {
		id       string
		to, back float64
	}{
		{"sys.skin", 1, 0},
		{"time.trig_pos", 40, 50},
		{"time.trig_pos", 70, 50},
		{"trig.level", 1, 1.5},
		{"time.zoom", 5, 1},
		{"ch1.vdiv", 2, 1},
		{"ch1.offset", 1, 0},
		{"ch1.vdiv", .5, 1},
	} {
		set(row.id, row.to)
		more(row.id, pass)
		if cut := row.id == "ch1.vdiv" && row.to < 1; mask.Counts().Cut != cut { // 0 to 3 V at 0.5 V/div
			t.Errorf("%s %g: part of the mask off range %v", row.id, row.to, !cut)
		}
		set(row.id, row.back)
		more(row.id+" back", pass)
	}
	for _, row := range []struct {
		id       string
		to, back float64
	}{{"trig.edge", 1, 0}, {"ch1.coupling", 1, 0}, {"time.tdiv", 1e-3, 500e-6}} {
		set(row.id, row.to)
		more(row.id, skip)
		set(row.id, row.back)
		more(row.id+" back", pass)
	}
}

// The trigger's level goes along when another type is chosen on the running
// scope, and back.
// TRLC-LINKS: REQ-DSO-011
func TestATriggerTypeKeepsTheLevel(t *testing.T) {
	s := startDemo(t)
	waitFor(t, "frames", func() bool { return s.num(t, "seq") > 3 })
	set := func(row string, v float64) {
		t.Helper()
		if r := s.env.UI.SheetSet(row, v, ""); !r.OK {
			t.Fatalf("%s to %g: %s", row, v, r.Error)
		}
	}
	level := func() float64 { st := s.env.Model.State(); return st.Trigger.LevelV() }
	set("trig.level", 1.75)
	for _, typ := range []float64{101, 100} { // pulse, edge
		set("trig.type", typ)
		time.Sleep(300 * time.Millisecond) // what the engine does with it
		st := s.env.Model.State()
		if got := level(); got < 1.7 || got > 1.8 {
			t.Errorf("type %g: %g V, set %v, %+v", typ, got, st.LevelSet, st.Trigger.Active())
		}
	}
	// a pulse trigger has one level: volts, with the width's settings kept, or
	// a share of the swing, shown in volts
	if r := s.post(t, "/api/sim/signal", `{"ch":"C1","spec":"square,1e3,3,1.5"}`); r["ok"] != true {
		t.Fatalf("signal: %v", r)
	}
	shown := func() float64 {
		for _, sh := range s.env.UI.Sheets().Tabs {
			for _, row := range sh.Rows {
				if v, ok := row.Value.(float64); ok && row.ID == "trig.level" {
					return v
				}
			}
		}
		return math.NaN()
	}
	set("trig.type", 101)
	set("trig.pulse_when", 1)
	set("trig.level", 2)
	set("trig.pulse_min", 5e-6)
	if st := s.env.Model.State(); st.Qual.PulseCond != 1 || !st.Trigger.Active().Placed || math.Abs(level()-2) > .05 || math.Abs(shown()-2) > .05 {
		t.Errorf("at 2 V: %g V, shown %g V, %+v, placed %v", level(), shown(), st.Qual, st.Trigger.Active().Placed)
	}
	set("trig.pulse_level", 50) // of 0 to 3 V, or of what it learned before
	for end := time.Now().Add(10 * time.Second); math.Abs(shown()-1.5) > .4; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("at half of the swing it learned the level shown is %g V", shown())
		}
	}
}
