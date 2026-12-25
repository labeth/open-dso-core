// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"strconv"
	"unsafe"
)

// The instrument frame's numbers (design-system.md, Implementation and
// accessibility): a unit with every value, a space before it, the SI
// prefix switched before a number is cut, µ for micro. They are appended to
// a caller's buffer, which stays on its stack: a frame's readouts allocate
// nothing.

// siPrefixes are the SI prefixes from giga to pico.
var siPrefixes = [...]struct {
	scale float64
	p     string
}{{1e9, "G"}, {1e6, "M"}, {1e3, "k"}, {1, ""}, {1e-3, "m"}, {1e-6, "µ"}, {1e-9, "n"}, {1e-12, "p"}}

// appendQ appends v with sig significant figures, a space, an SI prefix
// and unit: "1.024 MS/s", "500 µs", "3.00 V". trim drops trailing zeros
// ("1 V", "2.5 ms"). Not a number appends "—".
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func appendQ(b []byte, v float64, unit string, sig int, trim bool) []byte {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return append(b, "—"...)
	}
	if v < 0 {
		b, v = append(b, "−"...), -v
	}
	if v == 0 {
		b = append(b, '0')
		if !trim && sig > 1 {
			b = append(b, '.')
			for range sig - 1 {
				b = append(b, '0')
			}
		}
		b = append(b, ' ')
		return append(b, unit...)
	}
	k := 3 // the unprefixed unit
	for i, p := range siPrefixes {
		if v >= p.scale*(1-0.5*pow10(-sig)) {
			k = i
			break
		}
		k = i
	}
	up := 1 + 0.5*pow10(-sig) // 9.996 has the digits of 10.0
	m := v / siPrefixes[k].scale
	dec := max(0, sig-1-floorLog10(m*up))
	if r := pow10(dec); math.Round(m*r)/r >= 1000 && k > 0 {
		k--
		m = v / siPrefixes[k].scale
		dec = max(0, sig-1-floorLog10(m*up))
	}
	b = strconv.AppendFloat(b, m, 'f', dec, 64)
	if trim && dec > 0 {
		for b[len(b)-1] == '0' {
			b = b[:len(b)-1]
		}
		if b[len(b)-1] == '.' {
			b = b[:len(b)-1]
		}
	}
	b = append(b, ' ')
	b = append(b, siPrefixes[k].p...)
	return append(b, unit...)
}

// pow10 is math.Pow(10, n), tabled for the decades the figures need: a
// frame's readouts asked it hundreds of times.
// TRLC-LINKS: REQ-DSO-021
func pow10(n int) float64 {
	if i := n + len(pow10s)/2; uint(i) < uint(len(pow10s)) {
		return pow10s[i]
	}
	return math.Pow(10, float64(n))
}

var pow10s = func() (t [17]float64) {
	for i := range t {
		t[i] = math.Pow(10, float64(i-len(t)/2))
	}
	return t
}()

// floorLog10 is int(math.Floor(math.Log10(x))): a compare tells the decade
// of the figures shown, 1 to 1000; at a decade's edge, and outside, the
// logarithm decides.
// TRLC-LINKS: REQ-DSO-021
func floorLog10(x float64) int {
	switch {
	case x > 1+1e-9 && x < 10-1e-8:
		return 0
	case x > 10+1e-8 && x < 100-1e-7:
		return 1
	case x > 100+1e-7 && x < 1000-1e-6:
		return 2
	}
	return int(math.Floor(math.Log10(x)))
}

// appendNum appends v plainly, with up to dec decimals and trailing zeros
// dropped, a minus sign for negatives: the graticule's axis numbers.
// TRLC-LINKS: REQ-DSO-021
func appendNum(b []byte, v float64, dec int) []byte {
	if math.Abs(v) < 0.5*pow10(-dec) {
		return append(b, '0')
	}
	if v < 0 {
		b, v = append(b, "−"...), -v
	}
	b = strconv.AppendFloat(b, v, 'f', dec, 64)
	if dec > 0 {
		for b[len(b)-1] == '0' {
			b = b[:len(b)-1]
		}
		if b[len(b)-1] == '.' {
			b = b[:len(b)-1]
		}
	}
	return b
}

// appendInt appends n.
// TRLC-LINKS: REQ-DSO-021
func appendInt(b []byte, n int) []byte { return strconv.AppendInt(b, int64(n), 10) }

// appendDepth appends a record depth as the foot shows it: "20k", "16k",
// "1M", "512".
// TRLC-LINKS: REQ-DSO-021
func appendDepth(b []byte, n int) []byte {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return append(appendInt(b, n>>20), 'M')
	case n >= 1_000_000 && n%1_000_000 == 0:
		return append(appendInt(b, n/1_000_000), 'M')
	case n >= 1024 && n%1024 == 0:
		return append(appendInt(b, n>>10), 'k')
	case n >= 1000 && n%1000 == 0:
		return append(appendInt(b, n/1000), 'k')
	case n >= 10000:
		return append(appendNum(b, float64(n)/1000, 1), 'k')
	}
	return appendInt(b, n)
}

// bstr is b as a string without a copy: for drawing a buffer the caller
// keeps unchanged while it is drawn.
// TRLC-LINKS: REQ-DSO-021
func bstr(b []byte) string { return unsafe.String(unsafe.SliceData(b), len(b)) } //nolint:gosec // G103: the caller keeps b unchanged (above)

// appendProbe appends probe factor p in up to three significant figures: "10",
// "2.5", "0.01".
// TRLC-LINKS: REQ-DSO-021
func appendProbe(b []byte, p float64) []byte {
	if p >= 100 {
		return appendNum(b, p, 0)
	}
	return appendNum(b, p, 2-floorLog10(p))
}
