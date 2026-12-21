//go:build !arm

// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import "unsafe"

// TRLC-LINKS: REQ-DSO-096
func sumU8Block(p *uint8, n int) uint32 {
	s := unsafe.Slice(p, n) //nolint:gosec // ABI shared with NEON twin; n is a multiple of 32
	var sum uint32
	for ; len(s) >= 4; s = s[4:] {
		sum += uint32(s[0]) + uint32(s[1]) + uint32(s[2]) + uint32(s[3])
	}
	return sum
}

// TRLC-LINKS: REQ-DSO-096
func shiftU8Block(dst, src *uint8, n int, shift int) {
	d := unsafe.Slice(dst, n) //nolint:gosec // ABI shared with NEON twin; n is a multiple of 32
	s := unsafe.Slice(src, n) //nolint:gosec // ABI shared with NEON twin; n is a multiple of 32
	var lut [256]uint8
	for v := range lut {
		lut[v] = uint8(min(max(v+shift, 0), 255)) //nolint:gosec // clamped to 0..255
	}
	for ; len(s) >= 4; s, d = s[4:], d[4:] {
		_ = d[3]
		d[0] = lut[s[0]]
		d[1] = lut[s[1]]
		d[2] = lut[s[2]]
		d[3] = lut[s[3]]
	}
}
