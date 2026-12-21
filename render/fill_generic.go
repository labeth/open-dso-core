//go:build !arm

// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "unsafe"

// fill16 writes v into n consecutive RGB565 pixels starting at dst using
// 64-bit write-only stores (4 pixels/store) without source DRAM reads.
// TRLC-LINKS: REQ-DSO-021
func fill16(dst *uint16, n int, v uint16) {
	if n <= 0 {
		return
	}
	s := unsafe.Slice(dst, n) //nolint:gosec // ABI shared with NEON twin; caller checked bounds
	i := 0
	for i < n && uintptr(unsafe.Pointer(&s[i]))&7 != 0 { //nolint:gosec // align to 8 bytes
		s[i] = v
		i++
	}
	if rem := n - i; rem >= 4 {
		w := uint64(v)
		w |= w << 16
		w |= w << 32
		u64 := unsafe.Slice((*uint64)(unsafe.Pointer(&s[i])), rem/4) //nolint:gosec // 8-byte aligned slice of rem/4 words
		for k := range u64 {
			u64[k] = w
		}
		i += len(u64) * 4
	}
	for ; i < n; i++ {
		s[i] = v
	}
}
