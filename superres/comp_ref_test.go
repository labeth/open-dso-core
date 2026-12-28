// comp_ref_test.go — Go port of the analog-falloff compensation (DSP bandwidth
// enhancement) from webclient/superres_comp.js, algorithm-faithful so the
// device LCD review and the web show the SAME de-embedded stack (see
// comp_jsparity_test.go).
//
// It de-embeds the MEASURED channel magnitude response (scope front end + ×10
// passive probe with its ground lead, one channel at 1 GS/s; another probe
// needs its own measurement) from a crunched super-res stack by reshaping its
// spectrum toward a flat target: G(f) = Htarget·Hcal/(Hcal²+ε²),
// Wiener-regularised, zero-phase, capped at gmax and allowed below 1 where
// |Hcal| > 1. The stack's extra ENOB is the SNR headroom the high-frequency
// boost spends — a single frame has no headroom to give.
//
// Numeric parity notes (same discipline as superres.go): products that feed
// sums are materialized into named float64 locals so Go's FMA fusion on
// arm64/ppc64 can't diverge from V8/amd64; loop bounds and evaluation order
// mirror the JS statement-for-statement.
// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES
package superres

import "math"

// Measured chain magnitude response |H_chain(f)|, normalised to 1 at DC,
// sampled every compDF Hz from 0 to 200 MHz (51 points; JS SRCOMP_HCAL —
// combined 1/2.5/5/10/25/31.25 MHz square-wave harmonic combs on a ×10 passive
// probe with ground lead, one channel at 1 GS/s).
const compDF = 4e6

var compHCal = [...]float64{
	1.0, 1.0006, 1.0084, 1.0235, 1.0445, 1.0714, 1.1116, 1.126,
	1.1494, 1.2175, 1.3028, 1.3874, 1.4392, 1.5014, 1.455, 1.3723,
	1.0834, 0.8443, 0.7242, 0.6335, 0.4958, 0.4751, 0.5132, 0.6027,
	0.653, 0.6657, 0.6394, 0.7407, 0.7915, 0.7105, 0.6419, 0.6025,
	0.5802, 0.5367, 0.4755, 0.464, 0.4228, 0.4187, 0.4187, 0.3818,
	0.293, 0.2148, 0.2001, 0.21, 0.2543, 0.284, 0.2623, 0.2282,
	0.2065, 0.2034, 0.2513,
}

const (
	// CompMeasF3Hz is the measured chain first −3 dB crossing (reported, not tuned).
	CompMeasF3Hz = 72.8e6
	compFCA      = 120e6 // 2-pole rolloff tail beyond the 200 MHz measured table
	compFCB      = 120e6
)

// CompOpts mirrors the JS options object. Zero fields take the JS
// SRCOMP_DEFAULT values ({fbw:150e6, order:3, eps:0.06, gmax:6}), exactly like
// Object.assign({}, SRCOMP_DEFAULT, opts). BudgetDb/BitsGained/Auto are
// informational (filled by CompAuto).
// TRLC-LINKS: REQ-DSO-142
type CompOpts struct {
	Fbw        float64 // target −3 dB (Hz)
	Order      int     // super-Gaussian order of the flat-top target
	Eps        float64 // Wiener regularisation floor
	Gmax       float64 // hard boost cap (linear)
	BudgetDb   float64 // auto: the spent noise budget (dB)
	BitsGained float64 // auto: the stack bits the budget came from
	Auto       bool    // set by CompAuto
}

// TRLC-LINKS: REQ-DSO-142
func (o CompOpts) withDefaults() CompOpts {
	if o.Fbw == 0 {
		o.Fbw = 150e6
	}
	if o.Order == 0 {
		o.Order = 3
	}
	if o.Eps == 0 {
		o.Eps = 0.06
	}
	if o.Gmax == 0 {
		o.Gmax = 6
	}
	return o
}

// CompCalH is the measured chain response at |f|, linearly interpolated over
// the 0..200 MHz cal table; beyond 200 MHz, a matched 2-pole rolloff tail
// (JS srCompCalH).
// TRLC-LINKS: REQ-DSO-142
func CompCalH(f float64) float64 {
	f = math.Abs(f)
	last := float64(len(compHCal)-1) * compDF
	if f <= 0 {
		return 1
	}
	if f >= last {
		tp := func(ff float64) float64 {
			ra := ff / compFCA
			rb := ff / compFCB
			pa := ra * ra
			pb := rb * rb
			return 1 / math.Sqrt((1+pa)*(1+pb))
		}
		k := compHCal[len(compHCal)-1] / tp(last)
		v := k * tp(f)
		if v < 1e-4 {
			v = 1e-4
		}
		return v
	}
	i := int(math.Floor(f / compDF))
	w := f/compDF - float64(i)
	p1 := compHCal[i] * (1 - w)
	p2 := compHCal[i+1] * w
	return p1 + p2
}

// CompTargetH is the flat-top target response: −3 dB at fbw, order-`order`
// super-Gaussian (JS srCompTargetH).
// TRLC-LINKS: REQ-DSO-142
func CompTargetH(f, fbw float64, order int) float64 {
	r := math.Abs(f) / fbw
	return math.Exp(-0.6931471805599453 * math.Pow(r, float64(2*order)))
}

