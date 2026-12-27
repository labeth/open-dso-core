// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// View is how a channel's codes are shown: volts = (code - 128)*VoltsPerCode -
// OffV at the probe tip, under the display's coupling (dsp.CoupleAC, which puts
// the zero at the record's mean, and dsp.CoupleGND), turned over by Invert.
type View struct {
	VoltsPerCode, OffV float64
	SampleS            float64
	Coupling           int
	Invert             bool
}

// Shown measures channel ch of frame f as v shows it: the one way from a record
// to the figures of the screen, the page and every remote query. nil without
// samples of the channel.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-021, REQ-DSO-096
func (v View) Shown(f *sample.Frame, ch int) *Result {
	r := v.Measure(f, ch)
	if r == nil {
		return nil
	}
	return v.Ends(r.WithClip(TraceClips(&f.Traces[ch], f.Len())))
}

// Measure is Shown before the converter's ends and the invert are told of (Ends):
// what a reader keeps from one picture to the next.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-021, REQ-DSO-096
func (v View) Measure(f *sample.Frame, ch int) *Result {
	if f == nil || ch < 0 || ch >= len(f.Traces) {
		return nil
	}
	if v.Coupling != dsp.CoupleDC {
		v.OffV = 0 // a coupled trace lies about the centre whatever the position
	}
	t := &f.Traces[ch]
	if t.Absent() { // the flat line that stands for it
		return Compute(sample.FlatLine(flatPart), v.VoltsPerCode, v.OffV, v.SampleS)
	}
	r := v.measure(f, ch)
	if v.Coupling == dsp.CoupleGND {
		return r
	}
	return r.WithPeaks(t, f.Len(), f.Content == sample.PeakPairs)
}

// measure is Measure of a channel that is there.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-021
func (v View) measure(f *sample.Frame, ch int) *Result {
	t := &f.Traces[ch]
	pairs := f.Content == sample.PeakPairs
	if t.Format.Storage == sample.U16 {
		r := TraceOfFrame(f, t, v.VoltsPerCode, v.OffV, v.Coupling)
		if r == nil || !pairs {
			return r
		}
		return OfFrame(f, t.View8(), nil, func(sig []uint8, _ []uint16) *Result { return v.ofPairs(r, f, ch, sig) })
	}
	return OfFrame(f, t.Codes8, t.Precision, func(sig []uint8, q []uint16) *Result {
		r := ComputeAcquisition(sig, q, v.VoltsPerCode, v.OffV, v.SampleS, v.Coupling, f.Cond.Guard)
		if r == nil || !pairs {
			return r
		}
		return v.ofPairs(r, f, ch, sig)
	})
}

// flatPart is enough of a flat line to measure it.
const flatPart = 1024

// ofPairs is OfEnvelope as v shows the pairs.
// TRLC-LINKS: REQ-DSO-021
func (v View) ofPairs(r *Result, f *sample.Frame, ch int, env []uint8) *Result {
	c := *r.OfEnvelope(f, ch, env, v.VoltsPerCode, v.OffV, v.SampleS, v.Coupling)
	c.PairsFollow = PairsResolve(env)
	return &c
}

// Ends is r, with the converter's ends it stands at (WithClip), as v's invert
// shows it. It comes last: the invert swaps rise and fall and complements the
// duty, which the envelope's timing would otherwise put back.
// TRLC-LINKS: REQ-DSO-021
func (v View) Ends(r *Result) *Result {
	if v.Invert {
		return r.Inverted()
	}
	return r
}
