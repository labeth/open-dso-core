// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/engine"
)

// The mode reads Normal and Peak "not here" where the scope has no peak detect
// at its settings, and a turn goes past it.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-412
func TestPeakNotHere(t *testing.T) {
	r := rowByID["acq.mode"]
	s := &sv{}
	s.st.AcqMode, s.st.BandKind = engine.AcqPeak, "sram"
	if r.get(s) != engine.AcqPeak || r.options(s)[3].t != "Peak" {
		t.Fatalf("with peak detect: %d of %v", r.get(s), r.options(s))
	}
	s.st.PeakWhy = "not available"
	if r.get(s) != engine.AcqNormal || r.options(s)[3].t != noPeakHere {
		t.Errorf("without: %d of %v", r.get(s), r.options(s))
	}
	if o := hdChoices(s, r); o.unfit != 1<<3 || !strings.Contains(o.labels[3], "not here") {
		t.Errorf("the touch layout offers %v, unfit %b", o.labels, o.unfit)
	}
	unfit := func(k int) bool { return k == 3 }
	for _, c := range [][3]int{{3, 1, 4}, {3, -1, 2}, {2, 1, 2}} {
		if got := pastUnfit(c[0], c[1], 5, unfit); got != c[2] {
			t.Errorf("a turn %d to %d stops at %d", c[1], c[0], got)
		}
	}
	if got := pastUnfit(3, 1, 4, unfit); got != 2 {
		t.Errorf("at the end the turn stops at %d", got)
	}
}

// An AUTO that frames nothing leaves Peak chosen, where the scope has it and
// where it has it not: what the board says of it is of a capture before.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-212
func TestAFailedAutoLeavesPeakChosen(t *testing.T) {
	const none = "not available"
	for _, why := range [][2]string{{none, ""}, {"", none}, {none, none}, {"", ""}} {
		b := newSimBench(t, func(float64, float64, int) float64 { return 0 })
		b.eng.SetAcqMode(engine.AcqPeak)
		b.eng.stats.PeakWhy = why[0]
		e := b.c.autoEntryNow()
		b.eng.stats.PeakWhy = why[1]
		b.c.restoreAuto(e, true)
		if got := b.eng.Snapshot().AcqMode; got != engine.AcqPeak {
			t.Errorf("%q, then %q: mode %d", why[0], why[1], got)
		}
		b.eng.SetAcqMode(engine.AcqNormal) // as if AUTO had set it
		b.c.restoreAuto(e, true)
		if got := b.eng.Snapshot().AcqMode; got != engine.AcqPeak {
			t.Errorf("%q, then %q: mode %d after Normal", why[0], why[1], got)
		}
	}
}

// Precision is offered where the scope has its filter: one whose hardware keeps picked
// samples does not name the mode, and refuses it with its reason.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-313
func TestPrecisionOnlyWhereItIs(t *testing.T) {
	r := rowByID["acq.mode"]
	s := &sv{}
	s.st.BandKind = "sram"
	if o := r.options(s); o[len(o)-1].t != "Precision" {
		t.Fatalf("a scope with the filter offers %v", o)
	}
	s.hw = absentHW{why: map[string]string{"precision": "no filter"}}
	if o := r.options(s); o[len(o)-1].t == "Precision" {
		t.Errorf("a scope without it offers %v", o)
	}
	b := newSimBench(t, func(float64, float64, int) float64 { return 0 })
	b.c.hw = absentHW{why: map[string]string{"precision": "no filter"}}
	if err := b.c.setAcqMode(engine.AcqPrecision); err == nil || !strings.Contains(err.Error(), "no filter") {
		t.Errorf("set: %v", err)
	}
	if got := b.eng.Snapshot().AcqMode; got != engine.AcqNormal {
		t.Errorf("mode %d", got)
	}
}

// What the trigger does not see in peak detect stands at the mode, on the
// scope's own sheet and the page's, and not where there is nothing to say.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-212
func TestThePeakNoteIsAtTheMode(t *testing.T) {
	r := rowByID["acq.mode"]
	s := &sv{}
	if m := rowModel(s, r); strings.Contains(m.Help, "Peak now") {
		t.Errorf("nothing to say: %q", m.Help)
	}
	s.st.PeakNote = "short glitches are drawn but do not trigger"
	if m := rowModel(s, r); !strings.HasSuffix(m.Help, " Peak now: short glitches are drawn but do not trigger.") {
		t.Errorf("the help says %q", m.Help)
	}
}
