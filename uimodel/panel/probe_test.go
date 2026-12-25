// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/instrument"
)

// A probe factor below 1 counts as it is: a record taken behind it is drawn
// at its own size, and picking another factor keeps the input's range.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-403
func TestProbeFactorBelowOne(t *testing.T) {
	r := newHDHand(t)
	if err := r.m.Change(func(s *instrument.State) error { s.PickProbe(0, .1); return nil }); err != nil {
		t.Fatal(err)
	}
	f := toneFrame("")
	f.Traces[0].Probe = .1
	r.show(f)
	if v := r.draw(); v.Channels[0].Probed != 1 || v.Channels[0].Probe != "0.1×" {
		t.Errorf("a record behind the 0.1x of now is drawn %g times as tall, the dock says %q", v.Channels[0].Probed, v.Channels[0].Probe)
	}
	fe, ok := r.c.fe.(halAnalog)
	if !ok {
		t.Fatalf("a front end of %T", r.c.fe)
	}
	if got := fe.ProbeFactor(0); got != .1 {
		t.Errorf("ProbeFactor = %g, want 0.1", got)
	}
	bnc := fe.VdivV(0)
	fe.PickProbe(0, 10)
	if got := fe.VdivV(0); math.Abs(got-bnc) > 1e-9 {
		t.Errorf("from 0.1x to 10x the range went from %g to %g V/div at the input", bnc, got)
	}
}

// A probe picked keeps the trigger's comparator: the level follows at the tip.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-318
func TestPickProbeKeepsTheComparator(t *testing.T) {
	st := instrument.State{Channels: []hal.Channel{{On: true, VoltsDiv: 1, OffsetV: .5, Probe: 1}, {On: true, VoltsDiv: 1, Probe: 1}}}
	st.Trigger.Fill(2)
	if err := st.Trigger.SetLevel(1, 2); err != nil {
		t.Fatal(err)
	}
	st.PickProbe(1, 10) // the trigger watches the other channel
	if got := st.Trigger.LevelV(); got != 1 {
		t.Errorf("another channel's probe moved the level to %g V", got)
	}
	st.PickProbe(0, .1)
	if c := st.Channels[0]; math.Abs(st.Trigger.LevelV()-.1) > 1e-12 || math.Abs(c.VoltsDiv-.1) > 1e-12 || math.Abs(c.OffsetV-.05) > 1e-12 {
		t.Errorf("at 0.1x: level %g V, %g V/div, offset %g V, want 0.1, 0.1 and 0.05", st.Trigger.LevelV(), c.VoltsDiv, c.OffsetV)
	}
}

// The Probe row names the factor in use, one it does not offer too, and has
// it among its choices.
// TRLC-LINKS: REQ-DSO-212
func TestProbeRowNamesTheFactor(t *testing.T) {
	for p, want := range map[float64]string{1: "1", .1: "0.1", .5: "0.5", 2.5: "2.5", 10: "10", 1000: "1000", 12.345: "12.3", 5000.5: "5000", .0025: "0.0025"} {
		if got := probeText(p); got != want {
			t.Errorf("probeText(%g) = %q, want %q", p, got, want)
		}
	}
	c, m, _ := halRig(t, 2)
	row := rowByID["ch1.probe"]
	for _, p := range []float64{10, 2.5} {
		_ = m.Change(func(s *instrument.State) error { s.PickProbe(0, p); return nil })
		s := c.snap()
		label := ""
		for _, o := range row.opts(s) {
			if o.v == row.get(s) {
				label = o.t
			}
		}
		if label != probeText(p)+"x" {
			t.Errorf("at %gx the row reads %q", p, label)
		}
	}
	if len(probeOpts) != 3 {
		t.Errorf("the row's own choices grew to %v", probeOpts)
	}
}
