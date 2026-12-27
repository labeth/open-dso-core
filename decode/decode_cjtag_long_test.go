// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestCJTAGLongScans: a scan reads whole at any length: an IDCODE's 32 bits
// with the highest set, a 35-bit debug register, a chain of 100 bits; one
// longer than the text tells shows that it goes on. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-254, REQ-DSO-073
func TestCJTAGLongScans(t *testing.T) {
	var js jsVecs
	for _, tc := range []struct{ n, set int }{{32, 31}, {35, 34}, {35, 3}, {64, 63}, {100, 99}, {256, 255}, {300, 250}} {
		j := &synth.CJTAGLine{P: synth.NewPair(2e6), Per: 1 / 250e3}
		for range 4 {
			j.Rise(0)
		}
		j.Escape(6)
		for _, b := range []int{1, 1, 0, 0, 1, 0, 0, 1, 1, 0, 0, 0, 1} {
			j.Rise(b)
		}
		j.TCK(0, 0, 0, true)
		j.Scan(true, 4, 0x5, 0x1)
		j.TCK(0, 1, 0, false) // select DR
		j.TCK(0, 0, 0, false) // capture
		j.TCK(0, 0, 0, false) // shift
		for i := range tc.n {
			tdi, tdo, tms := 0, 0, 0
			if i == 0 || i == tc.set {
				tdi = 1
			}
			if i == 1 || i == tc.set {
				tdo = 1
			}
			if i == tc.n-1 {
				tms = 1
			}
			j.TCK(tdi, tms, tdo, false)
		}
		j.TCK(0, 1, 0, false) // update
		j.TCK(0, 0, 0, false)
		more := ""
		if tc.n > 256 {
			more = ".."
		}
		top := string("1248"[tc.set%4]) + strings.Repeat("0", max(tc.set/4-1, 0))
		want := "DR" + more + top + "1 TDO" + more + top + "2"
		if tc.set < 4 {
			want = "DR9 TDOA"
		}
		a, b := j.P.A.Codes(), j.P.B.Codes()
		r := js.add(a, b, 1/2e6, nil, CJTAG(a, b, 1/2e6, ClockedCfg{}))
		if !r.OK || !strings.HasSuffix(r.Text, " "+want) {
			t.Errorf("%d bits: %q, want it to end %q", tc.n, r.Text, want)
		}
	}
	js.check(t)
}

// TestCJTAGScanCutByAnEscape: an escape in the middle of a shift ends the scan;
// the next one holds its own bits alone. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-254, REQ-DSO-073
func TestCJTAGScanCutByAnEscape(t *testing.T) {
	var js jsVecs
	for _, cut := range []int{0, 5} {
		j := &synth.CJTAGLine{P: synth.NewPair(2e6), Per: 1 / 250e3}
		on := func() {
			for range 4 {
				j.Rise(0)
			}
			j.Escape(6)
			for _, b := range []int{1, 1, 0, 0, 1, 0, 0, 1, 1, 0, 0, 0, 1} {
				j.Rise(b)
			}
			j.TCK(0, 0, 0, true)
		}
		on()
		if cut > 0 {
			j.TCK(0, 1, 0, false) // select DR
			j.TCK(0, 0, 0, false) // capture
			j.TCK(0, 0, 0, false) // shift
			for range cut {
				j.TCK(1, 0, 1, false)
			}
			on()
		}
		j.Scan(false, 8, 0x20, 0x40)
		a, b := j.P.A.Codes(), j.P.B.Codes()
		r := js.add(a, b, 1/2e6, nil, CJTAG(a, b, 1/2e6, ClockedCfg{}))
		if !r.OK || !strings.HasSuffix(r.Text, " DR20 TDO40") {
			t.Errorf("%d bits shifted before the escape: %q, want it to end DR20 TDO40", cut, r.Text)
		}
	}
	js.check(t)
}
