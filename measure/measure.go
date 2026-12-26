// Package measure computes oscilloscope auto-measurements over a raw 8-bit
// sample record. It is shared by the web frame path and the on-device LCD so
// both surfaces report identical numbers from one implementation.
//
// The vertical set (Vpp/Vmax/Vmin/Vmean/Vrms/Vtop/Vbase/Vampl and over/preshoot)
// is span/level based; the timing set (Freq/Period/Duty/rise/fall/±width) is
// derived from interpolated threshold crossings so it is accurate to a fraction
// of a sample. Timing is reported only when the record has a real, resolvable
// edge (a minimum amplitude and at least one full cycle).
// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE
package measure

import (
	"math"
	"unsafe"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// Result is the full auto-measurement set: volts, seconds and Hz. HasTiming is
// false when the record has no resolvable edge (flat/DC or sub-noise), in which
// case the timing fields are zero and callers should show them as "—".
// TRLC-LINKS: REQ-DSO-017
type Result struct {
	Vpp    float64 `json:"vpp"`
	Vmax   float64 `json:"vmax"`
	Vmin   float64 `json:"vmin"`
	Vmean  float64 `json:"vmean"`
	Vrms   float64 `json:"vrms"`    // true RMS, DC included (SCPI RMS)
	VrmsAC float64 `json:"vrms_ac"` // RMS about the mean (standard deviation)
	Vtop   float64 `json:"vtop"`
	Vbase  float64 `json:"vbase"`
	Vampl  float64 `json:"vampl"` // top − base (settled amplitude)

	Overshoot float64 `json:"overshoot"` // percent of amplitude above top
	Preshoot  float64 `json:"preshoot"`  // percent of amplitude below base

	Freq      float64 `json:"freq"`
	Period    float64 `json:"period"`
	Duty      float64 `json:"duty"` // percent high
	RiseS     float64 `json:"rise_s"`
	FallS     float64 `json:"fall_s"`
	PosWidthS float64 `json:"pos_width_s"`
	NegWidthS float64 `json:"neg_width_s"`

	// RiseCoarse and FallCoarse mark a time of an edge that too few samples lie
	// on (EdgeResolved): the figure is about the sample interval, whatever the
	// edge's own time is below that. RiseLimS and FallLimS are then what the
	// edge took less than, the sample intervals it lies in.
	RiseCoarse bool    `json:"-"`
	FallCoarse bool    `json:"-"`
	RiseLimS   float64 `json:"rise_lim_s,omitempty"`
	FallLimS   float64 `json:"fall_lim_s,omitempty"`

	// ClipLow and ClipHigh say that the record stands at the converter's low
	// or high end (WithClip): the signal went on past it, by how much is not
	// in the record (BoundOf).
	ClipLow  bool `json:"clip_low,omitempty"`
	ClipHigh bool `json:"clip_high,omitempty"`
	// PeakLow and PeakHigh: some samples stand at the converter's very end, too
	// few to move a mean or a level (WithPeaks): the extreme is a bound.
	PeakLow  bool `json:"-"`
	PeakHigh bool `json:"-"`
	// AboutMean: the levels lie about the record's own mean (AC coupling), which a
	// clipped record has wrong.
	AboutMean bool `json:"-"`

	HasTiming bool `json:"has_timing"`
	// EnvTiming marks timing measured on a peak-detect envelope: period,
	// frequency, duty and widths hold to a bucket, but edge shape (rise, fall,
	// over/preshoot) is unknown and reads 0 - unless EdgeShape.
	EnvTiming bool `json:"env_timing"`
	// EdgeShape marks rise, fall and over/preshoot taken from full-rate
	// windows around an envelope frame's edges (WithEdgeDetail).
	EdgeShape bool `json:"edge_shape"`
	// EnvAliased marks an envelope whose buckets mostly span the swing: the
	// signal is faster than a bucket, and the envelope's (min, max) pairs give
	// no mean or RMS (a pulse train's mean read its midpoint, 1.63 V for
	// 0.60 V) - Vmean, Vrms and AC rms are unknown unless the edge windows,
	// which then hold several periods, gave them.
	EnvAliased bool `json:"env_aliased"`
	// WindowTiming and WindowMean mark the timing (frequency, period, duty,
	// widths) taken from the edge windows, of a signal the envelope does not
	// resolve (WithEdgeDetail), and the mean and RMS taken from samples of
	// the record (OfEnvelope). Like the edge shape, they are carried to the
	// frames between window reads.
	WindowTiming bool `json:"window_timing,omitempty"`
	WindowMean   bool `json:"window_mean,omitempty"`

	// MeanUnknown, RMSUnknown and ACUnknown mark a mean, an RMS and an AC RMS
	// that an envelope frame does not tell (OfEnvelope): Unknown.
	MeanUnknown bool `json:"mean_unknown,omitempty"`
	RMSUnknown  bool `json:"rms_unknown,omitempty"`
	ACUnknown   bool `json:"ac_unknown,omitempty"`
	// ShootUnknown: the signal has no settled top or base (a triangle, a
	// ramp, a sine; top and base are its extremes), or its edge was seen in
	// the envelope alone: an overshoot or preshoot is not defined.
	ShootUnknown bool `json:"shoot_unknown,omitempty"`
	// Gaps: the record has gaps (a roll of chunks), and no stretch between them
	// holds a whole period of what swings in it (OfFrame).
	Gaps bool `json:"gaps,omitempty"`
	// PairsFollow: a live picture's pairs follow the signal (PairsResolve), so
	// that a math trace or an X-Y figure can be drawn from them.
	PairsFollow bool `json:"pairs_follow,omitempty"`
	// Said tells of each figure that is not exact or not
	// there (View.Said): the page shows it so and decides nothing itself. A pointer,
	// for Results are compared.
	Said *[]Saying `json:"said,omitempty"`
	// Dense: the envelope's buckets mostly span the swing, whatever the
	// samples told of its mean since (EnvAliased).
	Dense bool `json:"-"`
}

// EdgeWindow is one channel's samples around an edge of an envelope frame's
// record, at the record's rate.
type EdgeWindow struct {
	Sig     []uint8
	Q       []uint16 // calibrated Q8.8, or nil
	SampleS float64
	// Shape: the window samples the full rate, so its edges are the signal's;
	// a decimated record's are its filter's step response, which serves the
	// mean and RMS but no rise, fall or over/preshoot.
	Shape bool
}

// WithEdgeDetail takes rise, fall, overshoot and preshoot from full-rate
// windows around an envelope frame's edges - the envelope's (min, max)
// buckets hold no edge shape - and keeps every other figure. A window without
// a clean edge of the channel, or with a part of one longer than itself, adds
// nothing. A signal faster than the
// envelope's buckets resolve has no timing there, and an aliased mean; a
// window holding whole periods gives both.
// TRLC-LINKS: REQ-DSO-021
func (r *Result) WithEdgeDetail(voltsPerCode, offV float64, windows ...EdgeWindow) *Result {
	if r == nil || len(windows) == 0 {
		return r
	}
	c := *r
	var sum, sq float64 // an aliased envelope's mean and RMS from the windows
	var count int
	var period, pos, neg avg // timing the envelope does not resolve
	settles := false
	for _, w := range windows {
		if len(w.Sig) == 0 || !(w.SampleS > 0) {
			continue
		}
		t := ComputeAcquisition(w.Sig, w.Q, voltsPerCode, offV, w.SampleS, 0)
		if t != nil && r.EnvAliased {
			sum += t.Vmean
			sq += t.Vrms * t.Vrms
			count++
		}
		if t != nil && !r.HasTiming && t.HasTiming && r.wholeEdge(t) { // a ripple's period is not the signal's
			period.add(t.Period)
			pos.add(t.PosWidthS)
			neg.add(t.NegWidthS)
		}
		if t == nil || !w.Shape || !(t.RiseS > 0 || t.FallS > 0) || !r.wholeEdge(t) {
			continue
		}
		if c.RiseS == 0 && t.RiseS > 0 {
			c.RiseS, c.RiseCoarse, c.RiseLimS = t.RiseS, t.RiseCoarse, t.RiseLimS
		}
		if c.FallS == 0 && t.FallS > 0 {
			c.FallS, c.FallCoarse, c.FallLimS = t.FallS, t.FallCoarse, t.FallLimS
		}
		c.EdgeShape = true
		if !t.ShootUnknown {
			c.Overshoot, c.Preshoot, settles = max(c.Overshoot, t.Overshoot), max(c.Preshoot, t.Preshoot), true
		}
	}
	c.ShootUnknown = c.EdgeShape && !settles
	if count > 0 {
		// Faster than a bucket, the windows hold several periods each.
		c.Vmean = sum / float64(count)
		c.Vrms = math.Sqrt(sq / float64(count))
		c.VrmsAC = math.Sqrt(math.Max(0, c.Vrms*c.Vrms-c.Vmean*c.Vmean))
		c.settle(voltsPerCode / codeParts)
		c.EnvAliased, c.WindowMean = false, true
	}
	if p := period.mean(); p > 0 {
		c.Period, c.Freq = p, 1/p
		c.PosWidthS, c.NegWidthS = pos.mean(), neg.mean()
		c.Duty = c.PosWidthS / p * 100
		c.HasTiming, c.EnvTiming, c.WindowTiming = true, false, true
	}
	return &c
}

// wholeEdge reports that a window measured as t holds an edge of the signal
// measured as r from end to end: a triangle's side of a millisecond lasted 80 %
// of whatever window was read of it.
// TRLC-LINKS: REQ-DSO-021
func (r *Result) wholeEdge(t *Result) bool {
	if t.ShootUnknown { // its levels are where the window ends
		return t.Vpp >= .95*r.Vampl
	}
	return t.Vpp >= .75*r.Vampl
}

// avg is a running mean of the positive values added.
type avg struct {
	sum float64
	n   int
}

// TRLC-LINKS: REQ-DSO-021
func (a *avg) add(v float64) {
	if v > 0 {
		a.sum += v
		a.n++
	}
}

// mean is the values' mean, 0 with none.
// TRLC-LINKS: REQ-DSO-021
func (a *avg) mean() float64 {
	if a.n == 0 {
		return 0
	}
	return a.sum / float64(a.n)
}

// Inverted is the result for the channel displayed inverted (SCPI Cn:INVS):
// levels negate (max and min, top and base swap), rising and falling edges
// and positive and negative widths swap, duty becomes its complement; Vpp,
// amplitude, RMS, frequency and period hold. A new value: callers cache r.
// Without it an inverted trace reads Vmax +3.3 V while it runs 0 to -3.3 V.
// TRLC-LINKS: REQ-DSO-021
func (r *Result) Inverted() *Result {
	if r == nil {
		return nil
	}
	c := *r
	c.Vmax, c.Vmin = -r.Vmin, -r.Vmax
	c.Vmean = -r.Vmean
	c.Vtop, c.Vbase = -r.Vbase, -r.Vtop
	c.Overshoot, c.Preshoot = r.Preshoot, r.Overshoot
	c.RiseS, c.FallS = r.FallS, r.RiseS
	c.RiseCoarse, c.FallCoarse, c.RiseLimS, c.FallLimS = r.FallCoarse, r.RiseCoarse, r.FallLimS, r.RiseLimS
	c.ClipLow, c.ClipHigh = r.ClipHigh, r.ClipLow
	c.PeakLow, c.PeakHigh = r.PeakHigh, r.PeakLow
	c.PosWidthS, c.NegWidthS = r.NegWidthS, r.PosWidthS
	if r.HasTiming && r.Duty != 0 {
		c.Duty = 100 - r.Duty
	}
	return &c
}

// DropTiming removes the timing results: a peak-detect envelope holds each
// bucket's extremes, not samples in time order, so periods, widths and edges
// measured on it are artefacts. Amplitude extremes stay valid.
// TRLC-LINKS: REQ-DSO-021
func (r *Result) DropTiming() {
	if r == nil {
		return
	}
	r.Freq, r.Period, r.Duty, r.RiseS, r.FallS, r.PosWidthS, r.NegWidthS = 0, 0, 0, 0, 0, 0, 0
	r.Overshoot, r.Preshoot, r.ShootUnknown = 0, 0, false
	r.HasTiming, r.EnvTiming, r.EdgeShape, r.WindowTiming = false, false, false, false
	r.RiseCoarse, r.FallCoarse, r.RiseLimS, r.FallLimS = false, false, 0, 0
}

// WithoutTiming returns a copy with the timing results removed (see
// DropTiming); cached results are left untouched.
// TRLC-LINKS: REQ-DSO-021
func (r *Result) WithoutTiming() *Result {
	if r == nil {
		return nil
	}
	c := *r
	c.DropTiming()
	return &c
}

// envMinBuckets is the fewest envelope buckets per period for which an
// envelope's timing is trusted: each edge is placed to within one bucket.
const envMinBuckets = 8

// WithEnvelopeTiming returns a copy whose timing is measured on a peak-detect
// envelope (min,max pairs per bucket, sampleS apart) instead of dropped. The
// pairs are not samples in time order, but each bucket's midpoint is: a level
// bucket sits at the level, an edge bucket between. Period, frequency, duty
// and pulse widths come from those midpoints, to within a bucket, when a
// period spans at least envMinBuckets buckets; so do rise and fall of edges as
// long (a triangle's). Shorter ones and over/preshoot, which happen inside a
// bucket, stay dropped. Without it every running frame
// at 10 us/div and slower has no frequency.
// TRLC-LINKS: REQ-DSO-021
func (r *Result) WithEnvelopeTiming(env []uint8, voltsPerCode, offV, sampleS float64) *Result {
	c := r.WithoutTiming()
	n := len(env) / 2
	if c == nil {
		return c
	}
	if n == 0 {
		return c
	}
	// One pass for the swing and one for the buckets spanning its middle
	// half (with their midpoints), shared by the aliasing, narrow-pulse and
	// edge-count checks: each used to rescan the envelope for itself.
	q := scanEnvelope(env)
	var midBuf, classBuf [2048]uint8
	var mids, class []uint8
	if n <= len(midBuf) {
		mids, class = midBuf[:n:n], classBuf[:n:n]
	} else {
		mids, class = make([]uint8, n), make([]uint8, n)
	}
	spans := 0
	for i := range mids {
		a, b := int(env[2*i]), int(env[2*i+1])
		lo, hi := min(a, b), max(a, b)
		k := uint8(bucketBetween)
		switch {
		case lo <= q.q1 && hi >= q.q3:
			k = bucketSpans
			spans++
		case hi <= q.q1:
			k = bucketLow
		case lo >= q.q3:
			k = bucketHigh
		}
		class[i] = k
		mids[i] = uint8((a + b + 1) / 2) //nolint:gosec // a, b are 8-bit codes: their rounded mean is one
	}
	c.EnvAliased = q.resolvable() && 2*spans > n
	if n < 2*envMinBuckets || !(sampleS > 0) || (q.resolvable() && narrowPulseIn(class)) {
		return c
	}
	bucket := 2 * sampleS
	t := Compute(mids, voltsPerCode, offV, bucket)
	if !t.HasTiming || t.Period < envMinBuckets*bucket {
		return c
	}
	// Midpoints of an unresolved signal alias into a slower false period.
	// A resolved one has about two edge buckets (spanning the swing) per
	// period; refuse when there are many more than the period implies.
	if float64(spans) > 1.5*2*float64(n)*bucket/t.Period+2 {
		return c
	}
	c.Freq, c.Period, c.Duty, c.PosWidthS, c.NegWidthS = t.Freq, t.Period, t.Duty, t.PosWidthS, t.NegWidthS
	c.HasTiming, c.EnvTiming = true, true
	if t.RiseS >= envMinBuckets*bucket {
		c.RiseS, c.EdgeShape = t.RiseS, true
	}
	if t.FallS >= envMinBuckets*bucket {
		c.FallS, c.EdgeShape = t.FallS, true
	}
	c.ShootUnknown = c.EdgeShape
	return c
}

// envSwing is an envelope's extremes and the bounds of the middle half of
// its swing.
// TRLC-LINKS: REQ-DSO-021
type envSwing struct{ lo, hi, q1, q3 int }

// TRLC-LINKS: REQ-DSO-021
func scanEnvelope(env []uint8) envSwing {
	lo, hi := minMax8(env)
	l, h := int(lo), int(hi)
	return envSwing{l, h, l + (h-l)/4, h - (h-l)/4}
}

// TRLC-LINKS: REQ-DSO-021
func (q envSwing) resolvable() bool { return q.hi-q.lo >= minAmplCodes }

// Bucket classes against the middle half of the swing: spanning it, wholly
// below or above it, or neither.
const (
	bucketBetween = iota
	bucketSpans
	bucketLow
	bucketHigh
)

// narrowPulseIn is the narrow-pulse test on classified buckets: a run of one
// or two spanning buckets between buckets wholly at the same level.
// TRLC-LINKS: REQ-DSO-021
func narrowPulseIn(class []uint8) bool {
	n := len(class)
	for i := 1; i+1 < n; i++ {
		if class[i] != bucketSpans || class[i-1] == bucketSpans {
			continue
		}
		j := i // the run of spanning buckets from i
		for j+1 < n && class[j+1] == bucketSpans && j-i < 2 {
			j++
		}
		if j-i < 2 && j+1 < n {
			if l := class[i-1]; (l == bucketLow || l == bucketHigh) && l == class[j+1] {
				return true
			}
		}
	}
	return false
}

// minAmplCodes is the smallest top−base span (in ADC codes) for which timing is
// considered resolvable; below it the record is treated as flat/noise.
const minAmplCodes = 8

// Clipped reports whether a trace is clipping against the ADC rails, calibrated
// to THIS hardware (device-measured): the low rail clamps dead-consistently at
// code 6, the high rail at 252–255 under overdrive. Crucially, a clean signal
// whose real level sits high on screen reaches code ~249 (3.9 divisions) — only
// a few codes below the moderate high clamp — so a high-code test alone
// false-flags it. The low rail (6) is the robust discriminator: a clean signal's
// low excursion is nowhere near it, and this symmetric front end rails BOTH ends
// on overdrive, so low-rail pileup catches it; the high side only flags at the
// hard clamp (>=253). >0.5 % of samples piled within 2 codes of the rail ⇒ clipped.
// TRLC-LINKS: REQ-DSO-017
func Clipped(sig []uint8) bool {
	low, high := pinned(sig, railLo, railHi)
	return low || high
}

// railLo and railHi are where an 8-bit converter's rails are taken to be.
const (
	railLo = 6
	railHi = 253
)

// ClippedIn is Clipped for samples of code format fm on the 8-bit view: a
// converter whose range ends inside the view (a 12-bit one's 0x080 to 0xF7F
// are 8 and 248 there) rails at its own ends, which Clipped's codes never are.
// A zero format has Clipped's rails.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-1003
func ClippedIn(sig []uint8, fm sample.CodeFormat) bool {
	low, high := ClipEnds(sig, fm)
	return low || high
}

// ClipEnds is ClippedIn for each end of the converter's range.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-1003
func ClipEnds(sig []uint8, fm sample.CodeFormat) (low, high bool) {
	lo, hi := RailsOf(fm)
	return pinned(sig, lo, hi)
}

// RailsOf is where samples of code format fm stop on the 8-bit view: a trace
// past the converter's range stands within two codes of them.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-1003
func RailsOf(fm sample.CodeFormat) (lo, hi int) {
	lo, hi = railLo, railHi
	if fm.Bits != 0 && fm.Max > fm.Min {
		lo, hi = max(lo, int(fm.Code8(fm.Min))), min(hi, int(fm.Code8(fm.Max)))
	}
	return lo, hi
}

// TraceClips is ClipEnds of trace t's first n samples: whether they stand at the
// converter's low and high end, which is not the screen's edge. Words wider than
// the 8-bit view are read as they are: sixteen of a 12-bit converter's codes share
// the view's last one, and a trace that only comes near the end is not clipped.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-1003
func TraceClips(t *sample.Trace, n int) (low, high bool) {
	if t.Ends[1] > t.Ends[0] && len(t.Precision) >= n {
		return standsAt(t.Precision[:n], t.Ends[0], t.Ends[1])
	}
	if fm := t.Format; fm.Storage == sample.U16 && fm.Bits > 8 && fm.Max > fm.Min && len(t.Codes16) >= n {
		return standsAt(t.Codes16[:n], uint16(fm.Min), uint16(fm.Max)) //nolint:gosec // words of 16 bits
	}
	if t.Format.Storage == sample.U16 {
		return ClipEnds(t.View8()[:min(n, t.Valid)], t.Format)
	}
	return ClipEnds(t.Codes8[:min(n, len(t.Codes8))], t.Format)
}

// standsAt reports whether more than one word in 200 is at or past lo or hi.
// TRLC-LINKS: REQ-DSO-017
func standsAt(w []uint16, lo, hi uint16) (low, high bool) {
	atLo, atHi := 0, 0
	for _, v := range w {
		if v <= lo {
			atLo++
		}
		if v >= hi {
			atHi++
		}
	}
	return atLo*200 > len(w), atHi*200 > len(w)
}

// pinned reports whether more than one sample in 200 lies within 2 codes of
// the record's extreme, that extreme being at or past the low or the high rail.
// TRLC-LINKS: REQ-DSO-017
func pinned(sig []uint8, railLo, railHi int) (low, high bool) {
	n := len(sig)
	if n == 0 {
		return false, false
	}
	lo8, hi8 := minMax8(sig)
	mn, mx := int(lo8), int(hi8)
	if mn > railLo && mx < railHi { // neither extreme is against a rail
		return false, false
	}
	hi, lo := 0, 0
	for _, v := range sig {
		iv := int(v)
		if iv >= mx-2 {
			hi++
		}
		if iv <= mn+2 {
			lo++
		}
	}
	return mn <= railLo && lo*200 > n, mx >= railHi && hi*200 > n
}

// Compute returns the measurement set for a record. voltsPerCode maps an ADC
// code step to volts (already probe-scaled); offV is the input-referred offset
// (v = (code-128)·voltsPerCode − offV); sampleS is per-sample seconds. Returns
// nil for an empty record.
// TRLC-LINKS: REQ-DSO-017
func Compute(sig []uint8, voltsPerCode, offV, sampleS float64) *Result {
	return compute(sig, voltsPerCode, offV, sampleS, 1)
}

// ComputeQ8 preserves fractional acquisition codes in every measurement.
// TRLC-LINKS: REQ-DSO-017
func ComputeQ8(sig []uint16, voltsPerCode, offV, sampleS float64) *Result {
	return compute(sig, voltsPerCode/256, offV, sampleS, 256)
}

// ComputeAcquisition chooses the precision record when available, else the
// codes. Coupling 1 removes the record's mean in the measurement domain, without
// quantizing samples; coupling 2 grounds the displayed input. The samples come as
// they were read; ones that are coupled already read the same.
// TRLC-LINKS: REQ-DSO-017
func ComputeAcquisition(raw []uint8, q []uint16, voltsPerCode, offV, sampleS float64, coupling int, guard ...int) *Result {
	if len(raw) == 0 {
		return nil
	}
	if coupling == dsp.CoupleGND {
		return &Result{}
	}
	var r *Result
	if len(q) != len(raw) {
		r = Compute(raw, voltsPerCode, offV, sampleS)
	} else {
		if len(guard) > 0 && guard[0] > 0 && 2*guard[0] < len(raw) {
			q = q[guard[0] : len(q)-guard[0]]
		}
		r = ComputeQ8(q, voltsPerCode, offV, sampleS)
	}
	if coupling == dsp.CoupleAC {
		r.blockDC(voltsPerCode / codeParts)
	}
	return r
}

// blockDC takes r's mean out of its levels, as AC coupling shows the record; res
// is settle's.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-096
func (r *Result) blockDC(res float64) {
	mean := r.Vmean
	r.AboutMean = true
	r.Vmin -= mean
	r.Vmax -= mean
	r.Vtop -= mean
	r.Vbase -= mean
	r.Vmean = 0
	r.Vrms = r.VrmsAC
	r.settle(res)
}

// codeParts are the parts of a converter code a level can resolve at all: a
// Q8.8 record's 256, and the mean of a million of them. What a surface shows
// of it is its own.
const codeParts = 1 << 24

// settle reads 0 where a level is under half of res volts, the least a
// record resolves: a mean that is what floating point left of code less
// offset read "-0.000222 pV".
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func (r *Result) settle(res float64) {
	for _, v := range [...]*float64{&r.Vpp, &r.Vmax, &r.Vmin, &r.Vmean, &r.Vrms, &r.VrmsAC, &r.Vtop, &r.Vbase, &r.Vampl} {
		if math.Abs(*v) < res/2 {
			*v = 0
		}
	}
}

// TRLC-LINKS: REQ-DSO-017
func compute[T ~uint8 | ~uint16](sig []T, voltsPerCode, offV, sampleS, scale float64) *Result {
	return computeMin(sig, voltsPerCode, offV, sampleS, scale, minAmplCodes)
}

// computeMin is compute with timing resolvable from a top-base span of
// minAmpl 8-bit codes.
// TRLC-LINKS: REQ-DSO-017
func computeMin[T ~uint8 | ~uint16](sig []T, voltsPerCode, offV, sampleS, scale, minAmpl float64) *Result {
	n := len(sig)
	if n == 0 {
		return nil
	}
	cmin, cmax := int(sig[0]), int(sig[0])
	// Center moments on an exact sample code. Subtracting DC-sized moments
	// otherwise loses small Q8.8 ripple when the record is nearly constant.
	reference := int(sig[0])
	var sum, sum2 int64
	// The modes are found on whole ADC codes (below): a Q8.8 value's code is
	// its high byte. Counting codes directly keeps a 65536-bin histogram and
	// its per-bin division (no divide instruction on this ARM: a fifth of the
	// device's CPU at the live frame rate) out of every measurement.
	shift := 0
	if scale >= 256 {
		shift = 8
	}
	var hist [256]int // on the stack: no allocation a measurement
	coarse := hist[:]
	var lowSum *[256]uint32
	switch {
	case unsafe.Sizeof(sig[0]) == 1 && shift == 0:
		// 8-bit codes: the histogram alone gives the extremes and both
		// moments, so a sample costs one count instead of a 64-bit
		// multiply-accumulate and two compares. Four tables keep runs of
		// equal codes from waiting on the previous increment's store.
		var h [4][256]int32
		histogram4(&h, unsafe.Slice((*uint8)(unsafe.Pointer(&sig[0])), n)) //nolint:gosec // T is 1 byte here (case above): the same samples as []uint8
		cmin = -1
		for c := range hist {
			k := int(h[0][c] + h[1][c] + h[2][c] + h[3][c])
			if k == 0 {
				continue
			}
			hist[c] = k
			if cmin < 0 {
				cmin = c
			}
			cmax = c
			d := int64(c - reference)
			sum += d * int64(k)
			sum2 += d * d * int64(k)
		}
	case unsafe.Sizeof(sig[0]) == 2 && shift == 8:
		// A 16-bit delta's square fits 32 bits: one multiply a sample, not
		// this core's 64x64 sequence. Each code's low-byte sum gives the
		// settled levels (below) without a second pass; it fits 32 bits up
		// to 2^24 samples a code.
		lowSum = new([256]uint32)
		var sq uint64
		cmin, cmax, sum, sq = moments16(unsafe.Slice((*uint16)(unsafe.Pointer(&sig[0])), n), reference, &hist, lowSum) //nolint:gosec // T is 2 bytes here (case above): the same samples as []uint16
		sum2 = int64(sq)                                                                                               //nolint:gosec // under 2^24 samples of squares under 2^32: below 2^63
	default:
		for _, v := range sig {
			iv := int(v)
			cmin, cmax = min(cmin, iv), max(cmax, iv)
			delta := int64(iv - reference)
			sum += delta
			sum2 += delta * delta
			coarse[min(iv>>shift, 255)]++
		}
	}
	meanDelta := float64(sum) / float64(n)
	mean := float64(reference) + meanDelta
	variance := float64(sum2)/float64(n) - meanDelta*meanDelta
	if variance < 0 {
		variance = 0
	}
	toV := func(code float64) float64 { return (code-128*scale)*voltsPerCode - offV }

	// Top/base via histogram modes either side of the midpoint — robust against
	// overshoot ringing (which max/min would capture) — or the extremes on a side
	// where the signal settles at no level (settledMode).
	// The modes are found on whole ADC codes: a Q8.8 histogram has 256 bins per
	// code, far too sparse for a mode. The settled level is then the mean of the
	// samples in the winning code.
	mid := (cmin + cmax) / 2
	topCode, baseCode := cmax, cmin
	lowC, midC, highC := cmin>>shift, mid>>shift, cmax>>shift
	topC := settledMode(coarse, midC+1, highC, highC-lowC, false)
	baseC := settledMode(coarse, lowC, midC, highC-lowC, true)
	if shift == 0 {
		if topC >= 0 {
			topCode = topC
		}
		if baseC >= 0 {
			baseCode = baseC
		}
	} else if topC >= 0 || baseC >= 0 {
		topCode, baseCode = settledCodes(sig, shift, topC, baseC, topCode, baseCode, &hist, lowSum)
	}

	r := &Result{
		Vpp:    float64(cmax-cmin) * voltsPerCode,
		Vmax:   toV(float64(cmax)),
		Vmin:   toV(float64(cmin)),
		Vmean:  toV(mean),
		VrmsAC: math.Sqrt(variance) * voltsPerCode,
		Vtop:   toV(float64(topCode)),
		Vbase:  toV(float64(baseCode)),
		Vampl:  float64(topCode-baseCode) * voltsPerCode,

		ShootUnknown: topC < 0 || baseC < 0,
	}
	// True RMS of the displayed volts: the AC RMS and the mean in quadrature.
	// Reporting the standard deviation as Vrms reads 1.6 V for a 0-3.3 V square
	// (2.32 V true RMS).
	r.Vrms = math.Hypot(r.Vmean, r.VrmsAC)
	r.settle(voltsPerCode * scale / codeParts)
	// Over/preshoot are the excursions beyond the settled levels, as a percent
	// of amplitude (0 when amplitude is degenerate).
	if amp := topCode - baseCode; amp > 0 && !r.ShootUnknown {
		r.Overshoot = float64(cmax-topCode) / float64(amp) * 100
		r.Preshoot = float64(baseCode-cmin) / float64(amp) * 100
	}

	// Timing needs a resolvable two-level edge.
	if float64(topCode-baseCode) < minAmpl*scale || sampleS <= 0 {
		return r
	}
	base, top := float64(baseCode), float64(topCode)
	lo10 := base + 0.10*(top-base)
	hi90 := base + 0.90*(top-base)
	mid50 := base + 0.50*(top-base)

	// 50% crossings drive period/duty (interpolated for sub-sample accuracy),
	// held on the stack up to 256 each.
	var riseBuf, fallBuf [256]float64
	riseIdx, fallIdx := riseBuf[:0], fallBuf[:0]
	// Confirm a complete transition through a Schmitt band; small midpoint
	// recrossings must not turn a single noisy edge into multiple periods.
	hyst := math.Max(scale, .05*(top-base))
	midCode := int(math.Ceil(mid50))
	lowCode := int(math.Floor(mid50 - hyst))
	highCode := int(math.Ceil(mid50 + hyst))
	// The Schmitt walk scans for one condition at a time (integer compares
	// only: a float compare stalls this core's pipeline every sample).
	// lowCode < midCode <= highCode, so a rise starts below midCode and a
	// fall at or above it.
	riseIdx, fallIdx = schmittCrossings(sig, lowCode, midCode, highCode, mid50, riseIdx, fallIdx)
	for k, at := range riseIdx {
		riseIdx[k] = fitCrossing(sig, at, lowCode, highCode, mid50)
	}
	for k, at := range fallIdx {
		fallIdx[k] = fitCrossing(sig, at, lowCode, highCode, mid50)
	}

	// Positive width: a rising 50% crossing to the next falling one; negative:
	// the reverse. Of the period's own cycles, so that the two make the period
	// and the duty; of a record without a whole cycle, whatever pulse it holds.
	period, pw, nw := cycles(riseIdx, fallIdx)
	if period > 0 {
		r.Period, r.Freq, r.HasTiming = period*sampleS, 1/(period*sampleS), true
	} else {
		pw, nw = avgWidth(riseIdx, fallIdx), avgWidth(fallIdx, riseIdx)
	}
	r.PosWidthS, r.NegWidthS = pw*sampleS, nw*sampleS
	if r.HasTiming && r.Period > 0 {
		r.Duty = r.PosWidthS / r.Period * 100
	}
	// Rise/fall over the first clean 10→90 % edge.
	if t10, t90, ok := firstEdge(sig, lo10, hi90, true); ok {
		r.RiseS, r.RiseCoarse = (t90-t10)*sampleS, !EdgeResolved(t10, t90)
		if r.RiseCoarse {
			r.RiseLimS = edgeSpan(t10, t90) * sampleS
		}
	}
	if t90, t10, ok := firstEdge(sig, hi90, lo10, false); ok {
		r.FallS, r.FallCoarse = (t10-t90)*sampleS, !EdgeResolved(t90, t10)
		if r.FallCoarse {
			r.FallLimS = edgeSpan(t90, t10) * sampleS
		}
	}
	return r
}

// EdgeResolved reports whether an edge that crosses its 10 and 90 % levels at
// the sample indices from and to has the samples on it to be timed: two at the
// least. With fewer the crossings are where a straight line between a sample
// before the edge and one after it puts them, which times the sampling.
// TRLC-LINKS: REQ-DSO-017
func EdgeResolved(from, to float64) bool { return math.Floor(to)-math.Ceil(from) >= 1 }

// edgeSpan is the sample intervals the crossings from and to lie in: the edge
// took less than these between its 10 and 90 % levels.
// TRLC-LINKS: REQ-DSO-017
func edgeSpan(from, to float64) float64 { return max(math.Ceil(to)-math.Floor(from), 1) }

// settledCodes are the settled top and base levels of a Q8.8 record (shift
// 8): the mean of the samples in the top and base modes' whole codes (topC,
// baseC; -1 for none, which keeps top or base as given). Both means come in
// one pass over the record, or from the histogram's low-byte sums.
// TRLC-LINKS: REQ-DSO-017
func settledCodes[T ~uint8 | ~uint16](sig []T, shift, topC, baseC, top, base int, hist *[256]int, lowSum *[256]uint32) (topCode, baseCode int) {
	topCode, baseCode = top, base
	// Both codes' means in one pass over the record. int64: the device's
	// int is 32 bits, and a 1 M-sample record's count × Q8.8 code
	// (~2.6e10) wraps it, so a single shot would measure top -6.35 V and
	// base -4.82 V on a 0-3.3 V square.
	var nTop, sumTop, nBase, sumBase int64
	if lowSum != nil && len(sig) < 1<<24 {
		if topC >= 0 {
			nTop = int64(hist[topC])
			sumTop = int64(topC)<<8*nTop + int64(lowSum[topC])
		}
		if baseC >= 0 {
			nBase = int64(hist[baseC])
			sumBase = int64(baseC)<<8*nBase + int64(lowSum[baseC])
		}
	} else {
		for _, v := range sig {
			switch int(v) >> shift {
			case topC:
				nTop++
				sumTop += int64(v)
			case baseC:
				nBase++
				sumBase += int64(v)
			}
		}
	}
	settled := func(code int, n, sum int64) int {
		if n == 0 {
			return code<<shift + 1<<shift/2
		}
		return int((sum + n/2) / n)
	}
	if topC >= 0 {
		topCode = settled(topC, nTop, sumTop)
	}
	if baseC >= 0 {
		baseCode = settled(baseC, nBase, sumBase)
	}
	return topCode, baseCode
}

// schmittCrossings appends to rise and fall the record's 50 % crossings
// (interpolated at mid50) of each complete transition through the Schmitt
// band: below lowCode, across midCode, beyond highCode. Small midpoint
// recrossings do not turn one noisy edge into several periods.
// TRLC-LINKS: REQ-DSO-017
func schmittCrossings[T ~uint8 | ~uint16](sig []T, lowCode, midCode, highCode int, mid50 float64, rise, fall []float64) ([]float64, []float64) {
	n := len(sig)
	state := 0
	if int(sig[0]) <= lowCode {
		state = -1
	}
	if int(sig[0]) >= highCode {
		state = 1
	}
	i := 1
	for ; state == 0 && i < n; i++ {
		if b := int(sig[i]); b <= lowCode {
			state = -1
		} else if b >= highCode {
			state = 1
		}
	}
walk:
	for i < n {
		if state < 0 { //nolint:nestif // both directions inline: the walk scans for one integer condition a sample
			for i < n && int(sig[i]) < midCode {
				i++
			}
			if i == n {
				return rise, fall
			}
			candidate := interp(float64(sig[i-1]), float64(sig[i]), i, mid50)
			for ; i < n; i++ {
				b := int(sig[i])
				if b >= highCode {
					rise = append(rise, candidate)
					state = 1
					i++
					continue walk
				}
				if b < midCode {
					continue walk
				}
			}
		} else {
			for i < n && int(sig[i]) >= midCode {
				i++
			}
			if i == n {
				return rise, fall
			}
			candidate := interp(float64(sig[i-1]), float64(sig[i]), i, mid50)
			for ; i < n; i++ {
				b := int(sig[i])
				if b <= lowCode {
					fall = append(fall, candidate)
					state = -1
					i++
					continue walk
				}
				if b >= midCode {
					continue walk
				}
			}
		}
	}

	return rise, fall
}

// fitMin is the samples an edge has in the Schmitt band for a line to be fitted
// to them; a faster edge is timed between the two samples about the crossing.
const fitMin = 16

// fitCrossing is where the edge that crosses mid at about at does so by the
// straight line through its samples in the Schmitt band (lowCode, highCode).
// Two samples alone put a sine's crossing off by the noise of one sample over
// the little the sine moves in it: 0.05 % of a frequency over four periods. An
// edge of under fitMin samples keeps at.
// TRLC-LINKS: REQ-DSO-017
func fitCrossing[T ~uint8 | ~uint16](sig []T, at float64, lowCode, highCode int, mid float64) float64 {
	in := func(i int) bool { return i >= 0 && i < len(sig) && int(sig[i]) > lowCode && int(sig[i]) < highCode }
	a, b := int(at), int(at)+1 // the band's samples are [a+1, b)
	for in(a) {
		a--
	}
	for in(b) {
		b++
	}
	n := b - a - 1
	if n < fitMin || a < 0 || b >= len(sig) {
		return at
	}
	var sum, dot int64 // of the samples, and of them by twice their distance from the middle
	for i, v := range sig[a+1 : b] {
		sum += int64(v)
		dot += int64(v) * int64(2*i-(n-1))
	}
	m := float64(n)
	slope := float64(dot) * 6 / (m * (m*m - 1)) // codes a sample
	if slope == 0 {
		return at
	}
	fit := float64(a+b)/2 + (mid-float64(sum)/m)/slope
	if fit <= float64(a) || fit >= float64(b) {
		return at
	}
	return fit
}

// moments16 is compute's pass over a Q8.8 record: the extremes, the sum and
// sum of squares of the deltas from ref, and each whole code's count and
// low-byte sum. Out of line for the same reason as histogram4.
// TRLC-LINKS: REQ-DSO-017
//
//go:noinline
func moments16(sig []uint16, ref int, coarse *[256]int, lowSum *[256]uint32) (cmin, cmax int, sum int64, sq uint64) {
	cmin, cmax = int(sig[0]), int(sig[0])
	for _, v := range sig {
		iv := int(v)
		if iv < cmin { // branches: a new extreme is rare (minMax8)
			cmin = iv
		} else if iv > cmax {
			cmax = iv
		}
		delta := iv - ref
		sum += int64(delta)
		ad := uint32(delta) //nolint:gosec // |delta| < 2^16: both are 16-bit codes
		if delta < 0 {
			ad = uint32(-delta) //nolint:gosec // as above
		}
		sq += uint64(ad * ad)
		c := uint8(iv >> 8 & 0xff)
		coarse[c]++
		lowSum[c] += uint32(iv & 0xff)
	}
	return cmin, cmax, sum, sq
}

// minMax8 is the extremes of a non-empty s (dsp.MinMax8: a long run in
// blocks on the vector unit, the rest by predicted branches).
// TRLC-LINKS: REQ-DSO-017
func minMax8(s []uint8) (lo, hi uint8) {
	return dsp.MinMax8(s)
}

// histogram4 counts s into four tables, alternating, so runs of equal codes
// do not wait on the previous increment's store. Out of line on purpose: in
// the caller's large frame every table address is reloaded from a literal
// pool per sample, here the tables sit behind one register.
// TRLC-LINKS: REQ-DSO-017
//
//go:noinline
func histogram4(h *[4][256]int32, s []uint8) {
	h0, h1, h2, h3 := &h[0], &h[1], &h[2], &h[3]
	for len(s) >= 4 {
		a, b, c, d := s[0], s[1], s[2], s[3] // loads first: their latency overlaps
		h0[a]++
		h1[b]++
		h2[c]++
		h3[d]++
		s = s[4:]
	}
	for _, v := range s {
		h0[v]++
	}
}

// interp returns the fractional sample index where a segment [a,b] straddling
// samples (i-1,i) crosses level. a and b are the sample values.
// TRLC-LINKS: REQ-DSO-017
func interp(a, b float64, i int, level float64) float64 {
	if b == a {
		return float64(i)
	}
	return float64(i-1) + (level-a)/(b-a)
}

// modeInRange returns the most-populated code in [lo,hi] (inclusive), or -1 if
// the range is empty.
// TRLC-LINKS: REQ-DSO-017
func modeInRange(hist []int, lo, hi int) int {
	if lo < 0 {
		lo = 0
	}
	if hi > 255 {
		hi = 255
	}
	best, bestN := -1, 0
	for c := lo; c <= hi; c++ {
		if hist[c] > bestN {
			best, bestN = c, hist[c]
		}
	}
	return best
}

// settledMode is the most-populated code of a record's half [lo, hi], the lower
// one if low, when the signal settles there; -1 when it does not, whose level is
// then its extreme. swing is the record's, in codes. It settles where an eighth of
// the swing holds most of the half's samples: a flat top, whatever its noise. Of a
// triangle's half it holds a quarter, of a sine's under a half; the first code of
// a triangle's flat histogram made its amplitude half of what it is, its duty
// 73 %. A half whose samples thin out toward the extreme (noise about one level,
// a long ringing) has no better level than its mode, as an extreme is none.
// TRLC-LINKS: REQ-DSO-017
func settledMode(hist []int, lo, hi, swing int, low bool) int {
	mode := modeInRange(hist, lo, hi)
	if mode < 0 {
		return -1
	}
	lo, hi = max(lo, 0), min(hi, 255)
	all, outer, half := 0, 0, (hi-lo)/2
	for c := lo; c <= hi; c++ {
		all += hist[c]
		if low && c <= lo+half || !low && c >= hi-half {
			outer += hist[c]
		}
	}
	width := max(swing/8, 1)
	for from := max(mode-width+1, lo); from <= mode; from++ {
		in := 0
		for c := from; c < from+width && c <= hi; c++ {
			in += hist[c]
		}
		if 2*in > all {
			return mode
		}
	}
	if 4*outer < all {
		return mode
	}
	return -1
}

// cycles are the period, the high and the low time (in samples) of the
// signal crossing up at rise and down at fall (which alternate): the means
// over the cycles, rise to rise, within a quarter of their median. A steady
// signal keeps every cycle (the period is then the span over the cycles, to a
// fraction of a sample); a burst clock (an SPI flash read) leaves out the
// idle gaps between its bursts, which as a span over the record read a
// 104 MHz clock as 75 MHz, and as a low time made -Width 4.89 us of a 5 us
// clock at half duty. High and low make the period. 0 without a whole cycle.
// TRLC-LINKS: REQ-DSO-017
func cycles(rise, fall []float64) (period, high, low float64) {
	if len(rise) < 2 {
		return 0, 0, 0
	}
	var buf [256]float64
	gaps := buf[:0]
	for k := 1; k < len(rise); k++ {
		gaps = append(gaps, rise[k]-rise[k-1])
	}
	med := nthFloat(gaps, len(gaps)/2) // one of the cycles, so at least one is kept
	n, j := 0, 0
	for k := 1; k < len(rise); k++ { // the cycles again, in their own order
		for j < len(fall) && fall[j] <= rise[k-1] {
			j++
		}
		g := rise[k] - rise[k-1]
		if j == len(fall) || math.Abs(g-med) > 0.25*med {
			continue
		}
		period += g
		high += fall[j] - rise[k-1]
		n++
	}
	if n == 0 {
		return med, 0, 0
	}
	period, high = period/float64(n), high/float64(n)
	return period, high, period - high
}

// nthFloat returns the value sorting would put at x[k] (Hoare selection,
// reordering x): the median of a record's gaps without sorting them.
// TRLC-LINKS: REQ-DSO-017
func nthFloat(x []float64, k int) float64 {
	lo, hi := 0, len(x)-1
	for lo < hi {
		p := x[lo+(hi-lo)/2]
		i, j := lo, hi
		for i <= j {
			for x[i] < p {
				i++
			}
			for x[j] > p {
				j--
			}
			if i <= j {
				x[i], x[j] = x[j], x[i]
				i++
				j--
			}
		}
		switch {
		case k <= j:
			hi = j
		case k >= i:
			lo = i
		default:
			return x[k]
		}
	}
	return x[k]
}

// avgWidth returns the mean sample-count from each `from` crossing to the next
// `to` crossing after it (0 if none pair up). Used for ± pulse width. Both
// lists must be ascending (they are: Compute builds them scanning the record
// forward), which makes the matching `to` index non-decreasing across `from` —
// a single merge pass instead of a rescan per crossing (a deep 20480-sample
// record with many cycles made the rescan quadratic).
// TRLC-LINKS: REQ-DSO-017
func avgWidth(from, to []float64) float64 {
	if len(from) == 0 || len(to) == 0 {
		return 0
	}
	var sum float64
	var cnt int
	j := 0
	for _, f := range from {
		for j < len(to) && to[j] <= f {
			j++
		}
		if j == len(to) {
			break
		}
		sum += to[j] - f
		cnt++
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

// firstEdge finds the first clean transition crossing `first` then `second`
// without reversing between them, returning both interpolated crossing indices.
// rising=true looks for an upward edge (first=lo10, second=hi90); rising=false
// a downward edge (first=hi90, second=lo10).
// TRLC-LINKS: REQ-DSO-017
func firstEdge[T ~uint8 | ~uint16](sig []T, first, second float64, rising bool) (float64, float64, bool) {
	n := len(sig)
	firstUp, firstDown := int(math.Ceil(first)), int(math.Floor(first))
	secondUp, secondDown := int(math.Ceil(second)), int(math.Floor(second))
	// One loop a direction: the sample compares are then all a sample costs.
	// An inner scan starts at j=i so an edge faster than one sample (both
	// thresholds crossed in the same interval) still yields an
	// interpolated, sub-sample rise/fall; it gives the candidate up when the
	// edge reverses before reaching second.
	if rising {
		for i := 1; i < n; i++ { //nolint:dupl // one loop a direction (the falling one below): the compares are then all a sample costs
			if b := int(sig[i]); b < firstUp || int(sig[i-1]) >= firstUp {
				continue
			}
			for j := i; j < n; j++ {
				d := int(sig[j])
				if d < firstUp {
					break
				}
				if c := int(sig[j-1]); c < secondUp && d >= secondUp {
					return interp(float64(sig[i-1]), float64(sig[i]), i, first), interp(float64(c), float64(d), j, second), true
				}
			}
		}
		return 0, 0, false
	}
	for i := 1; i < n; i++ { //nolint:dupl // the rising loop's mirror
		if b := int(sig[i]); b > firstDown || int(sig[i-1]) <= firstDown {
			continue
		}
		for j := i; j < n; j++ {
			d := int(sig[j])
			if d > firstDown {
				break
			}
			if c := int(sig[j-1]); c > secondDown && d <= secondDown {
				return interp(float64(sig[i-1]), float64(sig[i]), i, first), interp(float64(c), float64(d), j, second), true
			}
		}
	}
	return 0, 0, false
}
