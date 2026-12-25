// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// sentLine is SENT frames of the data nibbles given (status 0, their CRC
// after them), a pause pulse of pause ticks after each (0: none), at 3 us a
// tick and perTick samples in it; ticks before the first are the rest of a
// frame before: the end of its pause.
// TRLC-LINKS: REQ-DSO-018
func sentLine(perTick float64, pause int, frames ...[]int) ([]uint8, float64) {
	const tick = 3e-6
	w := synth.NewLine(perTick / tick)
	pulse := func(n int) {
		w.Add(0, 5*tick)
		w.Add(1, float64(n-5)*tick)
	}
	w.Add(1, 30*tick)
	if pause > 0 {
		pulse(pause)
	}
	for _, d := range frames {
		pulse(56)
		pulse(12)
		for _, v := range d {
			pulse(12 + v)
		}
		pulse(12 + sentCRC4(d))
		if pause > 0 {
			pulse(pause)
		}
	}
	pulse(56) // the next frame's start
	pulse(12)
	return w.Codes(), tick / perTick
}

// TestSENTFramesOfAnyLength: frames of one to six data nibbles read, with no
// setting: the frames' CRCs tell the length. With a pause pulse of any length
// as well: one of 45 to 67 ticks looks like a SYNC, and every frame after the
// first was read at a wrong tick. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestSENTFramesOfAnyLength(t *testing.T) {
	var js jsVecs
	data := [][]int{{2, 3, 4, 5, 6, 7}, {15, 0, 8, 1, 14, 9}, {1, 1, 2, 3, 5, 8}, {13, 2, 1, 3, 4, 5}, {0, 0, 0, 7, 0, 0}, {9, 10, 11, 12, 13, 14}}
	for n := 1; n <= 6; n++ {
		for _, pause := range []int{0, 30, 40, 45, 46, 50, 56, 60, 66, 67, 77, 100, 400, 768} {
			for _, perTick := range []float64{5, 12.3} {
				var frames [][]int
				var want []string
				for _, d := range data {
					frames = append(frames, d[:n])
					s := []string{"SYNC", "0"}
					for _, v := range d[:n] {
						s = append(s, sentHex1(v))
					}
					want = append(want, strings.Join(append(s, sentHex1(sentCRC4(d[:n]))), " "))
				}
				c, dt := sentLine(perTick, pause, frames...)
				r := js.add(c, nil, dt, nil, SENT(c, dt, SENTCfg{}))
				if got := r.Text; !r.OK || !strings.HasPrefix(got, strings.Join(want, " ")) || strings.Contains(got, "!") {
					t.Errorf("%d data nibbles, pause %d, %g samples a tick: ok %v %q, want %q", n, pause, perTick, r.OK, r.Text, strings.Join(want, " "))
				}
			}
		}
	}
	js.check(t)
}

// TestSENTWrongCRCStaysWrong: a bus of six data nibbles whose frame has a bad
// CRC is flagged, not read as a shorter frame that happens to check.
// TRLC-LINKS: REQ-DSO-018
func TestSENTWrongCRCStaysWrong(t *testing.T) {
	c, dt := sentLine(8, 0, []int{1, 2, 3, 4, 5, 6}, []int{6, 5, 4, 3, 2, 1}, []int{1, 2, 3, 4, 5, 6})
	r := SENT(c, dt, SENTCfg{})
	bad := r
	for i := range bad.Spans {
		if bad.Spans[i].Kind == "crc" { // the first frame's CRC pulse, two ticks longer
			at := bad.Spans[i].I1
			c = append(append(append([]uint8{}, c[:at-2]...), make([]uint8, 0)...), append([]uint8{c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2], c[at-2]}, c[at-2:]...)...)
			break
		}
	}
	if r = SENT(c, dt, SENTCfg{}); !r.OK || strings.Count(r.Text, "!") != 1 || !strings.HasPrefix(r.Text, "SYNC 0 1 2 3 4 5 6 !") {
		t.Errorf("ok %v %q", r.OK, r.Text)
	}
}
