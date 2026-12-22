// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"bytes"
	"testing"

	"github.com/labeth/open-dso-core/decode"
)

// A byte stream's packets share one stretch of memory for their bytes: what
// is appended to one's bytes or flags must not reach the next one's.
// TRLC-LINKS: REQ-DSO-214
func TestPacketsBytesAreTheirOwn(t *testing.T) {
	var spans []decode.Span
	for p := range 5 {
		for k := range p + 1 {
			i := 1000*p + 100*k + 500
			spans = append(spans, decode.Span{I0: i, I1: i + 90, Kind: "data", Val: 16*p + k})
		}
	}
	r := decode.Result{OK: true, Proto: "uart", SPB: 10, Spans: spans}
	ps := Packets(r, 10000)
	if len(ps) != 5 {
		t.Fatalf("%d packets, want 5", len(ps))
	}
	for i := range ps {
		_ = append(ps[i].Bytes, 0xEE)
		_ = append(ps[i].ByteErr, true)
	}
	for p := range ps {
		var want []byte
		for k := range p + 1 {
			want = append(want, byte(16*p+k))
		}
		if !bytes.Equal(ps[p].Bytes, want) || len(ps[p].ByteErr) != len(want) || bytes.Contains(boolBytes(ps[p].ByteErr), []byte{1}) {
			t.Errorf("packet %d: % x %v, want % x and no error", p, ps[p].Bytes, ps[p].ByteErr, want)
		}
	}
}

// boolBytes is l as 0s and 1s.
// TRLC-LINKS: REQ-DSO-214
func boolBytes(l []bool) []byte {
	b := make([]byte, len(l))
	for i, v := range l {
		if v {
			b[i] = 1
		}
	}
	return b
}
