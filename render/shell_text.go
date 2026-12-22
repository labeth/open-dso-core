// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"
	"sync"
)

// The frame's wording (design-system.md: a unit with every value and a
// space before it, channels as CH1 and CH2). The UI model's short texts are
// shared with the web page, the remotes and the touch-first layout, which
// write them compactly in ASCII ("C1 200mV/div", "500us", "max|d|"); the
// frame writes the same facts its own way as it draws them, so no text has
// two sources. Decoded bytes, file names and transcripts are drawn as they
// are, never through here.

// shText is s as the frame writes it: "C1 500us" is "CH1 500 µs". A text is
// worked out once and kept, so a frame's unchanged texts allocate nothing.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func shText(s string) string {
	if s == "" {
		return s
	}
	shTexts.Lock()
	defer shTexts.Unlock()
	if t, ok := shTexts.m[s]; ok {
		return t
	}
	t, ok := shWhole[s]
	if !ok {
		t = shRewrite(s)
	}
	if len(shTexts.m) >= shTextsMax {
		clear(shTexts.m)
	}
	shTexts.m[strings.Clone(s)] = t
	return t
}

// shTextsMax bounds the kept texts: live readings come and go.
const shTextsMax = 1024

var shTexts = struct {
	sync.Mutex
	m, heads map[string]string // the rewritten texts and headings
}{m: make(map[string]string, 256), heads: map[string]string{}}

// shUnits are the units a number is followed by, the longest first. No unit
// is a hex digit: "0A" and "100A" are a bus's bytes and words, never amperes.
var shUnits = [...]string{"samples/s", "bit/s", "V/div", "s/div", "Sa/s", "S/s", "Vpp", "Vrms", "dBV", "dBu", "div", "deg", "dB", "Bd", "Hz", "V", "s", "W"}

// shWords are whole words the frame writes otherwise.
var shWords = map[string]string{
	"C1": "CH1", "C2": "CH2", "C3": "CH3", "C4": "CH4",
	"dt": "Δt", "dV": "ΔV", "dV1": "ΔV CH1", "dV2": "ΔV CH2", "dV3": "ΔV CH3", "dV4": "ΔV CH4",
	"S/DIV": "Time/Div", "TREMOLO": "Tremolo", "VIBRATO": "Vibrato", "C1xC2": "CH1×CH2",
}

// shWhole are whole texts whose "-" is a minus sign, no range or hyphen.
var shWhole = map[string]string{"C1-C2": "CH1−CH2", "C2-C1": "CH2−CH1", "-Width": "−Width"}

// shRewrite rewrites one text.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func shRewrite(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		c := s[i]
		prev := byte(' ')
		if i > 0 {
			prev = s[i-1]
		}
		switch {
		case shDigit(c) && !shWordByte(prev):
			n := i
			for n < len(s) && (shDigit(s[n]) || s[n] == '.' && n+1 < len(s) && shDigit(s[n+1])) {
				n++
			}
			b.WriteString(s[i:n])
			i = n
			if u, l := shUnitAt(s[n:]); l > 0 {
				b.WriteString(u)
				i += l
			}
		case strings.HasPrefix(s[i:], "Position < >"):
			b.WriteString("the Position knob")
			i += len("Position < >")
		case shAlpha(c) && !shWordByte(prev):
			n := i
			for n < len(s) && (shWordByte(s[n]) || s[n] == '/' && strings.HasPrefix(s[i:], "S/DIV")) {
				n++
			}
			if w, ok := shWords[s[i:n]]; ok {
				b.WriteString(w)
			} else {
				b.WriteString(s[i:n])
			}
			i = n
		default:
			sign, n := shSignAt(s, i)
			b.WriteString(sign)
			i += n
		}
	}
	return b.String()
}

// shSigns are the signs written in ASCII, as the frame writes them.
var shSigns = [...][2]string{
	{"---", "—"}, // no reading
	{"+-", "±"}, {" - ", " – "}, {"|d|", " |Δ|"}, {"...", "…"},
}

