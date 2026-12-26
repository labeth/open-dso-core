// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEWEB

package scopeweb_test

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/scopeweb"
)

// The page's readings of a roll with gaps are of every sample shown, in DC and AC,
// with precision words or without.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-163
func TestReadingsOfARollWithGaps(t *testing.T) {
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
	for _, words := range []bool{true, false} {
		if !words {
			for ch := range f.Traces {
				f.Traces[ch].Precision, f.Traces[ch].PrecisionFrac = nil, 0
			}
			f.Seq++
		}
		s := scopeweb.New(scopeweb.Config{Board: halfake.New(halfake.Config{}), Instrument: instrument.New(instrument.State{TimeDivS: .1}, nil), Frames: oneFrame{f}, Scales: pinScales{cpl: [2]int{0, 1}}})
		rep := s.BuildReply(f, scopeweb.ReplyQuery{Cols: 800, Full: true, Vpc: [2]float64{.04, .04}, PosFrac: .5})
		if m := rep.M1; m == nil || math.Abs(m.Vmean-share*2) > 1e-9 || math.Abs(m.Vrms-math.Sqrt(share)*2) > 1e-9 || !m.Gaps {
			t.Errorf("words %v, DC: %.3f of the samples are high: %+v", words, share, m)
		}
		ac := 2 * math.Sqrt(share*(1-share))
		if m := rep.M2; m == nil || math.Abs(m.Vmean) > .021 || math.Abs(m.VrmsAC-ac) > 1e-9 || math.Abs(m.Vmax-2*(1-share)) > .021 {
			t.Errorf("words %v, AC: %.3f of the samples are high: %+v", words, share, m)
		}
	}
}
