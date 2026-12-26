// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// The mean and the RMS of a live envelope frame. Its (min, max) pairs hold
// neither: flat noise of 0.49 codes read 1.05 as the deviation of its extremes,
// a narrow pulse's mean was its middle. The engine reads a few raw stretches of
// the same record now and then (sample.Stretch) and states their moments in the
// trace (sample.Moments); every surface takes its mean, RMS and AC RMS from
// those, through OfEnvelope alone.
//
// Stretches of a long record do not hold what the screen does: of a slow square
// they would give the share of the time they happened to fall on. So the
// envelope tells what it can, the middle of every bucket, and the samples only
// what it cannot: how far the mean and the mean square of a bucket lie from
// those of its middle. That is averaged over the buckets read, each kind of
// bucket for itself (momentClass: how much of the swing it spans, and on which
// side of its middle it lies), and weighed by how many of the kind the envelope
// has.

const (
	momentClasses = 8
	// momentSure is the buckets of a class read from which their own spread
	// says how sure their mean is; of fewer the share of their height does
	// that the buckets of every class were off by.
	momentSure = 4
	// momentPart is the samples of a bucket that stand for all of it, of a
	// bucket longer than a stretch.
	momentPart = 2048
)

// momentClass sums the buckets of one kind, in Q8.8 codes from the reference:
// all of the envelope's, and those read as samples.
type momentClass struct {
	n             int64
	mid2, height  int64  // twice the middles, the heights
	mid2sq, highq uint64 // and their squares

	read           int64
	mean, meansq   float64 // a bucket's mean less its middle's
	power, powersq float64 // its mean square less its middle's
}

// EnvelopeMoments estimates the moments of the record an envelope reduces: Begin
// with the envelope, Add each stretch of samples read, then Moments. Its zero
// value is ready; it holds no storage of its own.
type EnvelopeMoments struct {
	env     *sample.Trace
	per     float64 // samples a bucket
	buckets int
	lo, hi  int
	ref     int // what the sums are taken from: near the mean, for their sake
	class   [momentClasses]momentClass
}

// q88 is sample i of t on the 8-bit view in Q8.8: its precision word where it
// has them.
// TRLC-LINKS: REQ-DSO-017
func q88(t *sample.Trace, i int) int {
	if len(t.Precision) >= t.Valid {
		return int(t.Precision[i])
	}
	if t.Format.Storage == sample.U16 {
		return int(t.Format.Q88(uint32(t.Codes16[i])))
	}
	return int(t.Codes8[i]) << 8
}

// whole reports that t holds the samples it says.
// TRLC-LINKS: REQ-DSO-017
func whole(t *sample.Trace) bool {
	if t.Format.Storage == sample.U16 {
		return len(t.Codes16) >= t.Valid
	}
	return len(t.Codes8) >= t.Valid
}

// Begin starts the estimate for envelope env, a (min, max) pair every per
// samples; false when that is no envelope.
// TRLC-LINKS: REQ-DSO-017
func (e *EnvelopeMoments) Begin(env *sample.Trace, per float64) bool {
	*e = EnvelopeMoments{env: env, per: per, buckets: env.Valid / 2}
	if e.buckets == 0 || !(per >= 1) || !whole(env) {
		return false
	}
	e.lo = q88(env, 0)
	e.hi = e.lo
	sum := int64(0)
	for i := range 2 * e.buckets {
		v := q88(env, i)
		e.lo, e.hi = min(e.lo, v), max(e.hi, v)
		sum += int64(v)
	}
	e.ref = int(sum / int64(2*e.buckets))
	for j := range e.buckets {
		a, b := q88(env, 2*j), q88(env, 2*j+1)
		c := &e.class[e.classOf(a, b)]
		m, h := int64(a+b-2*e.ref), int64(max(a, b)-min(a, b))
		c.n++
		c.mid2 += m
		c.height += h
		c.mid2sq += uint64(m * m) //nolint:gosec // a square
		c.highq += uint64(h * h)  //nolint:gosec // a square
	}
	return true
}

// classOf is the kind of a bucket of extremes a and b.
// TRLC-LINKS: REQ-DSO-017
func (e *EnvelopeMoments) classOf(a, b int) int {
	swing, height := e.hi-e.lo, max(a, b)-min(a, b)
	k := 0
	switch {
	case height*16 <= swing:
	case height*4 <= swing:
		k = 1
	case height*8 <= swing*5:
		k = 2
	default:
		k = 3
	}
	if a+b > e.lo+e.hi {
		k += momentClasses / 2
	}
	return k
}

