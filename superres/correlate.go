// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES

package superres

import (
	"math"

	"github.com/labeth/open-dso-core/framecalc"
)

// The searches compare a template with a signal at every place, and a signal with
// itself at every lag. Summed one place after another that is work growing with the
// square of the span: seconds for a screen of 16k samples on a scope's core. The
// scores of all places come from a few Fourier transforms instead, correct to
// scoreTol, and a score is summed as before (exact) where so little decides, so the
// places found and their scores are bit for bit those of the plain sums.

const (
	// scoreTol is the error of a transform's sums, against the product of the
	// two sides' lengths: far above what float64 leaves in 2^19 points.
	scoreTol = 1e-9
	// directWork is the work of a search, places times samples, up to which
	// it is summed plainly: the transforms cost more.
	directWork = 1 << 18
)

// scores are the scores of a run of places: near ones with an error of up to
// tol, until exact is asked for one.
type scores struct {
	v, tol []float64 // tol 0: exact
	exact  func(k int) float64
	summed int // the places exact was asked for
}

// at is place k's exact score.
// TRLC-LINKS: REQ-DSO-141
func (s *scores) at(k int) float64 {
	if s.tol[k] != 0 {
		s.v[k], s.tol[k] = s.exact(k), 0
		s.summed++
	}
	return s.v[k]
}

// below reports at(k) < x.
// TRLC-LINKS: REQ-DSO-141
func (s *scores) below(k int, x float64) bool {
	if math.Abs(s.v[k]-x) > s.tol[k] {
		return s.v[k] < x
	}
	return s.at(k) < x
}

// above reports at(k) > x.
// TRLC-LINKS: REQ-DSO-141
func (s *scores) above(k int, x float64) bool {
	if math.Abs(s.v[k]-x) > s.tol[k] {
		return s.v[k] > x
	}
	return s.at(k) > x
}

// less reports at(j) < at(k).
// TRLC-LINKS: REQ-DSO-141
func (s *scores) less(j, k int) bool {
	if math.Abs(s.v[j]-s.v[k]) > s.tol[j]+s.tol[k] {
		return s.v[j] < s.v[k]
	}
	return s.at(j) < s.at(k)
}

// score is template t's normalized correlation with the samples from loc.
// TRLC-LINKS: REQ-DSO-141
func score[T uint8 | float32](t *gateTpl, sig []T, loc int) float64 {
	sig = sig[loc : loc+t.L]
	mean := 0.0
	for _, v := range sig {
		mean += float64(v)
	}
	mean /= float64(t.L)
	dot, ss := 0.0, 0.0
	for i, v := range sig {
		s := float64(v) - mean
		p := t.data[i] * s // materialize (no FMA fuse)
		dot += p
		q := s * s
		ss += q
	}
	if den := t.norm * math.Sqrt(ss); den > 0 {
		return dot / den
	}
	return 0
}

// searchRoom is a template's working room, kept from frame to frame: its
// transform, two stretches of a signal, and the places' scores.
type searchRoom struct{ v, tol, tr, ti, re, im []float64 }

