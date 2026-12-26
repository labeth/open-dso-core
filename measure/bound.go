// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import "github.com/labeth/open-dso-core/sample"

// Bound is how a figure stands to the signal's own.
type Bound uint8

// The bounds. A figure is Exact unless the record cannot give it.
const (
	Exact   Bound = iota
	AtLeast       // the signal's own is this or more: ">"
	AtMost        // the signal's own is this or less: "<"
	NoValue       // the record does not tell
)

// The reasons of a bound, as a reading shows them.
const (
	WhyClipped = "Clipped"
	WhyTooFast = "Too fast"
	// WhyEnvelope: the record's extremes do not tell a mean or an RMS, and
	// too few of its samples were read, or none.
	WhyEnvelope = "Envelope"
	// WhyNoLevels: the signal settles at no top and base (ShootUnknown).
	WhyNoLevels = "No levels"
	// WhyGaps: no stretch between a roll's gaps holds a whole period (Gaps).
	WhyGaps = "Gaps"
)

// Mark is what stands before a figure of bound b.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func (b Bound) Mark() string {
	switch b {
	case AtLeast:
		return ">"
	case AtMost:
		return "<"
	case Exact, NoValue:
	}
	return ""
}

// WithClip is r of a record that stands at the converter's low or high end
// (ClipEnds of the codes as they were read, whatever the coupling shows).
// TRLC-LINKS: REQ-DSO-017
func (r *Result) WithClip(low, high bool) *Result {
	if r == nil || !low && !high {
		return r
	}
	c := *r
	c.ClipLow, c.ClipHigh = low, high
	return &c
}

// peakFew is how many samples at the converter's very end make an extreme a
// bound; of a live picture's extremes, each of a bucket of samples, one does.
const peakFew = 3

// WithPeaks is r of trace t's first n samples, which reach the converter's very
// low or high end if only for a few of them (WithClip's 1 in 200 is what moves a
// mean): pulses of 0.3 % duty read 5 V for 10 V, as exact. pairs: they are a live
// picture's extremes.
// TRLC-LINKS: REQ-DSO-017
func (r *Result) WithPeaks(t *sample.Trace, n int, pairs bool) *Result {
	if r == nil {
		return r
	}
	few := peakFew
	if pairs {
		few = 1
	}
	low, high := false, false
	fm := t.Format
	switch {
	case t.Ends[1] > t.Ends[0] && len(t.Precision) >= n:
		low, high = reaches(t.Precision[:n], t.Ends[0], t.Ends[1], few)
	case fm.Storage == sample.U16 && fm.Bits > 8 && fm.Max > fm.Min && len(t.Codes16) >= n:
		low, high = reaches(t.Codes16[:n], uint16(fm.Min), uint16(fm.Max), few) //nolint:gosec // words of 16 bits
	default:
		sig := t.Codes8
		if fm.Storage == sample.U16 {
			sig = t.View8()
		}
		lo, hi := RailsOf(fm)
		low, high = reaches(sig[:min(n, len(sig))], uint8(lo), uint8(hi), few) //nolint:gosec // codes of the 8-bit view
	}
	if !low && !high {
		return r
	}
	c := *r
	c.PeakLow, c.PeakHigh = low, high
	return &c
}

// reaches reports whether few words and more are at or past lo or hi.
// TRLC-LINKS: REQ-DSO-017
func reaches[T uint8 | uint16](w []T, lo, hi T, few int) (low, high bool) {
	atLo, atHi := 0, 0
	for _, v := range w {
		if v <= lo {
			atLo++
		} else if v >= hi {
			atHi++
		}
	}
	return atLo >= few, atHi >= few
}

// levelCut reports that the top (or the base) is itself the cut extreme: the
// pulses were flat against the converter's end.
// TRLC-LINKS: REQ-DSO-017
func (r *Result) levelCut() (low, high bool) {
	near := 0.02 * r.Vpp
	return r.PeakLow && r.Vbase-r.Vmin <= near, r.PeakHigh && r.Vmax-r.Vtop <= near
}

