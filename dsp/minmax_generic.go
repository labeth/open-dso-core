//go:build !arm

// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import "unsafe"

// TRLC-LINKS: REQ-DSO-017
func minMax8Block(p *uint8, n int) (lo, hi uint8) {
	s := unsafe.Slice(p, n) //nolint:gosec // the block ABI the NEON twin shares: p points at n codes
	lo, hi = s[0], s[0]
	for _, v := range s {
		lo, hi = min(lo, v), max(hi, v)
	}
	return lo, hi
}

// TRLC-LINKS: REQ-DSO-017
func minMax8Spans(s *uint8, lo, hi *int32, mn, mx *uint8, n int) {
	minMaxSpans(s, lo, hi, mn, mx, n)
}

// minMaxSpans is the spans' minimum and maximum for either sample width.
// TRLC-LINKS: REQ-DSO-017
func minMaxSpans[T uint8 | uint16](s *T, lo, hi *int32, mn, mx *T, n int) {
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
