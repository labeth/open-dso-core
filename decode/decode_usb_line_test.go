// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"fmt"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// TestUSBEitherLine: a control transfer's packets read whole and checked on
// D+ and on D-, at low and at full speed, close together and far apart: on
// the line that rests low the end of packet shows no edge, and the last ones
// of a packet are told by its being whole bytes. Every last byte is tried, so
// every number of ones before the end. Here and in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestUSBEitherLine(t *testing.T) {
	var js jsVecs
	for _, rate := range []float64{synth.USBLowSpeed, synth.USBFullSpeed} {
		for _, gap := range []float64{2, 40} {
			for last := 0; last < 256; last += 5 {
				d := []int{0x80, 0x06, 0xFF, last}
				p := synth.NewPair(16 * rate)
				synth.USBWave(p, rate, 0, 0, [][]int{
					synth.USBPacketBits(0xD, synth.USBTokenBits(last&0x7f, 1)),
					synth.USBPacketBits(0x3, synth.USBDataBits(d, 0)),
					synth.USBPacketBits(0x2, nil), // ACK
					synth.USBPacketBits(0xE, nil), // STALL
				}, gap)
				texts := map[string]string{}
				for name, l := range map[string]*synth.Line{"D+": p.A, "D-": p.B} {
					c := l.Codes()
					r := js.add(c, nil, 1/(16*rate), map[string]any{"bitrate": rate}, USBLS(c, 1/(16*rate), USBLSCfg{Bitrate: int(rate)}))
					texts[name] = r.Text
				}
				want := fmt.Sprintf("| DATA0 80 06 FF %02X ", last)
				if texts["D+"] != texts["D-"] || strings.Contains(texts["D+"], "!") || !strings.HasPrefix(texts["D+"], "SETUP ") ||
					!strings.Contains(texts["D+"], want) || !strings.HasSuffix(texts["D+"], " | ACK | STALL") {
					t.Errorf("rate %g gap %g last byte %02X:\n D+ %s\n D- %s", rate, gap, last, texts["D+"], texts["D-"])
				}
			}
		}
	}
	js.check(t)
}

// TestUSBTokenOfTheWrongLengthIsMarked: a token a byte short is told, not
// shown as a good packet.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func TestUSBTokenOfTheWrongLengthIsMarked(t *testing.T) {
	var js jsVecs
	p := synth.NewPair(16 * synth.USBLowSpeed)
	synth.USBWave(p, synth.USBLowSpeed, 0, 0, [][]int{synth.USBPacketBits(0xD, synth.USBTokenBits(1, 0)[:8])}, 40)
	c := p.B.Codes()
	r := js.add(c, nil, 1/(16*synth.USBLowSpeed), nil, USBLS(c, 1/(16*synth.USBLowSpeed), USBLSCfg{}))
	if r.Text != "SETUP 01 LENGTH!" {
		t.Errorf("read %q", r.Text)
	}
	js.check(t)
}
