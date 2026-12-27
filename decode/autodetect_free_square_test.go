// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math"
	"testing"
)

// An IR NEC message every 108 ms beside an unrelated 1 kHz square is no SPI bus on
// a screen of 50 ms, wherever it begins: also where only a message's last or first
// edges are on it, too few to show at once that the square does not clock them.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectNoSPIBesideAFreeSquare(t *testing.T) {
	const n, screen, unit = 25000, 50.0, 0.5625 // ms
	mark := func(ms float64) bool {
		if ms = math.Mod(ms, 108); ms < 13.5 {
			return ms < 9
		}
		ms -= 13.5
		for i := range 32 {
			bit := 2 * unit
			if uint32(0xF708FB04)>>i&1 == 1 {
				bit = 4 * unit
			}
			if ms < bit {
				return ms < unit
			}
			ms -= bit
		}
		return ms < unit
	}
	for k := range 216 {
		from, phase := float64(k)/2, math.Mod(float64(k)*math.Phi, 1)
		ir, sq := make([]uint8, n), make([]uint8, n)
		for i := range ir {
			ms := float64(i) * screen / n
			ir[i], sq[i] = 60, 60
			if mark(from + ms) {
				ir[i] = 200
			}
			if math.Mod(ms+phase, 1) < 0.5 {
				sq[i] = 200
			}
		}
		if r, _ := AutodetectFast(ir, sq, screen*1e-3/n, "hex"); r.Proto == protoSPI {
			t.Errorf("a screen from %g ms: %s %s", from, r.Src, r.Text)
		}
	}
}
