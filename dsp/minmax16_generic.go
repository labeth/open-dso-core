//go:build !arm

// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import "unsafe"

// TRLC-LINKS: REQ-DSO-017
func minMax16Spans(s *uint16, lo, hi *int32, mn, mx *uint16, n int) {
	los := unsafe.Slice(lo, n) //nolint:gosec // ABI shared with NEON twin; caller checked bounds
	his := unsafe.Slice(hi, n) //nolint:gosec // ABI shared with NEON twin; caller checked bounds
	mns := unsafe.Slice(mn, n) //nolint:gosec // ABI shared with NEON twin; caller checked bounds
	mxs := unsafe.Slice(mx, n) //nolint:gosec // ABI shared with NEON twin; caller checked bounds
	var maxEnd int32
	for _, b := range his {
		if b > maxEnd {
			maxEnd = b
		}
	}
	src := unsafe.Slice(s, int(maxEnd)+1) //nolint:gosec // caller validated hi[i] < len(s)
	for i := range n {
		a, b := los[i], his[i]
		cur := src[a : b+1]
		loV, hiV := cur[0], cur[0]
		for _, v := range cur[1:] {
			if v < loV {
				loV = v
			} else if v > hiV {
				hiV = v
			}
		}
		mns[i], mxs[i] = loV, hiV
	}
}
