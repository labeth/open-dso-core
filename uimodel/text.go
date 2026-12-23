// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package uimodel

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// Rules every surface's texts keep: no negative zero, and no line that ends
// between a value and its unit.

// ZeroAt is v, or 0 where v with dec decimals reads as a zero: "-0.0" is no
// reading.
// TRLC-LINKS: REQ-DSO-311
func ZeroAt(v float64, dec int) float64 {
	if v >= 1 || v <= -1 {
		return v
	}
	if uint(dec) < uint(len(halves)) { // the frame's readings ask often: a compare tells, but at the very edge
		switch a := math.Abs(v); {
		case a > halves[dec]*1.0001:
			return v
		case a < halves[dec]*0.9999:
			return 0
		}
	}
	var buf [32]byte
	for _, c := range strconv.AppendFloat(buf[:0], v, 'f', dec, 64) {
		if c >= '1' && c <= '9' || c >= 'A' { // a figure, or NaN
			return v
		}
	}
	return 0
}

// Resolved is v, or 0 where v is under half of res, the least the reading
// resolves: what floating point leaves of a mean of nothing (-2e-16 V) is no
// reading, and no prefix fits it. NaN stays, as does v with no res known.
// TRLC-LINKS: REQ-DSO-311
func Resolved(v, res float64) float64 {
	if math.Abs(v) < res/2 {
		return 0
	}
	return v
}

// halves are half a unit of the last of so many decimals.
var halves = [...]float64{0.5, 0.05, 0.005, 0.0005, 0.00005}

// units are the words that follow a number and are read with it, without
// their SI prefix; none is a hex digit ("20 0A" are a bus's bytes).
var units = []string{
	"V", "Vpp", "Vrms", "V/div", "V/us", "V/µs", "dB", "dBV", "dBu", "s", "s/div", "Hz", "Sa/s", "S/s", "samples/s", "pts", "bit/s", "Bd",
	"div", "deg", "°", "%", "×", "W", "Ω", "UI", "samples", "bytes", "bits", "captures", "cent", "cents", "min", "h",
}

// isUnit reports a word that is a unit, with an SI prefix or without.
// TRLC-LINKS: REQ-DSO-311
func isUnit(w string) bool {
	w = strings.TrimRight(w, ",.;:)…")
	if w == "" {
		return false
	}
	if slices.Contains(units, w) {
		return true
	}
	for _, p := range [...]string{"G", "M", "k", "m", "µ", "u", "n", "p"} {
		if r, ok := strings.CutPrefix(w, p); ok {
			return slices.Contains(units, r)
		}
	}
	return false
}

// isNumber reports a word that ends in a figure and is one: "−71", "(3.00",
// "±0.5".
// TRLC-LINKS: REQ-DSO-311
func isNumber(w string) bool {
	if w == "" || w[len(w)-1] < '0' || w[len(w)-1] > '9' {
		return false
	}
	return strings.Trim(w, "0123456789.,(+-−±<>≤≥=~–") == ""
}

// isByte reports a match's token: two hex digits, a "?" for any, or a name.
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-214
func isByte(w string) bool {
	return len(w) == 2 && strings.Trim(w, "0123456789ABCDEF?") == "" || w == "ERR" || w == "SOF" || w == "CMD" || w == "STS"
}

// isLabel reports a fact's name before its value, at the start of a line or
// after a divider: "RBW", "floor".
// TRLC-LINKS: REQ-DSO-311
func isLabel(before string) bool {
	at := strings.LastIndexByte(before, ' ') + 1
	if at > 0 && !strings.HasSuffix(before[:at], "· ") {
		return false
	}
	return before != "" && strings.Trim(strings.ToLower(before[at:]), "abcdefghijklmnopqrstuvwxyz") == "" && before[at:] != ""
}

// Breakable reports whether a line may end at the space s[i]: not between a
// number and its unit, nor between a fact's name and its value ("· floor
// −49 dBV"), nor between the bytes of a match ("55 AA").
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-214
func Breakable(s string, i int) bool {
	if w, _, _ := strings.Cut(s[i+1:], " "); isLabel(s[:i]) && isNumber(w) {
		return false
	}
	return Whole(s, i)
}

// Whole reports whether the space s[i] parts whole values: not a number from
// its unit, nor two bytes of a match.
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-214
func Whole(s string, i int) bool {
	before, after := s[:i], s[i+1:]
	before = before[strings.LastIndexByte(before, ' ')+1:]
	after, _, _ = strings.Cut(after, " ")
	return (!isNumber(before) || !isUnit(after)) && (!isByte(before) || !isByte(strings.TrimRight(after, ",.;:)")))
}

// Unbroken is where s, cut at byte i, may end: i, or the start of the value
// whose unit or figures the cut would take from it; i again when nothing is
// before that.
// TRLC-LINKS: REQ-DSO-311
func Unbroken(s string, i int) int {
	if i <= 0 || i >= len(s) {
		return i
	}
	at := i
	if s[i] != ' ' { // inside a word: it goes with the word before it, if with any
		at = strings.LastIndexByte(s[:i], ' ')
	}
	if at <= 0 || Whole(s, at) {
		return i
	}
	for at > 0 && !Whole(s, at) {
		at = strings.LastIndexByte(s[:at], ' ')
	}
	if at <= 0 {
		return i
	}
	return at
}

// AnyByte is a match every byte fits, in words.
const AnyByte = "any byte"

// AppendMatch appends a serial trigger's match (its tokens, a space between
// them) in words: its bytes, without the frame's start before them; AnyByte
// when every byte will do. Every place that names a match writes it so.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214, REQ-DSO-333
func AppendMatch(b []byte, m string) []byte {
	n, wild := len(b), true
	for m != "" {
		var t string
		t, m, _ = strings.Cut(m, " ")
		switch t {
		case "", "SOF":
			continue
		case "ERR":
			t, wild = "error", false
		case "CMD":
			t, wild = "command", false
		default:
			wild = wild && strings.Trim(t, "?") == ""
		}
		if len(b) > n {
			b = append(b, ' ')
		}
		b = append(b, t...)
	}
	if wild {
		return append(b[:n], AnyByte...)
	}
	return b
}
