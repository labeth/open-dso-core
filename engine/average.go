// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math/bits"

	"github.com/labeth/open-dso-core/instrument"
)

// EresQ8 filters src in place with a centred moving average of length samples,
// keeping fractional codes. The shrinking end windows never wrap or introduce
// fabricated samples.
// TRLC-LINKS: REQ-DSO-012
func EresQ8(src []uint16, length int) {
	length = ClampEresLen(length)
	if length <= 1 || len(src) == 0 {
		return
	}
	half := length / 2
	var was [instrument.MaxEresLen]uint16 // the last samples written over, by index
	lo, hi, sum := 0, 0, uint32(0)
	var by Recip // division by the window's samples, rebuilt where it shrinks
	byN := uint32(0)
	for i := range src {
		end := min(i+half+1, len(src))
		for hi < end {
			sum += uint32(src[hi])
			hi++
		}
		start := max(i-half, 0)
		for lo < start {
			sum -= uint32(was[lo%len(was)])
			lo++
		}
		n := uint32(hi - lo)
		if n != byN {
			by, byN = NewRecip(n), n
		}
		was[i%len(was)] = src[i]
		src[i] = uint16(by.Div(sum + n/2)) //nolint:gosec // G115: a mean of Q8.8 codes
	}
}

// Recip divides by d with a multiply and a shift (the ARM has no divide
// instruction; a division is a library call): exact, by Granlund and
// Montgomery's bound, for every dividend below 2^(17+⌈log₂d⌉), which a sum of
// at most d 16-bit samples and half d is.
type Recip struct {
	m uint64
	s uint
}

// NewRecip is division by d (at least 1).
// TRLC-LINKS: REQ-DSO-012
func NewRecip(d uint32) Recip {
	l := uint(bits.Len32(d - 1)) // ⌈log₂d⌉
	s := 17 + 2*l
	return Recip{m: (uint64(1)<<s + uint64(d) - 1) / uint64(d), s: s}
}

// Div is x/d, rounded down.
// TRLC-LINKS: REQ-DSO-012
func (r Recip) Div(x uint32) uint32 { return uint32(uint64(x) * r.m >> r.s) } //nolint:gosec // G115: NewRecip picks m and s so the quotient fits 32 bits
