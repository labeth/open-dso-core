// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package shape

import "math"

// The coupling display modes (/api/set coupling values; measure's coupling).
const (
	CouplingDC  = 0
	CouplingAC  = 1
	CouplingGND = 2
)

// growI16 returns dst resized to length n, reusing its capacity when sufficient.
// TRLC-LINKS: REQ-DSO-163
func growI16(dst []int16, n int) []int16 {
	if cap(dst) >= n {
		return dst[:n]
	}
	return make([]int16, n)
}

// growU8 returns dst resized to length n, reusing its capacity when sufficient.
// TRLC-LINKS: REQ-DSO-163
func growU8(dst []uint8, n int) []uint8 {
	if cap(dst) >= n {
		return dst[:n]
	}
	return make([]uint8, n)
}

// growU16 returns dst resized to length n, reusing its capacity when sufficient.
// TRLC-LINKS: REQ-DSO-163
func growU16(dst []uint16, n int) []uint16 {
	if cap(dst) >= n {
		return dst[:n]
	}
	return make([]uint16, n)
}

// ResampleEnv nearest-resamples an envelope column array to n output columns.
// TRLC-LINKS: REQ-DSO-163
func ResampleEnv(v []uint8, envCols, n int) []int16 {
	return ResampleEnvInto(make([]int16, n), v, envCols, n)
}

// ResampleEnvInto nearest-resamples v into dst (reused when large enough).
// TRLC-LINKS: REQ-DSO-163
func ResampleEnvInto(dst []int16, v []uint8, envCols, n int) []int16 {
	out := growI16(dst, n)
	if n <= 0 {
		return out
	}
	vlen := len(v)
	if vlen == 0 {
		clear(out)
		return out
	}
	if envCols == n && vlen >= n {
		src := v[:n]
		_ = out[n-1]
		for i, b := range src {
			out[i] = int16(b)
		}
		return out
	}
	if envCols == 0 {
		fill := int16(v[0])
		for i := range out {
			out[i] = fill
		}
		return out
	}
	if envCols < 0 {
		for x := range n {
			c := x * envCols / n
			if c >= 0 && c < vlen {
				out[x] = int16(v[c])
			} else {
				out[x] = 0
			}
		}
		return out
	}
	q, r := envCols/n, envCols%n
	c, rem := 0, 0
	if int64(n-1)*int64(envCols)/int64(n) < int64(vlen) {
		_ = out[n-1]
		for x := range n {
			out[x] = int16(v[c])
			c += q
			rem += r
			if rem >= n {
				rem -= n
				c++
			}
		}
		return out
	}
	for x := range n {
		if c >= vlen {
			clear(out[x:])
			break
		}
		out[x] = int16(v[c])
		c += q
		rem += r
		if rem >= n {
			rem -= n
			c++
		}
	}
	return out
}

// ResampleEnvU8Into nearest-resamples v into a uint8 destination slice,
// reusing dst when large enough.
// TRLC-LINKS: REQ-DSO-163
func ResampleEnvU8Into(dst, v []uint8, envCols, n int) []uint8 {
	out := growU8(dst, n)
	if n <= 0 {
		return out
	}
	vlen := len(v)
	if vlen == 0 {
		clear(out)
		return out
	}
	if envCols == n && vlen >= n {
		copy(out, v[:n])
		return out
	}
	if envCols == 0 {
		fill := v[0]
		for i := range out {
			out[i] = fill
		}
		return out
	}
	if envCols < 0 {
		for x := range n {
			c := x * envCols / n
			if c >= 0 && c < vlen {
				out[x] = v[c]
			} else {
				out[x] = 0
			}
		}
		return out
	}
	q, r := envCols/n, envCols%n
	c, rem := 0, 0
	if int64(n-1)*int64(envCols)/int64(n) < int64(vlen) {
		_ = out[n-1]
		for x := range n {
			out[x] = v[c]
			c += q
			rem += r
			if rem >= n {
				rem -= n
				c++
			}
		}
		return out
	}
	for x := range n {
		if c >= vlen {
			clear(out[x:])
			break
		}
		out[x] = v[c]
		c += q
		rem += r
		if rem >= n {
			rem -= n
			c++
		}
	}
	return out
}

// RawInt16 copies a raw code slice to the []int16 wire type without resampling —
// used when there is no trigger to anchor on (free-run). Codes are contiguous.
// TRLC-LINKS: REQ-DSO-163
func RawInt16(codes []uint8) []int16 {
	return RawInt16Into(make([]int16, len(codes)), codes)
}

