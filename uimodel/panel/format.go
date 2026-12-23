// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/uimodel"
)

// siSteps are the SI prefixes the readouts use, largest first.
var siSteps = []struct {
	scale float64
	pre   string
}{{1e9, "G"}, {1e6, "M"}, {1e3, "k"}, {1, ""}, {1e-3, "m"}, {1e-6, "u"}, {1e-9, "n"}, {1e-12, "p"}}

// leastStep is the least any figure tells apart: a picovolt, a picosecond.
// What is under half of it is floating point's leftover, and reads 0.
const leastStep = 1e-12

// si formats v at three significant figures with an SI prefix and unit, the
// LCD's style ("1.25V", "500us", "-20mV"), never in exponent notation. The
// prefix boundary is rounding-aware: 999.96 reads "1kHz", not "1e+03Hz".
// TRLC-LINKS: REQ-DSO-212
func si(v float64, unit string) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "---"
	}
	if v = uimodel.Resolved(v, leastStep); v == 0 {
		return join("0", unit)
	}
	neg := ""
	a := v
	if a < 0 {
		neg, a = "-", -a
	}
	for _, p := range siSteps {
		if a >= p.scale*0.9995 {
			return join(neg, g3(a/p.scale), p.pre, unit)
		}
	}
	last := siSteps[len(siSteps)-1]
	return join(neg, g3(a/last.scale), last.pre, unit)
}

// qty formats v at sig significant figures, trailing zeros kept, with a
// space, an SI prefix and the unit ("3.00 V", "500 µs"): the instrument
// frame's readings (open-dso/docs/ux/design-system.md). No value is "—".
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func qty(v float64, unit string, sig int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "—"
	}
	if unit == "Hz" {
		v = uimodel.ZeroAt(v, sig-1)
	}
	v = uimodel.Resolved(v, leastStep)
	neg, a := "", v
	if a < 0 {
		neg, a = "−", -a
	}
	if a == 0 {
		return join(fixed(0, sig-1), " ", unit)
	}
	if unit == "Hz" && a < 0.9995 { // a spread below one hertz: "0.40 Hz"
		return join(neg, fixed(a, sig-1), " Hz")
	}
	round := 1 - halfUnit(sig) // 999.96 is 1.00 k, not 1000
	p := siSteps[len(siSteps)-1]
	for _, s := range siSteps {
		if a >= s.scale*round {
			p = s
			break
		}
	}
	x := a / p.scale
	// 9.996 has the digits of 10.0, and 0.9997 k those of 1.00 k
	dec := max(0, sig-1-floorLog10(x*(1+halfUnit(sig))))
	pre := p.pre
	if pre == "u" {
		pre = "µ"
	}
	return join(neg, fixed(x, dec), " ", pre, unit)
}

// sgnQty is qty with an explicit + on positive values (times from the
// trigger).
// TRLC-LINKS: REQ-DSO-217, REQ-DSO-311
func sgnQty(v float64, unit string, sig int) string {
	if unit == "Hz" {
		v = uimodel.ZeroAt(v, sig-1)
	}
	if uimodel.Resolved(v, leastStep) > 0 {
		return join("+", qty(v, unit, sig))
	}
	return qty(v, unit, sig)
}

// signed is fixed with a + on zero and up.
// TRLC-LINKS: REQ-DSO-215, REQ-DSO-311
func signed(v float64, dec int) string {
	if v = uimodel.ZeroAt(v, dec); v < 0 {
		return fixed(v, dec)
	}
	return join("+", fixed(v, dec))
}

// si5 formats v at five significant figures with an SI prefix, a space and
// the unit ("2.0001 Mbit/s"), trailing zeros kept: the web's eng(v, unit, 5),
// for the figures both show (the BUS eye's bit rate).
// TRLC-LINKS: REQ-DSO-215
func si5(v float64, unit string) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "---"
	}
	if v = uimodel.Resolved(v, leastStep); v == 0 {
		return "0 " + unit
	}
	neg, a := "", v
	if a < 0 {
		neg, a = "-", -a
	}
	p := siSteps[len(siSteps)-1]
	for _, s := range siSteps {
		if a >= s.scale*0.999995 {
			p = s
			break
		}
	}
	x := a / p.scale
	digits := max(0, floorLog10(x)) // a value promoted to the next prefix (0.99999..) reads 1.0000
	return join(neg, fixed(x, max(0, 4-digits)), " ", p.pre, unit)
}

// texts are a surface's number formats: the touch-first layout's compact
// ones (its 5×7 font has no µ) or the instrument frame's (qty).
type texts struct{ frame bool }

// q is a quantity: "1kHz", in the frame "1.00 kHz".
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-311
func (t texts) q(v float64, unit string) string {
	if t.frame {
		return qty(v, unit, 3)
	}
	return si(v, unit)
}

