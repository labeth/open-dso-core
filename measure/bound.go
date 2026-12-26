// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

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

// clipBound is BoundOf in a clipped record.
// TRLC-LINKS: REQ-DSO-017
func (r *Result) clipBound(id string) Bound {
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
