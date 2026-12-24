// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode_test

import (
	"testing"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/siggen"
)

// An SPI bus whose bytes happen to frame as PDI instructions is SPI wherever
// the record begins: the PDI characters run over the pause between two
// messages, where PDI's clock never rests.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-254
func TestSPIWithPDILikeBytesIsSPI(t *testing.T) {
	t.Parallel()
	const n, dt = 8192, 10 * 50e-6 / 8192
	b := siggen.NewBank(2)
	bus := ",200000,3.3,1.65,data=9f3ac5170081e42b,idle=97e-6"
	if err := b.SetMany(map[int]string{0: "spi.mosi" + bus, 1: "spi.clk" + bus}); err != nil {
		t.Fatal(err)
	}
	lines := [2][]uint8{make([]uint8, n), make([]uint8, n)}
	const phases = 40
	read := 0 // the phases whose bytes do frame as PDI
	for k := range phases {
		for ch := range lines {
			s := b.Signal(ch)
			for i := range lines[ch] {
				lines[ch][i] = uint8(100 + 15*s.V(float64(k)*420e-6/phases+float64(i)*dt))
			}
		}
		if r := decode.PDI(lines[1], lines[0], dt, decode.ClockedCfg{}); r.OK && len(r.Bytes) >= 6 {
			read++
		}
		if r, _ := decode.AutodetectFast(lines[0], lines[1], dt, "hex"); r.Proto != "spi" {
			t.Errorf("record %d of %d: named %q", k, phases, r.Proto)
		}
	}
	if read == 0 {
		t.Fatal("no record reads as PDI: the test shows nothing")
	}
}
