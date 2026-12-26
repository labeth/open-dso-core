// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// slowRoll is a chunked roll's screen of a slow square, 0 and 50 codes high, and
// the share of the samples shown that are high.
// TRLC-LINKS: REQ-DSO-010
func slowRoll() (*sample.Frame, float64) {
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
	return f, float64(high) / float64(all)
}

// MEASURE reads the mean and the RMS of a roll with gaps over every sample on the
// screen, and says that no period fits between the gaps.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-217, REQ-DSO-403
func TestMeasureARollWithGaps(t *testing.T) {
	f, share := slowRoll()
	s := &sv{nch: 2, probe: [maxChans]float64{1, 1}, vert: [maxChans]vstep{testLadder[10], testLadder[10]}}
	m := measureCh(new([]uint8), f, s, 0)
	if m == nil || math.Abs(m.Vmean-share*m.Vpp) > 1e-9*m.Vpp || math.Abs(m.Vrms-math.Sqrt(share)*m.Vpp) > 1e-9*m.Vpp || !(m.Vpp > 0) {
		t.Fatalf("%.3f of the samples are high: %+v", share, m)
	}
	if _, why := m.BoundOf(measFreq); why != measure.WhyGaps || !math.IsNaN(measValue(m, measIndex(measFreq))) {
		t.Errorf("the frequency: %q", why)
	}
}
