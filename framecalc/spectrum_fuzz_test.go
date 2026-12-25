// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"math"
	"math/rand"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// checkSpec fails unless sp is a whole spectrum of a record of valid samples:
// a power of two of points taken from inside the record, finite magnitudes
// and the largest of them as its peak.
// TRLC-LINKS: REQ-DSO-070
func checkSpec(t *testing.T, sp Spec, valid int) {
	t.Helper()
	if sp.N < 16 || sp.N > MaxFFT || sp.N&(sp.N-1) != 0 || sp.Stride < 1 {
		t.Fatalf("%d samples: %d points at stride %d", valid, sp.N, sp.Stride)
	}
	// a resampled record's points (stride 1) are at most twice its samples
	if sp.N*sp.Stride > valid && (sp.Stride != 1 || sp.N >= 2*valid) {
		t.Fatalf("%d samples: %d points at stride %d reach past the record", valid, sp.N, sp.Stride)
	}
	if len(sp.Mags) < 4 || len(sp.Mags) > sp.N/2 || sp.PeakK < 1 || sp.PeakK >= len(sp.Mags) {
		t.Fatalf("%d samples: %d magnitudes of %d points, peak at %d", valid, len(sp.Mags), sp.N, sp.PeakK)
	}
	peak := 1e-9
	for k, m := range sp.Mags {
		if !(m >= 0) || math.IsInf(m, 0) {
			t.Fatalf("%d samples: magnitude %d is %v", valid, k, m)
		}
		if k >= 1 {
			peak = max(peak, m)
		}
	}
	if sp.Peak != peak {
		t.Fatalf("%d samples: peak %v, the largest magnitude is %v", valid, sp.Peak, peak)
	}
}

// Peak pairs that do not carry the Envelope flag have a spectrum at every
// length: one of 7000 samples (3 to a point, not whole pairs) was read past
// its end. The points stay inside the record, whole pairs each.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
func TestPeakPairsOfAnyLength(t *testing.T) {
	r := rand.New(rand.NewSource(15))
	var buf RowBuf
	lengths := []int{7000, 6143, 6144, 8191, 3*MaxFFT - 1, 3 * MaxFFT, 4*MaxFFT - 1, 5 * MaxFFT, 7*MaxFFT + 1}
	for n := range 200 {
		lengths = append(lengths, n)
	}
	for _, n := range lengths {
		f := refFrame(r, n)
		f.Content = sample.PeakPairs
		sp, ok := Spectrum(f, 0, f.SampleS)
		rows := SpectrumRows(f, 0, f.SampleS, &buf)
		if ok != (n >= 32) || ok != (len(rows) > 0) { // 16 pairs is the least
			t.Fatalf("%d samples: spectrum %v, %d rows", n, ok, len(rows))
		}
		if !ok {
			continue
		}
		checkSpec(t, sp, n)
		if want := n / sp.N &^ 1; sp.Stride != want { // whole pairs, as many as fit
			t.Fatalf("%d samples: stride %d, want %d", n, sp.Stride, want)
		}
		for _, row := range rows {
			checkSpec(t, row, n)
		}
		if want := 0.5 / f.SampleS / float64(sp.Stride); sp.EffNyq != want {
			t.Fatalf("%d samples: Nyquist %v, want %v", n, sp.EffNyq, want)
		}
	}
}

// Mags of a length it cannot transform is no spectrum, not a panic.
// TRLC-LINKS: REQ-DSO-070
func TestMagsOfAnyLength(t *testing.T) {
	for n := range 300 {
		mags, peak, peakK := Mags(make([]float64, n))
		half := n / 2
		if half&(half-1) != 0 {
			half = 0
		}
		if len(mags) != half || peak != 1e-9 || peakK != 1 {
			t.Fatalf("%d samples: %d magnitudes, peak %v at %d", n, len(mags), peak, peakK)
		}
	}
}

