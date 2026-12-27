// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"math"
	"math/rand"
	"slices"
	"sync"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// The spectrum as it was before its tables and working rooms were kept
// between frames: the oracle today's matches bit for bit.

// TRLC-LINKS: REQ-DSO-070
func magsRef(samples []float64) ([]float64, float64, int) {
	n := len(samples)
	half := n / 2
	win, cos, sin := make([]float64, n), make([]float64, half), make([]float64, half)
	for i := range win {
		win[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1))
	}
	for k := range cos {
		cos[k], sin[k] = math.Cos(2*math.Pi*float64(k)/float64(n)), math.Sin(2*math.Pi*float64(k)/float64(n))
	}
	var mean float64
	for _, v := range samples {
		mean += v
	}
	mean /= float64(n)
	zr, zi := make([]float64, half), make([]float64, half)
	for k := range half {
		zr[k] = (samples[2*k] - mean) * win[2*k]
		zi[k] = (samples[2*k+1] - mean) * win[2*k+1]
	}
	fftRef(zr, zi)
	mags := make([]float64, half)
	peak, peakK := 1e-9, 1
	for k := range half {
		j := half - k
		if k == 0 {
			j = 0
		}
		er, ei := (zr[k]+zr[j])/2, (zi[k]-zi[j])/2
		or, oi := (zi[k]+zi[j])/2, (zr[j]-zr[k])/2
		c, s := cos[k], sin[k]
		mags[k] = hypotFinite(er+c*or+s*oi, ei+c*oi-s*or)
		if k >= 1 && mags[k] > peak {
			peak, peakK = mags[k], k
		}
	}
	return mags, peak, peakK
}

// TRLC-LINKS: REQ-DSO-070
func blockMeansRef(src []uint8, n, stride int) []float64 {
	out := make([]float64, n)
	for i := range out {
		sum := 0
		for _, v := range src[i*stride : (i+1)*stride] {
			sum += int(v)
		}
		out[i] = float64(sum) / float64(stride)
	}
	return out
}

// TRLC-LINKS: REQ-DSO-070
func resampleRef(src []uint8, n int) []float64 {
	out := make([]float64, n)
	k := float64(len(src)-1) / float64(n-1)
	for i := range out {
		x := float64(i) * k
		j := int(x)
		p := int((x-float64(j))*fillPhases + 0.5)
		for q := range fillTaps {
			at := j + p/fillPhases + q - fillTaps/2 + 1
			out[i] += fillTable().taps[p%fillPhases*fillTaps+q] * float64(src[min(max(at, 0), len(src)-1)])
		}
	}
	return out
}

// TRLC-LINKS: REQ-DSO-070
func specOfStepRef(samples []float64, stride, pair, valid int, step, sampleS, bw float64) Spec {
	n := len(samples)
	mags, peak, peakK := magsRef(samples)
	if valid > 0 {
		mags = mags[:min(n/2, int(float64(n)*step/2))]
	}
	if loss := (lossKey{n: n, mean: stride / pair, valid: valid}).loss(); loss != nil {
		peak, peakK = 1e-9, 1
		for k := range mags {
			if mags[k] /= loss[k]; k > 0 && mags[k] > peak {
				peak, peakK = mags[k], k
			}
		}
	}
	sp := Spec{Mags: mags, N: n, Stride: stride, Peak: peak, PeakK: peakK}
	if sampleS > 0 {
		sp.EffNyq = 0.5 / sampleS / step
		sp.BinHz = sp.EffNyq / float64(n/2)
		sp.SpanHz = sp.EffNyq
		if valid > 0 {
			sp.EffNyq, sp.SpanHz = 0.5/sampleS, float64(len(mags))*sp.BinHz
		}
		if bw > 0 && bw < sp.EffNyq {
			kb := min(len(mags), max(4, int(math.Ceil(bw/sp.BinHz))))
			sp.Mags, sp.SpanHz, sp.Peak, sp.PeakK = mags[:kb], float64(kb)*sp.BinHz, 1e-9, 1
			for k := 1; k < kb; k++ {
				if mags[k] > sp.Peak {
					sp.Peak, sp.PeakK = mags[k], k
				}
			}
		}
	}
	return sp
}

