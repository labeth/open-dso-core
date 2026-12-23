package uimodel

import (
	"math"
	"testing"
)

// A value that reads as zero has no sign; any other is as it was.
// TRLC-LINKS: REQ-DSO-311
func TestZeroAtHasNoSign(t *testing.T) {
	for _, c := range []struct {
		v    float64
		dec  int
		zero bool
	}{
		{math.Copysign(0, -1), 1, true},
		{-0.04, 1, true},
		{-0.049999, 1, true},
		{-0.5, 0, true},
		{-1e-12, 3, true},
		{-0.06, 1, false},
		{-0.51, 0, false},
		{-1, 0, false},
		{0.04, 1, true},
		{12.5, 1, false},
	} {
		got := ZeroAt(c.v, c.dec)
		if c.zero && (got != 0 || math.Signbit(got)) || !c.zero && got != c.v {
			t.Errorf("ZeroAt(%g, %d) = %g", c.v, c.dec, got)
		}
	}
	if !math.IsNaN(ZeroAt(math.NaN(), 1)) {
		t.Error("ZeroAt gives a figure for no value")
	}
}

// A line may end between words, not inside a value or a match.
// TRLC-LINKS: REQ-DSO-311, REQ-DSO-214
func TestALineEndsAtNoValuesUnit(t *testing.T) {
	for s, want := range map[string]bool{
		"floor| −71 dBV": false, "Hann · RBW 2.86 kHz · floor| −49 dBV": false, "Hann · RBW| 2.86 kHz": false, "RBW 2.86 kHz ·| floor −49 dBV": true, "pick at most| 8 peaks": true, "−71| dBV": false, "3.00| V, then": false, "(500| µs)": false, "55| AA": false, "A?| ERR": false,
		"0F,| 64": true, "55| AA,": false, "at 50| %": false, "CH1| 5": true, "64| captures": false, "3| views": true, "F1| V": true, "to 10| MHz": false,
	} {
		i := 0
		for s[i] != '|' {
			i++
		}
		if got := Breakable(s[:i]+s[i+1:], i); got != want {
			t.Errorf("%q: a line may end %v", s, got)
		}
	}
	for _, c := range [][2]string{{"floor −71 d|BV", "floor"}, {"floor −71| dBV", "floor"}, {"floor| −71 dBV", "floor"}, {"match 55 |AA", "match"}, {"−71 |dBV", "−71 "}, {"wor|ds", "wor"}} {
		i := 0
		for c[0][i] != '|' {
			i++
		}
		s := c[0][:i] + c[0][i+1:]
		if got := s[:Unbroken(s, i)]; got != c[1] {
			t.Errorf("%q is cut to %q, want %q", c[0], got, c[1])
		}
	}
}
