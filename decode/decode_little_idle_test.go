// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestIRWithLittleIdle: a remote's frame reads with any idle around it, of a
// receiver's active-low line and an emitter's active-high one: with 5 ms each
// side NEC's 9 ms leader is the record's longest run, and the line was read
// upside down. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-234, REQ-DSO-073
func TestIRWithLittleIdle(t *testing.T) {
	var nec, sirc jsVecs
	for _, idle := range []float64{2e-3, 5e-3, 8.9e-3, 9.1e-3, 20e-3} {
		for _, high := range []bool{false, true} {
			for _, p := range []string{"NEC", "SIRC"} {
				w := synth.NewLine(100e3)
				l := synth.IRLine{W: w, ActiveHigh: high}
				rest := byte(1)
				if high {
					rest = 0
				}
				w.Add(rest, idle)
				var r Result
				want := ""
				if p == "NEC" {
					synth.NECFrame(l, 4, -1, 8)
					w.Add(rest, idle)
					c := w.Codes()
					r, want = nec.add(c, nil, 1e-5, nil, IRNEC(c, 1e-5, IRCfg{})), "LDR A04 FB C08 F7"
				} else {
					synth.SIRCFrame(l, 12, 0x15, 1, 0)
					w.Add(rest, idle)
					c := w.Codes()
					r, want = sirc.add(c, nil, 1e-5, nil, IRSIRC(c, 1e-5, IRCfg{})), "SIRC C15 A01"
				}
				if !r.OK || r.Text != want || r.Inverted != high {
					t.Errorf("%s, idle %g ms, active high %v: ok %v inverted %v %q %s", p, idle*1e3, high, r.OK, r.Inverted, r.Text, r.Error)
				}
			}
		}
	}
	nec.check(t)
	sirc.check(t)
}
