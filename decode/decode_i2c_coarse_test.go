// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import "testing"

// TestI2CDataThatMovesWithTheClockIsABit: at a few samples a clock a data
// line that moved while the clock was low shows its edge in the sample the
// clock rises in. That is a bit, not a START or a STOP; the real ones, with
// the clock high before them, stand. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestI2CDataThatMovesWithTheClockIsABit(t *testing.T) {
	var js jsVecs
	for _, tc := range []struct {
		data byte
		want string
	}{{0xA5, "START 50 W ACK A5 ACK STOP"}, {0x5A, "START 50 W ACK 5A ACK STOP"}, {0x55, "START 50 W ACK 55 ACK STOP"}} {
		var scl, sda []uint8
		add := func(c, d uint8, n int) {
			for range n {
				scl, sda = append(scl, 40+170*c), append(sda, 40+170*d)
			}
		}
		add(1, 1, 12)
		add(1, 0, 4) // START
		last := uint8(0)
		bit := func(b uint8) {
			add(0, last, 2) // four samples a clock: SDA still where it was while SCL reads low
			add(1, b, 2)
			last = b
		}
		for _, v := range []byte{0x50 << 1, tc.data} {
			for k := 7; k >= 0; k-- {
				bit(v >> k & 1)
			}
			bit(0) // ACK
		}
		add(0, 0, 2)
		add(1, 0, 2)
		add(1, 1, 12) // STOP
		r := js.add(scl, sda, 1e-6, nil, I2C(scl, sda, 1e-6, I2CCfg{}))
		if r.Text != tc.want {
			t.Errorf("read %q, want %q", r.Text, tc.want)
		}
	}
	js.check(t)
}
