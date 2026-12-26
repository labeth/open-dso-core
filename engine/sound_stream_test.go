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