// Add takes a stretch of the record's samples, t, whose first is the first'th
// from the envelope's start; guard samples at either end are not used
// (sample.Conditioning.Guard).
// TRLC-LINKS: REQ-DSO-017
func (e *EnvelopeMoments) Add(t *sample.Trace, first, guard int) {
	if !whole(t) {
		return
	}
	from, to := guard, t.Valid-guard
	at := func(j int) int { return int(math.Round(float64(j)*e.per)) - first }
	for j := max(int(float64(first+from)/e.per), 0); j < e.buckets; j++ {
		a, end := at(j), at(j+1)
		if a >= to {
			return
		}
		lo, hi := max(a, from), min(end, to)
		if hi <= lo || hi-lo < end-a && hi-lo < momentPart {
			continue // cut by the stretch's end
		}
		p, q := q88(e.env, 2*j), q88(e.env, 2*j+1)
		c := &e.class[e.classOf(p, q)]
		n := float64(hi - lo)
		s, sq := momentSums(t, lo, hi, e.ref)
		mean, mid := float64(s)/n, float64(p+q-2*e.ref)/2
		d, z := mean-mid, float64(sq)/n-mid*mid
		c.read++
		c.mean += d
		c.meansq += d * d
		c.power += z
		c.powersq += z * z
	}
}

// most is how far a bucket's mean and mean square lie from its middle's, at the
// most and on average.
// TRLC-LINKS: REQ-DSO-017
func (c *momentClass) most() (mean, power float64) {
	n := float64(c.n)
	mean = float64(c.height) / 2 / n
	return mean, 2*float64(c.highq)/4/n/3 + math.Abs(float64(c.mid2))/n*mean
}

// like is what class k, of which no bucket was read, lies off its middle, and the
// variance within its buckets, as the read class of the nearest height says; none
// is like it when all are of less than half its height or more than twice.
// TRLC-LINKS: REQ-DSO-017
func (e *EnvelopeMoments) like(k int) (off, within float64, ok bool) {
	tall := func(c *momentClass) float64 { return float64(c.height) / float64(max(c.n, 1)) }
	h, best := tall(&e.class[k]), 2.01
	for i := range e.class {
		c := &e.class[i]
		if g := tall(c); c.read > 0 && g > 0 && h > 0 {
			by, far := h/g, max(h/g, g/h)
			if far > best || far == best && i/(momentClasses/2) != k/(momentClasses/2) {
				continue
			}
			best, ok = far, true
			d, mid := c.mean/float64(c.read), float64(c.mid2)/2/float64(c.n)
			within = max(c.power/float64(c.read)-2*mid*d-d*d, 0) * by * by
			if off = d * by; i/(momentClasses/2) != k/(momentClasses/2) {
				off = -off // on the other side of the middle: its mirror image
			}
		}
	}
	return off, within, ok
}

// parts are the shares of most, squared, that the buckets read were off by.
// TRLC-LINKS: REQ-DSO-017
func (e *EnvelopeMoments) parts() (mean, power float64) {
	var d, dMost, z, zMost float64
	for k := range e.class {
		if c := &e.class[k]; c.read > 0 {
			m, p := c.most()
			d, dMost = d+c.meansq, dMost+float64(c.read)*m*m
			z, zMost = z+c.powersq, zMost+float64(c.read)*p*p
		}
	}
	mean, power = 1, 1
	if dMost > 0 {
		mean = min(d/dMost, 1)
	}
	if zMost > 0 {
		power = min(z/zMost, 1)
	}
	return mean, power
}

