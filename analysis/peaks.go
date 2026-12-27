// ENGMODEL-OWNER-UNIT: FU-DSO-ANALYSIS

package analysis

// Spectral peaks for the SPECTRUM workspace's peak table, harmonics and THD.
// The peak search is the web's (peaks.js detectPeaks, held together by
// TestPeaksJSParity); harmonics and THD are new on both surfaces.

import (
	"cmp"
	"math"
	"slices"

	"github.com/labeth/open-dso-core/framecalc"
)

const (
	// PeakFloorDB is how far below the spectrum's strongest bin a local
	// maximum may lie and still be a peak (peaks.js floorDb).
	PeakFloorDB = -50.0

	// MaxHarmonic is the highest harmonic numbered and counted in the THD.
	MaxHarmonic = 10
)

// Peak is one spectral peak.
//
// DB is the tone's level, in the spectrum's own dB units: the peak bin's
// level corrected for its window's scalloping at the refined frequency. A tone
// between two bins reads up to 1.42 dB low in its bin through a Hann window
// and 3.92 dB through none; corrected it reads within 0.06 dB (the parabola's
// own vertex would read up to 0.32 dB high). peaks.js shows the bin level,
// which is db[Bin].
// TRLC-LINKS: REQ-DSO-216
type Peak struct {
	Freq  float64 // Hz, parabola-refined: (Bin + offset) * binHz
	DB    float64 // the tone's level
	RelDB float64 // DB less the largest peak's DB (0 for the largest)
	Bin   int     // the local maximum's bin
	Harm  int     // harmonic number set by Harmonics: 1 the fundamental, 0 none
}

// windowGain is a window's response to a tone d bins (|d| <= 0.5) from a bin,
// relative to a tone on the bin: Hann sinc(d) / (1 - d^2), none sinc(d). The
// flat top's is within 0.01 dB of 1, which is what it is for.
// TRLC-LINKS: REQ-DSO-216
func windowGain(w framecalc.Window, d float64) float64 {
	if d == 0 || w == framecalc.FlatTop {
		return 1
	}
	sinc := math.Sin(math.Pi*d) / (math.Pi * d)
	if w == framecalc.Rectangular {
		return sinc
	}
	return sinc / (1 - d*d)
}

// peakOffset is how far (in bins) a tone lies from its peak bin of level b,
// between neighbours of levels a and c (dB): the parabola through the three,
// or, without a window, whose two bins a tone lies between stand in the ratio
// of its distances to them, that ratio.
// TRLC-LINKS: REQ-DSO-216
func peakOffset(w framecalc.Window, a, b, c float64) float64 {
	d := 0.5 * (a - c) / (a - 2*b + c) // within +-0.5 at a local maximum
	if w == framecalc.Rectangular {
		r := math.Pow(10, (math.Max(a, c)-b)/20)
		d = math.Copysign(r/(1+r), c-a)
	}
	if !finite(d) || math.Abs(d) > 1 {
		return 0
	}
	if w == framecalc.FlatTop {
		return flatOffset(d)
	}
	return d
}

// flatSteps is the steps of flatOffsets to half a bin.
const flatSteps = 20

// flatOffsets is the parabola's answer for a tone 0, 1/40 .. 1/2 bin from its
// peak bin through the flat top: the parabola does not fit that window's shape
// and put a tone up to 0.14 bin off.
var flatOffsets = func() (t [flatSteps + 1]float64) {
	a := [5]float64{0.21557895, -0.41663158, 0.277263158, -0.083578947, 0.006947368} // the cosines of framecalc's window
	lvl := func(d float64) float64 {
		s := a[0] / d
		for j := 1; j < len(a); j++ {
			s += a[j] * d / (d*d - float64(j*j))
		}
		return math.Log(math.Abs(math.Sin(math.Pi*d) * s))
	}
	for i := 1; i <= flatSteps; i++ {
		d := float64(i) / (2 * flatSteps)
		l, b, c := lvl(d+1), lvl(d), lvl(d-1)
		t[i] = 0.5 * (l - c) / (l - 2*b + c)
	}
	return t
}()

// flatOffset is the place of a tone the parabola puts at d through the flat top.
// TRLC-LINKS: REQ-DSO-216
func flatOffset(d float64) float64 {
	m, i := math.Abs(d), 1
	for i < flatSteps && flatOffsets[i] < m {
		i++
	}
	at := (float64(i-1) + (m-flatOffsets[i-1])/(flatOffsets[i]-flatOffsets[i-1])) / (2 * flatSteps)
	return math.Copysign(math.Min(0.5, at), d)
}

// Peaks finds the peaks of a Hann-windowed spectrum: WindowPeaks.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-070
func Peaks(db []float64, binHz float64, maxPeaks int) []Peak {
	return WindowPeaks(db, binHz, maxPeaks, framecalc.Hann)
}

