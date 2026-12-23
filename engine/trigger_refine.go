// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
)

// triggerRefineSpan is how far either side of the hardware trigger index the
// exact crossing is sought. The FPGA reports the trigger per SRAM word (two
// samples) after its hysteresis comparator fires, so the true level crossing
// lies within a few samples.
const triggerRefineSpan = 12

// maxRefineSpan bounds that span on a plan whose index steps are longer
// (hal.Plan.IndexStep).
const maxRefineSpan = 48

// RefineTriggerEdge returns the sub-sample position where the trigger channel
// crosses level in the trigger's direction, nearest the hardware index edgeX,
// by linear interpolation between the bracketing samples (Q8.8 values when q
// is present, codes otherwise). level is in 8-bit codes. It returns edgeX
// unchanged when no crossing lies within triggerRefineSpan. Word-level
// placement leaves the displayed edge wandering 4 ns peak to peak, 0.8
// divisions at 5 ns/div.
// TRLC-LINKS: REQ-DSO-011
func RefineTriggerEdge(sig []uint8, q []uint16, valid int, edgeX, level float64, rising bool) float64 {
	return refineEdge(sig, q, valid, edgeX, level, rising, triggerRefineSpan)
}

// refineEdge is RefineTriggerEdge within span samples, at most maxRefineSpan.
// TRLC-LINKS: REQ-DSO-011
func refineEdge(sig []uint8, q []uint16, valid int, edgeX, level float64, rising bool, span int) float64 {
	if valid < 2 || !(edgeX >= 0) || math.IsInf(edgeX, 0) {
		return edgeX
	}
	centre := int(edgeX)
	lo, hi := max(centre-span, 0), min(centre+span, valid-1)
	if lo >= hi {
		return edgeX
	}
	// the span's samples, from the source chosen once
	var buf [2*maxRefineSpan + 1]float64
	v := buf[:hi-lo+1]
	if len(q) >= valid {
		for k := range v {
			v[k] = float64(q[lo+k]) / 256
		}
	} else {
		for k := range v {
			v[k] = float64(sig[lo+k])
		}
	}
	best, bestDist := edgeX, math.Inf(1)
	for i := lo; i < hi; i++ {
		a, b := v[i-lo], v[i-lo+1]
		crossed := a < level && b >= level
		if !rising {
			crossed = a > level && b <= level
		}
		if !crossed || a == b {
			continue
		}
		x := float64(i) + (level-a)/(b-a)
		if d := math.Abs(x - edgeX); d < bestDist {
			best, bestDist = x, d
		}
	}
	return best
}

// ConfirmTriggerEdge reports whether the calibrated record really crosses
// level in the trigger's direction at the hardware trigger index edgeX. The
// fabric compares raw interleaved codes, whose five converters sit up to ~11
// codes apart: a level within that spread of a flat baseline fires on one
// converter's noise, with no edge in the signal (5 V/div at 1.6 V, 10 V/div
// at 1.6 V). Such a frame is not a trigger: software may
// check a trigger the FPGA pointed out, never search data it did not point
// at (owner rule). An envelope (min, max pairs) confirms when the buckets
// beside the index reach both sides of the level.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func ConfirmTriggerEdge(sig []uint8, q []uint16, valid int, edgeX, level float64, rising, envelope bool) bool {
	return confirmEdge(sig, q, valid, edgeX, level, rising, envelope, triggerRefineSpan)
}

// confirmEdge is ConfirmTriggerEdge within span samples.
// TRLC-LINKS: REQ-DSO-011, REQ-DSO-016
func confirmEdge(sig []uint8, q []uint16, valid int, edgeX, level float64, rising, envelope bool, span int) bool {
	if valid < 2 || !(edgeX >= 0) || edgeX >= float64(valid) {
		return false
	}
	at := func(i int) float64 {
		if len(q) >= valid {
			return float64(q[i]) / 256
		}
		return float64(sig[i])
	}
	centre := int(edgeX)
	if envelope {
		below, above := false, false
		for i := max(centre-4, 0); i <= min(centre+4, valid-1); i++ {
			v := at(i)
			below = below || v < level
			above = above || v >= level
		}
		return below && above
	}
	for i := max(centre-span, 0); i < min(centre+span, valid-1); i++ {
		a, b := at(i), at(i+1)
		if (rising && a < level && b >= level) || (!rising && a > level && b <= level) {
			return true
		}
	}
	return false
}