// Moments is the estimate; its Read and Averaged are the caller's.
// TRLC-LINKS: REQ-DSO-017
func (e *EnvelopeMoments) Moments() sample.Moments {
	var mean, power float64         // from the reference
	var meanVar, powerVar float64   // the errors of what was read, squared
	var meanMost, powerMost float64 // the most that what was not read is off
	meanPart, powerPart := e.parts()
	for k := range e.class {
		c := &e.class[k]
		if c.n == 0 {
			continue
		}
		n, share := float64(c.n), float64(c.n)/float64(e.buckets)
		half2 := float64(c.highq) / 4 / n
		mid, mid2 := float64(c.mid2)/2/n, float64(c.mid2sq)/4/n
		offMean, offPower := c.most()
		if d, in, ok := e.like(k); c.read == 0 && ok {
			mean += share * (mid + d)
			power += share * (mid2 + in + 2*mid*d + d*d)
			meanVar += share * share * meanPart * offMean * offMean
			powerVar += share * share * powerPart * offPower * offPower
			continue
		}
		if c.read == 0 { // an even rise from one extreme to the other
			mean += share * mid
			power += share * (mid2 + half2/3)
			meanMost += share * offMean
			powerMost += share * offPower
			continue
		}
		r := float64(c.read)
		d, z := c.mean/r, c.power/r
		mean += share * (mid + d)
		power += share * (mid2 + z)
		left := max(1-r/n, 0) / r
		errMean, errPower := meanPart*offMean*offMean*left, powerPart*offPower*offPower*left
		if c.read >= momentSure {
			errMean = max(c.meansq/r-d*d, 0) * r / (r - 1) * left
			errPower = max(c.powersq/r-z*z, 0) * r / (r - 1) * left
		}
		meanVar += share * share * errMean
		powerVar += share * share * errPower
	}
	const code, code2 = 256, 256 * 256
	return sample.Moments{
		Mean: (float64(e.ref) + mean) / code, Var: max(power-mean*mean, 0) / code2,
		MeanErr: (math.Sqrt(meanVar) + meanMost) / code, VarErr: (math.Sqrt(powerVar) + powerMost) / code2,
	}
}

// SampleMoments are the moments of all of t's samples but guard at either end:
// of a record read whole.
// TRLC-LINKS: REQ-DSO-017
func SampleMoments(t *sample.Trace, guard int) (sample.Moments, bool) {
	n := t.Valid - 2*guard
	if n <= 0 || !whole(t) {
		return sample.Moments{}, false
	}
	ref := q88(t, guard)
	s, sq := momentSums(t, guard, guard+n, ref)
	mean := float64(s) / float64(n)
	return sample.Moments{
		Mean: (float64(ref) + mean) / 256, Var: max(float64(sq)/float64(n)-mean*mean, 0) / (256 * 256),
	}, true
}

// momentSums are the sum and the sum of squares of samples [lo, hi) of t less
// ref, in Q8.8 codes. A difference fits 17 bits and its square 32: one multiply
// a sample on a 32-bit core, as in moments16.
// TRLC-LINKS: REQ-DSO-017
func momentSums(t *sample.Trace, lo, hi, ref int) (sum int64, sq uint64) {
	add := func(v int) {
		d := v - ref
		sum += int64(d)
		u := uint32(max(d, -d)) //nolint:gosec // both are 16-bit words: under 2^16
		sq += uint64(u * u)
	}
	switch {
	case len(t.Precision) >= t.Valid:
		for _, v := range t.Precision[lo:hi] {
			d := int(v) - ref
			sum += int64(d)
			u := uint32(max(d, -d)) //nolint:gosec // as above
			sq += uint64(u * u)
		}
	case t.Format.Storage == sample.U16:
		for _, v := range t.Codes16[lo:hi] {
			add(int(t.Format.Q88(uint32(v))))
		}
	default:
		for _, v := range t.Codes8[lo:hi] {
			add(int(v) << 8)
		}
	}
	return sum, sq
}

// pairMoments are the moments as far as peak pairs alone tell them (a roll, a
// peak-detect record, an average): the middles, and within a bucket an even rise
// from one extreme to the other. That holds where the signal crosses many
// buckets, and the errors say where it does not: a mean is unsure by what of a
// bucket's height the step to its neighbours does not account for, a variance by
// half of what the heights add to it, too.
// TRLC-LINKS: REQ-DSO-017
func pairMoments(env []uint8) sample.Moments {
	n := len(env) / 2
	if n == 0 {
		return sample.Moments{}
	}
	// Sums over a block of pairs fit 32 bits: a multiply a term on a 32-bit core.
	const block = 1024
	var sum, sumsq, high2, over, over2 int64 // of twice the middles, of the heights, of four times the rest
	last := int(env[0]) + int(env[1])
	at := last // twice the middle of the pair at j, last of the one before
	for from := 0; from < n; from += block {
		to := min(from+block, n)
		var s int32
		var sq, h2, o, o2 uint32
		for j := from; j < to; j++ {
			next := at
			if j+1 < n {
				next = int(env[2*j+2]) + int(env[2*j+3])
			}
			h := int(env[2*j]) - int(env[2*j+1])
			h = max(h, -h)
			step := next - last
			m, u := at-2*sample.Mid8, max(4*h-max(step, -step), 0) // u of a half height, in eighths
			s += int32(m)                                          //nolint:gosec // G115: within +-256
			sq += uint32(m * m)                                    //nolint:gosec // G115: at most 2^16
			h2 += uint32(h * h)                                    //nolint:gosec // G115: at most 2^16
			o += uint32(u)                                         //nolint:gosec // G115: at most 1020
			o2 += uint32(u * u)                                    //nolint:gosec // G115: at most 2^20
			last, at = at, next
		}
		sum, sumsq, high2 = sum+int64(s), sumsq+int64(sq), high2+int64(h2)
		over, over2 = over+int64(o), over2+int64(o2)
	}
	of := 1 / float64(n)
	mean, half2 := float64(sum)*of/2, float64(high2)*of/4
	return sample.Moments{
		Mean: sample.Mid8 + mean, Var: max(float64(sumsq)*of/4-mean*mean, 0) + half2/3,
		MeanErr: float64(over) * of / 8 / math.Sqrt(3), VarErr: half2/2 + float64(over2)*of/64*2/3,
	}
}

