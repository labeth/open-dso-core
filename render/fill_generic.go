//go:build !arm

// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "unsafe"

// fill16 writes v into the n (at least 1) pixels from dst: a short stretch by
// hand, the rest copies of it that stay in the cache.
// TRLC-LINKS: REQ-DSO-021
func fill16(dst *uint16, n int, v uint16) {
	s := unsafe.Slice(dst, n) //nolint:gosec // ABI shared with the NEON twin; the caller checked the bounds
	i := min(n, 32)
	for k := range s[:i] {
		s[k] = v
	}
	for i < n {
		i += copy(s[i:], s[:min(i, 1024)])
	}
}

// fillLike fills row d with v, as row like is: a copy.
// TRLC-LINKS: REQ-DSO-021
func fillLike(d, like []uint16, _ uint16) { copy(d, like) }
