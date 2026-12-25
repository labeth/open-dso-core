// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/labeth/open-dso-core/sample"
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

// The noise on a slope that fills the capture (a tenth of a 1 kHz cycle at
// 10 us/div) is no frequency, wherever on the cycle the capture lies: AUTO left
// a burst at 200 ns/div, now and then. A square under a rare spike keeps
// its own.
// TRLC-LINKS: REQ-DSO-137, REQ-DSO-224
func TestNoiseOnASlopeIsNoFrequency(t *testing.T) {
	c, _, _ := newC(t)
	const n, dt = 5000, 20e-9
	r := rand.New(rand.NewPCG(1, 2))
	flat := make([]uint8, n)
	for i := range flat {
		flat[i] = 128
	}
	read := func(at func(i int) float64) float64 {
		sig := make([]uint8, n)
		for i := range sig {
			sig[i] = uint8(min(max(math.Round(at(i)+r.NormFloat64()), 0), 255))
		}
		c.SetFrameSource(func(fn func(*sample.Frame)) {
			fn(&sample.Frame{SampleS: dt, Traces: []sample.Trace{{Codes8: sig, Valid: n}, {Ch: 1, Codes8: flat, Valid: n}}})
		})
		m, _ := c.measureChans()
		if !has(m[0]) {
			return 0
		}
		return m[0].Freq
	}
	const places = 400
	bad := 0
	for k := range places {
		if f := read(func(i int) float64 {
			return 128 + 82*math.Sin(2*math.Pi*(float64(k)/places+float64(i)*dt*1e3))
		}); f > 0 {
			bad++
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d slopes read a frequency", bad, places)
	}
	if f := read(func(i int) float64 {
		if i >= 2500 && i < 2520 {
			return 240
		}
		return 70 + float64(i/50%2)*88
	}); math.Abs(f-500e3) > 5e3 {
		t.Errorf("a 500 kHz square under a rare spike reads %g Hz", f)
	}
}
