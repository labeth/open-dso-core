// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestWS281xFourColourStrips: a strip of LEDs with four bytes each (SK6812
// RGBW) is a whole frame, as one with three is; one with neither is not.
// Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-233, REQ-DSO-073
func TestWS281xFourColourStrips(t *testing.T) {
	var js jsVecs
	for n, want := range map[int]bool{3: true, 4: true, 6: true, 8: true, 12: true, 20: true, 5: false, 7: false, 10: false} {
		b := make([]int, n)
		for i := range b {
			b[i] = 0x11 * (i%15 + 1)
		}
		w := synth.NewLine(20e6)
		w.Add(0, 80e-6)
		synth.WS281xFrame(w, 800e3, b)
		w.Add(0, 20e-6)
		c := w.Codes()
		if r := js.add(c, nil, 50e-9, nil, WS281x(c, 50e-9, WS281xCfg{})); r.OK != want || len(r.Bytes) != n {
			t.Errorf("%d bytes: ok %v, read %d: %s", n, r.OK, len(r.Bytes), r.Error)
		}
	}
	js.check(t)
}