// TRLC-LINKS: REQ-DSO-070
func spectrumRef(f *sample.Frame, ch int, sampleS float64) (Spec, bool) {
	if f == nil || f.Flags.Has(sample.Envelope) || f.Content == sample.PeakPairs || ch < 0 || ch >= len(f.Traces) || len(codes8(f, ch)) == 0 {
		return Spec{}, false
	}
	valid := Valid(f)
	if len(codes8(f, ch)) < valid {
		return Spec{}, false
	}
	n := 1
	for n*2 <= valid/EnvPair(f) && n < MaxFFT {
		n <<= 1
	}
	if n < 16 {
		return Spec{}, false
	}
	if EnvPair(f) == 1 && valid > n && 2*n <= MaxFFT {
		return specOfStepRef(resampleRef(Channel(f, ch, valid), 2*n), 1, 1, valid, float64(valid-1)/float64(2*n-1), sampleS, f.Cond.BandwidthHz), true
	}
	stride := PairStride(f, valid/n)
	return specOfStepRef(blockMeansRef(Channel(f, ch, valid), n, stride), stride, EnvPair(f), 0, float64(stride), sampleS, f.Cond.BandwidthHz), true
}

// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
func spectrumRowsRef(f *sample.Frame, ch int, sampleS float64) []Spec {
	full, ok := spectrumRef(f, ch, sampleS)
	if !ok {
		return nil
	}
	src := Channel(f, ch, Valid(f))
	n := full.N
	if n > len(src) {
		n /= 2
	}
	k := n / RowFFT
	if k < 2 {
		return []Spec{full}
	}
	seg := RowFFT * full.Stride
	out := make([]Spec, 0, k)
	for i := range k {
		out = append(out, specOfStepRef(blockMeansRef(src[i*seg:(i+1)*seg], RowFFT, full.Stride), full.Stride, EnvPair(f), 0, float64(full.Stride), sampleS, f.Cond.BandwidthHz))
	}
	return out
}

// sameSpec reports two spectra equal to the last bit.
// TRLC-LINKS: REQ-DSO-070
func sameSpec(a, b Spec) bool {
	bits := math.Float64bits
	return a.N == b.N && a.Stride == b.Stride && a.PeakK == b.PeakK && bits(a.Peak) == bits(b.Peak) &&
		bits(a.EffNyq) == bits(b.EffNyq) && bits(a.SpanHz) == bits(b.SpanHz) && bits(a.BinHz) == bits(b.BinHz) &&
		slices.EqualFunc(a.Mags, b.Mags, func(x, y float64) bool { return bits(x) == bits(y) })
}

// refFrame is a random two-channel record of n samples: tones in noise,
// noise alone, or codes held flat.
// TRLC-LINKS: REQ-DSO-070
func refFrame(r *rand.Rand, n int) *sample.Frame {
	f := &sample.Frame{WinPoints: n, SampleS: math.Exp(r.Float64()*12 - 21), Traces: make([]sample.Trace, 2)}
	for ch := range f.Traces {
		c := make([]uint8, n)
		amp, noise, w := float64(r.Intn(3)*50), float64(r.Intn(3)*20), r.Float64()*3
		for i := range c {
			c[i] = uint8(min(max(128+amp*math.Sin(w*float64(i))+noise*r.NormFloat64(), 0), 255))
		}
		f.Traces[ch] = sample.Trace{Ch: ch, Codes8: c, Valid: n}
	}
	return f
}

// Mags gives the first version's bits at every length, and leaves its input
// alone; twice over, so kept tables and used rooms are met too.
// TRLC-LINKS: REQ-DSO-070
func TestMagsIsTheReference(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	for range 3 {
		for n := 2; n <= 2*MaxFFT; n *= 2 { // past MaxFFT too: nothing is kept there
			x := make([]float64, n)
			for i := range x {
				x[i] = 128 + 40*r.NormFloat64()
			}
			in := slices.Clone(x)
			mags, peak, peakK := Mags(x)
			want, wantPeak, wantK := magsRef(in)
			if !sameSpec(Spec{Mags: mags, Peak: peak, PeakK: peakK}, Spec{Mags: want, Peak: wantPeak, PeakK: wantK}) {
				t.Fatalf("n %d: not the reference's bits", n)
			}
			if !slices.Equal(x, in) {
				t.Fatalf("n %d: the samples were changed", n)
			}
		}
	}
}