// sep parts two facts of one notice: a middle dot, on the touch layout
// (its font has none) a comma.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-311
func (t texts) sep() string { return choose(t.frame, " · ", ", ") }

// dq is a signed difference: "+2kHz", in the frame "+2.00 kHz".
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-311
func (t texts) dq(v float64, unit string) string {
	if t.frame {
		return sgnQty(v, unit, 3)
	}
	return sgnSI(v, unit)
}

// dB is a level: "2.6dBV", in the frame "2.61 dBV".
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-311
func (t texts) dB(v float64, unit string) string {
	if t.frame {
		s := join(fixed(math.Abs(v), 2), " ", unit)
		if v < 0 && s[:4] != "0.00" {
			return join("−", s)
		}
		return s
	}
	return join(fixed(v, 1), unit)
}

// deg is a phase: "52deg", in the frame "52°".
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-311
func (t texts) deg(v float64) string {
	s := fixed(v, 0)
	if t.frame {
		return strings.Replace(s, "-", "−", 1) + "°"
	}
	return s + "deg"
}

// texts are the number formats of the surface this scope draws.
// TRLC-LINKS: REQ-DSO-212
func (c *Controller) texts() texts { return texts{frame: c.touchLayout() == nil} }

// g3 is three significant figures without exponent or trailing zeros.
// TRLC-LINKS: REQ-DSO-212
func g3(x float64) string {
	if x == 0 {
		x = 0 // a negative zero has no sign
	}
	var buf [32]byte
	return intern(strconv.AppendFloat(buf[:0], x, 'g', 3, 64))
}

// sgnSI is si with an explicit + on positive values (positions, offsets).
// TRLC-LINKS: REQ-DSO-212
func sgnSI(v float64, unit string) string {
	if uimodel.Resolved(v, leastStep) > 0 {
		return join("+", si(v, unit))
	}
	return si(v, unit)
}

// fmtPct formats a percentage: "50 %".
// TRLC-LINKS: REQ-DSO-212
func fmtPct(p float64) string { return strconv.FormatFloat(uimodel.ZeroAt(p, 12), 'f', -1, 64) + " %" }

// cut shortens s to n characters with a trailing "..".
// TRLC-LINKS: REQ-DSO-212
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:max(1, n-2)] + ".."
}

// wrapText breaks s into lines of at most n characters at spaces, none
// inside a value or a match (uimodel.Breakable) unless that alone is longer.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-311
func wrapText(s string, n int) []string {
	if !singleSpaced(s) {
		s = strings.Join(strings.Fields(s), " ")
	}
	return wrapSpaced(s, n)
}

// singleSpaced reports ASCII text whose words are parted by single spaces,
// with none at either end: every line wrapText makes of it is a stretch of
// it.
// TRLC-LINKS: REQ-DSO-212
func singleSpaced(s string) bool {
	if s == "" || s[0] == ' ' || s[len(s)-1] == ' ' {
		return false
	}
	for i := range len(s) {
		switch c := s[i]; {
		case c >= 0x80, c == '\t', c == '\n', c == '\v', c == '\f', c == '\r':
			return false
		case c == ' ' && s[i-1] == ' ':
			return false
		}
	}
	return true
}

// wrapSpaced is wrapText on single-spaced text: its lines cut from s, not
// built word by word.
// TRLC-LINKS: REQ-DSO-212
func wrapSpaced(s string, n int) []string {
	out := make([]string, 0, len(s)/n+1)
	a, b := 0, -1 // the line under way is s[a:b]; b < 0 none
	for ws := 0; ws < len(s); {
		we := ws
		for we < len(s) && s[we] != ' ' {
			we++
		}
		for we-ws > n {
			if b >= 0 {
				out = append(out, s[a:b])
				b = -1
			}
			out = append(out, s[ws:ws+n])
			ws += n
		}
		switch {
		case b < 0:
			a, b = ws, we
		case b-a+1+we-ws <= n:
			b = we
		default:
			end := b
			for end > a && !uimodel.Breakable(s, end) {
				end = strings.LastIndexByte(s[:end], ' ')
			}
			if end <= a || we-end-1 > n { // the value alone is longer than a line
				end = b
			}
			out = append(out, s[a:end])
			a, b = end+1, we
		}
		ws = we + 1
	}
	if b >= 0 {
		out = append(out, s[a:b])
	}
	return out
}

// hexBytes is 00 to FF, one after another.
var hexBytes = func() string {
	const d = "0123456789ABCDEF"
	b := make([]byte, 0, 512)
	for i := range 256 {
		b = append(b, d[i>>4], d[i&15])
	}
	return string(b)
}()

// hex2 is a byte as two upper-case hex digits.
// TRLC-LINKS: REQ-DSO-214
func hex2(b byte) string {
	return hexBytes[2*int(b) : 2*int(b)+2]
}
