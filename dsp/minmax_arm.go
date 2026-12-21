// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

// minMax8Block is the extremes of the n codes at p, n a multiple of 32 and
// at least 32.
//
// TRLC-LINKS: REQ-DSO-017
//
//go:noescape
func minMax8Block(p *uint8, n int) (lo, hi uint8)

// minMax8Spans computes the extremes of s[lo[i]..hi[i]] for i in 0..n-1.
// All lo[i], hi[i] must satisfy 0 <= lo[i] <= hi[i] < len(s).
//
// TRLC-LINKS: REQ-DSO-017
//
//go:noescape
func minMax8Spans(s *uint8, lo, hi *int32, mn, mx *uint8, n int)