// Spectrum and SpectrumRows give the first version's bits for every
// transform length, records between and past the powers of two, peak pairs
// and a decimated capture's filter bandwidth.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
func TestSpectrumIsTheReference(t *testing.T) {
	r := rand.New(rand.NewSource(12))
	var buf RowBuf
	sizes := map[int]bool{}
	check := func(f *sample.Frame) {
		t.Helper()
		for ch := range f.Traces {
			got, ok := Spectrum(f, ch, f.SampleS)
			want, wantOK := spectrumRef(f, ch, f.SampleS)
			if ok != wantOK || !sameSpec(got, want) {
				t.Fatalf("%d samples, content %v, ch %d: spectrum differs", Valid(f), f.Content, ch)
			}
			sizes[got.N] = true
			rows, wantRows := SpectrumRows(f, ch, f.SampleS, &buf), spectrumRowsRef(f, ch, f.SampleS)
			if !slices.EqualFunc(rows, wantRows, sameSpec) {
				t.Fatalf("%d samples, content %v, ch %d: %d rows differ from %d", Valid(f), f.Content, ch, len(rows), len(wantRows))
			}
		}
	}
	for n := 8; n <= 4*MaxFFT; n *= 2 {
		for _, valid := range []int{n, n + 1, n + r.Intn(n), 2*n - 1} {
			f := refFrame(r, valid)
			check(f)
			f.Cond.BandwidthHz = r.Float64() * 0.6 / f.SampleS
			check(f)
			f.SampleS = 0
			check(f)
		}
		f := refFrame(r, n)
		f.Content = sample.PeakPairs
		check(f)
	}
	for n := 16; n <= MaxFFT; n *= 2 {
		if !sizes[n] {
			t.Errorf("no spectrum of %d points was compared", n)
		}
	}
}

// Displays, a screen grab and waterfalls at once, of different frames and
// lengths: each gets its own frame's spectrum whole, and one kept while
// later ones are taken stays as it was.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
func TestSpectraAtOnce(t *testing.T) {
	r := rand.New(rand.NewSource(13))
	type job struct {
		f    *sample.Frame
		want [2]Spec
		rows [2][]Spec
	}
	var jobs []job
	for i, n := range []int{100, 1000, 2048, 3000, 4096, 5000, 8192, 20000} {
		j := job{f: refFrame(r, n)}
		j.f.Seq = uint64(9000 + i)
		for ch := range 2 {
			j.want[ch], _ = spectrumRef(j.f, ch, j.f.SampleS)
			j.rows[ch] = spectrumRowsRef(j.f, ch, j.f.SampleS)
		}
		jobs = append(jobs, j)
	}
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Go(func() {
			var buf RowBuf
			var kept, keptWant Spec
			for i := range 60 {
				j, ch := jobs[(i*(g+1)+g)%len(jobs)], i%2
				if sp, ok := Spectrum(j.f, ch, j.f.SampleS); !ok || !sameSpec(sp, j.want[ch]) {
					t.Errorf("%d samples: not the frame's spectrum", Valid(j.f))
				} else if i%7 == 0 {
					kept, keptWant = sp, j.want[ch]
				}
				if rows := SpectrumRows(j.f, ch, j.f.SampleS, &buf); !slices.EqualFunc(rows, j.rows[ch], sameSpec) {
					t.Errorf("%d samples: not the frame's rows", Valid(j.f))
				}
				if !sameSpec(kept, keptWant) {
					t.Error("a kept spectrum changed")
				}
			}
		})
	}
	wg.Wait()
}

// Nothing but its result is allocated for a spectrum, nothing at all for
// waterfall rows, and the tables kept stay few whatever lengths come by.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
func TestSpectrumRoomIsKept(t *testing.T) {
	for n := 2; n <= 4*MaxFFT; n *= 2 {
		Mags(make([]float64, n))
	}
	bytes := 0
	for _, tab := range magsCache.last {
		bytes += 8 * (len(tab.win) + len(tab.cos) + len(tab.sin))
	}
	for i := range fftLevels {
		if tw := fftLevels[i].Load(); tw != nil {
			bytes += 8 * (len(tw.re) + len(tw.im))
		}
	}
	if bytes > 288<<10 {
		t.Errorf("%d bytes of tables kept", bytes)
	}
	if raceBuild {
		t.Skip("the race detector's pool drops buffers")
	}
	f := refFrame(rand.New(rand.NewSource(14)), 20000)
	var buf RowBuf
	if n := testing.AllocsPerRun(50, func() { SpectrumRows(f, 0, f.SampleS, &buf) }); n >= 1 {
		t.Errorf("waterfall rows: %v allocations", n)
	}
	if n := testing.AllocsPerRun(50, func() { Spectrum(f, 0, f.SampleS) }); n >= 2 {
		t.Errorf("a spectrum: %v allocations, want its magnitudes alone", n)
	}
}
