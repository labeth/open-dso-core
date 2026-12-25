// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// A channel switched on over a record it is not in has no trace, no reading
// and no frequency: its place in the record is a flat line nobody sampled.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-402
func TestAChannelNotInTheRecordIsNotDrawn(t *testing.T) {
	f := flatFrame(168, 128)
	f.Traces[1].Unread = true
	hud := HUD{Ch: [MaxChans]Channel{{VdivV: 1, Show: true}, {VdivV: 1, Show: true}}, TdivS: 500e-6, TrigPosFrac: .5, NumChans: 2, ChanExplicit: true}
	sf := NewImage565(m800)
	drawTraces(sf, fullPlot, f, hud, nil)
	if n := countColor(sf, colC2); n != 0 {
		t.Errorf("%d points of channel 2's colour over a record without it", n)
	}
	if n := countColor(sf, colC1); n == 0 {
		t.Error("channel 1 is in the record and not drawn")
	}
	if chanMeasure(f, hud, 1) != nil {
		t.Error("channel 2 is measured")
	}
	f.Flags.Set(sample.Envelope, true)
	for ch := range f.Traces {
		f.Traces[ch].Min8, f.Traces[ch].Max8 = f.Traces[ch].Codes8, f.Traces[ch].Codes8
	}
	sf = NewImage565(m800)
	drawTraces(sf, fullPlot, f, hud, nil)
	if n := countColor(sf, colC2); n != 0 {
		t.Errorf("envelope: %d points of channel 2's colour", n)
	}

	d := HD{v: &touchui.View{}}
	d.v.State.On = [4]bool{true, true}
	d.takeTraces(f)
	if d.drawn != 1 || d.order[0] != 0 {
		t.Errorf("the touch layout draws %d traces, the first of channel %d", d.drawn, d.order[0]+1)
	}
}

// A probe factor below 1 counts: a record taken behind 0.1x is drawn and read at
// the volts it was taken with, after a change of the factor too.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-403
func TestAProbeFactorBelowOneIsDrawn(t *testing.T) {
	tr := &sample.Trace{Codes8: []uint8{128}, Valid: 1, Format: sample.Format8, CodesPerDiv: 25, Scale: sample.Scale{PerCode: .1 / 25, Zero: 128}, Probe: .1}
	k := &touchui.Channel{Coupling: "DC", Probed: 1}
	k.Scale.V = .1
	if z, s := HDPlaced(tr, k); z != 1 || s != 0 {
		t.Errorf("a record of 0.1x at its own scale is drawn %g times as tall, %g div away", z, s)
	}
	c := Channel{VdivV: 1, Probe: .1} // 1 V/div at the input
	if vpc, _ := c.scale(25); vpc != 1.0/25*hal.ProbeFactor(.1) {
		t.Errorf("%g V a code", vpc)
	}
	for p, want := range map[float64]string{.1: "0.1", .001: "0.001", 1: "1", 2.5: "2.5", 10: "10", 1000: "1000"} {
		if got := string(appendProbe(nil, p)); got != want {
			t.Errorf("the foot writes a factor of %g as %q", p, got)
		}
	}
}
