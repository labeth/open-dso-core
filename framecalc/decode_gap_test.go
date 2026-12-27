// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// A roll with a gap is decoded over its longest stretch without one, wherever
// the view is, and no byte is read across the gap.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestARollWithAGapIsDecodedOnOneSide(t *testing.T) {
	const n, bit = 30000, 10
	c, held := make([]uint8, n), make([]bool, n)
	for i := range c {
		c[i] = 200
	}
	for at := 100; at+11*bit < n; at += 200 { // 0x55 at 100 kBd, 1 us a sample
		for b := range 10 {
			if b == 0 || b < 9 && 0x55>>(b-1)&1 == 0 {
				for x := range bit {
					c[at+b*bit+x] = 50
				}
			}
		}
	}
	const from, upto = 12140, 12450 // it opens inside a byte
	for i := from; i < upto; i++ {
		held[i], c[i] = true, c[from-1]
	}
	f := &sample.Frame{SampleS: 1e-6, TriggerAt: -1}
	f.Traces = []sample.Trace{{Codes8: c, Valid: n, Held: held}}
	f.SetLen(n)
	for _, at := range []Focus{{}, {I0: 0, I1: 5000}, {I0: 20000, I1: 25000}} {
		res := DecodeAt(f, DecodeParams{Proto: ProtoUART, Baud: 100000}, at)
		if !res.OK || len(res.Bytes) < 80 {
			t.Fatalf("view %+v: %d bytes, %q", at, len(res.Bytes), res.Error)
		}
		for _, s := range res.Spans {
			if s.I0 < upto {
				t.Fatalf("view %+v: a span from %d, over the gap to %d", at, s.I0, upto)
			}
		}
		for _, b := range res.Bytes {
			if b != 0x55 {
				t.Fatalf("view %+v: read %#x", at, b)
			}
		}
	}
}

// Of a stretch longer than a decode takes the newest part is read, and the
// result says which.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func TestALongRollWithAGapSaysWhatIsDecoded(t *testing.T) {
	const n, gap = 200000, 5000
	c, held := make([]uint8, n), make([]bool, n)
	for i := range c {
		c[i] = 200
		if i/20%2 == 0 {
			c[i] = 50
		}
		held[i] = i >= gap && i < gap+100
	}
	f := &sample.Frame{SampleS: 1e-6, TriggerAt: -1}
	f.Traces = []sample.Trace{{Codes8: c, Valid: n, Held: held}}
	f.SetLen(n)
	res := DecodeAt(f, DecodeParams{Proto: ProtoUART, Baud: 50000}, Focus{I1: n})
	if len(res.Parts) != 1 || res.Parts[0].From != n-maxDecodeEdges || res.Parts[0].Upto != n || res.Parts[0].Spans != len(res.Spans) {
		t.Fatalf("the newest %d of %d samples are decoded, the result says %+v", maxDecodeEdges, n-gap, res.Parts)
	}
}