// CompGain is the real, zero-phase de-embed gain G(f): Wiener inverse of the
// cal reshaped to the target, capped at Gmax and allowed below 1 where
// |Hcal| > 1 (JS srCompGain).
// TRLC-LINKS: REQ-DSO-142
func CompGain(f float64, o CompOpts) float64 {
	o = o.withDefaults()
	hc := CompCalH(f)
	ht := CompTargetH(f, o.Fbw, o.Order)
	num := ht * hc
	d1 := hc * hc
	d2 := o.Eps * o.Eps
	g := num / (d1 + d2)
	if g > o.Gmax {
		return o.Gmax
	}
	return g
}

// CompInfo carries the data-independent filter figures (JS srCompInfo).
// TRLC-LINKS: REQ-DSO-142
type CompInfo struct {
	PeakBoostDb float64 // peak of G(f) in dB (>= 0 since DC is held at unity)
	RecoveredF3 float64 // first −3 dB crossing of the compensated response Hcal·G (Hz)
}

// CompFigures scans G and Hcal·G on the JS 0..400 MHz / 0.5 MHz grid.
// TRLC-LINKS: REQ-DSO-142
func CompFigures(o CompOpts) CompInfo {
	o = o.withDefaults()
	peak := 1.0
	var f3, prevDb, prevF float64
	for i := range 801 { // f = 0, 0.5e6, …, 400e6 — the exact JS grid
		f := float64(i) * 0.5e6
		g := CompGain(f, o)
		if g > peak {
			peak = g
		}
		hg := CompCalH(f) * g
		if hg < 1e-9 {
			hg = 1e-9
		}
		respDb := 20 * math.Log10(hg)
		if f3 == 0 && f > 0 && respDb <= -3 && prevDb > -3 {
			num := (f - prevF) * (-3 - prevDb)
			f3 = prevF + num/(respDb-prevDb) // linear interp, as in JS
		}
		prevDb, prevF = respDb, f
	}
	return CompInfo{PeakBoostDb: 20 * math.Log10(peak), RecoveredF3: f3}
}

// CompAuto sizes the compensation to spend the stack's MEASURED noise
// reduction as high-frequency boost (JS srCompAuto): budget = bits·6.02·spend
// dB (min 4), then the HIGHEST recovered bandwidth whose peak boost fits.
// Ceilings: 0.8×raw Nyquist and the 200 MHz end of the measured table; floor
// min(40 MHz, ceil).
// TRLC-LINKS: REQ-DSO-142
func CompAuto(bitsGained, rawNyqHz, spend float64) CompOpts {
	s := spend
	if !(s > 0) {
		s = 0.8
	}
	bg := bitsGained
	if math.IsNaN(bg) {
		bg = 0
	}
	t1 := bg * 6.0206
	budgetDb := t1 * s
	if !(budgetDb > 4) {
		budgetDb = 4
	}
	budgetLin := math.Pow(10, budgetDb/20)
	eps := 0.5 / budgetLin // Wiener floor admits up to budgetLin boost
	if eps > 0.12 {
		eps = 0.12
	}
	gmax := budgetLin * 1.25 // hard cap just above the budget
	nyq := rawNyqHz
	if !(nyq > 0) {
		nyq = 250e6
	}
	ceil := 0.8 * nyq
	if ceil > 200e6 {
		ceil = 200e6
	}
	floor := min(40e6, ceil)
	peak := func(fbw float64) float64 {
		return CompFigures(CompOpts{Fbw: fbw, Eps: eps, Gmax: gmax, Order: 3}).PeakBoostDb
	}
	mk := func(fbw float64) CompOpts {
		return CompOpts{
			Fbw: fbw, Eps: eps, Gmax: gmax, Order: 3,
			BudgetDb: budgetDb, BitsGained: bg, Auto: true,
		}
	}
	if peak(floor) >= budgetDb {
		return mk(floor)
	}
	if peak(ceil) <= budgetDb {
		return mk(ceil)
	}
	lo, hi := floor, ceil
	for range 26 {
		mid := (lo + hi) / 2
		if peak(mid) <= budgetDb {
			lo = mid
		} else {
			hi = mid
		}
	}
	return mk(lo)
}

