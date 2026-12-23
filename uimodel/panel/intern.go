// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"strconv"
	"sync"

	"github.com/labeth/open-dso-core/uimodel"
)

// The panes' texts are made anew at every display tick, nearly always the
// same ones as at the tick before. They are written into a buffer on the
// stack and looked up by their bytes among the last ones made: the same
// bytes are the same string, so a text found there cannot be a stale one,
// and only a new text is allocated.

// internMax is the longest text kept; internSlots how many are kept, in sets
// of internWays by the text's hash (a new text takes its set's oldest one's
// place).
const (
	internMax   = 128
	internSlots = 1024
	internWays  = 4
)

var interned struct {
	sync.Mutex
	s [internSlots / internWays][internWays]string
}

// intern is string(b).
// TRLC-LINKS: REQ-DSO-211
func intern(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if len(b) > internMax {
		return string(b)
	}
	h := uint32(2166136261)
	for _, c := range b {
		h = (h ^ uint32(c)) * 16777619
	}
	h ^= h >> 15
	interned.Lock()
	set := interned.s[h%(internSlots/internWays)][:]
	for i := range set {
		if set[i] == string(b) { // compared in place: no conversion
			s := set[i]
			interned.Unlock()
			return s
		}
	}
	copy(set[1:], set) // the oldest of the set goes
	s := string(b)
	set[0] = s
	interned.Unlock()
	return s
}

// join is its parts one after another.
// TRLC-LINKS: REQ-DSO-211
func join(parts ...string) string {
	var buf [internMax]byte
	b := buf[:0]
	for _, p := range parts {
		b = append(b, p...)
	}
	return intern(b)
}

// join1 is a list's texts with a space between ("55 AA").
// TRLC-LINKS: REQ-DSO-214
func join1(l []string) string {
	var buf [internMax]byte
	b := buf[:0]
	for i, p := range l {
		if i > 0 {
			b = append(b, ' ')
		}
		b = append(b, p...)
	}
	return intern(b)
}

// itoa is n in decimal.
// TRLC-LINKS: REQ-DSO-211
func itoa(n int) string {
	var buf [20]byte
	return intern(strconv.AppendInt(buf[:0], int64(n), 10))
}

// itoa2 is n in decimal, two digits at the least ("%02d").
// TRLC-LINKS: REQ-DSO-211
func itoa2(n int) string {
	if n >= 0 && n < 10 {
		return join("0", itoa(n))
	}
	return itoa(n)
}

// fixed is v with dec decimals ("%.1f"), never "-0.0".
// TRLC-LINKS: REQ-DSO-211
func fixed(v float64, dec int) string {
	var buf [32]byte
	return intern(strconv.AppendFloat(buf[:0], uimodel.ZeroAt(v, dec), 'f', dec, 64))
}

// halfUnit is half a unit of the sig'th significant figure of 1:
// 0.5*10^-sig, as math.Pow gives it.
// TRLC-LINKS: REQ-DSO-212
func halfUnit(sig int) float64 {
	if uint(sig) < uint(len(halfUnits)) {
		return halfUnits[sig]
	}
	return 0.5 * math.Pow(10, float64(-sig))
}

var halfUnits = func() (t [8]float64) {
	for i := range t {
		t[i] = 0.5 * math.Pow(10, float64(-i))
	}
	return t
}()

// floorLog10 is int(math.Floor(math.Log10(x))): the figures shown are of 1
// to 1000, whose decade a compare tells; at a decade's edge, and outside,
// the logarithm decides, a software routine on this ARM.
// TRLC-LINKS: REQ-DSO-212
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
