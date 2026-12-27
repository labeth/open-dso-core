// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"time"

	"github.com/labeth/open-dso-core/sample"
)

// OppositeEdgeBucket is the first bucket after the trigger's (trig) where the
// trigger channel's envelope - unordered (min, max) pairs - comes back from
// the level the trigger edge went to: the next edge the other way. -1 when the
// window has none.
// TRLC-LINKS: REQ-DSO-021
func OppositeEdgeBucket(pairs []uint8, trig int, rising bool) int {
	n := len(pairs) / 2
	if trig < 0 || trig >= n {
		return -1
	}
	lo, hi := 255, 0
	for _, v := range pairs {
		lo, hi = min(lo, int(v)), max(hi, int(v))
	}
	if hi-lo < 16 {
		return -1
	}
	q1, q3 := lo+(hi-lo)/4, hi-(hi-lo)/4
	at := func(i int) (int, int) {
		a, b := int(pairs[2*i]), int(pairs[2*i+1])
		return min(a, b), max(a, b)
	}
	i := trig + 1
	for ; i < n; i++ { // past the trigger edge: a bucket wholly at its new level
		mn, mx := at(i)
		if rising && mn >= q3 || !rising && mx <= q1 {
			break
		}
	}
	for ; i < n; i++ {
		mn, mx := at(i)
		if rising && mn <= q1 || !rising && mx >= q3 {
			return i
		}
	}
	return -1
}

// NearestEdgeBucket is the edge of the envelope - unordered (min, max)
// pairs - nearest bucket trig, either way: a bucket spanning both levels, or
// the first one past the middle of a step between neighbours or of a slope
// over several (a sine's); rising says which way the line goes there. A serial, pulse or video trigger points at no
// edge of the trigger's own direction (a UART match ends in its stop bit), so
// the edge windows go to the nearest edges instead. -1 when there is none.
// TRLC-LINKS: REQ-DSO-021
func NearestEdgeBucket(pairs []uint8, trig int) (int, bool) {
	n := len(pairs) / 2
	if trig < 0 || trig >= n {
		return -1, false
	}
	lo, hi := 255, 0
	for _, v := range pairs {
		lo, hi = min(lo, int(v)), max(hi, int(v))
	}
	if hi-lo < 16 {
		return -1, false
	}
	q1, q3 := lo+(hi-lo)/4, hi-(hi-lo)/4
	level := func(i int) int { // +1 high, -1 low, 0 an edge inside
		a, b := int(pairs[2*i]), int(pairs[2*i+1])
		switch mn, mx := min(a, b), max(a, b); {
		case mn >= q3:
			return 1
		case mx <= q1:
			return -1
		case mn <= q1 && mx >= q3:
			return 0
		}
		return 2 // between the levels: no decision
	}
	side := func(i int) int { // +1 past the middle, -1 below
		if int(pairs[2*i])+int(pairs[2*i+1]) >= lo+hi {
			return 1
		}
		return -1
	}
	// the level a bucket is reached from and left to, 0 for none: one pass
	// each way, for a search from every bucket is quadratic on an envelope
	// that spans both levels all along
	from, to := make([]int8, n), make([]int8, n)
	for i := 1; i < n; i++ {
		if from[i] = from[i-1]; level(i-1) == 1 || level(i-1) == -1 {
			from[i] = int8(level(i - 1)) //nolint:gosec // G115: 1 or -1
		}
	}
	for i := n - 2; i >= 0; i-- {
		if to[i] = to[i+1]; level(i+1) == 1 || level(i+1) == -1 {
			to[i] = int8(level(i + 1)) //nolint:gosec // G115: 1 or -1
		}
	}
	edgeAt := func(i int) (bool, bool) {
		l := level(i)
		if l == 0 {
			before, after := from[i], to[i]
			return before != after && (before == 1 || before == -1) && (after == 1 || after == -1), after == 1
		}
		if i == 0 || level(i-1) == 0 {
			return false, false // the bucket before spans the edge
		}
		if l == 2 {
			l = int(to[i])
		}
		return l != 0 && int(from[i]) == -l && side(i-1) != l && side(i) == l, l == 1
	}
	for d := range n {
		for _, i := range []int{trig - d, trig + d} {
			if i >= 0 && i < n {
				if ok, rising := edgeAt(i); ok {
					return i, rising
				}
			}
		}
	}
	return -1, false
}

// EdgeRead numbers the read frame f's edge windows, or with none the moments
// of its samples, come from (0: neither): they are carried to the frames
// between reads.
// TRLC-LINKS: REQ-DSO-021
func EdgeRead(f *sample.Frame) uint64 {
	for _, r := range [2]sample.Role{sample.Edge, sample.EdgeOpp} {
		if d := f.Detail(r); d != nil {
			return d.Read
		}
	}
	for i := range f.Traces {
		if n := f.Traces[i].Moments.Read; n != 0 {
			return n
		}
	}
	return 0
}

// EdgeDetailEvery is how often the edge windows are read, and the moments'
// stretches at the most: the edge windows' two reads cost a live frame about
// 25 ms, which on every frame took the rate from 28 to 16 a second; the
// measurements they serve repaint four times a second.
const EdgeDetailEvery = 500 * time.Millisecond
