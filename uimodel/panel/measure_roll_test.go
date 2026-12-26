// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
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

// MEASURE's statistics, and Auto's own look at a frame, are over every sample shown of
// a roll with gaps, as the value is.
// TRLC-LINKS: REQ-DSO-010, REQ-DSO-137, REQ-DSO-217
func TestStatisticsOfARollWithGaps(t *testing.T) {
	c, eng, now := spiCtl(t, wsview.Measure)
	it, share := measItem{ch: 0, param: measIndex("mean")}, 0.0
	c.mu.Lock()
	c.meas, c.showMeas = []measItem{it, {ch: 0, param: mPkpk}, {ch: 0, param: mFreq}}, true
	c.mu.Unlock()
	var f *sample.Frame
	for seq := range uint64(3) {
		f, share = slowRoll()
		f.Seq = seq + 1
		*now = now.Add(stabEvery)
		c.OnFrame(f)
	}
	st, pp := c.ana.stats[it], c.ana.stats[measItem{ch: 0, param: mPkpk}]
	if st == nil || pp == nil || st.N() < 2 {
		t.Fatalf("no statistics: %v", c.ana.stats)
	}
	es := eng.Snapshot()
	m := c.measureFrame(f, &es)[0]
	low := m.Vmin
	if math.Abs(m.Vmean-low-share*m.Vpp) > 1e-3*m.Vpp || m.HasTiming {
		t.Errorf("Auto: mean %g over the low, %.3f of %g wanted (timed %v)", m.Vmean-low, share, m.Vpp, m.HasTiming)
	}
	if math.Abs(st.Mean()-share*m.Vpp) > 1e-3*m.Vpp || math.Abs(pp.Mean()-m.Vpp) > 1e-3*m.Vpp {
		t.Errorf("the statistics' mean %g and Vpp %g, want %g and %g", st.Mean(), pp.Mean(), share*m.Vpp, m.Vpp)
	}
	if x := c.ana.stats[measItem{ch: 0, param: mFreq}]; x != nil && x.N() > 0 {
		t.Errorf("%d frequencies counted across gaps", x.N())
	}
}
