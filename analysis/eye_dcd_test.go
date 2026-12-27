// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

import (
	"testing"

	"github.com/labeth/open-dso-core/decode"
)

// Rising and falling edges shifted against each other stay in the jitter's
// deterministic part however long the eye runs.
// TRLC-LINKS: REQ-DSO-199, REQ-DSO-215
func TestTheEyeKeepsBothKindsOfEdges(t *testing.T) {
	const d = 3.0 // samples
	bits := prbs7(8000)
	recs := prbsRecords(330, 20480, 50, wave{lo: 60, hi: 200, noise: 1, rise: 5}, func(_, k int) float64 {
		if bits[k] == 1 {
			return d
		}
		return -d
	})
	// a capture with as many rises as falls, over and over: every second edge is
	// then always of one kind
	var even []float64
	for i := range recs {
		if e, _ := feedEye(recs[i:i+1], eyeSampleS, 0); e.tieSeen > 0 && e.tieSeen%2 == 0 {
			even = recs[i]
			break
		}
	}
	if even == nil {
		t.Fatal("no capture with as many rises as falls")
	}
	for i := range recs {
		recs[i] = even
	}
	e, r := feedEye(recs, eyeSampleS, 0)
	if e.tieSeen < eyeTIECap+5000 {
		t.Fatalf("only %d edges", e.tieSeen)
	}
	if want := 2 * d * eyeSampleS; r.DJ < .8*want || r.DJ > 1.2*want {
		t.Errorf("DJ %g s after %d edges, want %g", r.DJ, e.tieSeen, want)
	}
}

// A buffer with one mode and a median at its top is one mode.
// TRLC-LINKS: REQ-DSO-199
func TestOneEmptySideIsOneMode(t *testing.T) {
	tie := make([]float64, 400)
	for i := range tie {
		tie[i] = -1e-9
		if i%3 == 0 {
			tie[i] = -1.01e-9
		}
	}
	if _, dj, ok := RJDJ(tie); !ok || dj != 0 {
		t.Errorf("DJ %g", dj)
	}
}

// A start and a stop with no address between offer no match.
// TRLC-LINKS: REQ-DSO-248
func TestNoMatchWithoutAnAddress(t *testing.T) {
	if toks, addr, ok := LayerMatch("eeprom24xx", Packet{Complete: true}); ok {
		t.Errorf("match %q at address %#x", toks, addr)
	}
	if _, addr, ok := LayerMatch("eeprom24xx", Packet{HasAddr: true, Addr: 0x50, Read: true}); !ok || addr != 0x50 {
		t.Errorf("a read at 0x50: address %#x, %v", addr, ok)
	}
}

// The words of a 9-bit bus take two bytes in every part of a long record.
// TRLC-LINKS: REQ-DSO-214
func TestWordsAreAsWideInEveryPart(t *testing.T) {
	r := decode.Result{Proto: "uart", SPB: 10, Spans: []decode.Span{
		{I0: 10, I1: 100, Val: 0x141, Kind: "data"}, {I0: 1010, I1: 1100, Val: 0x42, Kind: "data"},
	}, Parts: []decode.Part{{Spans: 1, From: 0, Upto: 1000}, {Spans: 2, From: 1000, Upto: 2000}}}
	for i, p := range Packets(r, 2000) {
		if len(p.Bytes) != 2 {
			t.Errorf("part %d: % x", i, p.Bytes)
		}
	}
}