// compFFT is the radix-2 iterative FFT from superres_comp.js (in place; n must
// be a power of two; inverse scales by 1/n).
// TRLC-LINKS: REQ-DSO-142
func compFFT(re, im []float64, inverse bool) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	// Each level's twiddles follow one recurrence from 1 at every block's
	// start: made once a level they are the very values each block made, and
	// the butterflies no longer wait on the recurrence.
	twr, twi := make([]float64, n/2), make([]float64, n/2)
	for length := 2; length <= n; length <<= 1 {
		sign := -2.0
		if inverse {
			sign = 2.0
		}
		ang := sign * math.Pi / float64(length)
		wr, wi := math.Cos(ang), math.Sin(ang)
		half := length / 2
		cr, ci := 1.0, 0.0
		for k := range half {
			twr[k], twi[k] = cr, ci
			u1 := cr * wr
			u2 := ci * wi
			ncr := u1 - u2
			u3 := cr * wi
			u4 := ci * wr
			ci = u3 + u4
			cr = ncr
		}
		for i := 0; i < n; i += length {
			ar, ai := re[i:i+half], im[i:i+half]
			br, bi := re[i+half:i+length], im[i+half:i+length]
			ai, br, bi = ai[:len(ar)], br[:len(ar)], bi[:len(ar)]
			cs, sn := twr[:len(ar)], twi[:len(ar)]
			for k := range ar {
				cr, ci := cs[k], sn[k]
				t1 := br[k] * cr
				t2 := bi[k] * ci
				xr := t1 - t2
				t3 := br[k] * ci
				t4 := bi[k] * cr
				xi := t3 + t4
				br[k] = ar[k] - xr
				bi[k] = ai[k] - xi
				ar[k] += xr
				ai[k] += xi
			}
		}
	}
	if inverse {
		for i := range n {
			re[i] /= float64(n)
			im[i] /= float64(n)
		}
	}
}

// compResample circular-linearly resamples src[0..m-1] → length nDst over the
// SAME time span (JS srCompResample), so bin k always maps to k/T.
// TRLC-LINKS: REQ-DSO-142
func compResample(src []float64, m, nDst int) []float64 {
	dst := make([]float64, nDst)
	ratio := float64(m) / float64(nDst)
	for j := range nDst {
		t := float64(j) * ratio
		i0 := int(math.Floor(t))
		w := t - float64(i0)
		// i0 is within [0, m): the wrap needs a compare, not two divisions.
		i1 := i0 + 1
		if i1 == m {
			i1 = 0
		}
		a := src[i0]
		b := src[i1]
		p1 := a * (1 - w)
		p2 := b * w
		dst[j] = p1 + p2
	}
	return dst
}

// Compensate de-embeds a code-space fine-grid stack (JS srCompensate):
// mean is the crunched trace (−1 = unfilled-gap sentinel), dtFine the seconds
// per fine bin (SampleS/K). Gaps are interpolation-filled for the transform
// and RESTORED after (never fabricate a stacked sample); an endpoint detrend
// keeps the circular FFT from ringing a gated step across the record; DC is
// held at unity so the vertical offset is preserved; filled samples floor at
// 0. Returns the input slice untouched when inapplicable (dtFine ≤ 0, fewer
// than 8 bins, or an all-gap grid) — the same gating as the JS.
// TRLC-LINKS: REQ-DSO-142
func Compensate(mean []float32, dtFine float64, o CompOpts) []float32 {
	o = o.withDefaults()
	m := len(mean)
	if !(dtFine > 0) || m < 8 {
		return mean
	}

	// 1. Fill −1 gaps by linear interpolation into a work buffer.
	x := make([]float64, m)
	anyFilled := false
	for i, v := range mean {
		if v >= 0 {
			x[i] = float64(v)
			anyFilled = true
		}
	}
	if !anyFilled {
		return mean
	}
	last := -1
	for i := range m {
		if mean[i] >= 0 {
			if last >= 0 && i-last > 1 {
				a, b := x[last], x[i]
				d := b - a
				for j := last + 1; j < i; j++ {
					num := d * float64(j-last)
					x[j] = a + num/float64(i-last)
				}
			} else if last < 0 {
				for j := range i { // leading gap: hold first value
					x[j] = x[i]
				}
			}
			last = i
		}
	}
	if last >= 0 && last < m-1 { // trailing gap
		for j := last + 1; j < m; j++ {
			x[j] = x[last]
		}
	}

	// 1b. Endpoint detrend (boundary-match the circular record).
	den := max(m-1, 1)
	trend0 := x[0]
	trendSlope := (x[m-1] - x[0]) / float64(den)
	for i := range m {
		p := trendSlope * float64(i)
		x[i] -= trend0 + p
	}

	// 2. Resample to the NEAREST power of two (exact frequency map bin k ↔ k/T).
	n := 1
	for n < m {
		n <<= 1
	}
	if n-m > m-(n>>1) && (n>>1) >= 8 {
		n >>= 1
	}
	re := compResample(x, m, n)
	im := make([]float64, n)

	// 3. FFT → real, even, zero-phase gain per bin; DC held at unity.
	compFFT(re, im, false)
	T := float64(m) * dtFine
	for k := 0; k <= n>>1; k++ {
		g := 1.0
		if k != 0 {
			g = CompGain(float64(k)/T, o)
		}
		re[k] *= g
		im[k] *= g
		kk := (n - k) % n
		if kk != k {
			re[kk] *= g
			im[kk] *= g
		}
	}
	compFFT(re, im, true)

	// 4. Resample back, floor filled samples at 0, restore the gap pattern.
	back := compResample(re, n, m)
	comp := make([]float32, m)
	for i := range m {
		if mean[i] < 0 {
			comp[i] = -1
			continue
		}
		p := trendSlope * float64(i)
		v := back[i] + trend0 + p
		if v < 0 {
			v = 0
		}
		comp[i] = float32(v)
	}
	return comp
}
