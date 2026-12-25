// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode_test

import (
	"testing"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/siggen"
)

// A UART beside a slow sine is the UART wherever the record starts: its
// one-bit highs are no STEP pulses with the sine as DIR, and its bits clock no
// I2C addresses that nobody acknowledges.
// TRLC-LINKS: REQ-DSO-018
func TestAUARTBesideASineIsNoClock(t *testing.T) {
	const n = 4096
	for _, tx := range []int{0, 1} {
		b := siggen.NewBank(2)
		if err := b.SetMany(map[int]string{1 - tx: "sine,2500,2,0,noise=0.02"}); err != nil {
			t.Fatal(err)
		}
		if err := b.SetBus(siggen.Bus{Kind: "uart", Lines: map[string]int{"tx": tx}, Rate: 115200, Vpp: 3.3, Offset: 1.65, Opts: map[string]string{"data": "48656c6c6f"}}); err != nil {
			t.Fatal(err)
		}
		for _, at := range []struct {
			div   float64
			start []int // of 97.3 us, the ones once misread among them
		}{
			{50e-6, []int{0, 11, 200, 724, 1300}},
			{100e-6, []int{0, 76, 77, 528, 1001}},
		} {
			dt := 10 * at.div / n
			for _, k := range at.start {
				var c [2][]uint8
				for ch := range c {
					c[ch] = make([]uint8, n)
					s := b.Signal(ch)
					for i := range c[ch] {
						c[ch][i] = uint8(100 + 25*s.V(1+float64(k)*97.3e-6+float64(i)*dt))
					}
				}
				if r, _ := decode.AutodetectFast(c[0], c[1], dt, "hex"); !r.OK || r.Proto != "uart" || r.Roles.ChA != tx {
					t.Errorf("TX on CH%d, %g s/div, start %d: named %q (%s)", tx+1, at.div, k, r.Proto, r.Src)
				}
			}
		}
	}
}
