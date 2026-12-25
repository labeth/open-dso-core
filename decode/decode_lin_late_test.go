// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestLINLateResponseIsRead: a response within the time the standard gives
// one, 1.4 times its length without pauses, is read however the node spreads
// it: late after the identifier, or with pauses between its bytes. Characters
// far after it are none of the frame's. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-232, REQ-DSO-073
func TestLINLateResponseIsRead(t *testing.T) {
	const baud, bit = 19200.0, 1 / 19200.0
	var js jsVecs
	d := []int{0xA5, 0x5A, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06}
	const whole = "BRK SYNC ID12 A5 5A 01 02 03 04 05 06 CK"
	for _, tc := range []struct {
		name       string
		space, gap float64 // bits before the response, and after each byte
		data       []int
		text       string
	}{
		{"at once", 0, 0, d, whole},
		{"30 bits late", 30, 0, d, whole},
		{"spread", 4, 4, d, whole},
		{"two bytes, 25 bits late", 25, 0, d[:2], "BRK SYNC ID12 A5 5A CK"},
		{"no response, a character long after", 300, 0, nil, "BRK SYNC ID12"},
	} {
		w := synth.NewLine(1e6)
		w.Idle(40 * bit)
		w.Add(0, 13*bit)
		w.Add(1, bit)
		pid := synth.LINPID(0x12)
		for _, v := range []int{0x55, pid} {
			synth.UARTChar(w, v, baud, parityNone, 1)
		}
		w.Idle(tc.space * bit)
		want := tc.text
		if tc.data == nil {
			synth.UARTChar(w, 0x80, baud, parityNone, 1)
		} else {
			ck := synth.LINChecksum(pid, tc.data, true)
			for _, v := range append(append([]int{}, tc.data...), ck) {
				synth.UARTChar(w, v, baud, parityNone, 1)
				w.Idle(tc.gap * bit)
			}
			want += hex2(ck)
		}
		w.Idle(40 * bit)
		c := w.Codes()
		r := js.add(c, nil, 1e-6, map[string]any{"baud": baud}, LIN(c, 1e-6, LINCfg{Baud: baud}))
		if !r.OK || r.Text != want {
			t.Errorf("%s: %q, want %q", tc.name, r.Text, want)
		}
	}
	js.check(t)
}
