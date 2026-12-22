// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import (
	"math/rand"
	"testing"
)

// TRLC-LINKS: REQ-DSO-017
func TestMinMax16Spans(t *testing.T) {
	rng := rand.New(rand.NewSource(1601))
	const n = 4096
	s := make([]uint16, n)
	for i := range s {
		s[i] = uint16(rng.Uint32())
	}
	// Plant unsigned-boundary extremes (0, 0x7fff, 0x8000, 0xffff) to catch signed bugs.
	s[0], s[7], s[8], s[15], s[16], s[31], s[32] = 0x7fff, 0x8000, 0, 0xffff, 0x8000, 0x7fff, 0

	lens := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 14, 15, 16, 17, 23, 24, 31, 32, 33, 47, 48, 49, 63, 64, 65, 100, 513}
	var lo, hi []int32
	for _, l := range lens {
		for _, off := range []int{0, 1, 2, 3, 7, 13, 16, 33, 500} {
			if off+l <= n {
				lo = append(lo, int32(off))
				hi = append(hi, int32(off+l-1))
			}
		}
	}
	mn := make([]uint16, len(lo)+1)
	mx := make([]uint16, len(lo)+1)
	mn[len(lo)], mx[len(lo)] = 0xbeef, 0xcafe
	MinMax16Spans(s, lo, hi, mn[:len(lo)], mx[:len(lo)])
	for i := range lo {
		a, b := lo[i], hi[i]
		wantLo, wantHi := s[a], s[a]
		for _, v := range s[a+1 : b+1] {
			wantLo, wantHi = min(wantLo, v), max(wantHi, v)
		}
		if mn[i] != wantLo || mx[i] != wantHi {
			t.Fatalf("span %d [%d..%d] (len %d): got (%#x,%#x), want (%#x,%#x)",
				i, a, b, b-a+1, mn[i], mx[i], wantLo, wantHi)
		}
	}
	if mn[len(lo)] != 0xbeef || mx[len(lo)] != 0xcafe {
		t.Fatal("MinMax16Spans wrote past end")
	}
	// Empty inputs are a no-op.
	MinMax16Spans(nil, lo, hi, mn, mx)
	MinMax16Spans(s, nil, hi, mn, mx)
}

// TRLC-LINKS: REQ-DSO-017
func BenchmarkMinMax16Spans(b *testing.B) {
	const n = 20000
	const cols = 800
	s := make([]uint16, n)
	for i := range s {
		s[i] = uint16(i * 131)
	}
	lo, hi := make([]int32, cols), make([]int32, cols)
	for x := range cols {
		lo[x] = int32(x * n / cols)
		hi[x] = int32((x+1)*n/cols - 1)
	}
	mn, mx := make([]uint16, cols), make([]uint16, cols)
	for b.Loop() {
		MinMax16Spans(s, lo, hi, mn, mx)
	}
}
