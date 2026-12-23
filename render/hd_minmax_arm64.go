// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

// hdMinMax16 is dsp.MinMax16Spans on the 64-bit vector unit: the least and
// the greatest word of s[lo[i]:hi[i]+1] for each column i.
// TRLC-LINKS: REQ-DSO-021
func hdMinMax16(s []uint16, lo, hi []int32, mn, mx []uint16) {
	n := min(len(lo), len(hi), len(mn), len(mx))
	if len(s) == 0 || n == 0 {
		return
	}
	last := uint32(len(s) - 1) //nolint:gosec // a record's length fits int32
	for i := range n {
		if a, b := lo[i], hi[i]; uint32(a) > last || uint32(b) > last || a > b { //nolint:gosec // negative is far too great
			panic("render: hdMinMax16 index out of range")
		}
	}
	hdSpans16(&s[0], &lo[0], &hi[0], &mn[0], &mx[0], n)
}

// hdSpans16 is hdMinMax16 for n columns, at least one, all inside s.
//
// TRLC-LINKS: REQ-DSO-021
//
//go:noescape
func hdSpans16(s *uint16, lo, hi *int32, mn, mx *uint16, n int)
