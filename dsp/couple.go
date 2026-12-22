// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import "math"

// The coupling modes CoupleDisplay knows, hal.Coupling's values: a scope
// whose relay cannot block DC or ground its input models AC and GND on the
// samples instead.
const (
	CoupleDC  = 0
	CoupleAC  = 1
	CoupleGND = 2
)

// CoupleDisplay applies a coupling mode's software transform to a copy of sig
// for the display and measurements: DC passes through unchanged; AC removes the
// DC component (mean → mid-scale); GND shows a flat trace at mid-scale (the
// ground reference). The input is never mutated (it is shared with
// trigger/decode). Callers zero the channel's offset for AC/GND so the ground
// marker sits at the centred baseline.
// TRLC-LINKS: REQ-DSO-096
func CoupleDisplay(sig []uint8, mode int) []uint8 {
	switch mode {
	case CoupleAC:
		return RemoveDC(sig)
	case CoupleGND:
		out := make([]uint8, len(sig))
		for i := range out {
			out[i] = 128
		}
		return out
	default:
		return sig
	}
}

// CoupleDisplayInto is CoupleDisplay with the copy made in *buf, grown when
// it is too short: DC returns sig itself, any other mode a stretch of *buf,
// good until the next call with it.
// TRLC-LINKS: REQ-DSO-096
func CoupleDisplayInto(buf *[]uint8, sig []uint8, mode int) []uint8 {
	if mode != CoupleAC && mode != CoupleGND || len(sig) == 0 {
		return sig
	}
	if cap(*buf) < len(sig) {
		*buf = make([]uint8, len(sig))
	}
	out := (*buf)[:len(sig)]
	if mode == CoupleGND {
		for i := range out {
			out[i] = 128
		}
		return out
	}
	shiftInto(out, sig, dcShift(sig))
	return out
}

// CoupleDisplayBy is CoupleDisplay for part, a stretch of sig drawn on its own
// (a zoom's detail): AC moves it by what takes sig's DC away, so it sits where
// the whole trace does. part is never mutated.
// TRLC-LINKS: REQ-DSO-096
func CoupleDisplayBy(part, sig []uint8, mode int) []uint8 {
	switch mode {
	case CoupleAC:
		if len(sig) == 0 {
			return part
		}
		return shifted(part, dcShift(sig))
	case CoupleGND:
		return CoupleDisplay(part, CoupleGND)
	default:
		return part
	}
}

// CoupleDisplayByInto is CoupleDisplayBy with its copy in dst's storage, kept
// when it is large enough; DC passes part itself through and leaves dst alone.
// TRLC-LINKS: REQ-DSO-096
func CoupleDisplayByInto(dst, part, sig []uint8, mode int) []uint8 {
	if mode != CoupleAC && mode != CoupleGND || mode == CoupleAC && len(sig) == 0 {
		return part
	}
	if cap(dst) < len(part) {
		dst = make([]uint8, len(part))
	}
	out := dst[:len(part)]
	if mode == CoupleGND {
		for i := range out {
			out[i] = 128
		}
		return out
	}
	shiftInto(out, part, dcShift(sig))
	return out
}

// RemoveDC returns a copy of sig with its DC component removed: the record mean
// is shifted to mid-scale (code 128), clamped to [0,255]. The input is never
// mutated.
// TRLC-LINKS: REQ-DSO-096
func RemoveDC(sig []uint8) []uint8 {
	if len(sig) == 0 {
		return sig
	}
	return shifted(sig, dcShift(sig))
}

// DCShift is the integer code shift that moves sig's mean to mid-scale
// (code 128), returning 0 for an empty slice.
// TRLC-LINKS: REQ-DSO-096
func DCShift(sig []uint8) int {
	if len(sig) == 0 {
		return 0
	}
	return dcShift(sig)
}

// coupleBulk is the shortest run dcShift hands to sumU8Block (matching
// minMaxBulk so the NEON->ARM transfer cost is amortized). sumChunk caps each
// call so the 32-bit NEON accumulator never overflows.
const (
	coupleBulk = 64
	sumChunk   = 1 << 20
)

// dcShift is what moves sig's mean to mid-scale (code 128).
// TRLC-LINKS: REQ-DSO-096
func dcShift(sig []uint8) int {
	var sum uint64
	s := sig
	for len(s) >= coupleBulk {
		n := min(len(s)&^31, sumChunk)
		sum += uint64(sumU8Block(&s[0], n))
		s = s[n:]
	}
	for _, v := range s {
		sum += uint64(v)
	}
	return 128 - int(math.Round(float64(sum)/float64(len(sig))))
}

// shifted is a copy of sig moved by shift codes, clamped to [0,255].
// TRLC-LINKS: REQ-DSO-096
func shifted(sig []uint8, shift int) []uint8 {
	out := make([]uint8, len(sig))
	shiftInto(out, sig, shift)
	return out
}

// shiftInto writes sig moved by shift codes, clamped to [0,255], to out, as
// long as sig.
// TRLC-LINKS: REQ-DSO-096
func shiftInto(out, sig []uint8, shift int) {
	if len(sig) == 0 {
		return
	}
	switch {
	case shift == 0:
		copy(out, sig)
		return
	case shift <= -255:
		clear(out)
		return
	case shift >= 255:
		for i := range out {
			out[i] = 255
		}
		return
	}
	n := len(sig) &^ 31
	if n >= 32 {
		shiftU8Block(&out[0], &sig[0], n, shift)
	}
	for i := n; i < len(sig); i++ {
		out[i] = uint8(min(max(int(sig[i])+shift, 0), 255)) //nolint:gosec // clamped to 0..255
	}
}