// RawInt16Into widens codes into dst, reusing dst's backing array when large enough.
// TRLC-LINKS: REQ-DSO-163
func RawInt16Into(dst []int16, codes []uint8) []int16 {
	n := len(codes)
	out := growI16(dst, n)
	if n == 0 {
		return out
	}
	_ = out[n-1]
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
	return WindowInto(make([]int16, n), sig, valid, winCols, edgeX, interp, n, posFrac)
}

// windowBounds computes the window start, column step, and [xLo, xHi) interior
// indices where 0 < left + x*step < valid-1.
// TRLC-LINKS: REQ-DSO-163
func windowBounds(valid, win, n int, edgeX, posFrac float64) (left, step float64, xLo, xHi int, constant bool, constPos float64) {
	xc := edgeX
	// !(xc >= 0) also catches NaN and -Inf; +Inf is handled by the upper clamp.
	if !(xc >= 0) {
		xc = float64(valid)/2 + (posFrac-0.5)*float64(win)
	}
	left = xc - float64(win)*posFrac
	maxPos := float64(valid - 1)
	if valid == 1 || math.IsNaN(left) || math.IsInf(left, -1) {
		return 0, 0, 0, 0, true, 0
	}
	if math.IsInf(left, 1) {
		return 0, 0, 0, 0, true, maxPos
	}
	if win <= 0 {
		pos := left
		if !(pos >= 0) {
			pos = 0
		} else if pos > maxPos {
			pos = maxPos
		}
		return 0, 0, 0, 0, true, pos
	}
	step = float64(win) / float64(n)
	if left <= 0 {
		f := math.Floor(-left/step) + 1
		if f >= float64(n) {
			xLo = n
		} else if f > 0 {
			xLo = int(f)
		}
		for xLo > 0 && left+float64(xLo-1)*step > 0 {
			xLo--
		}
		for xLo < n && !(left+float64(xLo)*step > 0) {
			xLo++
		}
	}
	xHi = n
	if left+float64(n-1)*step >= maxPos {
		f := math.Ceil((maxPos - left) / step)
		if f <= float64(xLo) {
			xHi = xLo
		} else if f < float64(n) {
			xHi = int(f)
		}
		for xHi > xLo && left+float64(xHi-1)*step >= maxPos {
			xHi--
		}
		for xHi < n && left+float64(xHi)*step < maxPos {
			xHi++
		}
	}
	return left, step, xLo, xHi, false, 0
}

// WindowInto maps a record onto n screen columns in dst, reusing dst's backing
// array when large enough.
// TRLC-LINKS: REQ-DSO-163
func WindowInto(dst []int16, sig []uint8, valid, winCols int, edgeX float64, interp bool, n int, posFrac float64) []int16 {
	out := growI16(dst, n)
	if n <= 0 {
		return out
	}
	if valid < 1 {
		for x := range out {
			out[x] = -1
		}
		return out
	}
	sig = sig[:valid]
	win := min(winCols, valid)
	left, step, xLo, xHi, constant, constPos := windowBounds(valid, win, n, edgeX, posFrac)
	if constant {
		var val int16
		if !interp {
			val = int16(sig[int(constPos)])
		} else {
			i := int(constPos)
			v := float64(sig[i])
			if i+1 < valid {
				frac := constPos - float64(i)
				v = v + (float64(sig[i+1])-v)*frac
			}
			val = int16(v + 0.5)
		}
		for x := range out {
			out[x] = val
		}
		return out
	}
	_ = out[n-1]
	first := int16(sig[0])
	for x := range xLo {
		out[x] = first
	}
	last := int16(sig[valid-1])
	for x := xHi; x < n; x++ {
		out[x] = last
	}
	if !interp {
		if left == math.Trunc(left) {
			// Exact integer left: integer Bresenham matches left + x*win/n bit-for-bit
			// with zero floating-point work or division in the loop.
			num := int64(xLo) * int64(win)
			c := int(left) + int(num/int64(n))
			rem := int(num % int64(n))
			q, r := win/n, win%n
			for x := xLo; x < xHi; x++ {
				out[x] = int16(sig[c])
				c += q
				rem += r
				if rem >= n {
					rem -= n
					c++
				}
			}
			return out
		}
		for x := xLo; x < xHi; x++ {
			out[x] = int16(sig[int(left+float64(x)*step)])
		}
		return out
	}
	for x := xLo; x < xHi; x++ {
		pos := left + float64(x)*step
		i := int(pos)
		a := float64(sig[i])
		out[x] = int16(a + (float64(sig[i+1])-a)*(pos-float64(i)) + 0.5)
	}
	return out
}

