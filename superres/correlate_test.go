// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERRES

package superres

import (
	"math"
	"math/rand"
	"reflect"
	"testing"
)

// The plain sums the searches are held against, as the scope had them.

// TRLC-LINKS: REQ-DSO-141
func (st *Stack) plainAmbientMax(ref []float32) float64 {
	t := st.gtpl
	L, n := t.L, st.N
	best, prev, prev2 := 0.0, -2.0, -2.0
	for loc := 0; loc <= n-L; loc++ {
		mean := 0.0
		for i := range L {
			mean += float64(ref[loc+i])
		}
		mean /= float64(L)
		dot, ss := 0.0, 0.0
		for i := range L {
			s := float64(ref[loc+i]) - mean
			p := t.data[i] * s // materialize
			dot += p
			q := s * s
			ss += q
		}
		den := t.norm * math.Sqrt(ss)
		sc := 0.0
		if den > 0 {
			sc = dot / den
		}
		if prev > prev2 && prev >= sc {
			ploc := loc - 1
			d := ploc - st.GateLo
			if d < 0 {
				d = -d
			}
			if d >= L>>1 && prev < 0.93 && prev > best {
				best = prev
			}
		}
		prev2 = prev
		prev = sc
	}
	return best
}

// TRLC-LINKS: REQ-DSO-141
func plainDetectPeriod(ref []float32, lo, hi int) int {
	W := hi - lo
	if W < 32 {
		return 0
	}
	mean := 0.0
	for i := lo; i < hi; i++ {
		mean += float64(ref[i])
	}
	mean /= float64(W)
	x := make([]float64, W)
	for i := range W {
		x[i] = float64(ref[lo+i]) - mean
	}
	minLag, maxLag := 8, W>>1
	prev, rising, dipped := -2.0, false, false
	for lag := minLag; lag <= maxLag; lag++ {
		dot, ea, eb := 0.0, 0.0, 0.0
		m := W - lag
		for i := range m {
			a, b := x[i], x[i+lag]
			p := a * b
			dot += p
			qa := a * a
			ea += qa
			qb := b * b
			eb += qb
		}
		den := math.Sqrt(ea * eb)
		r := 0.0
		if den > 0 {
			r = dot / den
		}
		// A SQUARE stays highly self-correlated across its flat tops, so the raw
		// "first peak > 0.5" fires at lag ~8 (the main lobe) → a bogus tiny period.
		// Require the autocorrelation to DIP below 0.3 first (proof we crossed a
		// half-period); the first strong peak AFTER that is the true fundamental.
		if r < 0.3 {
			dipped = true
		}
		if dipped && rising && r < prev && prev > 0.5 {
			return lag - 1
		}
		rising = r > prev
		prev = r
	}
	return 0
}

// TRLC-LINKS: REQ-DSO-141
func (st *Stack) plainGateFind(sig []uint8, base, radius int) []hit {
	t := st.gtpl
	if t == nil {
		return nil
	}
	L, data, tnorm, n := t.L, t.data, t.norm, st.N
	lo, hi := 0, n-L
	if radius > 0 {
		c := st.GateLo + base
		lo = max(c-radius, 0)
		hi = min(c+radius, n-L)
	}
	if hi < lo {
		return nil
	}
	M := hi - lo + 1
	ncc := make([]float64, M)
	// The window's sum runs along with it: whole codes, so the integer sum
	// is exactly the float sum the mean took sample by sample.
	run := 0
	for i := range L {
		run += int(sig[lo+i])
	}
	for loc := lo; loc <= hi; loc++ {
		if loc > lo {
			run += int(sig[loc+L-1]) - int(sig[loc-1])
		}
		mean := float64(run)
		mean /= float64(L)
		dot, ss := 0.0, 0.0
		for i := range L {
			s := float64(sig[loc+i]) - mean
			p := data[i] * s // materialize
			dot += p
			q := s * s
			ss += q
		}
		den := tnorm * math.Sqrt(ss)
		sc := 0.0
		if den > 0 {
			sc = dot / den
		}
		ncc[loc-lo] = sc
	}
	floor := st.AdaptFloor
	if floor == 0 {
		floor = st.MinMatch
	}
	if floor == 0 {
		floor = 0.8
	}
	minSep := max(L>>1, 1)
	var hits []hit
	lastLoc := -(1 << 30)
	for k := range M {
		sc := ncc[k]
		if sc < floor {
			continue
		}
		if k > 0 && ncc[k-1] >= sc {
			continue
		}
		if k+1 < M && ncc[k+1] > sc {
			continue
		}
		loc := lo + k
		if loc-lastLoc < minSep {
			continue
		}
		if !t.segMatch(sig, loc) { // partial/mixed match → not a hit
			continue
		}
		delta := 0.0
		if k > 0 && k+1 < M {
			yl, y0, yr := ncc[k-1], sc, ncc[k+1]
			t2 := 2 * y0 // materialize (no FMA fuse of yl - 2*y0)
			den2 := yl - t2 + yr
			if den2 < 0 {
				num := 0.5 * (yl - yr)
				delta = num / den2
				if delta > 0.5 {
					delta = 0.5
				} else if delta < -0.5 {
					delta = -0.5
				}
			}
		}
		hits = append(hits, hit{loc: loc, score: sc, delta: delta})
		lastLoc = loc
	}
	return hits
}