// FuzzSpectrum takes the spectrum and the waterfall rows of records of any
// length, content kind, flags, code format and rate, the channels as long as
// each other or not: each is whole or none, and the same when asked again.
// TRLC-LINKS: REQ-DSO-068, REQ-DSO-070
func FuzzSpectrum(f *testing.F) {
	pairs, raw := uint8(sample.PeakPairs), uint8(sample.RawFullRate)
	f.Add(uint32(7000), uint32(7000), uint32(7000), pairs, uint16(0), uint8(0), 1e-9, 0.0, int64(1))
	f.Add(uint32(3*MaxFFT), uint32(3*MaxFFT), uint32(3*MaxFFT), pairs, uint16(sample.Ordered), uint8(1), 1e-9, 1e7, int64(2))
	f.Add(uint32(20000), uint32(20000), uint32(20000), raw, uint16(0), uint8(2), 2e-9, 4e6, int64(3))
	f.Add(uint32(0), uint32(0), uint32(0), raw, uint16(0), uint8(0), 0.0, 0.0, int64(4))
	f.Add(uint32(100), uint32(40), uint32(200), pairs, uint16(0), uint8(3), 1e-3, 1.0, int64(5))
	f.Add(uint32(4096), uint32(4096), uint32(4096), pairs, uint16(sample.Envelope), uint8(0), 1e-9, 0.0, int64(6))
	var buf RowBuf
	f.Fuzz(func(t *testing.T, len0, len1, valid uint32, content uint8, flags uint16, wide uint8, sampleS, bw float64, seed int64) {
		const most = 6*MaxFFT + 100
		r := rand.New(rand.NewSource(seed))
		fr := &sample.Frame{
			Content: sample.Content(content % 8), Flags: sample.ContentFlag(flags),
			SampleS: sampleS, WinPoints: int(valid % most), Seq: r.Uint64(),
			Traces: make([]sample.Trace, 2),
		}
		fr.Cond.BandwidthHz = bw
		for ch, n := range [2]int{int(len0 % most), int(len1 % most)} {
			tr := &fr.Traces[ch]
			tr.Ch, tr.Valid = ch, int(valid%most)
			if wide>>ch&1 != 0 {
				tr.Format = sample.CodeFormat{Storage: sample.U16, Bits: 12}
				tr.Codes16 = make([]uint16, n)
				for i := range tr.Codes16 {
					tr.Codes16[i] = uint16(r.Intn(4096))
				}
				continue
			}
			tr.Codes8 = make([]uint8, n)
			r.Read(tr.Codes8)
		}
		for ch := -1; ch <= len(fr.Traces); ch++ {
			sp, ok := Spectrum(fr, ch, sampleS)
			again, againOK := Spectrum(fr, ch, sampleS)
			rows := SpectrumRows(fr, ch, sampleS, &buf)
			if againOK != ok || (len(rows) > 0) != ok {
				t.Fatalf("ch %d: spectrum %v, again %v, %d rows", ch, ok, againOK, len(rows))
			}
			if !ok {
				continue
			}
			checkSpec(t, sp, Valid(fr))
			if !sameSpec(sp, again) {
				t.Fatalf("ch %d: another spectrum the second time", ch)
			}
			for _, row := range rows {
				checkSpec(t, row, Valid(fr))
			}
		}
	})
}

// FuzzMags gives the transform and the resampling samples of any number.
// TRLC-LINKS: REQ-DSO-070
func FuzzMags(f *testing.F) {
	f.Add([]byte{}, uint16(0))
	f.Add([]byte{1, 2, 3, 4, 5, 6}, uint16(16))
	f.Add(make([]byte, 100), uint16(1))
	f.Add([]byte("\xff\xff"), uint16(66)) // rounds to just over 255
	f.Fuzz(func(t *testing.T, src []byte, n uint16) {
		out := Resample(src, int(n))
		if len(out) != int(n) {
			t.Fatalf("%d samples, want %d", len(out), n)
		}
		for i, v := range out {
			if !(v >= -1e-9 && v <= 255+1e-9) { // interpolation rounds
				t.Fatalf("sample %d is %v", i, v)
			}
		}
		mags, peak, peakK := Mags(out)
		if len(mags) != 0 && len(mags) != len(out)/2 || !(peak >= 1e-9) || peakK < 1 {
			t.Fatalf("%d samples: %d magnitudes, peak %v at %d", n, len(mags), peak, peakK)
		}
	})
}
