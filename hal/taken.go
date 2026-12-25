package hal

import (
	"math"

	"github.com/labeth/open-dso-core/sample"
)

// ProbeFactor is a probe attenuation as the volts at the tip are scaled by it:
// p, below 1 too (a current probe's or an amplifier's), and 1 when none is set.
// TRLC-LINKS: REQ-DSO-015
func ProbeFactor(p float64) float64 {
	if p > 0 {
		return p
	}
	return 1
}

// TakenScale is how trace t's codes on the 8-bit view read in volts at the
// probe tip: volts = (code - 128)*vpc - off, at the scale and the offset the
// record was taken with, behind the probe factor of now. A setting changed
// since moves the picture, not the volts. A trace states what its codes are
// worth at the converter (sample.Scale): on a step that is a display zoom, the
// coarser range's (RangeV), so the zoom of the picture has no part in it, and
// neither have the codes a division nor the ladder. ok is false for a trace
// that states no scale.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-163
func TakenScale(t *sample.Trace, _ float64, _ []Step, probe float64) (off, vpc float64, ok bool) {
	if t == nil || t.Scale.PerCode == 0 {
		return 0, 0, false
	}
	k := 1.0
	if t.Probe > 0 && probe > 0 {
		k = probe / t.Probe
	}
	vpc = t.Scale.PerCode * t.Format.Unit8() * k
	off = ((t.Scale.Zero-float64(t.Format.Mid))*t.Scale.PerCode + t.Scale.OffsetV) * k
	return off, vpc, true
}

// RangeV is the V/div at the probe tip of the analog range channel ch of fe
// runs at setting c: c's V/div, or, on a step that is a display zoom
// (Step.Zoom), the coarser range the converter's codes are on.
// TRLC-LINKS: REQ-DSO-015
func RangeV(fe FrontEnd, ch int, c Channel) float64 {
	if fe == nil || !(c.VoltsDiv > 0) {
		return c.VoltsDiv
	}
	k := 1.0 // the ladder is behind the probe applied, which c may yet change
	if p := fe.Get(ch).Probe; p > 0 && c.Probe > 0 {
		k = c.Probe / p
	}
	zoom, near := 1.0, math.Inf(1)
	for _, s := range fe.Ladder(ch) {
		if d := math.Abs(math.Log(s.VoltsDiv * k / c.VoltsDiv)); d < near {
			zoom, near = max(s.Zoom, 1), d
		}
	}
	return c.VoltsDiv * zoom
}

// ScaleOf is TakenScale of a record beside the scale off and vpc that the
// settings of now give: theirs when the record states none or reads alike
// (the gain within half a percent, the offset within the half code a DAC's
// step makes of it). An AC-coupled channel's codes are stated from their
// mean, without an offset: the one of now stands.
// TRLC-LINKS: REQ-DSO-015, REQ-DSO-163
func ScaleOf(t *sample.Trace, cpd float64, ladder []Step, probe, off, vpc float64) (ownOff, ownVpc float64) {
	o, v, ok := TakenScale(t, cpd, ladder, probe)
	if !ok || t.Unread {
		return off, vpc
	}
	if t.Scale.Zero != float64(t.Format.Mid) {
		o = off
	}
	if math.Abs(v-vpc) <= .005*math.Abs(vpc) && math.Abs(o-off) <= .5*math.Abs(vpc) {
		return off, vpc
	}
	return o, v
}
