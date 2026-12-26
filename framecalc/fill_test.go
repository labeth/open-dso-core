// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// toneFrame is n samples at 500 MS/s of tones of the frequencies and
// amplitudes (codes) given, rounded to codes.
// TRLC-LINKS: REQ-DSO-070
func toneFrame(n int, hz, amp []float64) *sample.Frame {
	c := make([]uint8, n)
	for i := range c {
		v := 128.0
		for j := range hz {
			v += amp[j] * math.Sin(2*math.Pi*hz[j]*float64(i)*2e-9+.4)
		}
		c[i] = uint8(math.Round(v))
	}
	return &sample.Frame{SampleS: 2e-9, WinPoints: n, Traces: []sample.Trace{{Codes8: c, Valid: n}}}
}

// around is the level (codes) and place (Hz) of the largest bin within a few
// bins of hz.
// TRLC-LINKS: REQ-DSO-070
func around(sp Spec, hz float64) (amp float64) {
	k := int(hz/sp.BinHz + .5)
	for b := max(k-3, 0); b <= min(k+3, len(sp.Mags)-1); b++ {
		amp = math.Max(amp, 4*sp.Mags[b]/float64(sp.N))
	}
	return amp
}

// At 500 ns and 1 us/div the record is 5512 samples at 500 MS/s, on 8192
// points: its spectrum shows the record's rate and ends at half of it, a tone
// reads right anywhere in it, and nothing stands there that the signal lacks.
// TRLC-LINKS: REQ-DSO-070, REQ-DSO-216
func TestAResampledRecordsSpectrum(t *testing.T) {
	withWindow(FlatTop, func() {
		for _, n := range []int{5512, 2756, 2000, 5000, 7900} {
			for _, hz := range []float64{5e6, 50e6, 100e6, 150e6, 200e6, 215e6} {
				sp, ok := Spectrum(toneFrame(n, []float64{hz}, []float64{100}), 0, 2e-9)
				if !ok || sp.SpanHz > 250e6 || sp.SpanHz < 249e6 || math.Abs(sp.EffNyq-250e6) > 1 || sp.Mean != 1 {
					t.Fatalf("%d samples: %v, span %g, Nyquist %g", n, ok, sp.SpanHz, sp.EffNyq)
				}
				if e := 20 * math.Log10(around(sp, hz)/100); math.Abs(e) > .1 {
					t.Errorf("%d samples: a tone at %g MHz reads %+.2f dB", n, hz/1e6, e)
				}
				for k, m := range sp.Mags {
					if f := float64(k) * sp.BinHz; math.Abs(f-hz) > 8*sp.BinHz && f > 8*sp.BinHz && m > sp.Peak*math.Pow(10, -50./20) {
						t.Fatalf("%d samples: a tone at %g MHz shows at %g MHz too, %.1f dB down", n, hz/1e6, f/1e6, 20*math.Log10(sp.Peak/m))
					}
				}
			}
		}
	})
}

// A record averaged three to a point (5 us/div: 25512 samples) keeps the level
// of its tones to the top of the span, on the waterfall's rows too, and says
// that points are averaged.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070, REQ-DSO-216
func TestAnAveragedRecordsSpectrum(t *testing.T) {
	withWindow(FlatTop, func() {
		for _, hz := range []float64{1e6, 30e6, 60e6, 70e6, 80e6} {
			f := toneFrame(25512, []float64{hz}, []float64{100})
			sp, ok := Spectrum(f, 0, 2e-9)
			if !ok || sp.Mean != 3 {
				t.Fatalf("%v, %d to a point", ok, sp.Mean)
			}
			if e := 20 * math.Log10(around(sp, hz)/100); math.Abs(e) > .1 {
				t.Errorf("a tone at %g MHz reads %+.2f dB", hz/1e6, e)
			}
			var buf RowBuf
			for _, r := range SpectrumRows(f, 0, 2e-9, &buf) {
				if e := 20 * math.Log10(around(r, hz)/100); math.Abs(e) > .1 {
					t.Errorf("a row: a tone at %g MHz reads %+.2f dB", hz/1e6, e)
				}
			}
		}
	})
}
