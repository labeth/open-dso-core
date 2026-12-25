// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math/bits"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestSWDRequestRightAfterTheTurnaround: transfers back to back, each request
// in the cycle after the turnaround that ends the one before, read whole with
// the turnaround low and with it high, as SWDIO's pull-up leaves it: after a
// read, a WAIT and a FAULT; after a write, which ends on the host's own bits,
// at once. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-236, REQ-DSO-073
func TestSWDRequestRightAfterTheTurnaround(t *testing.T) {
	const cyc = 1e-6
	var js jsVecs
	for _, trn := range []byte{0, 1} {
		p := synth.NewPair(20 / cyc)
		clock := func(vs ...byte) { // the bits change at the falls
			for _, v := range vs {
				p.Add(0, v, cyc/2)
				p.Add(1, v, cyc/2)
			}
		}
		word := func(v uint32) {
			for k := range 32 {
				clock(byte(v >> k & 1))
			}
			clock(byte(bits.OnesCount32(v) & 1))
		}
		p.Add(1, 0, 5*cyc)
		clock(0, 0, 0, 0)
		for range 2 {
			clock(1, 0, 1, 0, 0, 1, 0, 1, trn, 1, 0, 0) // RDP0 OK
			word(0x2BA01477)
			clock(trn)
			clock(1, 1, 1, 0, 1, 1, 0, 1, trn, 0, 1, 0, trn) // RAP8 WAIT
			clock(1, 0, 1, 1, 0, 0, 0, 1, trn, 0, 0, 1, trn) // RDP4 FAULT
			clock(1, 0, 0, 0, 0, 0, 0, 1, trn, 1, 0, 0, trn) // WDP0 OK
			word(0x0000001E)
		}
		clock(0, 0, 0, 0)
		p.Add(1, 0, 5*cyc)
		const one = "RDP0 OK 2BA01477 RAP8 WAIT RDP4 FAULT WDP0 OK 0000001E"
		c, d := p.A.Codes(), p.B.Codes()
		r := js.add(c, d, cyc/20, nil, SWD(c, d, cyc/20, ClockedCfg{}))
		if !r.OK || r.Text != one+" "+one {
			t.Errorf("turnaround %d: ok %v: %s", trn, r.OK, r.Text)
		}
	}
	js.check(t)
}
