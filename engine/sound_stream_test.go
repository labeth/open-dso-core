// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"slices"
	"testing"
	"time"
)

// Mark words are 32-bit counts: they extend to the stream's ordinal near
// the words drained, before and after a wrap.
// TRLC-LINKS: REQ-DSO-272
func TestUnwrapWord(t *testing.T) {
	cases := []struct {
		w    uint32
		ref  uint64
		want uint64
	}{{100, 90, 100}, {100, 5000, 100}, {0xfffffff0, 1<<32 + 10, 0xfffffff0}, {5, 1<<32 - 3, 1<<32 + 5}, {7, 3<<32 + 2, 3<<32 + 7}}
	for _, c := range cases {
		if got := UnwrapWord(c.w, c.ref); got != c.want {
			t.Errorf("unwrap(%#x, %#x) = %#x, want %#x", c.w, c.ref, got, c.want)
		}
	}
}

// A reader that keeps up with the stream is told of a loss that falls between
// two of its reads: the gap at the sample its next read opens with.
// TRLC-LINKS: REQ-DSO-265
func TestALossBetweenTwoReadsIsTold(t *testing.T) {
	r := NewSoundRing(10)
	push := func(gap bool) {
		q := make([]uint16, 100)
		r.PushQ(q, q, SoundScale{}, gap, time.Unix(0, 0))
	}
	push(false)
	a := r.Read(0, 1000, nil, nil, 1)
	push(true)
	b := r.Read(a.First+uint64(a.N), 1000, nil, nil, 1)
	if len(a.Gaps) != 0 || b.First != 100 || !slices.Equal(b.Gaps, []uint64{100}) {
		t.Errorf("the reads tell gaps at %v and, from %d on, at %v, want none and 100", a.Gaps, b.First, b.Gaps)
	}
	push(false)
	if c := r.Read(b.First+uint64(b.N), 1000, nil, nil, 1); len(c.Gaps) != 0 {
		t.Errorf("a gap at %v in a read after it", c.Gaps)
	}
}

// A stream that runs past its word counter's wrap twice, marked once: the mark is
// found by the look after it and by none later, whatever its word looks near to.
// TRLC-LINKS: REQ-DSO-272
func TestWordMarkAcrossTheWrap(t *testing.T) {
	const step = 1 << 28 // words between two looks
	for _, start := range []uint64{0, 1<<31 - 5, 1<<32 - 5, 3<<32 + 7} {
		var m WordMark
		if at, n := m.Look(1, uint32(start), start); n != 1 || at != start {
			t.Fatalf("the mark at %#x: %d at %#x", start, n, at)
		}
		for end := start; end < start+1<<33+2*step; end += step {
			if at, n := m.Look(1, uint32(start), end); n != 0 {
				t.Fatalf("the mark at %#x is found again at %#x with the stream at %#x", start, at, end)
			}
		}
		end := start + 1<<33
		if at, n := m.Look(3, uint32(end-2), end); n != 2 || at != end-2 {
			t.Errorf("two new marks at %#x: %d at %#x", end-2, n, at)
		}
		m.Unwatched()
		if _, n := m.Look(9, uint32(end), end+1<<32); n != 0 {
			t.Error("a mark made while nobody looked was taken for a new one")
		}
		if at, n := m.Look(10, uint32(end+9), end+1<<32); n != 1 || at != end+1<<32+9 {
			t.Errorf("the mark after it: %d at %#x", n, at)
		}
	}
	m := WordMark{seen: 65535}
	if _, n := m.Look(1, 7, 7); n != 2 {
		t.Errorf("%d marks across the count's wrap, want 2", n)
	}
}