// testSignals are n codes of the kinds a scope is shown, from r.
// TRLC-LINKS: REQ-DSO-141
func testSignals(n int, r *rand.Rand) map[string][]uint8 {
	period := float64(n) / (2.3 + 12*r.Float64())
	bits := make([]bool, n)
	for i := range bits {
		bits[i] = r.Intn(2) == 1
	}
	step := max(int(period/7), 1)
	of := func(noise float64, f func(i int) float64) []uint8 {
		s := make([]uint8, n)
		for i := range s {
			s[i] = uint8(max(0, min(255, math.Round(128+f(i)+noise*r.NormFloat64()))))
		}
		return s
	}
	square := func(i int) float64 { return math.Copysign(70, math.Sin(2*math.Pi*float64(i)/period)) }
	pulse := func(i int) float64 {
		if i > n/3 && i < n/3+n/40+4 {
			return 90
		}
		return -40
	}
	return map[string][]uint8{
		"sine":         of(1.5, func(i int) float64 { return 60 * math.Sin(2*math.Pi*float64(i)/period) }),
		"square":       of(1, square),
		"clean square": of(0, square),
		"pulse":        of(.4, pulse),
		"clean pulse":  of(0, pulse),
		"bits": of(1, func(i int) float64 {
			if bits[i/step] {
				return 50
			}
			return -50
		}),
		"noise": of(20, func(int) float64 { return 0 }),
		"flat":  of(0, func(int) float64 { return 9 }),
	}
}

// The searches by transforms find what the plain sums find, to the last bit.
// TRLC-LINKS: REQ-DSO-141
func TestTheFastSearchesFindWhatThePlainSumsDo(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	found := 0
	for _, n := range []int{40, 700, 2048, 5000} {
		for name, sig := range testSignals(n, r) {
			ref := make([]float32, n)
			for i, v := range sig {
				ref[i] = float32(v)
			}
			lo := r.Intn(n / 8)
			hi := n - r.Intn(n/8)
			if got, want := detectPeriod(ref, lo, hi), plainDetectPeriod(ref, lo, hi); got != want {
				t.Errorf("%s of %d: a period of %d, the sums find %d", name, n, got, want)
			}
			for _, wide := range []int{n / 9, n / 3, n * 3 / 4} {
				st := New(n, 4)
				st.GateLo = r.Intn(n - wide)
				st.gtpl = gateTemplate(ref, st.GateLo, st.GateLo+wide)
				if st.gtpl == nil {
					continue
				}
				if got, want := st.ambientMax(ref), st.plainAmbientMax(ref); got != want {
					t.Errorf("%s of %d, gate %d: ambient %v, the sums find %v", name, n, wide, got, want)
				}
				next := append(append([]uint8(nil), sig[n/11:]...), sig[:n/11]...)
				for _, radius := range []int{0, n / 5} {
					got, want := st.gateFind(next, 3, radius), st.plainGateFind(next, 3, radius)
					found += len(want)
					if !reflect.DeepEqual(got, want) {
						t.Errorf("%s of %d, gate %d, radius %d: hits %v, the sums find %v", name, n, wide, radius, got, want)
					}
				}
			}
		}
	}
	if found < 50 {
		t.Errorf("only %d hits to compare", found)
	}
}

// A long search sums a few places one by one, not all: its work does not grow
// with the square of the span.
// TRLC-LINKS: REQ-DSO-141
func TestALongSearchSumsFewPlaces(t *testing.T) {
	const n = 16384
	for name, sig := range testSignals(n, rand.New(rand.NewSource(3))) {
		x, ref := make([]float64, n), make([]float32, n)
		mean := 0.0
		for i, v := range sig {
			ref[i] = float32(v)
			mean += float64(v) / n
		}
		for i, v := range sig {
			x[i] = float64(v) - mean
		}
		lags := lagScores(x, n/2)
		firstPeriod(lags, 8, n/2)
		if name != "flat" && lags.summed > 40 {
			t.Errorf("%s: %d of %d lags summed", name, lags.summed, n/2)
		}
		tpl := gateTemplate(ref, n/4, n/2)
		if tpl == nil {
			continue
		}
		s := scoresIn(tpl, sig, 0, n-tpl.L)
		for k := 1; k < len(s.v)-1; k++ {
			if !s.below(k, .8) && s.less(k-1, k) && !s.less(k, k+1) {
				s.at(k)
			}
		}
		if s.summed > 40 {
			t.Errorf("%s: %d of %d places summed", name, s.summed, len(s.v))
		}
	}
}

// TRLC-LINKS: REQ-DSO-141
func BenchmarkDetectPeriodLong(b *testing.B) {
	sig := testSignals(16384, rand.New(rand.NewSource(3)))["sine"]
	for b.Loop() {
		DetectPeriodU8(sig, 0, len(sig))
	}
}
