// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode_test

import (
	"math"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/decode/synth"
)

// readsAs are the plain lines a protocol is built on: what a screen that holds a
// part of a frame may name it.
var readsAs = map[string][]string{
	"caliper": {"spi"}, "ps2": {"spi"}, "sdcard": {"spi", "mdio"}, "pdi": {"spi"},
	"dali": {"uart"}, "dht": {"uart"}, "dmx512": {"uart"}, "lin": {"uart"}, "mdio": {"uart"}, "midi": {"uart"},
	"modbus": {"uart"}, "pjdl": {"uart"}, "t55xx": {"uart"},
	"mil1553": {"miller"}, "qi": {"manchester"}, "usbpd": {"manchester"},
}

// A screen anywhere along a bus is named that bus, the plain line it is built
// on, or nothing: a part of a DMX512 universe is no SDQ line and one I2C message
// no SWD transfer, whatever sample the record starts on.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-256
func TestNoPartOfABusIsAnother(t *testing.T) {
	const n, places = 18000, 24
	for _, p := range synth.Protocols() {
		t.Run(p.Proto, func(t *testing.T) {
			t.Parallel()
			b, err := synth.Make(synth.Spec{Proto: p.Proto}, 0)
			if err != nil {
				t.Fatal(err)
			}
			idle := math.Max(b.Period*.3, 200e-6)
			if b.Continuous {
				idle = 0
			}
			waves, period := b.Waves(idle), b.Period+idle
			for _, tdiv := range []float64{50e-6, 200e-6, 500e-6} {
				dt := 18 * tdiv / n
				for k := range places {
					t0 := period*float64(k)/places + 1e-7
					var lines [2][]uint8
					for ch := range lines {
						lines[ch] = make([]uint8, n)
						for i := range lines[ch] {
							v := 1.0
							if ch < len(waves) {
								v = waves[ch].At(math.Mod(t0+float64(i)*dt, period))
							}
							lines[ch][i] = uint8(60 + v*130)
						}
					}
					r := decode.Autodetect(lines[0], lines[1], dt, "hex")
					if r.OK && r.Proto != b.Proto && !slices.Contains(readsAs[p.Proto], r.Proto) {
						t.Errorf("%g s/div, from %g s on: named %q (%.60s)", tdiv, t0, r.Proto, r.Text)
					}
				}
			}
		})
	}
}
