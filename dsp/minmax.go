// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

// minMaxBulk is the shortest run MinMax8 hands to the block: a shorter one
// is not worth the vector unit's result moving back (about 20 cycles on the
// Cortex-A8).
const minMaxBulk = 64

// MinMax8 is the least and the largest code of s (0, 0 for none): a record's
// extremes and a drawn column's, in 32-code blocks on the vector unit where
// the platform has one. Each sample's compare-and-branch is what a scan of a
// whole record cost.
// TRLC-LINKS: REQ-DSO-017
func MinMax8(s []uint8) (lo, hi uint8) {
	if len(s) == 0 {
		return 0, 0
	}
	lo, hi = s[0], s[0]
	if n := len(s) &^ 31; n >= minMaxBulk {
		lo, hi = minMax8Block(&s[0], n)
		s = s[n:]
	}
	for _, v := range s {
		if v < lo {
			lo = v
		} else if v > hi {
			hi = v
		}
	}
	return lo, hi
}

// MinMax8Spans computes the inclusive minimum and maximum of s[lo[i]:hi[i]+1]
// for each column i, writing them into mn[i] and mx[i]. It uses NEON on ARMv7
// with overlapping tail loads and direct lane stores (no NEON->ARM transfer).
// TRLC-LINKS: REQ-DSO-017
func MinMax8Spans(s []uint8, lo, hi []int32, mn, mx []uint8) {
	n := min(len(lo), len(hi), len(mn), len(mx))
	if len(s) == 0 || n == 0 {
		return
	}
	if !spansInside(lo[:n], hi[:n], len(s)) {
		panic("dsp: MinMax8Spans index out of range")
	}
	minMax8Spans(&s[0], &lo[0], &hi[0], &mn[0], &mx[0], n)
}

// spansInside reports whether every span lo[i]..hi[i] (hi included, as long
// as lo) runs forwards inside a record of n samples.
// TRLC-LINKS: REQ-DSO-017
func spansInside(lo, hi []int32, n int) bool {
	for i, a := range lo {
		if b := hi[i]; a < 0 || a > b || int(b) >= n {
			return false
		}
	}
	return true
}
