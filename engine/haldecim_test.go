package engine_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/simboard"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// A record the converters' decimation filled is counted in its stored
// samples: the stretch a zoomed view reads again of its live envelope lies
// where the view asked for it, a tenth of the screen about the trigger.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func TestViewWindowOfADecimatedRecord(t *testing.T) {
	b := newReducedBoard(t, 2, 20000, 4096)
	st := reducedState(2, 20000)
	st.TimeDivS, st.Sweep = 100e-6, hal.Auto
	st.Trigger.Fill(2)
	if err := b.Signals().SetMany(map[int]string{0: "sine,3e3,4,0"}); err != nil {
		t.Fatal(err)
	}
	inst := instrument.New(st, nil)
	c := startLoop(b, inst)
	inst.LeaseView(int(engine.ViewWeb), instrument.ViewWindow{A: -.05, B: .05, Cols: 2000}, time.Minute)
	f := c.last(t, "view window", func(f *sample.Frame) bool { return engine.ViewDetail(f, engine.ViewWeb) != nil })
	c.stop()
	v := engine.ViewDetail(f, engine.ViewWeb)
	if f.AcqDecim < 2 || f.Content != sample.PeakPairs {
		t.Fatalf("the live picture is %v decimated by %d, want a decimated envelope", f.Content, f.AcqDecim)
	}
	if want, got := float64(f.WinPoints)/10, v.To-v.From; math.Abs(got-want) > 4 {
		t.Errorf("the window lies over %g values of the envelope, want a tenth of the screen's %d", got, f.WinPoints)
	}
	if mid := (v.From + v.To) / 2; math.Abs(mid-f.TriggerAt) > 4 {
		t.Errorf("the window lies about %g, the trigger at %g", mid, f.TriggerAt)
	}
}

// A roll whose samples are finer words of the scope's 8-bit codes is
// published as a capture is: the codes with the words beside them, every
// channel in its place, at the rate its samples were stored at.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-1003
func TestRollOfFinerWords(t *testing.T) {
	const rate, tdiv = 500e6, 10e-3
	b, err := simboard.New(simboard.Config{
		Profile: hal.Profile{
			Channels: 2, Format: sample.Format8, Rates: []hal.Rate{{SamplesPerS: rate, MaxChannels: 2}}, MaxDepth: 20480,
			Timebase: hal.TimebaseSpec{RollFromS: tdiv}, Display: hal.DisplaySpec{W: 800, H: 480, Format: hal.RGB565, DivsH: 10, DivsV: 8},
		},
		CodesPerDiv: 25, Roll: &simboard.Roll{Frac: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Signals().SetMany(map[int]string{0: "sine,100,4,0", 1: "sine,100,2,0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Platform().BringUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, both := range []bool{true, false} {
		st := reducedState(2, 1)
		st.TimeDivS, st.Sweep, st.Channels[1].On = tdiv, hal.Auto, both
		st.Trigger.Fill(2)
		c := startLoop(b, instrument.New(st, nil))
		f := c.last(t, "a full roll view", func(f *sample.Frame) bool {
			return f.Flags.Has(sample.Roll) && f.Len() > 0 && height(f, 0) > 95
		})
		c.stop()
		if len(f.Traces) != 2 || f.Traces[0].Ch != 0 || f.Traces[1].Ch != 1 || f.Traces[1].Unread == both {
			t.Fatalf("CH2 on %v: the traces %d are not both channels in their places", both, len(f.Traces))
		}
		if h := height(f, 1); both && (h < 45 || h > 55) || !both && h != 0 {
			t.Errorf("CH2 on %v: its trace is %d codes high", both, h)
		}
		for i := range f.Traces {
			tr := &f.Traces[i]
			if len(tr.Codes8) != f.Len() || len(tr.Precision) != f.Len() || tr.Codes16 != nil || tr.Format != sample.Format8 {
				t.Fatalf("CH%d: %d codes, %d finer words, %d 16-bit codes in %+v", i+1, len(tr.Codes8), len(tr.Precision), len(tr.Codes16), tr.Format)
			}
		}
		if v := f.Traces[0].Scale.PerCode * f.Traces[0].CodesPerDiv; math.Abs(v-1) > 1e-6 || math.Abs(f.Traces[0].CodesPerDiv-25) > 1e-6 {
			t.Errorf("CH1's division is %g V of %g codes", v, f.Traces[0].CodesPerDiv)
		}
		if math.Abs(f.CaptureS*rate-1) > 1e-6 || math.Abs(f.StoredS()/f.SampleS-1) > 1e-6 {
			t.Errorf("captured every %g s, stored every %g s by %d: the samples are %g s apart", f.CaptureS, f.StoredS(), f.AcqDecim, f.SampleS)
		}
	}
}

// height is how many codes trace ch of frame f spans.
// TRLC-LINKS: REQ-DSO-010
func height(f *sample.Frame, ch int) int {
	c := f.Codes8(ch)
	if len(c) == 0 {
		return 0
	}
	return int(slices.Max(c)) - int(slices.Min(c))
}