// scoresIn are t's scores at the places lo to hi (included) of sig, whole codes,
// good until the next call: they lie in t's room.
// TRLC-LINKS: REQ-DSO-141
func scoresIn[T uint8 | float32](t *gateTpl, sig []T, lo, hi int) *scores {
	n := hi - lo + 1
	m := &t.room
	if cap(m.v) < n {
		m.v, m.tol = make([]float64, n), make([]float64, n)
	}
	s := &scores{v: m.v[:n], tol: m.tol[:n], exact: func(k int) float64 { return score(t, sig, lo+k) }}
	if n*t.L <= directWork {
		for k := range n {
			s.v[k], s.tol[k] = s.exact(k), 0
		}
		return s
	}
	in := sig[lo : hi+t.L]
	mid := 0.0 // taken off, it leaves the sums their digits; the template's mean is 0
	for _, v := range in {
		mid += float64(v)
	}
	mid = math.Round(mid / float64(len(in)))
	if m.tr == nil {
		size := 1024
		for size < 4*t.L {
			size *= 2
		}
		m.tr, m.ti, m.re, m.im = make([]float64, size), make([]float64, size), make([]float64, size), make([]float64, size)
		copy(m.tr, t.data)
		framecalc.FFT(m.tr, m.ti)
	}
	tr, ti, re, im := m.tr, m.ti, m.re, m.im
	size := len(tr)
	step := size - t.L + 1 // the places a transform gives
	for from := 0; from < n; from += 2 * step {
		// two stretches at once, the real and the imaginary part
		off := math.Sqrt(stretch(re, in, from, mid)+stretch(im, in, from+step, mid)) * scoreTol
		framecalc.FFT(re, im)
		for i := range re { // by the template's conjugate, the parts swapped: the same transform goes back
			a, b := re[i], im[i]
			re[i], im[i] = b*tr[i]-a*ti[i], a*tr[i]+b*ti[i]
		}
		framecalc.FFT(re, im)
		for k := from; k < min(from+2*step, n); k++ {
			dot := im
			at := k - from
			if at >= step {
				dot, at = re, at-step
			}
			s.v[k], s.tol[k] = dot[at]/float64(size), off
		}
	}
	// each place's own length, from sums that run along; whole codes, they are exact
	sum, sq := 0.0, 0.0
	for _, v := range in[:t.L] {
		d := float64(v) - mid
		sum, sq = sum+d, sq+d*d
	}
	for k := range n {
		if k > 0 {
			d, o := float64(in[k+t.L-1])-mid, float64(in[k-1])-mid
			sum, sq = sum+d-o, sq+d*d-o*o
		}
		if ss := sq - sum*sum/float64(t.L); ss > 1e-3 {
			r := 1 / math.Sqrt(ss)
			s.v[k], s.tol[k] = s.v[k]*r/t.norm, s.tol[k]*r+scoreTol
		} else { // one level throughout: two in it are ss = 1 - 1/t.L at the least
			s.v[k], s.tol[k] = 0, 0
		}
	}
	return s
}

// stretch fills dst with the samples of in from place from, mid taken off, and
// zeros past its end, and is their energy.
// TRLC-LINKS: REQ-DSO-141
func stretch[T uint8 | float32](dst []float64, in []T, from int, mid float64) (energy float64) {
	n := 0
	if from < len(in) {
		n = min(len(dst), len(in)-from)
		for i, v := range in[from : from+n] {
			d := float64(v) - mid
			dst[i] = d
			energy += d * d
		}
	}
	clear(dst[n:])
	return energy
}

// lagScores are the scores of x, its mean taken off, against itself at the lags
// 0 to most.
// TRLC-LINKS: REQ-DSO-141
func lagScores(x []float64, most int) *scores {
	w := len(x)
	s := &scores{v: make([]float64, most+1), tol: make([]float64, most+1), exact: func(lag int) float64 {
		dot, ea, eb := 0.0, 0.0, 0.0
		for i, b := range x[lag:] {
			a := x[i]
			p := a * b
			dot += p
			qa := a * a
			ea += qa
			qb := b * b
			eb += qb
		}
		if den := math.Sqrt(ea * eb); den > 0 {
			return dot / den
		}
		return 0
	}}
	if w*(most+1) <= directWork {
		for k := range s.v {
			s.v[k] = s.exact(k)
		}
		return s
	}
	size := 1024
	for size < w+most+1 {
		size *= 2
	}
	re, im := make([]float64, size), make([]float64, size)
	copy(re, x)
	framecalc.FFT(re, im)
	energy := 0.0
	for i := range re {
		re[i], im[i] = re[i]*re[i]+im[i]*im[i], 0
	}
	framecalc.FFT(re, im) // a real, even spectrum: forth is back
	for _, v := range x {
		energy += v * v
	}
	ea, eb := energy, energy // of all but the last and all but the first lag samples
	for lag := range s.v {
		if lag > 0 {
			ea -= x[w-lag] * x[w-lag]
			eb -= x[lag-1] * x[lag-1]
		}
		if min(ea, eb) <= 1e-9*energy {
			s.v[lag] = s.exact(lag)
			continue
		}
		r := 1 / math.Sqrt(ea*eb)
		s.v[lag], s.tol[lag] = re[lag]/float64(size)*r, scoreTol*(energy*r+1)
	}
	return s
}
