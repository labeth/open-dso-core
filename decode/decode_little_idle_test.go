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
	var nec, sirc, multi jsVecs
	for _, idle := range []float64{2e-3, 5e-3, 8.9e-3, 9.1e-3, 20e-3} {
		for _, high := range []bool{false, true} {
			for _, p := range []string{"NEC", "SIRC", "Samsung", "JVC"} {
				w := synth.NewLine(100e3)
				l := synth.IRLine{W: w, ActiveHigh: high}
				rest := byte(1)
				if high {
					rest = 0
				}
				w.Add(rest, idle)
				var r Result
				want := ""
				switch p {
				case "Samsung": // the leader of 4.5 ms
					synth.IRPulseDistance(l, 4.5e-3, 4.5e-3, append(synth.LSBBits(0x0707, 16), synth.LSBBits(0xFD02, 16)...), 550e-6, 550e-6, 1650e-6, idle)
					c := w.Codes()
					r, want = multi.add(c, nil, 1e-5, nil, IRMP(c, 1e-5, LineCfg{})), "SAMSG32 A707 CFD02"
				case "JVC":
					synth.IRPulseDistance(l, 9e-3, 4.5e-3, append(synth.LSBBits(3, 4), synth.LSBBits(0x17, 12)...), 560e-6, 560e-6, 1690e-6, idle)
					c := w.Codes()
					r, want = multi.add(c, nil, 1e-5, nil, IRMP(c, 1e-5, LineCfg{})), "JVC A3 C17"
				case "NEC":
					synth.NECFrame(l, 4, -1, 8)
					w.Add(rest, idle)
					c := w.Codes()
					r, want = nec.add(c, nil, 1e-5, nil, IRNEC(c, 1e-5, IRCfg{})), "LDR A04 FB C08 F7"
				case "SIRC":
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
	multi.check(t)
}
