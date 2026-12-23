// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"testing"
	"testing/synctest"
)

// knobState is what the knobs move, in one line.
// TRLC-LINKS: REQ-DSO-213
func knobState(r *viewRig) string {
	st, s := r.eng.Snapshot(), r.c.snap()
	sel := -1
	r.c.amu.Lock()
	if rows, partial := busRows(&r.c.ana); len(rows) > 0 {
		sel = busSelected(&r.c.ana, rows, partial)
	}
	r.c.amu.Unlock()
	return fmt.Sprintf("tdiv %.4g pos %.4g level %d vdiv %v off %.4g holdoff %.4g acq %d zoom %d/%.4g tab %d rows %v pick %d cmp %d cur %.4g spec %.4g packet %d",
		st.TdivS, st.TrigPosFrac, st.TrigCode, r.fe.idx, r.fe.offReqV, st.HoldoffS, st.AcqMode, s.zoom, s.zoomOff, s.ui.tab, s.ui.rowAt, s.ui.pick.start,
		s.ui.cmpRow, s.curX, s.ui.specF, sel)
}

// A knob event of several detents (a read that came late) does what as many
// single detents do: on every knob, both ways, in every workspace, on a
// sheet's rows, options and values, and in the byte picker. None is dropped.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-213
func TestEveryDetentOfAnEventCounts(t *testing.T) {
	synctest.Test(t, testEveryDetentOfAnEventCounts)
}

// testEveryDetentOfAnEventCounts is TestEveryDetentOfAnEventCounts in a bubble, whose clock skips the waits.
// TRLC-LINKS: REQ-DSO-135, REQ-DSO-213
func testEveryDetentOfAnEventCounts(t *testing.T) {
	places := []struct {
		name string
		at   func(t *testing.T, r *viewRig)
	}{
		{"scope", func(*testing.T, *viewRig) {}},
		{"scope zoomed", func(t *testing.T, r *viewRig) {
			t.Helper()
			press(t, r.c, "tdivpush")
		}},
		{"packets", func(t *testing.T, r *viewRig) {
			t.Helper()
			r.show(spiFlashFrame())
			press(t, r.c, "f2", "adjustpush")
			r.show(spiFlashFrame())
		}},
		{"byte picker", func(t *testing.T, r *viewRig) {
			t.Helper()
			r.show(spiFlashFrame())
			press(t, r.c, "f2", "adjustpush")
			r.show(spiFlashFrame())
			press(t, r.c, "adjustpush")
		}},
		{"spectrum", func(t *testing.T, r *viewRig) {
			t.Helper()
			press(t, r.c, "f3")
			r.show(toneFrame(""))
		}},
		{"fine marker", func(t *testing.T, r *viewRig) {
			t.Helper()
			press(t, r.c, "f3")
			r.show(toneFrame(""))
			press(t, r.c, "adjustpush")
		}},
		{"cursors", func(t *testing.T, r *viewRig) {
			t.Helper()
			press(t, r.c, "f4", "adjustpush")
			r.c.ui.curTurnT = r.c.now() // a quick turn: a lone slow detent is the fine step
		}},
		{"compare", func(t *testing.T, r *viewRig) {
			t.Helper()
			press(t, r.c, "f5")
		}},
		{"sheet rows", func(t *testing.T, r *viewRig) {
			t.Helper()
			press(t, r.c, "trigmenu")
		}},
		{"sheet options", func(t *testing.T, r *viewRig) {
			t.Helper()
			press(t, r.c, "acquire")
		}},
		{"sheet value", func(t *testing.T, r *viewRig) {
			t.Helper()
			press(t, r.c, "trigmenu")
			goRow(t, r.c, "trig.holdoff")
			press(t, r.c, "adjustpush")
		}},
	}
	knobsAt := []string{KnobTdiv, KnobCh1Vdiv, KnobCh2Vdiv, KnobCh1Pos, KnobCh2Pos, KnobTrigLevel, KnobHorizPos, KnobAdjust}
	moved := map[string]bool{}
	for _, p := range places {
		for _, name := range knobsAt {
			for _, n := range []int{3, -3} {
				var got [2]string
				var before string
				for i := range got {
					r := newViewRig(t)
					r.show(toneFrame(""))
					p.at(t, r)
					before = knobState(r)
					if i == 0 {
						r.c.Input(knob(name, n))
					} else {
						for range 3 {
							r.c.Input(knob(name, n/3))
						}
					}
					got[i] = knobState(r)
				}
				if got[0] != got[1] {
					t.Errorf("%s: %s %+d in one event\n  %s\nin three\n  %s", p.name, name, n, got[0], got[1])
				}
				if got[0] != before {
					moved[p.name+" "+name] = true
				}
			}
		}
	}
	// the places are what they are named: their own knob moves something
	for _, k := range []string{
		"scope tdiv", "scope horizpos", "scope zoomed tdiv", "packets adjust", "byte picker adjust", "spectrum adjust", "fine marker adjust",
		"cursors adjust", "compare adjust", "sheet rows adjust", "sheet rows tdiv", "sheet options horizpos", "sheet value adjust", "scope ch1vdiv", "scope ch2pos", "scope triglevel",
	} {
		if !moved[k] {
			t.Errorf("%s moved nothing", k)
		}
	}
}
