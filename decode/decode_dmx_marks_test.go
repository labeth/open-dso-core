// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestDMX512LongMarks: a DMX512 packet is whole whatever marks its sender
// leaves, up to the second the standard allows, after the break and between
// slots: 200 us after the break showed no slot at all, 200 us between slots
// ended a packet that then passed for a good one of a start code. A mark of
// more than a second ends it. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-232, REQ-DSO-073
func TestDMX512LongMarks(t *testing.T) {
	const bit = 4e-6
	var js jsVecs
	line := func(dt, mab, gap float64) []uint8 {
		w := synth.NewLine(1 / dt)
		w.Add(1, 300e-6)
		for range 2 {
			w.Add(0, 100e-6)
			w.Add(1, mab)
			for _, v := range []int{0, 0x11, 0x22, 0x33, 0x44, 0x55} {
				w.Add(0, bit)
				for k := range 8 {
					w.Add(byte(v>>k&1), bit)
				}
				w.Add(1, 2*bit+gap)
			}
		}
		w.Add(1, 300e-6)
		return w.Codes()
	}
	const packet = "BRK MAB SC00 11 22 33 44 55"
	for _, c := range []struct{ dt, mab, gap float64 }{{.5e-6, 12e-6, 0}, {.5e-6, 200e-6, 0}, {.5e-6, 12e-6, 150e-6}, {.5e-6, 12e-6, 200e-6}, {1e-6, 5e-3, 3e-3}, {1.25e-6, 50e-3, 10e-3}} {
		w := line(c.dt, c.mab, c.gap)
		if r := js.add(w, nil, c.dt, nil, DMX512(w, c.dt, DMXCfg{})); !r.OK || r.Text != packet+" "+packet {
			t.Errorf("mark after break %g, between slots %g: ok %v %q %s", c.mab, c.gap, r.OK, r.Text, r.Error)
		}
	}
	w := line(1.25e-6, 1.2, 0)
	if r := DMX512(w, 1.25e-6, DMXCfg{}); r.OK {
		t.Errorf("a break alone for 1.2 s and then characters: %q", r.Text)
	}
	js.check(t)
}
