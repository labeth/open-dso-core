// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/decode/synth"
)

// A PJON frame whose header asks for a 16-bit length but which the line
// cut after four bytes is shown as cut, not read past its end.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-253
func TestPJONFieldsCutBeforeLongHeader(t *testing.T) {
	var o wireOut
	if pjonFields(&o, []int{0x2a, 0x40, 0x00, 0x07}, []float64{0, 9, 18, 27}, 1, false) {
		t.Fatal("a cut frame checks")
	}
	if len(o.spans) != 4 || o.spans[3].Kind != "frame-error" {
		t.Fatalf("spans %+v", o.spans)
	}
}

// A Qi packet broken by a bad character keeps the bytes read before it. Here and
// in the browser.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-253
func TestQiKeepsTheBytesBeforeABadOne(t *testing.T) {
	const sr = 200e3
	w := synth.NewLine(sr)
	w.Add(0, 5e-3)
	synth.QiPacket(w, []int{0x01, 0x80}, false, 8e-3)
	at := len(w.Codes())
	synth.QiPacket(w, []int{0x01, 0x80}, false, 8e-3)
	c := w.Codes()
	// one bit of the second packet's checksum character flipped: a transition in
	// the middle of a 0 makes it a 1, and all after it stands the other way up
	lo, hi := slices.Min(c), slices.Max(c)
	for i := at + int((11+22+3.5)*500e-6*sr); i < len(c); i++ {
		c[i] = lo + hi - c[i]
	}
	var js jsVecs
	r := js.add(c, nil, 1/sr, nil, Qi(c, 1/sr, LineCfg{}))
	var data []int
	for _, s := range r.Spans {
		if s.Kind == kindData {
			data = append(data, s.Val)
		}
	}
	if bad := slices.ContainsFunc(r.Spans, func(s Span) bool { return s.Kind == kindParityError }); !bad || !slices.Equal(data, []int{0x01, 0x80, 0x81, 0x01, 0x80}) {
		t.Errorf("the good bytes read: %X (%q)", data, r.Text)
	}
	js.check(t)
}
