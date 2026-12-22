// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

// MinMax16Spans computes the inclusive minimum and maximum of s[lo[i]:hi[i]+1]
// for each column i, writing them into mn[i] and mx[i]. It uses NEON on ARMv7
// with overlapping tail loads and direct lane stores (no NEON->ARM transfer).
// TRLC-LINKS: REQ-DSO-017
func MinMax16Spans(s []uint16, lo, hi []int32, mn, mx []uint16) {
	n := min(len(lo), len(hi), len(mn), len(mx))
	if len(s) == 0 || n == 0 {
		return
	}
	maxIdx := uint32(len(s) - 1)
	for i := range n {
		a, b := lo[i], hi[i]
		if uint32(a) > maxIdx || uint32(b) > maxIdx || a > b {
			panic("dsp: MinMax16Spans index out of range")
		}
	}
	minMax16Spans(&s[0], &lo[0], &hi[0], &mn[0], &mx[0], n)
}
