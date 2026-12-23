//go:build !arm && !arm64

// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

// TRLC-LINKS: REQ-DSO-017
func minMax16Spans(s *uint16, lo, hi *int32, mn, mx *uint16, n int) {
	minMaxSpans(s, lo, hi, mn, mx, n)
}
