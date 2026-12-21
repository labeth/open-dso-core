// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

// minMax16Spans computes the extremes of s[lo[i]..hi[i]] for i in 0..n-1.
// All lo[i], hi[i] must satisfy 0 <= lo[i] <= hi[i] < len(s).
//
// TRLC-LINKS: REQ-DSO-017
//
//go:noescape
func minMax16Spans(s *uint16, lo, hi *int32, mn, mx *uint16, n int)