// How sure a mean or an RMS has to be to be shown, by its standard error: the
// share of the swing (a mean) or of itself (an RMS), or the codes, whichever is
// more.
const (
	momentShare     = .07 // the estimate's error is on the safe side: such readings are within 3 %
	pairShare       = .05 // of extremes alone
	meanShare       = .04
	momentCodes     = .1
	meanCodes       = .5
	meanCodesOfPair = 2 // of extremes alone: under a tenth of a division
)

// OfEnvelope is r, measured on the peak pairs env of frame f's channel ch, with
// what the frame's detail windows and moments tell beside them: the one place
// for every surface. Timing and the edge's shape are WithEnvelopeTiming's and
// WithEdgeDetail's. The mean, RMS and AC RMS are of the samples read of the
// record (Trace.Moments), else of the pairs as far as they tell them; what
// neither does is Unknown. env is as it was read, or coupled as displayed; offV is
// 0 under a coupling. A grounded channel (dsp.CoupleGND) is r: 0 V, no timing.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-021, REQ-DSO-311
func (r *Result) OfEnvelope(f *sample.Frame, ch int, env []uint8, voltsPerCode, offV, sampleS float64, coupling int) *Result {
	if coupling == dsp.CoupleGND {
		return r.WithoutTiming()
	}
	c := r.WithEnvelopeTiming(env, voltsPerCode, offV, sampleS).WithEdgeDetail(voltsPerCode, offV, EdgeWindows(f, ch)...)
	if c == nil || voltsPerCode == 0 {
		return c
	}
	c.Dense = c.EnvAliased
	var m sample.Moments
	for i := range f.Traces {
		if f.Traces[i].Ch == ch {
			m = f.Traces[i].Moments
		}
	}
	if m.Read == 0 && c.WindowMean { // no samples but the edge windows', which hold whole periods
		if coupling == dsp.CoupleAC { // as they were read
			c.Vmean, c.Vrms = 0, c.VrmsAC
		}
		return c
	}
	vpc := math.Abs(voltsPerCode)
	least, share, spread := meanCodes, momentShare, m
	if m.Read == 0 || m.Averaged {
		share, spread = pairShare, pairMoments(env)
	}
	if m.Read == 0 {
		m, least = spread, meanCodesOfPair
	}
	mean, meanErr := (m.Mean-sample.Mid8)*voltsPerCode-offV, m.MeanErr*vpc
	if coupling == dsp.CoupleAC {
		mean, meanErr = 0, 0
	}
	ac := math.Sqrt(spread.Var)
	acErr := math.Sqrt(spread.VarErr) // of no variance at all
	if ac > 0 {
		acErr = min(acErr, spread.VarErr/(2*ac))
	}
	ac, acErr = ac*vpc, acErr*vpc
	rms := math.Hypot(mean, ac)
	rmsErr := acErr
	if rms > 0 {
		rmsErr = (math.Abs(mean)*meanErr + ac*acErr) / rms
	}
	c.Vmean, c.VrmsAC, c.Vrms = mean, ac, rms
	c.settle(vpc / codeParts)
	c.MeanUnknown = meanErr > max(least*vpc, meanShare*c.Vpp)
	c.ACUnknown = acErr > max(momentCodes*vpc, share*ac)
	c.RMSUnknown = rmsErr > max(momentCodes*vpc, share*rms)
	c.WindowMean = m.Read != 0
	c.EnvAliased = c.EnvAliased && c.MeanUnknown && c.ACUnknown && c.RMSUnknown
	return c
}
