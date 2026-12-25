// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"math"
	"slices"
)

// What a digital line is told by (sliced.analogue), as shares of its swing
// and of its samples.
const (
	levelNear    = 0.12  // how near a level a sample lies to be on it
	midNear      = 0.06  // and to the third one of a bipolar line
	betweenShare = 0.40  // a line off its levels longer is none (a sine 53 %, a triangle 75 %)
	middleShare  = 0.45  // the middle third of the swing a blurred line may keep to (a clock's ramp a third, noise more)
	edgeTimeS    = 15e-9 // the longest a fast line's edge takes through the front end
	edgeSamples  = 4.1   // and through a decimated record's filter (the scope's captures of 250 kHz clocks at 256 ns a sample)
)

// analogue reports a line that is no digital line of any bus: one that spends
// its time between levels, not on them. A logic line rests low or high (a
// bipolar one in the middle too) and is off them for its edges only; a sine
// is between its extremes half the time, a triangle two thirds. A line whose
// edges, as long as the front end and the record (sampleS a sample) make
// them, fill that much of it may be a fast clock rounded to a sine: it is
// none only when it keeps to its middle, as noise does.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (s *sliced) analogue(sampleS float64) bool {
	if !(sampleS > 0) {
		return false
	}
	core, between := s.offLevels()
	edge := edgeSamples + edgeTimeS/sampleS
	if float64(len(s.edges))*edge > betweenShare*float64(s.n) || float64(s.medianRun()) < 2*edge {
		return between > betweenShare && core > middleShare
	}
	return between > betweenShare
}

// medianRun is the middle one of the line's runs between two edges.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (s *sliced) medianRun() int {
	if len(s.edges) < 2 {
		return s.n
	}
	runs := make([]int, len(s.edges)-1)
	for i := range runs {
		runs[i] = s.edges[i+1].i - s.edges[i].i
	}
	slices.Sort(runs)
	return runs[len(runs)/2]
}

// rounded reports a line off its levels as long as a sine: a clock so fast
// that the front end rounds it, or a sine (analogue cannot tell).
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (s *sliced) rounded() bool {
	_, between := s.offLevels()
	return between > betweenShare
}

// sineBeside reports a clock that may be a sine beside line d: rounded, and d
// not seen, sineEdges times, to move at one place in its cycle as clocked data
// does. A sine near a bus's bit rate keeps step with it for a dozen edges (a
// CAN FD line's arbitration read as SPI), and one near a multiple of it for five
// in six of any number (a Manchester line). A clock that stops, as SPI's does
// around a message, is no sine: it keeps its data's place for the dozen edges of
// a few bytes.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (c *clockInfo) sineBeside(d *sliced) bool {
	if !c.s.rounded() {
		return false
	}
	share, n := phaseLock(c, d)
	if c.pauses() {
		return n < burstEdges || share < 0.8
	}
	return n < sineEdges || share < 0.9
}

// The edges of a line that tell its clock from a sine beside it, and those that
// tell the clock of a burst.
const (
	sineEdges  = 32
	burstEdges = 12
)

// pauses reports a line of one half period that rests for pauseHalves of them
// or longer, before, after or between its edges.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (c *clockInfo) pauses() bool {
	const pauseHalves, steady = 4, 0.8
	if !c.ok || c.uniFrac < steady || len(c.s.edges) == 0 {
		return false
	}
	last, rest := 0, 0
	for _, e := range c.s.edges {
		rest, last = max(rest, e.i-last), e.i
	}
	return float64(max(rest, c.s.n-last)) >= pauseHalves*c.hp
}

// offLevels is the share of the line's samples in the middle third of its
// swing, and the share on none of its levels; 0 and 0 of a line too short or
// too small.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-214
func (s *sliced) offLevels() (core, between float64) {
	if !s.ok || len(s.edges) < 2 || s.n < 64 {
		return 0, 0
	}
	var hist [256]int
	for _, v := range s.codes {
		hist[v]++
	}
	// the levels: near the end of each side of the threshold, however little
	// of the record the line spends there (a Wiegand line's 50 us pulses)
	mid := codeCeil(s.threshold)
	n, low := len(s.codes), 0
	for _, k := range hist[:mid] {
		low += k
	}
	at := func(nth int) float64 {
		for v, k := range hist {
			if nth -= k; nth < 0 {
				return float64(v)
			}
		}
		return 255
	}
	lo, hi := at(low/20), at(n-1-(n-low)/20)
	swing := hi - lo
	if swing < 8 {
		return 0, 0
	}
	third, ends := 0, 0
	for v, k := range hist {
		x := float64(v)
		if x > lo+swing/3 && x < hi-swing/3 {
			third += k
		}
		if x <= lo+levelNear*swing+1 || x >= hi-levelNear*swing-1 {
			ends += k
		}
	}
	// a third level (a bipolar line's rest): a band the line stays in, where
	// one that only passes spends as long in those beside it
	within := func(from, to float64) (sum int) {
		for v := max(0, int(math.Ceil(from))); float64(v) <= to && v < 256; v++ {
			sum += hist[v]
		}
		return sum
	}
	middle, half := 0, max(midNear*swing, 1)
	for c := lo + 0.25*swing; c <= hi-0.25*swing; c++ {
		if in := within(c-half, c+half); in > middle && in > 3*(within(c-2*half, c+2*half)-in) {
			middle = in
		}
	}
	return float64(third) / float64(n), 1 - float64(ends+middle)/float64(n)
}
