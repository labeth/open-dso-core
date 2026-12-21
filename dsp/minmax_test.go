// ENGMODEL-OWNER-UNIT: FU-DSO-DSP

package dsp

import (
	"math/rand"
	"testing"
)

// TRLC-LINKS: REQ-DSO-017
func TestMinMax8Spans(t *testing.T) {
	rng := rand.New(rand.NewSource(801))
	const n = 4096
	s := make([]uint8, n)
	for i := range s {
		s[i] = uint8(rng.Uint32())
	}
	// Plant unsigned-boundary extremes (0, 127, 128, 255) to catch signed bugs.
	s[0], s[15], s[16], s[31], s[32], s[63], s[64] = 127, 128, 0, 255, 128, 127, 0

	lens := []int{1, 2, 3, 7, 8, 15, 16, 17, 23, 31, 32, 33, 47, 48, 49, 63, 64, 65, 95, 96, 97, 129, 513}
	var lo, hi []int32
	for _, l := range lens {
		for _, off := range []int{0, 1, 2, 3, 7, 15, 16, 31, 33, 500} {
			if off+l <= n {
				lo = append(lo, int32(off))
				hi = append(hi, int32(off+l-1))
			}
		}
	}
	mn := make([]uint8, len(lo)+1)
	mx := make([]uint8, len(lo)+1)
	mn[len(lo)], mx[len(lo)] = 0x5a, 0xa5
	MinMax8Spans(s, lo, hi, mn[:len(lo)], mx[:len(lo)])
	for i := range lo {
		a, b := lo[i], hi[i]
		wantLo, wantHi := s[a], s[a]
		for _, v := range s[a+1 : b+1] {
			wantLo, wantHi = min(wantLo, v), max(wantHi, v)
		}
		if mn[i] != wantLo || mx[i] != wantHi {
			t.Fatalf("span %d [%d..%d] (len %d): got (%d,%d), want (%d,%d)",
				i, a, b, b-a+1, mn[i], mx[i], wantLo, wantHi)
		}
	}
	if mn[len(lo)] != 0x5a || mx[len(lo)] != 0xa5 {
		t.Fatal("MinMax8Spans wrote past end")
	}
	MinMax8Spans(nil, lo, hi, mn, mx)
	MinMax8Spans(s, nil, hi, mn, mx)
}

// TRLC-LINKS: REQ-DSO-017
func BenchmarkMinMax8Spans(b *testing.B) {
	const n = 20000
	const cols = 800
	s := make([]uint8, n)
	for i := range s {
		s[i] = uint8(i * 37)
	}
	lo, hi := make([]int32, cols), make([]int32, cols)
	for x := range cols {
		lo[x] = int32(x * n / cols)
		hi[x] = int32((x+1)*n/cols - 1)
	}
	mn, mx := make([]uint8, cols), make([]uint8, cols)
	for b.Loop() {
		MinMax8Spans(s, lo, hi, mn, mx)
	}
}
