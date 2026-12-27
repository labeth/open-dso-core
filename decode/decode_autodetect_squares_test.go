// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// squarePair is a square of f0 and one of f1, the second phase of its period
// late, sampled every dt.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func squarePair(f0, f1, phase, dt float64, n int) (c1, c2 []uint8) {
	at := func(cycles float64) uint8 {
		if cycles-math.Floor(cycles) < 0.5 {
			return 210
		}
		return 45
	}
	c1, c2 = make([]uint8, n), make([]uint8, n)
	for i := range n {
		x := float64(i) * dt
		c1[i], c2[i] = at(x*f0+0.013), at(x*f1+0.013-phase)
	}
	return c1, c2
}

// Two squares carry no data, in step or not: no bus is named on them. CH1's 50
// kHz beside CH2's 1 MHz framed as PDI bytes of 00, every parity right.
// Quadrature's two lines are squares a quarter cycle apart and stay named.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectNamesNoBusOnTwoSquares(t *testing.T) {
	const f1 = 1e6
	for _, ratio := range []float64{1, 2, 3, 4, 5, 8, 9, 10, 11, 12, 16, 18, 20, 24, 32, 64, 2.37, 7.31, 17.9} {
		for _, phase := range []float64{0, 0.25, 0.5, 0.75} {
			if ratio == 1 && (phase == 0.25 || phase == 0.75) {
				continue // an encoder's two lines
			}
			for _, spb := range []float64{10.4, 25} { // samples a cycle of the faster square
				c1, c2 := squarePair(f1/ratio, f1, phase, 1/(f1*spb), 16384)
				for _, swap := range []bool{false, true} {
					if swap {
						c1, c2 = c2, c1
					}
					if r := Autodetect(c1, c2, 1/(f1*spb), "hex"); r.OK {
						t.Errorf("1 MHz beside 1/%g of it, phase %g, %g samples a cycle, swapped %v: %s", ratio, phase, spb, swap, fmt.Sprint(r.Proto, " ", r.Src, " ", len(r.Bytes), " bytes"))
					}
				}
			}
		}
	}
}

// A clock that pauses is no plain square, though the record hold one burst of
// it: SPI bytes of 0x55 or 0xAA, one, two or four to a burst, the clock still
// before and after, are SPI's, in every mode.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectNamesSPIOfAlternatingBits(t *testing.T) {
	const half, still = 12, 400 // samples
	for _, data := range []int{0x55, 0xaa} {
		for _, bytes := range []int{1, 2, 4} {
			for _, bursts := range []int{1, 3} {
				for mode := range 4 {
					cpol, cpha := mode>>1, mode&1
					var clk, mosi []uint8
					put := func(c, d, n int) {
						for range n {
							clk, mosi = append(clk, uint8(45+165*c)), append(mosi, uint8(45+165*d))
						}
					}
					put(cpol, 0, still)
					for range bursts {
						for b := range 8 * bytes {
							bit := data >> (7 - b%8) & 1
							if cpha == 0 {
								put(cpol, bit, half)
								put(1-cpol, bit, half)
							} else {
								put(1-cpol, bit, half)
								put(cpol, bit, half)
							}
						}
						put(cpol, 0, still)
					}
					r := Autodetect(clk, mosi, 1e-7, "hex")
					at := fmt.Sprintf("%#x, %d bytes, %d bursts, mode %d", data, bytes, bursts, mode)
					if !r.OK || r.Proto != protoSPI || r.Roles.ChA != 0 {
						t.Errorf("%s: %q %s, want SPI", at, r.Proto, r.Src)
					}
				}
			}
		}
	}
}

// An SPI message sent again and again is SPI, whatever its bytes: one of eight
// random bytes in twelve holds what reads as an SWD transfer with its parities
// right, once in every message, and one in five hundred PDI characters.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectNamesARepeatedSPIMessage(t *testing.T) {
	const half = 12 // samples: 1 MHz at 40 ns
	r := rand.New(rand.NewPCG(1, 2))
	messages := [][]int{
		{0x6c, 0x27, 0xdd, 0xb8, 0x6b, 0x62, 0x69, 0x69}, {0x97, 6, 0x90, 8, 0x91, 0x29, 0x59, 0xa9}, // SWD, one transfer and two
		{0x78, 0xc2, 0xfe, 0x9e, 0xf0, 0xf2, 0xc0, 0x76}, {0xfb, 0x3d, 0xec, 0xf5, 0x69, 0xd4, 0x0a, 0xf9}, // PDI
	}
	for range 200 {
		m := make([]int, 8)
		for i := range m {
			m[i] = r.IntN(256)
		}
		messages = append(messages, m)
	}
	for _, m := range messages {
		for _, still := range []int{40 * half, 12 * half} {
			var clk, mosi []uint8
			put := func(c, d, n int) {
				for range n {
					clk, mosi = append(clk, uint8(45+165*c)), append(mosi, uint8(45+165*d))
				}
			}
			put(0, 0, 100)
			last := 0
			for range 6 {
				for _, b := range m {
					for k := range 8 {
						last = b >> (7 - k) & 1
						put(0, last, half)
						put(1, last, half)
					}
				}
				put(0, last, still)
			}
			if res := Autodetect(clk, mosi, 4e-8, "hex"); res.Proto != protoSPI {
				t.Errorf("% x, a pause of %d half periods: %q (%s) %.60s", m, still/half, res.Proto, res.Error, res.Text)
			}
		}
	}
}
