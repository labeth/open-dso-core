// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math/rand"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// SPI sent as short transfers - a few bytes, idle between - is named SPI in
// all four modes: its clock's bursts are whole bytes, where I2C clocks 9 a
// byte and an SWD transaction 46. In mode 3 the data changes while the
// clock rests high between transfers and read as I2C STARTs (39 of 50
// captures), and in every mode a short transfer read as an SWD request with
// an OK now and then.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-238
func TestAutodetectShortSPITransfers(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var ok, total [4]int
	for trial := range 400 {
		mode := trial % 4
		frames, n, h := 2+rng.Intn(8), 1+rng.Intn(5), 4+rng.Intn(12)
		var clk, dat []uint8
		for range frames {
			b := make([]int, n)
			for k := range b {
				b[k] = rng.Intn(256)
			}
			c, d := spiModeWave(b, h, 0, mode&2 != 0, mode&1 != 0, true)
			clk, dat = append(clk, c...), append(dat, d...)
		}
		r, _ := AutodetectFast(clk, dat, 1e-7, "hex")
		total[mode]++
		if r.Proto == "spi" {
			ok[mode]++
		}
	}
	for m := range ok {
		if ok[m]*10 < total[m]*9 {
			t.Errorf("SPI mode %d: named SPI on %d of %d captures", m, ok[m], total[m])
		}
	}
}

// An I2C transfer's clock rises 9 times a byte and once more for its STOP:
// seven bytes make a burst of 64, whole bytes for SPI. Transfers of that
// length stay I2C.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-238
func TestAutodetectI2CBurstsOfWholeBytes(t *testing.T) {
	var scl, sda []uint8
	for i := range 4 {
		c, d := i2cWave(0x50+i, 0, []int{0x10, 0x20 + i, 0x30, 0x40, 0x50, 0x60}, 20) // address + 6 bytes
		scl, sda = append(scl, c...), append(sda, d...)
		for range 400 {
			scl, sda = append(scl, 210), append(sda, 210)
		}
	}
	if r, _ := AutodetectFast(scl, sda, 1e-7, "hex"); r.Proto != "i2c" {
		t.Fatalf("seven-byte I2C transfers named %q (%s)", r.Proto, r.Src)
	}
}

// SPI's data line holds one SENT frame at a place or two of a message, its CRC-4
// right by chance: no window of the bus, wherever it begins, is named SENT.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-238
func TestAutodetectSPIDataIsNoSENTFrame(t *testing.T) {
	b, sr := synthBus(t, synth.Spec{Proto: protoSPI}, 200e6/3)
	clk, dat := repeated(b, 12)
	const window = 6667 // the DL+'s record at 10 us/div
	period := len(clk) / 12
	for from := 0; from < period; from += 40 {
		if r, _ := AutodetectFast(clk[from:from+window], dat[from:from+window], 1/sr, "hex"); r.Proto == protoSENT {
			t.Fatalf("from sample %d of %d: %s on %s: %s", from, period, r.Proto, r.Src, r.Text)
		}
	}
}
