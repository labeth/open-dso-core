// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"testing"
	"time"
)

// The edge after the trigger edge, the other way: past the trigger edge's
// own bucket, the first bucket that comes back from the trigger edge's new
// level; none on a flat envelope or before it settles.
// TRLC-LINKS: REQ-DSO-021
func TestOppositeEdgeBucket(t *testing.T) {
	// A square of 20-bucket periods: high from bucket 10 to 19, low 0-9.
	pairs := make([]uint8, 0, 200)
	for b := range 100 {
		lo, hi := uint8(50), uint8(50)
		switch {
		case b%20 == 10: // a rising edge inside the bucket
			hi = 200
		case b%20 == 0 && b > 0: // a falling edge inside the bucket
			hi = 200
		case b%20 > 10:
			lo, hi = 200, 200
		}
		pairs = append(pairs, lo, hi)
	}
	if got := OppositeEdgeBucket(pairs, 10, true); got != 20 {
		t.Fatalf("falling edge after the rising trigger at bucket 10: %d", got)
	}
	if got := OppositeEdgeBucket(pairs, 20, false); got != 30 {
		t.Fatalf("rising edge after the falling trigger at bucket 20: %d", got)
	}
	flat := make([]uint8, 200)
	for i := range flat {
		flat[i] = 128
	}
	if got := OppositeEdgeBucket(flat, 10, true); got != -1 {
		t.Fatalf("flat envelope: %d", got)
	}
	if got := OppositeEdgeBucket(pairs, 90, true); got != -1 {
		t.Fatalf("no edge after the last one: %d", got)
	}
}

// A serial match ends in its stop bit, no edge: the edge windows go to the
// edge nearest the trigger point, either way, and the next one the other way
// (the owner's UART trigger read no rise, ever: the trigger window held the
// flat stop bit and the opposite one was sought in the edge trigger's sense).
// TRLC-LINKS: REQ-DSO-021
func TestNearestEdgeBucket(t *testing.T) {
	pairs := make([]uint8, 0, 200)
	for b := range 100 { // low 0-29, a rise inside 30, high 31-59, a fall between 59 and 60
		lo, hi := uint8(50), uint8(50)
		switch {
		case b == 30:
			hi = 200
		case b > 30 && b < 60:
			lo, hi = 200, 200
		}
		pairs = append(pairs, lo, hi)
	}
	if b, rising := NearestEdgeBucket(pairs, 50); b != 60 || rising {
		t.Fatalf("from 50: edge %d rising %v, want the fall at 60", b, rising)
	}
	if b, rising := NearestEdgeBucket(pairs, 36); b != 30 || !rising {
		t.Fatalf("from 36: edge %d rising %v, want the rise at 30", b, rising)
	}
	if b, _ := NearestEdgeBucket(pairs, 50); OppositeEdgeBucket(pairs, b, false) != -1 {
		t.Fatal("no rise after the fall at 60 in this record")
	}
	if b, rising := NearestEdgeBucket(pairs, 25); b != 30 || !rising {
		t.Fatalf("from 25: edge %d rising %v", b, rising)
	}
	flat := make([]uint8, 200)
	if b, _ := NearestEdgeBucket(flat, 10); b != -1 {
		t.Fatalf("a flat record has an edge at %d", b)
	}
}

// The nearest edge is found in one pass however long the envelope: one that
// spans both levels all along has none, and took the square of its length.
// TRLC-LINKS: REQ-DSO-021
func TestNearestEdgeOfALongAliasedEnvelope(t *testing.T) {
	const n = 1 << 16
	pairs := make([]uint8, 2*n)
	for i := range n {
		pairs[2*i], pairs[2*i+1] = 20, 220
	}
	at := time.Now()
	if i, _ := NearestEdgeBucket(pairs, n/2); i != -1 {
		t.Fatalf("an edge at %d of an envelope without one", i)
	}
	if d := time.Since(at); d > 2*time.Second { // about a millisecond; a search from every bucket took over ten seconds
		t.Fatalf("took %v for %d buckets", d, n)
	}
	pairs[0], pairs[1] = 20, 20 // low before it all, high after it: every bucket between is an edge
	pairs[2*n-2], pairs[2*n-1] = 220, 220
	if i, rising := NearestEdgeBucket(pairs, n/2); i != n/2 || !rising {
		t.Fatalf("the edge at %d, rising %v; want %d, rising", i, rising, n/2)
	}
}
