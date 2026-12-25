// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestWS281xPausesBetweenBytes: a driver that pauses between a strip's bytes,
// for less than a reset, sends a whole frame all the same; one whose bit rate
// changes inside a byte does not, nor does an SPI clock with its bytes apart. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-233, REQ-DSO-073
func TestWS281xPausesBetweenBytes(t *testing.T) {
	var js jsVecs
	bytes := []int{0x00, 0xFF, 0x12, 0x34, 0x56, 0x78, 0x9A, 0xBC, 0x01}
	line := func(pause, inside float64) []uint8 {
		w := synth.NewLine(20e6)
		w.Add(0, 80e-6)
		for _, v := range bytes {
			for k := range 8 {
				hi := .4e-6
				if v>>(7-k)&1 == 1 {
					hi = .8e-6
				}
				w.Add(1, hi)
				w.Add(0, 1.25e-6-hi)
				if k == 3 {
					w.Add(0, inside)
				}
			}
			w.Add(0, pause)
		}
		w.Add(0, 80e-6)
		return w.Codes()
	}
	for _, pause := range []float64{0, .5e-6, 3e-6, 10e-6, 30e-6} {
		c := line(pause, 0)
		if r := js.add(c, nil, 50e-9, nil, WS281x(c, 50e-9, WS281xCfg{})); !r.OK || r.Text != "00 FF 12 34 56 78 9A BC 01 RST" || r.Baud != 800000 {
			t.Errorf("a pause of %g us: ok %v at %d, %q %s", pause*1e6, r.OK, r.Baud, r.Text, r.Error)
		}
	}
	c := line(0, 3e-6)
	if r := js.add(c, nil, 50e-9, nil, WS281x(c, 50e-9, WS281xCfg{})); r.OK {
		t.Errorf("a pause inside each byte passes: %q", r.Text)
	}
	// Dark LEDs pause as well; a clock in eights is no strip, whatever its rate.
	for _, x := range []struct {
		hi, lo float64
		ok     bool
	}{{.35e-6, .9e-6, true}, {.4e-6, .85e-6, true}, {.625e-6, .625e-6, false}, {.5e-6, .5e-6, false}} {
		w := synth.NewLine(20e6)
		w.Add(0, 80e-6)
		for range 9 {
			for range 8 {
				w.Add(1, x.hi)
				w.Add(0, x.lo)
			}
			w.Add(0, 2e-6)
		}
		w.Add(0, 80e-6)
		c := w.Codes()
		if r := js.add(c, nil, 50e-9, nil, WS281x(c, 50e-9, WS281xCfg{})); r.OK != x.ok {
			t.Errorf("eights of %g us in %g: ok %v, want %v (%q)", x.hi*1e6, (x.hi+x.lo)*1e6, r.OK, x.ok, r.Text)
		}
	}
	js.check(t)
}