// shSignAt is what the frame writes for the sign at s[i], and its length in
// s: that byte itself when it is none.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func shSignAt(s string, i int) (string, int) {
	for _, g := range shSigns {
		if strings.HasPrefix(s[i:], g[0]) {
			return g[1], len(g[0])
		}
	}
	end := i+3 >= len(s) || !shWordByte(s[i+3])
	switch {
	case end && strings.HasPrefix(s[i:], "/us"):
		return "/µs", 3
	case end && strings.HasPrefix(s[i:], " us") && i > 0 && shDigit(s[i-1]): // already spaced: "100 us"
		return " µs", 3
	case s[i] == '-' && i+1 < len(s) && shDigit(s[i+1]) && (i == 0 || strings.IndexByte(" (=:", s[i-1]) >= 0): // a figure's sign
		return "−", 1
	}
	return s[i : i+1], 1
}

// shUnitAt is the unit s starts with as the frame writes it after a number
// (" µs", "×", "°") and its length in s; 0 when s starts with none.
// TRLC-LINKS: REQ-DSO-021
func shUnitAt(s string) (string, int) {
	if s == "" {
		return "", 0
	}
	end := func(n int) bool { return n >= len(s) || !shWordByte(s[n]) }
	if s[0] == 'x' && end(1) {
		return "×", 1
	}
	pre, k := "", 0
	if strings.IndexByte("GMkmunp", s[0]) >= 0 {
		pre, k = s[:1], 1
		if s[0] == 'u' {
			pre = "µ"
		}
	}
	for _, try := range [2]int{0, k} { // the bare unit first: "div", "deg"
		for _, u := range shUnits {
			if strings.HasPrefix(s[try:], u) && end(try+len(u)) {
				if u == "deg" {
					return "°", try + len(u)
				}
				p := ""
				if try > 0 {
					p = pre
				}
				return " " + p + u, try + len(u)
			}
		}
		if k == 0 {
			break
		}
	}
	return "", 0
}

// shDigit is whether c is an ASCII digit.
// TRLC-LINKS: REQ-DSO-021
func shDigit(c byte) bool { return c >= '0' && c <= '9' }

// shAlpha is whether c is an ASCII letter.
// TRLC-LINKS: REQ-DSO-021
func shAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// shWordByte is whether c is part of a word: a letter, a digit, "_" or a
// byte of a non-ASCII rune.
// TRLC-LINKS: REQ-DSO-021
func shWordByte(c byte) bool { return shDigit(c) || shAlpha(c) || c == '_' || c >= 0x80 }

// shHeading is a pane's shouted first line in sentence case ("NO BUS
// FOUND": "No bus found"), the names of buses and the like in capitals; a line
// that is not all capitals stays.
// TRLC-LINKS: REQ-DSO-021
func shHeading(s string) string {
	for i := range len(s) {
		if s[i] >= 'a' && s[i] <= 'z' {
			return s
		}
	}
	if len(s) < 2 {
		return s
	}
	shTexts.Lock()
	defer shTexts.Unlock()
	if t, ok := shTexts.heads[s]; ok {
		return t
	}
	words := strings.Split(s, " ")
	for i, w := range words {
		if bare := strings.Trim(w, "():,/."); shKeep[bare] || bare == "A" && i > 0 && words[i-1] == "REF" {
			continue
		}
		words[i] = strings.ToLower(w)
		if i == 0 {
			words[i] = w[:1] + strings.ToLower(w[1:])
		}
	}
	t := strings.Join(words, " ")
	if len(shTexts.heads) >= shTextsMax {
		clear(shTexts.heads)
	}
	shTexts.heads[strings.Clone(s)] = t
	return t
}

// shKeep are the words a heading keeps in capitals.
var shKeep = map[string]bool{
	"X-Y": true, "Y-T": true,
	"UART": true, "I2C": true, "SPI": true, "CAN": true, "LIN": true, "USB": true, "FFT": true, "FPGA": true,
	"REF": true, "LCD": true, "SCPI": true, "CH1": true, "CH2": true, "CH3": true, "CH4": true, "C1": true, "C2": true,
	"PSK": true, "QAM": true, "NRZ": true, "SENT": true, "RTU": true, "MIL-1553": true, "I2S": true, "TDM": true,
}
