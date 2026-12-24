// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"testing"
)

// The period AUTO shows a line by: a clock's own, its bursts' gaps aside, and
// two of a data line's shortest bits, off few cycles too.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func TestPeriodOfClockAndData(t *testing.T) {
	bits := func(s string) (sig []uint8) {
		for _, b := range s {
			for range 100 {
				sig = append(sig, uint8(60+(b-'0')*130))
			}
		}
		return sig
	}
	for _, x := range []struct {
		name, bits string
		steady     bool
	}{
		{"a clock", "0101010101010101010101", true},
		{"a clock in bursts", "010101010101000000000001010101010100000000", true},
		{"a data line", "100111110011101011000101000101111000000111100100", false},
		{"a few of its cycles", "10011111001110101100010100010", false},
	} {
		var l autoLook
		l.cycles[0], l.pulses[0] = pulsesOf(bits(x.bits), 128, 20, 5e-8) // 5 us a bit
		p, steady := periodOf([]autoLook{l}, 0)
		if math.Abs(p-10e-6) > 1e-7 || steady != x.steady {
			t.Errorf("%s (%d cycles): %.3g s, repeats %v, want 10 us, %v", x.name, len(l.cycles[0]), p, steady, x.steady)
		}
	}
}
