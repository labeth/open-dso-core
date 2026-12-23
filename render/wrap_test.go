// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/uimodel"
)

// A line ends, and a cut text stops, between a value and the next word,
// never between the value and its unit or inside a match, at any width.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311, REQ-DSO-214
func TestAValueAndItsUnitStayTogether(t *testing.T) {
	const s = "CH1 · floor −71 dBV and 3.00 Vpp at 500 µs/div, match 55 AA 0F, 64 captures at 10 MHz"
	for f := range fChoice {
		for w := 90; w < UIWidth(s, f); w += 3 {
			var lines [40]string
			n := wrapPx(s, w, f, lines[:])
			if strings.Join(lines[:n], " ") != s {
				t.Fatalf("face %d, %d wide: %q", f, w, lines[:n])
			}
			at := 0
			for _, l := range lines[:n-1] {
				if UIWidth(l, f) > w {
					t.Errorf("face %d: %q is wider than %d", f, l, w)
				}
				at += len(l)
				name, value := s[strings.LastIndexByte(s[:at], ' ')+1:at], s[at+1:]
				for i := 1; i < len(value); i++ {
					if value[i] == ' ' && uimodel.Whole(value, i) {
						value = value[:i]
					}
				}
				if !uimodel.Whole(s, at) || !uimodel.Breakable(s, at) && UIWidth(name+" "+value, f) <= w {
					t.Errorf("face %d, %d wide: a line ends in %q", f, w, l)
				}
				at++
			}
			cut := strings.TrimSuffix(cutTextUI(s, w, f), "…")
			if i := len(strings.TrimRight(cut, " ")); uimodel.Unbroken(s, i) != i {
				t.Errorf("face %d, cut to %d: %q", f, w, cut)
			}
		}
	}
}

// Numbers written over the plot have no negative zero.
// TRLC-LINKS: REQ-DSO-311
func TestNoPlotNumberIsANegativeZero(t *testing.T) {
	for _, v := range []float64{-0.0004, -0.04, -1e-14} {
		for _, s := range []string{string(appendNum(nil, v, 1)), centsText(v), g3(v * 0), si3(v * 0), siScale(v*0, voltUnits)} {
			if strings.HasPrefix(s, "-0") && strings.Trim(s, "-0. c") == "" || strings.HasPrefix(s, "−") {
				t.Errorf("%g is written %q", v, s)
			}
		}
	}
}
