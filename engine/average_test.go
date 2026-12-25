// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/labeth/open-dso-core/instrument"
	"github.com/labeth/open-dso-core/sample"
)

// TRLC-LINKS: REQ-DSO-012
func TestERESQ8(t *testing.T) {
	for _, n := range []int{1, 2, 9, 100} {
		src := make([]uint16, n)
		want := make([]uint16, n)
		for i := range src {
			src[i] = uint16((i*173 + 257) % 65536)
		}
		for _, l := range []int{3, 15, 63} {
			in := append([]uint16(nil), src...)
			for i := range src {
				sum, count := uint32(0), uint32(0)
				for j := i - l/2; j <= i+l/2; j++ {
					if j >= 0 && j < n {
						sum += uint32(src[j])
						count++
					}
				}
				want[i] = uint16((sum + count/2) / count)
			}
			EresQ8(in, l)
			for i := range in {
				if in[i] != want[i] {
					t.Fatalf("n=%d l=%d i=%d got=%d want=%d", n, l, i, in[i], want[i])
				}
			}
		}
	}
}

// averageFrame is a frame of two channels' Q8.8 samples.
func averageFrame(at float64, q1, q2 []uint16) *sample.Frame {
	f := &sample.Frame{TriggerAt: at, WinPoints: len(q1), Traces: []sample.Trace{{Precision: q1}, {Ch: 1, Precision: q2}}}
	for i := range f.Traces {
		t := &f.Traces[i]
		t.Valid, t.Codes8 = len(q1), make([]uint8, len(q1))
	}
	return f
}

// The average is the mean of the records until all are in, then a running
// average in which each record weighs 1/n: a fourth record moves a full
// average of three by a third of its difference, not a restart that shows it
// alone (every n-th frame was one raw capture).
// TRLC-LINKS: REQ-DSO-012
func TestAverageFractionsRunningAndReset(t *testing.T) {
	a := average{n: 3}
	for i, want := range []uint16{25600, 25728, 25856, 26027} {
		f := averageFrame(-1, []uint16{uint16(25600 + i*256)}, []uint16{65535})
		if a.add(f); a.k != min(i+1, 3) || f.Precision(0)[0] != want || f.Precision(1)[0] != 65535 {
			t.Fatalf("step %d: holds %d, %v %v", i, a.k, f.Precision(0), f.Precision(1))
		}
	}
	a = average{n: instrument.MaxAverages}
	f := averageFrame(-1, []uint16{1}, []uint16{2})
	if a.add(f); a.k != 1 || f.Precision(0)[0] != 1 {
		t.Fatal("a new average holds what was before")
	}
	for range 3 * instrument.MaxAverages {
		f = averageFrame(-1, []uint16{65535}, []uint16{65535})
		a.add(f)
	}
	if got := f.Precision(1)[0]; got < 65535-13000 {
		t.Fatalf("the longest average of the highest word: %d", got)
	}
}

// Records are laid on the first one's trigger, to a fraction of a sample.
// TRLC-LINKS: REQ-DSO-012
func TestAverageAlignsRecords(t *testing.T) {
	const n = 100
	a := average{n: 4}
	for k, at := range []float64{50, 53, 48, 50.5} {
		q1, q2 := make([]uint16, n), make([]uint16, n)
		for i := range q1 {
			q1[i] = uint16(20000 + (float64(i)-at)*128)
			q2[i] = uint16(30000 - (float64(i)-at)*64)
		}
		f := averageFrame(at, q1, q2)
		a.add(f)
		if a.k != k+1 || f.TriggerAt != 50 || f.Len() != n {
			t.Fatalf("record %d: %d held, %d samples, trigger at %g", k, a.k, f.Len(), f.TriggerAt)
		}
		for i := 4; i < n-4; i++ {
			if d := int(f.Precision(0)[i]) - (20000 + (i-50)*128); d < -1 || d > 1 {
				t.Fatalf("record %d, sample %d: off by %d", k, i, d)
			}
		}
	}
}

// A decimated record a sample or two longer or shorter than the first (its
// length moves with the trigger's phase: 14515 to 14517 samples at 20us/div)
// joins over the samples both hold, or the average restarts on each change and
// never reaches its count. A record of another plan starts a new one.
// TRLC-LINKS: REQ-DSO-012
func TestAverageGoesOnOverALengthWobble(t *testing.T) {
	a := average{n: 64}
	frame := func(n int) *sample.Frame {
		q1, q2 := make([]uint16, n), make([]uint16, n)
		for i := range q1 {
			q1[i], q2[i] = uint16(i%200)<<8, 128<<8
		}
		return averageFrame(500, q1, q2)
	}
	for k, n := range []int{14516, 14517, 14515, 14517, 14516, 14517, 14515, 14516} {
		f := frame(n)
		if a.add(f); a.k != k+1 {
			t.Fatalf("capture %d (%d samples): %d held", k, n, a.k)
		}
		if f.Len() > 14516 || f.Len() < 14515 || f.Precision(0)[300] != 100<<8 {
			t.Fatalf("capture %d: %d samples, Q1[300] %d", k, f.Len(), f.Precision(0)[300])
		}
	}
	if a.add(frame(7258)); a.k != 1 {
		t.Fatalf("another plan's record joined: %d held", a.k)
	}
}

// The noise of n averaged records falls by the root of n at least, and no
// record after the first takes memory in its proportion.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-295
func TestAverageNoise(t *testing.T) {
	const n = 4096
	rng := rand.New(rand.NewPCG(3, 1))
	for _, records := range []int{4, 16, 64, 256} {
		a := average{n: records}
		var f *sample.Frame
		for range 2 * records {
			q1, q2 := make([]uint16, n), make([]uint16, n)
			for i := range q1 {
				q1[i] = uint16(128*256 + 512*rng.NormFloat64())
			}
			f = averageFrame(n/2, q1, q2)
			a.add(f)
		}
		dev := 0.0
		for _, q := range f.Precision(0) {
			d := float64(q) - 128*256
			dev += d * d
		}
		if got, most := math.Sqrt(dev/n), 1.05*512/math.Sqrt(float64(records)); got > most {
			t.Errorf("%d records: %.1f of noise is left, want %.1f at most", records, got, most)
		}
		g := averageFrame(n/2, make([]uint16, n), make([]uint16, n))
		if got := testing.AllocsPerRun(5, func() { a.add(g) }); got > 20 {
			t.Errorf("%d records: %.0f allocations a record", records, got)
		}
	}
}