// BoundOf is how r's parameter id (the panel's name of it: "pkpk", "rise")
// stands to the signal's own, and why when it is not exact. A clipped record
// holds the least the signal swings, and neither its levels' shares (rise,
// fall, overshoot) nor its RMS. Its period stands: the same crossing comes round
// once a period at whatever level it is taken. The widths and the duty do not: they
// are taken halfway between the top and the base, and a cut one moves that level (a
// 50 % sine cut at its top reads 53 %). An
// edge that too few samples lie on took less than the intervals they span.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func (r *Result) BoundOf(id string) (b Bound, why string) {
	if r == nil {
		return Exact, ""
	}
	if r.ClipLow || r.ClipHigh {
		b = r.clipBound(id)
	}
	if b == Exact && (r.PeakLow || r.PeakHigh) {
		b = r.peakBound(id)
	}
	switch {
	case b != NoValue && r.ShootUnknown && (id == "ovsh" || id == "prsh"):
		return NoValue, WhyNoLevels
	case b != NoValue && r.Unknown(id):
		return NoValue, WhyEnvelope
	case b != Exact:
		return b, WhyClipped
	}
	if r.LimitS(id) > 0 {
		return AtMost, WhyTooFast
	}
	if r.Gaps && r.untimed(id) {
		return NoValue, WhyGaps
	}
	return Exact, ""
}

// untimed reports a time (id "freq", "rise") that r does not have.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func (r *Result) untimed(id string) bool {
	switch id {
	case "freq", "period", "duty":
		return !r.HasTiming
	case "rise":
		return !(r.RiseS > 0)
	case "fall":
		return !(r.FallS > 0)
	case "pwid":
		return !(r.PosWidthS > 0)
	case "nwid":
		return !(r.NegWidthS > 0)
	}
	return false
}

// Unknown reports a mean or an RMS (id "mean", "rms", "acrms") that neither the
// envelope nor the samples read of its record tell: it is shown as no reading.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func (r *Result) Unknown(id string) bool {
	switch id {
	case "mean":
		return r.EnvAliased || r.MeanUnknown
	case "rms":
		return r.EnvAliased || r.RMSUnknown
	case "acrms":
		return r.EnvAliased || r.ACUnknown
	}
	return false
}

// LimitS is what an edge too few samples lie on (id "rise" or "fall") took
// less than, 0 for one they resolve and for any other parameter.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func (r *Result) LimitS(id string) float64 {
	switch id {
	case "rise":
		return r.RiseLimS
	case "fall":
		return r.FallLimS
	}
	return 0
}

// peakBound is BoundOf in a record a few samples of which reach the converter's
// end: its extreme and what is reckoned from it.
// TRLC-LINKS: REQ-DSO-017
func (r *Result) peakBound(id string) Bound {
	lowCut, highCut := r.levelCut()
	switch id {
	case "pkpk":
		return AtLeast
	case "max":
		if r.PeakHigh {
			return AtLeast
		}
	case "min":
		if r.PeakLow {
			return AtMost
		}
	case "top":
		if highCut {
			return AtLeast
		}
	case "base":
		if lowCut {
			return AtMost
		}
	case "ampl":
		if lowCut || highCut {
			return AtLeast
		}
	case "rise", "fall":
		if lowCut || highCut {
			return NoValue
		}
	case "ovsh":
		return shareBound(r.PeakHigh, lowCut || highCut)
	case "prsh":
		return shareBound(r.PeakLow, lowCut || highCut)
	}
	return Exact
}

// shareBound is the bound of an excursion's share of the amplitude: more where
// its peak is cut, unknown where a level is.
// TRLC-LINKS: REQ-DSO-017
func shareBound(peak, level bool) Bound {
	switch {
	case level:
		return NoValue
	case peak:
		return AtLeast
	}
	return Exact
}

// clipBound is BoundOf in a clipped record. Under AC coupling its levels lie
// about a mean that is itself short of the signal's: 0 to 10 V pulses of 10 %
// duty cut at 5 V have a base at -0.5 V, and in truth at -1 V. Both ends are bounds
// then, whichever is cut, and the mean is 0.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-096
func (r *Result) clipBound(id string) Bound {
	if r.AboutMean {
		switch id {
		case "max", "top":
			return AtLeast
		case "min", "base":
			return AtMost
		case "mean":
			return Exact
		case "rms":
			return AtLeast // the AC RMS
		}
	}
	switch id {
	case "pkpk", "ampl", "acrms":
		return AtLeast
	case "max", "top":
		if r.ClipHigh {
			return AtLeast
		}
	case "min", "base":
		if r.ClipLow {
			return AtMost
		}
	case "mean":
		switch {
		case r.ClipLow && r.ClipHigh:
			return NoValue
		case r.ClipHigh:
			return AtLeast
		}
		return AtMost
	case "rms", "rise", "fall", "ovsh", "prsh", "duty", "pwid", "nwid":
		return NoValue
	}
	return Exact
}
