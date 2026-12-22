// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// A byte with a broken stop bit marks its packet: the line of the list, on
// whichever of the packet's lines the byte is, and the packet's mark in the
// decode lane; the packets around it stay sound.
// TRLC-LINKS: REQ-DSO-214
func TestAFramingErrorMarksItsPacket(t *testing.T) {
	r := newViewRig(t)
	const baud, sampleS, n = 9600.0, 2e-6, 40000
	msgs := []string{"Hello", "0123456789abcdefghijk"}
	r.show(uartFrame(msgs, baud, 4e-3, sampleS, n))
	press(t, r.c, "f2", "adjustpush")
	clean := uartFrame(msgs, baud, 4e-3, sampleS, n)
	r.show(clean)
	lines := r.c.View().Bus.Lines
	if len(lines) == 0 || slices.ContainsFunc(lines, func(l wsview.BusLine) bool { return l.Bad }) {
		t.Fatalf("a clean bus: %+v", lines)
	}
	broken := uartFrame(msgs, baud, 4e-3, sampleS, n)
	spb := 1 / baud / sampleS
	at := 20*spb + 2*11*spb + 9*spb // the third byte's stop bit
	for i := int(at); i < int(at+spb); i++ {
		broken.Codes8(0)[i] = 40
	}
	r.show(broken)
	b := r.c.View().Bus
	bad, sound := 0, 0
	for _, l := range b.Lines {
		if l.Bad {
			bad++
		} else {
			sound++
		}
	}
	if bad == 0 || sound == 0 {
		t.Fatalf("one byte broken: %d lines bad, %d sound: %+v", bad, sound, b.Lines)
	}
	marks := 0
	for _, m := range b.Marks {
		if m.Bad {
			marks++
		}
	}
	if marks != 1 || !b.Marks[0].Bad || b.Marks[0].Num != 1 {
		t.Fatalf("one byte broken: the marks are %+v", b.Marks)
	}
}
