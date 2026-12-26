// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"

	"github.com/labeth/open-dso-core/sample"
)

// pairsPart is the part of the swing (one in pairsPart) a bucket may span and
// still stand for the signal in it, and of the buckets that may span more.
const pairsPart = 8

// PairsResolve reports that an envelope's (min, max) pairs follow the signal, so
// that its values can be reckoned with one by one: no wider than an eighth of the
// swing but for the odd edge, and no pulse inside a bucket. Of any other the lowest
// of one channel would meet the lowest of the other, which they need not have at
// one time: the difference of two sines in antiphase was drawn as 0 V. A swing
// under the noise is as good as flat.
// TRLC-LINKS: REQ-DSO-021
func PairsResolve(env []uint8) bool {
	n := len(env) / 2
	if n == 0 {
		return false
	}
	q := scanEnvelope(env)
	if !q.resolvable() {
		return true
	}
	swing, wide := q.hi-q.lo, 0
	// the last two buckets that did not span the middle half, for a pulse of a
	// bucket or two between levels alike
	level, spanning := uint8(bucketBetween), 0
	for i := range n {
		a, b := int(env[2*i]), int(env[2*i+1])
		lo, hi := min(a, b), max(a, b)
		if (hi-lo)*pairsPart > swing {
			wide++
		}
		k := uint8(bucketBetween)
		switch {
		case lo <= q.q1 && hi >= q.q3:
			spanning++
			continue
		case hi <= q.q1:
			k = bucketLow
		case lo >= q.q3:
			k = bucketHigh
		}
		if spanning > 0 && spanning <= 2 && k != bucketBetween && k == level {
			return false
		}
		level, spanning = k, 0
	}
	return wide*pairsPart <= n
}

// Resolves reports that the values of f's channels chs, all of them there, can
// be reckoned with sample by sample: they are samples, or a live picture's pairs
// that follow the signal (PairsResolve).
// TRLC-LINKS: REQ-DSO-021
func Resolves(f *sample.Frame, chs ...int) bool {
	if f == nil || f.Flags.Has(sample.Envelope) {
		return false
	}
	if f.Content != sample.PeakPairs {
		return true
	}
	for _, ch := range chs {
		if t := f.Codes8(ch); !PairsResolve(t[:min(len(t), f.Len())]) {
			return false
		}
	}
	return true
}

// At is what a trace is at one place of its record.
type At int

// What a trace is at a place.
const (
	AtNone  At = iota // past the record's ends, or in a gap of a roll
	AtValue           // the code read there
	AtBand            // a live picture's bucket holds a swing: no one value
)

// CodeAt is the code of channel ch of f at place at (samples from the record's
// first, rounded down), read from sig, its codes as they are shown: the one rule
// of a time cursor on every surface. Of a live picture's bucket it is the middle
// where its two extremes are a noise apart, and none where they are further: which
// of the two the cursor stood on was chance.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-217
func CodeAt(f *sample.Frame, ch int, sig []uint8, at float64) (float64, At) {
	n := min(len(sig), f.Len())
	if !(at >= 0 && at < float64(n)) {
		return 0, AtNone
	}
	i := int(math.Floor(at))
	if held := f.Held(ch); i < len(held) && held[i] {
		return 0, AtNone
	}
	if f.Content != sample.PeakPairs {
		return float64(sig[i]), AtValue
	}
	j := i ^ 1
	if j >= n {
		j = i
	}
	a, b := int(sig[i]), int(sig[j])
	if max(a, b)-min(a, b) >= minAmplCodes {
		return 0, AtBand
	}
	return float64(a+b) / 2, AtValue
}
