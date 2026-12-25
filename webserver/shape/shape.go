// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package shape

import "math"

// The coupling display modes (/api/set coupling values; measure's coupling).
const (
	CouplingDC  = 0
	CouplingAC  = 1
	CouplingGND = 2
)

// belowHalf is the largest float64 below 0.5: int(v+belowHalf) is
// math.Round(v) for every v >= 0, where int(v+0.5) rounds belowHalf up to 1.
const belowHalf = 0.49999999999999994

// grow is dst at length n, its storage kept when it is large enough; the
// caller writes every element.
// TRLC-LINKS: REQ-DSO-163
func grow[T any](dst []T, n int) []T {
	if cap(dst) >= n {
		return dst[:n]
	}
	return make([]T, n)
}

// ResampleEnv nearest-resamples an envelope column array to n output columns.
// TRLC-LINKS: REQ-DSO-163
func ResampleEnv(v []uint8, envCols, n int) []int16 {
	return ResampleEnvInto(nil, v, envCols, n)
}

// ResampleEnvInto is ResampleEnv into dst's storage. Column x shows
// v[x*envCols/n], stepped without a division a column; columns past v read 0.
// TRLC-LINKS: REQ-DSO-163
func ResampleEnvInto(dst []int16, v []uint8, envCols, n int) []int16 {
	out := grow(dst, n)
	if n == 0 {
		return out
	}
	step, frac := envCols/n, envCols%n
	c, rem := 0, 0
	for x := range out {
		if c >= len(v) {
			clear(out[x:])
			break
		}
		out[x] = int16(v[c])
		c += step
		if rem += frac; rem >= n {
			rem -= n
			c++
		}
	}
	return out
}

// RawInt16 copies a raw code slice to the []int16 wire type without resampling —
// used when there is no trigger to anchor on (free-run). Codes are contiguous.
// TRLC-LINKS: REQ-DSO-163
func RawInt16(codes []uint8) []int16 { return RawInt16Into(nil, codes) }

// RawInt16Into is RawInt16 into dst's storage.
// TRLC-LINKS: REQ-DSO-163
func RawInt16Into(dst []int16, codes []uint8) []int16 {
	out := grow(dst, len(codes))
	for i, c := range codes {
		out[i] = int16(c)
	}
	return out
}

// Window maps a record onto n screen columns (spec 04 §5): centre on the
// software edge (or record middle for a flat frame), linear interpolation on
// native-fast bands, nearest sample on decimated. The window is clamped to
// stay within the record so the screen is filled with real data — the edge
// stays centred except near the record ends where there is no data to slide
// into view. Gaps (-1) only occur off the record; the client breaks the
// polyline there.
// TRLC-LINKS: REQ-DSO-163
func Window(sig []uint8, valid, winCols int, edgeX float64, interp bool, n int, posFrac float64) []int16 {
	return WindowInto(nil, sig, valid, winCols, edgeX, interp, n, posFrac)
}

// FlatInto is WindowInto of a flat line at the centre code, into dst's storage.
// TRLC-LINKS: REQ-DSO-163
func FlatInto(dst []int16, n int) []int16 {
	out := grow(dst, n)
	for x := range out {
		out[x] = 128
	}
	return out
}

