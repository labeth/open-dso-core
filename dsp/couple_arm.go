// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

// sumU8Block sums n uint8 codes at p, where n is a multiple of 32 and
// 32 <= n <= 1<<20.
//
// TRLC-LINKS: REQ-DSO-096
//
//go:noescape
func sumU8Block(p *uint8, n int) uint32

// shiftU8Block copies n bytes from src to dst adding shift with saturation to
// [0,255], where n is a multiple of 32, n >= 32, and -254 <= shift <= 254,
// shift != 0.
//
// TRLC-LINKS: REQ-DSO-096
//
//go:noescape
func shiftU8Block(dst, src *uint8, n int, shift int)
