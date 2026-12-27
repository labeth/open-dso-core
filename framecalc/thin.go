// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// Thin is f with its screen cut to about samples a screen, decimated as
// the FPGA decimates a record: means of k samples each, k the most that
// leaves the screen at least samples, then the precision filter's flat
// passband to 0.075 of the thinned rate (dsp.ConditionQ8). A board whose
// record is always its whole memory delivers a record far deeper than a
// reader asked for (390,000 samples where a bus search asked for 8,192),
// and a search of it decoded for seconds the edges of a bus that a record
// decimated to the samples asked for does not resolve: a 115200 Bd UART at
// 20ms/div, which the filter takes to its mean. f itself when it holds
// fewer than twice samples a screen, or is no record of samples.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func Thin(f *sample.Frame, samples int) *sample.Frame {
	if f == nil || samples <= 0 || f.WinPoints < 2*samples || f.Content == sample.PeakPairs ||
		f.Flags.Has(sample.Envelope) || f.Flags.Has(sample.Roll) {
		return f
	}
	k := f.WinPoints / samples
	valid := Valid(f)
	n := valid / k
	if n < 32 {
		return f
	}
	v := *f
	v.Store, v.Lasting = sample.Hold{}, false // its words are its own
	v.Traces = make([]sample.Trace, len(f.Traces))
	for i := range f.Traces {
		t := &f.Traces[i]
		o := sample.Trace{Ch: t.Ch, Format: sample.Format8, Valid: n, Scale: t.Scale, CodesPerDiv: t.CodesPerDiv8(), Probe: t.Probe}
		if c := codes8(f, i); len(c) >= n*k {
			o.Codes8 = means8(c[:n*k], k)
		}
		v.Traces[i] = o
	}
	v.Flags.Set(sample.Precision, false)
	v.SampleS *= float64(k)
	v.AcqDecim = max(f.AcqDecim, 1) * k
	v.Depth, v.WinPoints = n, f.WinPoints/k
	if f.TriggerAt >= 0 {
		v.TriggerAt = f.TriggerAt / float64(k)
	}
	v.Details, v.Match = nil, nil
	return &v
}

// Head is the first n samples of f, f itself where it holds no more.
// TRLC-LINKS: REQ-DSO-214
func Head(f *sample.Frame, n int) *sample.Frame { return Part(f, 0, n) }

// Part is the n samples of f from sample from on, or its last n where it holds
// fewer after that; f itself where it holds no more than n.
// TRLC-LINKS: REQ-DSO-214
func Part(f *sample.Frame, from, n int) *sample.Frame {
	if f == nil || n < 32 || n >= Valid(f) {
		return f
	}
	from = min(max(from, 0), Valid(f)-n)
	v := *f
	v.Traces = make([]sample.Trace, len(f.Traces))
	for i := range f.Traces {
		t := &f.Traces[i]
		v.Traces[i] = sample.Trace{Ch: t.Ch, Format: sample.Format8, Valid: n, Scale: t.Scale, CodesPerDiv: t.CodesPerDiv8(), Probe: t.Probe}
		if c := codes8(f, i); len(c) >= from+n {
			v.Traces[i].Codes8 = c[from : from+n]
		}
	}
	v.Flags.Set(sample.Precision, false)
	v.TriggerAt -= float64(from)
	v.Depth, v.Details, v.Match = n, nil, nil
	return &v
}

// means8 is the means of each k codes of c, filtered at their rate
// (dsp.ConditionQ8), rounded to codes.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func means8(c []uint8, k int) []uint8 {
	q := make([]uint16, len(c)/k)
	for i := range q {
		s := 0
		for _, x := range c[i*k : i*k+k] {
			s += int(x)
		}
		q[i] = uint16((s<<8 + k/2) / k) //nolint:gosec // G115: a mean of 8-bit codes in Q8.8
	}
	dsp.ConditionQ8(q, make([]uint16, len(q)))
	out := make([]uint8, len(q))
	for i, w := range q {
		out[i] = uint8(min(255, (int(w)+128)>>8))
	}
	return out
}
