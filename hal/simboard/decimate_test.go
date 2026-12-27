package simboard

import (
	"testing"
	"time"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
)

// A record its memory does not hold at the converters' rate is what the scope's
// fabric makes of it: averages, in which a 1 MHz square at 20 ms/div is a grey
// line, where picked samples show its two levels; the whole record's words
// average no more than the memory's depth asks for (1 MHz stands at 1 ms/div);
// peak detect keeps the extremes.
// TRLC-LINKS: REQ-DSO-1001
func TestADecimatedRecordIsAveraged(t *testing.T) {
	for _, c := range []struct {
		name     string
		dec      *Decimation
		tdiv     float64
		screen   int // the reader's samples, 0: the whole record's
		mode     hal.AcqMode
		min, max int // the swing in codes, of 75
	}{
		{"picked", nil, 20e-3, 8192, hal.Normal, 74, 76},
		{"cic3", &Decimation{Filter: "cic3", Words: 1 << 19, SamplesPerS: 500e6}, 20e-3, 8192, hal.Normal, 0, 4},
		{"box", &Decimation{Filter: "box", Words: 1 << 19, SamplesPerS: 500e6}, 20e-3, 8192, hal.Normal, 0, 8},
		{"whole record", &Decimation{Filter: "cic3", Words: 1 << 19, SamplesPerS: 500e6}, 1e-3, 0, hal.Normal, 70, 76},
		{"peak detect", &Decimation{Filter: "cic3", Words: 1 << 19, SamplesPerS: 500e6}, 20e-3, 8192, hal.PeakDetect, 74, 76},
	} {
		b, err := New(Config{
			Profile: hal.Profile{
				Channels: 1, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128},
				Rates: []hal.Rate{{SamplesPerS: 500e6, MaxChannels: 1}}, MaxDepth: 1 << 20,
				Display: hal.DisplaySpec{W: 800, H: 480, Format: hal.RGB565, DivsH: 10, DivsV: 8},
			},
			CodesPerDiv: 25, Depth: 20480, RecordScreens: 4, FrameInterval: time.Millisecond, Decimation: c.dec,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := b.Signals().Set(0, "square,1.0007e6,3,0"); err != nil {
			t.Fatal(err)
		}
		plan, err := b.Planner().Plan(hal.Request{TimePerDivS: c.tdiv, Channels: []int{0}, ScreenSamples: c.screen, Mode: c.mode})
		if err != nil {
			t.Fatal(err)
		}
		if c.dec != nil && c.mode == hal.Normal && c.screen > 0 && (plan.AcqDecim != 1<<14 || plan.Pick) {
			t.Errorf("%s: a word of %d samples (picked %v), want 2^14 averaged", c.name, plan.AcqDecim, plan.Pick)
		}
		want := sample.RawDecimated
		if c.mode == hal.PeakDetect {
			want = sample.PeakPairs
		}
		var tr sample.Trace
		b.trace(&tr, 0, b.viewOf(nil, 0, hal.Channel{On: true, VoltsDiv: 1}), 0, plan.SampleS, 4000, want, plan)
		if p := ptp(&tr); p < c.min || p > c.max {
			t.Errorf("%s: %d codes of swing, want %d to %d", c.name, p, c.min, c.max)
		}
	}
}