// WindowU8Into maps a record onto n screen columns directly as uint8 codes in
// dst, reusing dst's backing array when large enough (returns empty when valid < 1).
// TRLC-LINKS: REQ-DSO-163
func WindowU8Into(dst, sig []uint8, valid, winCols int, edgeX float64, interp bool, n int, posFrac float64) []uint8 {
	out := growU8(dst, n)
	if n <= 0 || valid < 1 {
		return out[:0]
	}
	sig = sig[:valid]
	win := min(winCols, valid)
	left, step, xLo, xHi, constant, constPos := windowBounds(valid, win, n, edgeX, posFrac)
	if constant {
		var val uint8
		if !interp {
			val = sig[int(constPos)]
		} else {
			i := int(constPos)
			v := float64(sig[i])
			if i+1 < valid {
				frac := constPos - float64(i)
				v = v + (float64(sig[i+1])-v)*frac
			}
			val = uint8(v + 0.5)
		}
		for x := range out {
			out[x] = val
		}
		return out
	}
	_ = out[n-1]
	first := sig[0]
	for x := range xLo {
		out[x] = first
	}
	last := sig[valid-1]
	for x := xHi; x < n; x++ {
		out[x] = last
	}
	if !interp {
		if left == math.Trunc(left) {
			num := int64(xLo) * int64(win)
			c := int(left) + int(num/int64(n))
			rem := int(num % int64(n))
			q, r := win/n, win%n
			for x := xLo; x < xHi; x++ {
				out[x] = sig[c]
				c += q
				rem += r
				if rem >= n {
					rem -= n
					c++
				}
			}
			return out
		}
		for x := xLo; x < xHi; x++ {
			out[x] = sig[int(left+float64(x)*step)]
		}
		return out
	}
	for x := xLo; x < xHi; x++ {
		pos := left + float64(x)*step
		i := int(pos)
		a := float64(sig[i])
		out[x] = uint8(a + (float64(sig[i+1])-a)*(pos-float64(i)) + 0.5)
	}
	return out
}

// CoupleQ8 copies precision words with the coupling display transform
// (Coupling*): a copy taken while the frame lock is held. AC centering uses
// its fractional mean; exported raw records bypass this display operation.
// TRLC-LINKS: REQ-DSO-163
func CoupleQ8(src []uint16, cpl int) []uint16 {
	if len(src) == 0 {
		return nil
	}
	return CoupleQ8Into(make([]uint16, len(src)), src, cpl)
}

// CoupleQ8Into writes the coupling display transform of src into dst, reusing
// dst's backing array when large enough.
// TRLC-LINKS: REQ-DSO-163
func CoupleQ8Into(dst, src []uint16, cpl int) []uint16 {
	n := len(src)
	if n == 0 {
		return dst[:0]
	}
	out := growU16(dst, n)
	if cpl == CouplingDC {
		copy(out, src)
		return out
	}
	if cpl == CouplingGND {
		for i := range out {
			out[i] = 32768
		}
		return out
	}
	var sum uint64
	for _, v := range src {
		sum += uint64(v)
	}
	// For every integer v in [0, 65535], max(0, min(65535, round(v - mean + 32768)))
	// equals clamp(v + floor(32768.5 - mean), 0, 65535).
	delta := int32(math.Floor(32768.5 - float64(sum)/float64(n)))
	if delta == 0 {
		copy(out, src)
		return out
	}
	_ = out[n-1]
	if delta > 0 {
		d := uint32(delta)
		for i, v := range src {
			x := uint32(v) + d
			if x > 65535 {
				x = 65535
			}
			out[i] = uint16(x)
		}
		return out
	}
	d := uint32(-delta)
	for i, v := range src {
		if uint32(v) <= d {
			out[i] = 0
		} else {
			out[i] = v - uint16(d)
		}
	}
	return out
}

// HeldRanges is the [a, b) runs of held samples among the first n; nil when
// there are none.
// TRLC-LINKS: REQ-DSO-071
func HeldRanges(held []bool, n int) [][2]int {
	if len(held) < n {
		return nil
	}
	held = held[:n]
	var out [][2]int
	for i := 0; i < n; i++ {
		if !held[i] {
			continue
		}
		j := i + 1
		for j < n && held[j] {
			j++
		}
		out = append(out, [2]int{i, j})
		i = j
	}
	return out
}
