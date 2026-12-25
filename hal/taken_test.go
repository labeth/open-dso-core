package hal

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// A record reads at the settings it was taken with, behind the probe factor
// of now, on whichever V/div the ladder stands since.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-163
func TestScaleOfARecord(t *testing.T) {
	ladder := []Step{{.002, 5}, {.005, 2}, {.01, 1}, {.02, 1}, {1, 1}, {2, 1}, {10, 1}}
	tenfold := []Step{{.02, 5}, {.05, 2}, {.1, 1}, {.2, 1}, {10, 1}, {20, 1}}
	at := func(perCode, off, zero, probe float64) *sample.Trace {
		return &sample.Trace{Format: sample.Format8, Scale: sample.Scale{Zero: zero, PerCode: perCode, OffsetV: off}, CodesPerDiv: 25, Probe: probe}
	}
	for _, tc := range []struct {
		name               string
		t                  *sample.Trace
		ladder             []Step
		probe, off, vpc    float64 // now
		wantOff, wantVolts float64 // of a code
	}{
		{"as set", at(.04, .5, 128, 1), ladder, 1, .5, .04, .5, .04},
		{"the offset's DAC step", at(.04, .5, 128, 1), ladder, 1, .51, .04, .51, .04},
		{"V/div since", at(.04, .5, 128, 1), ladder, 1, .5, .08, .5, .04},
		{"offset since", at(.04, .5, 128, 1), ladder, 1, -1, .04, .5, .04},
		{"a trim that brings a range near a zoomed step", at(.00024, 0, 128, 1), ladder, 1, 0, .04, 0, .00024},
		{"the gain trim", at(.042, 0, 128, 1), ladder, 1, 0, .08, 0, .042},
		{"probe since", at(.04, .5, 128, 1), tenfold, 10, 5, .4, 5, .4},
		{"probe and V/div since", at(.04, .5, 128, 1), tenfold, 10, 0, .8, 5, .4},
		{"no scale stated", &sample.Trace{Format: sample.Format8}, ladder, 1, .5, .08, .5, .08},
		{"AC coupled", at(.04, 0, 140, 1), ladder, 1, .3, .08, .3, .04},
		{"a zoomed step", at(.0004, 0, 128, 1), ladder, 1, 0, .0004, 0, .0004},
		{"a zoomed step, V/div since", at(.0004, 0, 128, 1), ladder, 1, 0, .04, 0, .0004},
		{"no probe stated", at(.04, 0, 128, 0), tenfold, 10, 0, .08, 0, .04},
	} {
		off, vpc := ScaleOf(tc.t, 25, tc.ladder, tc.probe, tc.off, tc.vpc)
		if math.Abs(off-tc.wantOff) > 1e-9 || math.Abs(vpc-tc.wantVolts) > 1e-9 {
			t.Errorf("%s: offset %g V, %g V a code; want %g, %g", tc.name, off, vpc, tc.wantOff, tc.wantVolts)
		}
	}
}

// rangeFE is a front end of one ladder behind probe.
type rangeFE struct {
	FrontEnd
	ladder []Step
	probe  float64
}

func (f rangeFE) Get(int) Channel   { return Channel{Probe: f.probe} }
func (f rangeFE) Ladder(int) []Step { return f.ladder }

// A step that is a display zoom runs a coarser analog range; the others run
// their own, and a probe factor not applied yet moves both.
// TRLC-LINKS: REQ-DSO-015
func TestRangeOfAStep(t *testing.T) {
	fe := rangeFE{ladder: []Step{{.002, 5}, {.005, 2}, {.01, 1}, {.02, 0}}, probe: 1}
	for _, tc := range []struct{ vdiv, probe, want float64 }{
		{.002, 1, .01}, {.005, 1, .01}, {.01, 1, .01}, {.02, 1, .02}, {.02, 10, .1}, {.05, 10, .1}, {.1, 10, .1}, {0, 1, 0},
	} {
		if got := RangeV(fe, 0, Channel{VoltsDiv: tc.vdiv, Probe: tc.probe}); math.Abs(got-tc.want) > 1e-12 {
			t.Errorf("%g V/div behind %gx runs %g V/div, want %g", tc.vdiv, tc.probe, got, tc.want)
		}
	}
	if got := RangeV(nil, 0, Channel{VoltsDiv: 1}); got != 1 {
		t.Errorf("no front end: %g", got)
	}
}
