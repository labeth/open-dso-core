// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

// fill16 writes v into n consecutive RGB565 pixels starting at dst.
//
// TRLC-LINKS: REQ-DSO-021
//
//go:noescape
func fill16(dst *uint16, n int, v uint16)
