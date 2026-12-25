// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/engine"
	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// The head names what the shown record went through and the bandwidth that
// leaves: of a stopped record what was done to it, not what is set since.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-211
func TestTheHeadNamesTheAcquisition(t *testing.T) {
	rec := func(filter string, hz float64) *sample.Frame {
		f := &sample.Frame{}
		f.Cond.Filter, f.Cond.BandwidthHz = filter, hz
		return f
	}
	for _, c := range []struct {
		f    *sample.Frame
		st   instrument.Stats
		want string
	}{
		{rec("average 3/16", 398e3), instrument.Stats{AcqMode: engine.AcqAverage, AvgCount: 16, Running: true}, "Avg 16 · 400 kHz"},
		{rec("CIC3; ERES 63-point boxcar", 13734), instrument.Stats{}, "ERes 63 · 14 kHz"},
		{rec("", 0), instrument.Stats{AcqMode: engine.AcqAverage, AvgCount: 4, Running: true}, "Avg 4"},
		{rec("", 0), instrument.Stats{AcqMode: engine.AcqAverage, AvgCount: 4}, ""},
		{nil, instrument.Stats{AcqMode: engine.AcqPeak, Running: true}, "Peak"},
		{nil, instrument.Stats{AcqMode: engine.AcqPeak, PeakWhy: "no", Running: true}, ""},
		{rec("", 1e6), instrument.Stats{Running: true}, ""},
	} {
		if got := AcqName(c.f, &c.st); got != c.want {
			t.Errorf("%+v of mode %d: %q, want %q", c.f, c.st.AcqMode, got, c.want)
		}
	}
}

// The packet list says what it is of when the screen shows less of the record:
// all of it, or a roll's longest stretch without a gap.
// TRLC-LINKS: REQ-DSO-214
func TestThePacketListSaysWhatItCovers(t *testing.T) {
	const n = 20000
	said := func(edit func(f *sample.Frame)) string {
		r := newBusHand(t)
		r.c.mu.Lock()
		r.c.decProto, r.c.decBaud, r.c.decChA = framecalc.ProtoUART, 100e6, 0
		r.c.mu.Unlock()
		f := denseUART(n)
		edit(f)
		r.show(f)
		r.c.OnFrame(f)
		r.c.amu.Lock()
		defer r.c.amu.Unlock()
		return r.c.ana.covers()
	}
	if got := said(func(*sample.Frame) {}); got != "" {
		t.Errorf("a record all on screen: %q", got)
	}
	held := func(f *sample.Frame) {
		h := slices.Repeat([]bool{false}, n)
		for i := 5000; i < 6000; i++ {
			h[i] = true
		}
		for i := range f.Traces {
			f.Traces[i].Held = h
		}
	}
	if got := said(held); !strings.Contains(got, "longest stretch without a gap, 28") {
		t.Errorf("a roll with a gap: %q", got)
	}
	a := &anaState{busG: geom{valid: n, sampleS: 2e-9}, busFor: framecalc.Focus{I0: 100, I1: 5000}, busOf: [2]int{0, n}}
	if got := a.covers(); got != "all 40.0 us of the record" && got != "all 40us of the record" {
		t.Errorf("a window on it: %q", got)
	}
	if got := a.coversShort(); got != "whole record" {
		t.Errorf("a window on it, short: %q", got)
	}
	a.res.Parts = []decode.Part{{From: 0, Upto: 5000}}
	if got := a.coversShort(); !strings.HasPrefix(got, "10") || !strings.Contains(got, " of 40") {
		t.Errorf("a stretch of it, short: %q", got)
	}
}
