// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

// fill16 writes v into n consecutive RGB565 pixels starting at dst.
//
// TRLC-LINKS: REQ-DSO-021
//
//go:noescape
func fill16(dst *uint16, n int, v uint16)

// fillLike fills row d (not empty) with v, as row like is: written, not
// copied, which would read as much memory as it writes.
// TRLC-LINKS: REQ-DSO-021
func fillLike(d, _ []uint16, v uint16) { fill16(&d[0], len(d), v) }
