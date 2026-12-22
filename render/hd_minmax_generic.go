//go:build !arm64

// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "github.com/labeth/open-dso-core/dsp"

// hdMinMax16 is dsp.MinMax16Spans: each column's least and greatest word.
// TRLC-LINKS: REQ-DSO-021
func hdMinMax16(s []uint16, lo, hi []int32, mn, mx []uint16) { dsp.MinMax16Spans(s, lo, hi, mn, mx) }
