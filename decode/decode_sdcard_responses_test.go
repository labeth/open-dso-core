// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestSDResponsesByCommand: a card's answers are named by the command they
// answer, and the ones that carry no CRC (the operating conditions: SDIO's
// R4, R3 of an SD card and an eMMC) are not flagged for it; an eMMC's answer
// to its own CMD5 has one, and one that fails is flagged. Here and in the
// browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-254, REQ-DSO-073
func TestSDResponsesByCommand(t *testing.T) {
	var js jsVecs
	ocr := func() []int { // the index and CRC fields all ones
		b := synth.SDToken(false, 0x3f, 0x80FF8000, false)
		for i := 40; i < 47; i++ {
			b[i] = 1
		}
		return b
	}
	for _, tc := range []struct {
		cmds []int // the last is the one answered
		resp []int
		want string
	}{
		{[]int{5}, ocr(), "R4 80 FF 80 00 FF"},
		{[]int{1}, ocr(), "R3 80 FF 80 00 FF"},
		{[]int{55, 41}, ocr(), "R3 80 FF 80 00 FF"},
		{[]int{5}, synth.SDToken(false, 5, 0x900, false), "R1 00 00 09 00 "},
		{[]int{5}, synth.SDToken(false, 5, 0x900, true), "R1 00 00 09 00 !"},
		{[]int{3}, synth.SDToken(false, 3, 0x12340500, false), "R6 12 34 05 00 "},
		{[]int{7}, synth.SDToken(false, 7, 0x900, false), "R1b 00 00 09 00 "},
		{[]int{8}, synth.SDToken(false, 8, 0x1AA, false), "R7 00 00 01 AA "},
		{[]int{52}, synth.SDToken(false, 52, 0x1055, false), "R5 00 00 10 55 "},
		{[]int{53}, synth.SDToken(false, 53, 0x1000, true), "R5 00 00 10 00 !"},
		{[]int{17}, synth.SDToken(false, 17, 0x900, false), "R1 00 00 09 00 "},
	} {
		bits := synth.SDIdle(16)
		for i, c := range tc.cmds {
			bits = append(bits, synth.SDToken(true, c, 0, false)...)
			if i < len(tc.cmds)-1 {
				bits = slices.Concat(bits, synth.SDIdle(4), synth.SDToken(false, c, 0x120, false), synth.SDIdle(12))
			}
		}
		bits = slices.Concat(bits, synth.SDIdle(4), tc.resp, synth.SDIdle(16))
		p := synth.NewPair(4e6)
		synth.ClockBits(p, bits, 1/250e3)
		a, b := p.A.Codes(), p.B.Codes()
		r := js.add(a, b, 1/4e6, nil, SDCard(a, b, 1/4e6, ClockedCfg{}))
		if k := strings.LastIndex(r.Text, " R"); !r.OK || k < 0 || !strings.HasPrefix(r.Text[k+1:], tc.want) || strings.Contains(r.Text, "!") != strings.Contains(tc.want, "!") {
			t.Errorf("CMD%v: %q, want it to end %q", tc.cmds, r.Text, tc.want)
		}
	}
	js.check(t)
}
