// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// The readouts of a roll with gaps are of every sample on the screen, not of the
// longest stretch without a gap: a slow square's mean was its high or its low.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-021
func TestReadoutsOfARollWithGaps(t *testing.T) {
	const n = 3800
	f := &sample.Frame{Seq: 7, WinPoints: n, TriggerAt: -1, SampleS: 262e-6, Content: sample.RawDecimated, Flags: sample.Roll | sample.Ordered | sample.Precision}
	held := make([]bool, n)
	for ch := range 2 {
		tr := sample.Trace{Ch: ch, Format: sample.CodeFormat{Bits: 8, Storage: sample.U8, Max: 255, Mid: 128}, CodesPerDiv: 25, Valid: n, Codes8: make([]uint8, n), Precision: make([]uint16, n), PrecisionFrac: 8, Held: held, Scale: sample.Scale{Zero: 128, PerCode: .04}}
		for i := range n {
			if held[i] = i%250 >= 190; !held[i] {
				tr.Codes8[i] = 128
				if i%1700 < 850 {
					tr.Codes8[i] = 178
				}
			} else {
				tr.Codes8[i] = tr.Codes8[i-1]
			}
			tr.Precision[i] = uint16(tr.Codes8[i]) << 8
		}
		f.Traces = append(f.Traces, tr)
	}
	high, all := 0, 0
	for i := range n {
		if !held[i] {
			all++
			if f.Traces[0].Codes8[i] == 178 {
				high++
			}
		}
	}
	share := float64(high) / float64(all)
	_ = share
	hud := HUD{NumChans: 2, SampleS: f.SampleS}
	for ch := range 2 {
		hud.Ch[ch].VdivV, hud.Ch[ch].Probe = 1, 1
	}
	for _, seq := range []uint64{0, 7} { // uncached, and kept
		f.Seq = seq
		m := chanMeasure(f, hud, 0)
		if m == nil || !(m.Vpp > 0) || math.Abs(m.Vmean-share*m.Vpp) > 1e-9*m.Vpp || math.Abs(m.Vrms-math.Sqrt(share)*m.Vpp) > 1e-9*m.Vpp || !m.Gaps {
			t.Errorf("%.3f of the samples are high: %+v", share, m)
		}
	}
}
