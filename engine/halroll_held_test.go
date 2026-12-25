// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// The view a STOP of the roll keeps is shown again at a V/div, a probe factor
// and a timebase set after it: the same record, its volts, and the probe's
// ten times.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-011, REQ-DSO-015
func TestAStoppedRollIsShownAtALaterSetting(t *testing.T) {
	st := &scaledStream{}
	st.vdiv.Store(math.Float64bits(1))
	s := loopState(hal.Auto)
	s.TimeDivS = 200e-3
	for i := range s.Channels {
		s.Channels[i].VoltsDiv, s.Channels[i].Probe = 1, 1
	}
	inst := instrument.New(s, nil)
	c := startLoop(wholeRollBoard{scaledRollBoard{halfake.New(halfake.Config{}), st}}, inst)
	defer c.stop()
	change := func(f func(*instrument.State)) {
		t.Helper()
		if err := inst.Change(func(s *instrument.State) error { f(s); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	n := 1
	for !c.waitFor(t, n)[n-1].Flags.Has(sample.Roll) {
		n++
	}
	change(func(s *instrument.State) { s.Running = false })
	for st.stops.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	all := c.waitFor(t, n)
	held := all[len(all)-1]
	last := held.Len() - 1
	want := held.Traces[0].Volts(last)
	seq := held.Seq
	for _, tc := range []struct {
		name  string
		set   func(*instrument.State)
		times float64 // the volts since the stop
		div   float64 // the V/div the codes a division stand for
	}{
		{"V/div", func(s *instrument.State) { s.Channels[0].VoltsDiv = 2 }, 1, 2},
		{"probe", func(s *instrument.State) { s.Channels[0].VoltsDiv, s.Channels[0].Probe = 20, 10 }, 10, 20},
		{"timebase", func(s *instrument.State) { s.TimeDivS = 1e-3 }, 10, 20},
	} {
		change(tc.set)
		var f *sample.Frame
		for end := time.Now().Add(10 * time.Second); f == nil; {
			got := c.waitFor(t, 1)
			if g := got[len(got)-1]; g.Seq > seq {
				f = g
			} else if time.Now().After(end) {
				t.Fatalf("%s: the stopped view was not shown again", tc.name)
			} else {
				time.Sleep(time.Millisecond)
			}
		}
		seq = f.Seq
		tr := &f.Traces[0]
		if !f.Flags.Has(sample.Roll) || f.Snapshot.TdivS != 200e-3 {
			t.Errorf("%s: roll %v at %g s/div, want the view as it was taken", tc.name, f.Flags.Has(sample.Roll), f.Snapshot.TdivS)
		}
		if v := tr.Volts(last); math.Abs(v-tc.times*want) > 1e-6*tc.times || math.Abs(tr.Scale.PerCode*tr.CodesPerDiv-tc.div) > 1e-6 {
			t.Errorf("%s: the newest sample reads %g V on %g V/div, want %g on %g", tc.name, v, tr.Scale.PerCode*tr.CodesPerDiv, tc.times*want, tc.div)
		}
	}
}
