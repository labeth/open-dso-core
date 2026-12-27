// ENGMODEL-OWNER-UNIT: FU-DSO-INSTRUMENT

package instrument

import (
	"math"

	"github.com/labeth/open-dso-core/hal"
)

// The clamps a controller's trigger and acquisition settings go through,
// whichever scope and controller (ADR-INSTRUMENT-CLAMPS): the SDS1000CML+'s.

// The holdoff's and the average's ranges. MaxHoldoffS is the longest holdoff of a
// board whose trigger names none (hal.TrigCaps.MaxHoldoffS): Model.MaxHoldoff.
const (
	MaxHoldoffS = 10
	MaxAverages = 256
	MaxEresLen  = 64
)

// DefaultEresLen is the enhanced resolution's length until one is chosen: a
// mode that is picked filters (a length of 1 does nothing).
const DefaultEresLen = 15

// OrderPair reads a qualifier's two limits as a range whichever way round
// they came: an inverted pair (W max under W min, slope High under Low, from
// the web or SCPI) would never trigger. A zero limit is "unset"
// (e.g. T max under "<min") and is left where it is.
// TRLC-LINKS: REQ-DSO-011
func OrderPair(lo, hi float64) (float64, float64) {
	if lo > hi && hi > 0 {
		return hi, lo
	}
	return lo, hi
}

// A trigger level given as a share of the signal's swing keeps clear of its top
// and base, where the noise alone would cross it.
const (
	MinLevelFrac = .05
	MaxLevelFrac = .95
)

// ClampFrac clamps a level fraction to [MinLevelFrac, MaxLevelFrac].
// TRLC-LINKS: REQ-DSO-011
func ClampFrac(f float64) float64 {
	if !(f > MinLevelFrac) {
		return MinLevelFrac
	}
	return math.Min(f, MaxLevelFrac)
}

// ClampEresLen clamps a boxcar length to [3, MaxEresLen] and makes it odd
// (an even length above 3 steps down by one); one that filters nothing (1 or
// less: none chosen, or an old setup's) is DefaultEresLen.
// TRLC-LINKS: REQ-DSO-012
func ClampEresLen(l int) int {
	if l <= 1 {
		return DefaultEresLen
	}
	return max(3, (min(l, MaxEresLen)-1)|1)
}

// ClampHoldoff clamps a holdoff to [0, most] seconds; one that is not a
// number is off.
// TRLC-LINKS: REQ-DSO-011
func ClampHoldoff(sec, most float64) float64 {
	if !(sec > 0) {
		return 0
	}
	return math.Min(sec, most)
}

// HoldoffMost is the longest holdoff a trigger of capabilities c takes, seconds.
// TRLC-LINKS: REQ-DSO-011
func HoldoffMost(c hal.TrigCaps) float64 {
	if c.MaxHoldoffS > 0 {
		return c.MaxHoldoffS
	}
	return MaxHoldoffS
}

// ClampAverages clamps an average's frame count to [1, MaxAverages].
// TRLC-LINKS: REQ-DSO-012
func ClampAverages(n int) int { return min(max(n, 1), MaxAverages) }

// ClampCond is a qualifier's condition number in its two bits.
// TRLC-LINKS: REQ-DSO-011
func ClampCond(c int) int { return c & 3 }