// WindowPeaks finds up to maxPeaks peaks in a magnitude spectrum db (dB, bin k at
// k*binHz) taken with window w, as the web does (peaks.js detectPeaks): a bin above its two
// neighbours on each side (bin 1, next to DC, above bin 0 and its two
// neighbours above it: a tone with one period in the window) and less than
// 50 dB below the strongest bin, its
// frequency refined from the bin and its neighbours (peakOffset). The
// strongest maxPeaks are kept and returned in frequency order, which holds
// still frame to frame where a magnitude ranking would jitter.
// TRLC-LINKS: REQ-DSO-216, REQ-DSO-070
func WindowPeaks(db []float64, binHz float64, maxPeaks int, w framecalc.Window) []Peak {
	if maxPeaks <= 0 || len(db) < 5 {
		return nil
	}
	top := math.Inf(-1)
	for _, v := range db {
		if v > top {
			top = v
		}
	}
	if math.IsInf(top, 0) {
		return nil // nothing finite, or an infinite bin no level is relative to
	}
	floor := top + PeakFloorDB
	var buf [128]Peak // nearly every spectrum's: only the ones returned are kept
	ps := buf[:0]
	for k := 1; k < len(db)-2; k++ {
		b := db[k]
		// The floor first: most bins of a spectrum lie under it (the tests
		// have no side effects, so their order changes nothing else).
		if !(b > floor && b > db[k-1] && b >= db[k+1] && (k < 2 || b > db[k-2]) && b >= db[k+2]) {
			continue
		}
		d := peakOffset(w, db[k-1], b, db[k+1])
		lvl := b - 20*math.Log10(windowGain(w, math.Max(-0.5, math.Min(0.5, d))))
		ps = append(ps, Peak{Freq: (float64(k) + d) * binHz, DB: lvl, Bin: k})
	}
	// the strongest first by bin level (the web's ranking), then by frequency
	slices.SortStableFunc(ps, func(a, b Peak) int { return cmp.Compare(db[b.Bin], db[a.Bin]) })
	if len(ps) > maxPeaks {
		ps = ps[:maxPeaks]
	}
	slices.SortStableFunc(ps, func(a, b Peak) int { return cmp.Compare(a.Freq, b.Freq) })
	best := math.Inf(-1)
	for _, p := range ps {
		best = math.Max(best, p.DB)
	}
	for i := range ps {
		ps[i].RelDB = ps[i].DB - best
	}
	if len(ps) == 0 {
		return nil
	}
	return append(make([]Peak, 0, len(ps)), ps...)
}

// THD is the harmonic distortion of a peak list.
// TRLC-LINKS: REQ-DSO-216
type THD struct {
	F0   float64 // the fundamental (Hz) the harmonics were counted against
	Fund int     // the fundamental's index in the peak list, -1 when no peak sits on F0
	N    int     // harmonics found among H2..H10
	Pct  float64 // THD in percent of the fundamental, NaN when no harmonic was found
	DB   float64 // the same as a level ratio, 20*log10(Pct/100)
}

// Harmonics numbers the peaks that sit on multiples of the fundamental f0 and
// returns the THD from H2..H10: the root sum of their powers relative to the
// fundamental. f0 <= 0 takes the largest peak as the fundamental; a measured
// frequency may be passed instead. A peak is harmonic n when it lies within
// 1.5 bins (or 1 % of n*f0, if wider) of n*f0; of several, the strongest. It
// sets ps[i].Harm in place (0 for the others). The bin width is recovered
// from the peaks themselves (Freq/Bin of the highest bin).
// TRLC-LINKS: REQ-DSO-216
func Harmonics(ps []Peak, f0 float64) THD {
	t := THD{F0: f0, Fund: -1, Pct: math.NaN(), DB: math.NaN()}
	for i := range ps {
		ps[i].Harm = 0
	}
	if !(f0 > 0) || math.IsInf(f0, 0) {
		strongest := -1
		for i, p := range ps {
			if finite(p.DB) && p.Freq > 0 && finite(p.Freq) && (strongest < 0 || p.DB > ps[strongest].DB) { //nolint:gosec // strongest is an index of ps once set
				strongest = i
			}
		}
		if strongest < 0 {
			return t
		}
		f0 = ps[strongest].Freq
		t.F0 = f0
	}
	binHz, topBin := 0.0, 0
	for _, p := range ps {
		if p.Bin > topBin && p.Freq > 0 && finite(p.Freq) {
			binHz, topBin = p.Freq/float64(p.Bin), p.Bin
		}
	}
	var best [MaxHarmonic + 1]int
	for n := range best {
		best[n] = -1
	}
	for i, p := range ps {
		if !finite(p.Freq) || !finite(p.DB) {
			continue
		}
		n := jsRound(p.Freq / f0)
		if !(n >= 1 && n <= MaxHarmonic) {
			continue
		}
		if math.Abs(p.Freq-n*f0) > math.Max(1.5*binHz, 0.01*n*f0) {
			continue
		}
		if k := int(n); best[k] < 0 || p.DB > ps[best[k]].DB {
			best[k] = i
		}
	}
	for n, i := range best {
		if i >= 0 {
			ps[i].Harm = n
		}
	}
	t.Fund = best[1]
	if t.Fund < 0 {
		return t
	}
	sum := 0.0
	for n := 2; n <= MaxHarmonic; n++ {
		if i := best[n]; i >= 0 {
			sum += math.Pow(10, (ps[i].DB-ps[t.Fund].DB)/10)
			t.N++
		}
	}
	if t.N > 0 {
		t.Pct = 100 * math.Sqrt(sum)
		t.DB = 10 * math.Log10(sum)
	}
	return t
}
