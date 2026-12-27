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

// Two squares with nothing in common name no bus, on a screen of many periods of
// the slower or of less than one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectNamesNoBusOnUnrelatedSquares(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, f := range [][2]float64{{7.013e3, 431e3}, {50e3, 1e6}, {9.7e3, 123.4e3}, {1.1e3, 700.3e3}, {31.7e3, 77.9e3}} {
		for _, screen := range []float64{20e-6, 50e-6, 100e-6, 200e-6, 500e-6, 2e-3} {
			n := min(25000, int(screen/2e-9))
			for range 40 {
				dt := screen / float64(n)
				c1, c2 := squarePair(f[0], f[1], r.Float64(), dt, n)
				k := r.IntN(n / 3) // another phase of the first too
				if res := Autodetect(c1[k:], c2[k:], dt, "hex"); res.OK {
					t.Errorf("%g and %g Hz on %g s: %q %s", f[0], f[1], screen, res.Proto, res.Src)
				}
			}
		}
	}
}

// SPI's clock in bursts of eight bytes, 100 us apart, is no SDQ bus, whether its
// data is 0x55 bytes or the other line is still.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectNamesNoSDQOnAClockInBursts(t *testing.T) {
	const half, dt = 25, 1e-7                      // 200 kHz
	for _, gap := range []int{0, half, 3 * half} { // between bytes
		for _, data := range []int{0x55, 0xaa, -1} {
			var clk, mosi []uint8
			put := func(c, d, n int) {
				for range n {
					clk, mosi = append(clk, uint8(45+165*c)), append(mosi, uint8(45+165*d))
				}
			}
			for range 8 {
				put(0, max(data, 0)&1, 500) // the last bit held, then the idle level
				put(0, 0, 500)
				for range 8 {
					for k := range 8 {
						bit := 0
						if data >= 0 {
							bit = data >> (7 - k) & 1
						}
						put(0, bit, half)
						put(1, bit, half)
					}
					put(0, max(data, 0)&1, gap)
				}
			}
			put(0, 0, 500)
			want := protoSPI
			if data < 0 {
				want = "off"
			}
			if r := Autodetect(clk, mosi, dt, "hex"); r.Proto != want {
				t.Errorf("data %#x, %d samples between bytes: %q %s %.60s, want %s", data, gap, r.Proto, r.Src, r.Text, want)
			}
		}
	}
}

// Bytes of 0x55 or 0xAA in bursts 100 us apart, their line read alone or beside
// their clock on the other channel, are no SDQ bus, whatever the line does in the
// pause: hold its last bit, go to 0 at once or later, or go to 1.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectNamesNoSDQOnDataInBursts(t *testing.T) {
	const dt = 1e-7
	for _, half := range []int{25, 50, 100, 200} { // 200 kHz to 25 kHz
		for _, data := range []int{0x55, 0xaa} {
			for _, bytes := range []int{1, 2, 8} {
				for _, pause := range [][2]int{{data & 1, data & 1}, {0, 0}, {data & 1, 0}, {1, 1}} {
					for _, phase := range []int{0, 700, 1900} {
						var clk, mosi []uint8
						put := func(c, d, n int) {
							for range n {
								clk, mosi = append(clk, uint8(45+165*c)), append(mosi, uint8(45+165*d))
							}
						}
						for range 12 {
							put(0, pause[0], 500)
							put(0, pause[1], 500)
							for k := range 8 * bytes {
								bit := data >> (7 - k%8) & 1
								put(0, bit, half)
								put(1, bit, half)
							}
						}
						flat := make([]uint8, len(clk))
						for i := range flat {
							flat[i] = 128
						}
						name := fmt.Sprintf("%#x, %d bytes, %d samples a half clock, pause %v, from %d", data, bytes, half, pause, phase)
						if r := Autodetect(mosi[phase:], flat[phase:], dt, "hex"); r.Proto == protoSDQ {
							t.Errorf("%s: alone: sdq %.40s", name, r.Text)
						}
						if r := Autodetect(mosi[phase:], clk[phase:], dt, "hex"); r.OK && r.Proto != protoSPI {
							t.Errorf("%s: clock on C2: %q %.40s", name, r.Proto, r.Text)
						}
					}
				}
			}
		}
	}
}

// Two lines half a run apart, an encoder's that turns steadily, are two signals
// however few samples a run is; a line and its copy, a noise apart, are one.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAnEncodersLinesAreNotOneSignal(t *testing.T) {
	for _, run := range []float64{2, 2.7, 3.3, 4, 6, 9.5, 20, 100} { // samples
		line := func(shift, noise float64) []uint8 {
			out := make([]uint8, int(60*run))
			for i := range out {
				var sum float64 // the converter's mean over the sample
				for k := range 16 {
					if _, f := math.Modf((float64(i) + float64(k)/16 + shift*run + 4*run) / (2 * run)); f < 0.5 {
						sum += 1. / 16
					}
				}
				out[i] = uint8(60 + 130*sum + noise*float64(i*7919%5-2))
			}
			return out
		}
		a, copied := sliceChannel(line(0, 1), 0, false), sliceChannel(line(0, -1), 0, false)
		for _, shift := range []float64{0.5, -0.5} {
			if b := sliceChannel(line(shift, -1), 0, false); sameLine(&a, &b) {
				t.Errorf("%g samples a run: lines %g of a run apart are one signal", run, shift)
			}
		}
		if !sameLine(&a, &copied) {
			t.Errorf("%g samples a run: a line and its copy are two signals", run)
		}
	}
}

// An SPI message sent every 84 us is no SWD bus on lines with noise, whatever part
// of it the record holds: its bits, which move at the clock's falls, read there as a
// request, an OK and another word each time, one in two with a parity that checks.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestAutodetectNamesNoSWDOnNoisySPI(t *testing.T) {
	const period, bits = 84e-6, 64
	message := []byte{0x9F, 0x3A, 0xC5, 0x17, 0x00, 0x81, 0xE4, 0x2B}
	for _, dt := range []float64{10e-9, 50e-9} {
		for _, screen := range []float64{200e-6, 500e-6} {
			for _, rise := range []float64{5e-9, 60e-9} {
				spi := 0
				for seed := range 40 {
					r := rand.New(rand.NewPCG(uint64(seed), 5))
					n, from, follow := int(screen/dt), r.Float64()*period, 1-math.Exp(-dt/rise)
					clk, mosi := make([]uint8, n), make([]uint8, n)
					var c, d float64
					for i := range n {
						at := math.Mod(from+float64(i)*dt, period) * 1e6 // in bits
						k := min(int(at), bits-1)
						toC, toD := 0., float64(message[k/8]>>(7-k%8)&1)
						if at < bits && at-float64(k) >= 0.5 {
							toC = 1
						}
						c, d = c+follow*(toC-c), d+follow*(toD-d)
						clk[i] = uint8(60 + 100*c + 6*(toD-d) + r.NormFloat64())
						mosi[i] = uint8(60 + 100*d + 12*(toC-c) + r.NormFloat64())
					}
					res, _ := AutodetectFast(mosi, clk, dt, "hex")
					if res.OK && res.Proto != protoSPI {
						t.Errorf("%g s at %g s, edges of %g s, %d: %q %.80s", screen, dt, rise, seed, res.Proto, res.Text)
					} else if res.OK {
						spi++
					}
				}
				if spi < 30 {
					t.Errorf("%g s at %g s, edges of %g s: SPI in %d of 40", screen, dt, rise, spi)
				}
			}
		}
	}
}