// WindowInto is Window into dst's storage.
// TRLC-LINKS: REQ-DSO-163
func WindowInto(dst []int16, sig []uint8, valid, winCols int, edgeX float64, interp bool, n int, posFrac float64) []int16 {
	out := grow(dst, n)
	if valid < 1 {
		for x := range out {
			out[x] = -1
		}
		return out
	}
	win := float64(max(min(winCols, valid), 0))
	xc := edgeX
	// !(xc >= 0) also catches NaN and -Inf; +Inf is handled by the per-column
	// upper clamp below. A non-finite index (int(NaN) = min-int) panicked the
	// whole serve goroutine on one bad frame (frame-serve fuzz).
	if !(xc >= 0) { // no crossing: the screen centred on the record (lcd traceWindow)
		xc = float64(valid)/2 + (posFrac-0.5)*win
	}
	// Anchor the crossing at posFrac of the window (0.5 = centre). Do NOT clamp
	// `left` into the record: that would drag the anchor off posFrac whenever the
	// record has no crossing near its middle (sub-period displays), which is what
	// made 50/100 µs jitter. Instead clamp the sample INDEX per column — off-record
	// columns extend the nearest rail (repeat-nearest). This keeps the anchor
	// exactly at posFrac every frame and is periodicity-invariant: a crossing near
	// a record end renders identically to a mid-record one. It is byte-identical
	// wherever the window already fits inside the record.
	left, last := xc-win*posFrac, float64(valid-1)
	at := columns{left: left, win: win, n: float64(n)}
	if n&(n-1) == 0 {
		at.inv = 1 / at.n
	}
	x := 0
	for ; x < n && !(at.pos(x) > 0); x++ { // before the record; NaN and -Inf too
		out[x] = int16(sig[0])
	}
	if interp {
		for ; x < n; x++ {
			pos := at.pos(x)
			if pos >= last {
				break
			}
			i := int(pos)
			frac := pos - float64(i)
			out[x] = int16(float64(sig[i])*(1-frac) + float64(sig[i+1])*frac + belowHalf)
		}
	} else {
		for ; x < n; x++ {
			pos := at.pos(x)
			if pos >= last {
				break
			}
			out[x] = int16(sig[int(pos)])
		}
	}
	for ; x < n; x++ { // past its last sample
		out[x] = int16(sig[valid-1])
	}
	return out
}

// columns are the sample positions of a window's columns: column x lies at
// left + x*win/n, the quotient rounded once (x times a rounded win/n lands a
// sample low where the quotient is whole). inv is 1/n where that is exact,
// for a power of two (the page asks for 2048 columns), and saves the
// division; else 0.
type columns struct{ left, win, n, inv float64 }

// TRLC-LINKS: REQ-DSO-163
func (c *columns) pos(x int) float64 {
	d := float64(x) * c.win
	if c.inv != 0 {
		return c.left + d*c.inv
	}
	return c.left + d/c.n
}

// CoupleQ8 copies precision words with the coupling display transform
// (Coupling*): a copy taken while the frame lock is held. AC centering uses
// its fractional mean; exported raw records bypass this display operation.
// TRLC-LINKS: REQ-DSO-163
func CoupleQ8(src []uint16, cpl int) []uint16 { return CoupleQ8Into(nil, src, cpl) }

// CoupleQ8Into is CoupleQ8 into dst's storage (dst may be src).
// TRLC-LINKS: REQ-DSO-163
func CoupleQ8Into(dst, src []uint16, cpl int) []uint16 {
	if cpl == CouplingDC || len(src) == 0 {
		return append(dst[:0], src...)
	}
	out := grow(dst, len(src))
	if cpl == CouplingGND {
		for i := range out {
			out[i] = 32768
		}
		return out
	}
	shift := Q8Shift(src)
	for i, v := range src {
		out[i] = uint16(min(max(int(v)+shift, 0), 65535))
	}
	return out
}

// Q8Shift is what moves src's mean to mid-scale; 0 for none.
// TRLC-LINKS: REQ-DSO-163
func Q8Shift(src []uint16) int {
	if len(src) == 0 {
		return 0
	}
	var sum uint64
	for _, v := range src {
		sum += uint64(v)
	}
	// round(v - mean + 32768) is v + floor(32768.5 - mean) for a whole v: a
	// half rounds up, as math.Round does it above zero, and below zero both
	// clamp to 0. 32-bit: |shift| <= 32768.
	return int(math.Floor(32768.5 - float64(sum)/float64(len(src))))
}

// HeldRanges is the [a, b) runs of held samples among the first n; nil when
// there are none.
// TRLC-LINKS: REQ-DSO-071
func HeldRanges(held []bool, n int) [][2]int { return HeldRangesInto(nil, held, n) }

// HeldRangesInto is HeldRanges into dst's storage.
// TRLC-LINKS: REQ-DSO-071
func HeldRangesInto(dst [][2]int, held []bool, n int) [][2]int {
	out := dst[:0]
	if len(held) < n {
		return out
	}
	for i := 0; i < n; i++ {
		if !held[i] {
			continue
		}
		j := i
		for j < n && held[j] {
			j++
		}
		out = append(out, [2]int{i, j})
		i = j
	}
	return out
}
