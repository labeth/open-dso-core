// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// bitLine is a line that moves to each level at its time.
type bitLine struct{ w synth.Wave }

// TRLC-LINKS: REQ-DSO-214
func (l *bitLine) to(at float64, level int) {
	if n := len(l.w.L); n == 0 || l.w.L[n-1] != float64(level) {
		l.w.T, l.w.L = append(l.w.T, at), append(l.w.L, float64(level))
	}
}

// TRLC-LINKS: REQ-DSO-214
func (l *bitLine) wave(period float64) *edgeWave {
	l.w.Period = period
	return newEdgeWave(l.w)
}

// msbFirst are the low n bits of v.
// TRLC-LINKS: REQ-DSO-214
func msbFirst(v, n int) (b []int) {
	for i := n - 1; i >= 0; i-- {
		b = append(b, v>>i&1)
	}
	return b
}

// randomMDIO is a station's random Clause 22 frames, its clock running on and
// the data pulled high between them.
// TRLC-LINKS: REQ-DSO-214
func randomMDIO(r *rand.Rand) []*edgeWave {
	const bit = 1 / 2.5e6
	var bits []int
	for range 12 {
		bits = append(bits, slices.Repeat([]int{1}, 32+r.IntN(60))...)
		bits = append(bits, 0, 1)
		bits = append(bits, msbFirst(1+r.IntN(2), 2)...)
		bits = append(bits, msbFirst(r.IntN(3), 5)...)
		bits = append(bits, msbFirst(r.IntN(32), 5)...)
		bits = append(bits, 1, 0)
		bits = append(bits, msbFirst(r.IntN(1<<16), 16)...)
	}
	var mdc, mdio bitLine
	mdio.to(0, 1)
	for i, b := range bits {
		at := float64(i) * bit
		mdc.to(at, 0)
		mdc.to(at+bit/2, 1)
		mdio.to(at+bit/50, b)
	}
	period := float64(len(bits)) * bit
	return []*edgeWave{mdc.wave(period), mdio.wave(period)}
}

// randomI2C is a master's random acknowledged writes at 400 kHz.
// TRLC-LINKS: REQ-DSO-214
func randomI2C(r *rand.Rand) []*edgeWave {
	const bit = 1 / 400e3
	var scl, sda bitLine
	at := 0.0
	scl.to(at, 1)
	sda.to(at, 1)
	send := func(b int) {
		scl.to(at, 0)
		sda.to(at+bit/8, b)
		scl.to(at+bit/2, 1)
		at += bit
	}
	for range 8 {
		at += bit * float64(2+r.IntN(30))
		sda.to(at, 0)
		at += bit / 2
		for k := range 2 + r.IntN(6) {
			v := r.IntN(256)
			if k == 0 {
				v &^= 1 // the address, to be written to
			}
			for _, b := range append(msbFirst(v, 8), 0) {
				send(b)
			}
		}
		send(0)
		sda.to(at, 1)
	}
	at += 5 * bit
	return []*edgeWave{scl.wave(at), sda.wave(at)}
}

// A bus of random messages is never named another whose check a few of its bits
// pass by chance: an MDIO line resting high while its clock runs read as an SWD
// line reset, with one transfer beside it, and I2C writes as Miller messages.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223, REQ-DSO-236
func TestDetectionOfRandomMessages(t *testing.T) {
	t.Parallel()
	for _, bus := range []struct {
		proto string
		make  func(*rand.Rand) []*edgeWave
		divs  []float64
		seeds []uint64 // messages named wrong once: swd; miller and spi
	}{
		{"mdio", randomMDIO, []float64{2e-6, 5e-6, 10e-6, 20e-6}, []uint64{13, 15, 29, 34, 77, 140, 159, 168, 235}},
		{"i2c", randomI2C, []float64{20e-6, 50e-6, 100e-6}, []uint64{17, 39, 44, 46, 52, 219, 255}},
	} {
		named := 0
		for _, seed := range bus.seeds {
			for _, sc := range sweepScopes {
				for _, div := range bus.divs {
					r := rand.New(rand.NewPCG(seed, math.Float64bits(div)))
					l := busLook(sc, div, bus.make(r), "", r)
					if name := l.res.Proto; name == bus.proto {
						named++
					} else if l.found && stands(l) && !weakFind(l.res) && name != sweepPlain[bus.proto] {
						t.Errorf("%s on the %s at %s/div, message %d: named %s, %q", bus.proto, sc.name, si(div, "s"), seed, name, l.res.Text)
					}
				}
			}
		}
		if named == 0 {
			t.Errorf("%s is never named", bus.proto)
		}
	}
}

// The looks of the full sweep that named another bus.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-223, REQ-DSO-236
func TestDetectionLooksOnceNamedWrong(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		proto, scope string
		place        int
		div          float64
	}{
		{"i2c", "cml", 30, 200e-6}, {"i2c", "dl", 66, 200e-6}, {"i2c", "dl", 165, 200e-6}, {"i2c", "800", 177, 200e-6}, // swd
		{"arinc429", "cml", 31, 50e-6},                         // miller
		{"canfd", "cml", 57, 5e-6}, {"canfd", "dl", 102, 5e-6}, // spi
		{"manchester", "dl", 13, 20e-6}, {"em4100", "cml", 75, 1e-3}, // spi, mil1553
		{"ook", "cml", 110, 5e-3}, {"ook", "dl", 123, 5e-3}, // dali
		{"usbls", "dl", 102, 5e-3}, {"usbls", "dl", 171, 5e-3}, // cjtag
		{"usbpd", "800", 141, 5e-3}, {"sdq", "dl", 70, 20e-6}, // onewire, sent
	} {
		t.Run(fmt.Sprintf("%s/%s/%d", x.proto, x.scope, x.place), func(t *testing.T) {
			bus, err := synth.Make(synth.Variants(x.proto)[0], 0)
			if err != nil {
				t.Fatal(err)
			}
			sc := sweepScopes[slices.IndexFunc(sweepScopes, func(s sweepScope) bool { return s.name == x.scope })]
			l, _ := sweepLookOn(busWaves(bus), x.proto, sc, x.div, x.place)
			if l.found && l.res.Proto != x.proto && stands(l) {
				t.Errorf("named %s, %q", l.res.Proto, l.res.Text)
			}
		})
	}
}
