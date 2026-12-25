// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestModbusWithoutParityTakesOneStopBit: with the parity set to none, frames
// of characters back to back with one stop bit (8N1, as many devices send)
// and with the standard's two read the same. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-232, REQ-DSO-073
func TestModbusWithoutParityTakesOneStopBit(t *testing.T) {
	var js jsVecs
	for _, stops := range []int{1, 2} {
		for _, parity := range []string{parityNone, ""} {
			w := synth.NewLine(1e6)
			w.Idle(3e-3)
			synth.ModbusFrame(w, 19200, parityNone, stops, []int{0x01, 0x03, 0x00, 0x6B, 0x00, 0x03})
			synth.ModbusFrame(w, 19200, parityNone, stops, []int{0x01, 0x03, 0x02, 0xFF, 0x00})
			c := w.Codes()
			r := js.add(c, nil, 1e-6, map[string]any{"baud": 19200, "parity": parity}, Modbus(c, 1e-6, ModbusCfg{Baud: 19200, Parity: parity}))
			if !r.OK || r.Text != "A01 F03 00 6B 00 03 74 17 A01 F03 02 FF 00 F9 B4" || r.Parity != parityNone {
				t.Errorf("%d stop bits, parity %q: ok %v, parity %q, %q", stops, parity, r.OK, r.Parity, r.Text)
			}
		}
	}
	js.check(t)
}
