// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

const (
	momentRecord  = 1 << 20
	momentBuckets = 2048
	momentPer     = momentRecord / momentBuckets
)

// momentSignals are the signals the readings are held to, in codes from the
// middle at sample i of the record.
var momentSignals = []struct {
	name string
	at   func(i int, r *rand.Rand) float64
}{
	{"flat noise", func(_ int, r *rand.Rand) float64 { return .3 + .488*r.NormFloat64() }},
	{"noise", func(_ int, r *rand.Rand) float64 { return -20 + 6*r.NormFloat64() }},
	{"slow sine", func(i int, _ *rand.Rand) float64 { return 10 + 80*math.Sin(2*math.Pi*float64(i)*5/momentRecord) }},
	{"sine of two buckets", func(i int, _ *rand.Rand) float64 { return 80 * math.Sin(2*math.Pi*float64(i)/1031) }},
	{"fast sine", func(i int, _ *rand.Rand) float64 { return 80 * math.Sin(2*math.Pi*float64(i)/50.3) }},
	{"slow square, a fifth high", func(i int, r *rand.Rand) float64 { return duty(i, momentRecord/5) + .5*r.NormFloat64() }},
	{"fast square, a fifth high", func(i int, r *rand.Rand) float64 { return duty(i, 100) + .5*r.NormFloat64() }},
	{"offset and ripple", func(i int, r *rand.Rand) float64 {
		return 90 + 4*math.Sin(2*math.Pi*float64(i)/333) + .5*r.NormFloat64()
	}},
}

// duty is a square of 0 and 100 codes, a fifth of its period high.
// TRLC-LINKS: REQ-DSO-017
func duty(i, period int) float64 {
	if i%period < period/5 {
		return 100
	}
	return 0
}

// momentTrace is a record of at, in 8-bit codes or a 12-bit converter's words.
// TRLC-LINKS: REQ-DSO-017
func momentTrace(at func(int, *rand.Rand) float64, wide bool) *sample.Trace {
	r := rand.New(rand.NewPCG(1, 2))
	t := &sample.Trace{Format: sample.Format8, Valid: momentRecord}
	if wide {
		t.Format = sample.CodeFormat{Bits: 12, Storage: sample.U16, Max: 4095, Mid: 2048}
	}
	for i := range momentRecord {
		v := at(i, r)
		if wide {
			t.Codes16 = append(t.Codes16, uint16(math.Round(2048+16*v)))
		} else {
			t.Codes8 = append(t.Codes8, uint8(math.Round(128+v)))
		}
	}
	return t
}

// part is samples [a, b) of t.
// TRLC-LINKS: REQ-DSO-017
func part(t *sample.Trace, a, b int) *sample.Trace {
	o := *t
	o.Valid = b - a
	if t.Codes16 != nil {
		o.Codes16 = t.Codes16[a:b]
	} else {
		o.Codes8 = t.Codes8[a:b]
	}
	return &o
}

// envelopeOf is the frame of t's (min, max) pairs.
// TRLC-LINKS: REQ-DSO-017
func envelopeOf(t *sample.Trace) *sample.Frame {
	e := sample.Trace{Format: t.Format, Valid: 2 * momentBuckets}
	for j := range momentBuckets {
		lo, hi := t.Word(j*momentPer), t.Word(j*momentPer)
		for i := j * momentPer; i < (j+1)*momentPer; i++ {
			lo, hi = min(lo, t.Word(i)), max(hi, t.Word(i))
		}
		if t.Codes16 != nil {
			e.Codes16 = append(e.Codes16, uint16(lo), uint16(hi))
		} else {
			e.Codes8 = append(e.Codes8, uint8(lo), uint8(hi))
		}
	}
	return &sample.Frame{Content: sample.PeakPairs, SampleS: momentPer / 2 * 1e-9, Traces: []sample.Trace{e}}
}

// readingsOf measures frame f's envelope as a surface does.
// TRLC-LINKS: REQ-DSO-017
func readingsOf(f *sample.Frame, vpc, off float64, coupling int) *Result {
	env := f.Traces[0].View8()
	return Compute(env, vpc, off, f.SampleS).OfEnvelope(f, 0, env, vpc, off, f.SampleS, coupling)
}

// A live envelope's mean, RMS and AC RMS are those of its record's samples,
// from the few stretches of it that are read, whatever they fall on.
// TRLC-LINKS: REQ-DSO-017
func TestAnEnvelopeReadsTheMeanAndRMSOfItsSamples(t *testing.T) {
	const vpc, off = .004, .1
	for _, s := range momentSignals {
		for _, wide := range []bool{false, true} {
			rec := momentTrace(s.at, wide)
			f := envelopeOf(rec)
			all, ok := SampleMoments(rec, 0)
			if !ok {
				t.Fatal("no samples")
			}
			mean, ac := (all.Mean-128)*vpc-off, math.Sqrt(all.Var)*vpc
			for seed := range uint64(8) {
				var e EnvelopeMoments
				if !e.Begin(&f.Traces[0], momentPer) {
					t.Fatal("no envelope")
				}
				r := rand.New(rand.NewPCG(3, seed))
				for k := range 4 {
					const long = 8128
					a := (momentRecord - long) * k / 4
					a += r.IntN((momentRecord - long) / 4)
					e.Add(part(rec, a, a+long), a, 31)
				}
				m := e.Moments()
				m.Read = 1
				f.Traces[0].Moments = m
				got := readingsOf(f, vpc, off, dsp.CoupleDC)
				for _, x := range []struct {
					id        string
					got, want float64
					near      float64
				}{{"mean", got.Vmean, mean, max(.5*vpc, .04*got.Vpp)}, {"acrms", got.VrmsAC, ac, max(.05*vpc, .05*ac)}, {"rms", got.Vrms, math.Hypot(mean, ac), .05 * math.Hypot(mean, ac)}} {
					if _, why := got.BoundOf(x.id); why != "" || math.Abs(x.got-x.want) > x.near {
						t.Errorf("%s, wide %v, places %d: %s %.5g V (%q), the samples' %.5g; moments %+v", s.name, wide, seed, x.id, x.got, why, x.want, m)
					}
				}
				if !got.WindowMean {
					t.Error("not marked as the samples'")
				}
			}
		}
	}
}

// Without samples (a roll, a peak-detect record) the extremes give a mean and an
// RMS only where the signal crosses many buckets; else there is no reading,
// never a wrong one.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-311
func TestAnEnvelopeAloneReadsOnlyWhatItTells(t *testing.T) {
	const vpc = .004
	told := map[string]bool{}
	for _, s := range momentSignals {
		rec := momentTrace(s.at, false)
		all, _ := SampleMoments(rec, 0)
		mean, ac := (all.Mean-128)*vpc, math.Sqrt(all.Var)*vpc
		got := readingsOf(envelopeOf(rec), vpc, 0, dsp.CoupleDC)
		for _, x := range []struct {
			id        string
			got, want float64
			near      float64
		}{{"mean", got.Vmean, mean, max(2*vpc, .04*got.Vpp)}, {"acrms", got.VrmsAC, ac, max(.1*vpc, .06*ac)}, {"rms", got.Vrms, math.Hypot(mean, ac), max(.1*vpc, .06*math.Hypot(mean, ac))}} {
			b, why := got.BoundOf(x.id)
			switch {
			case b == NoValue && why == WhyEnvelope:
			case b != Exact || math.Abs(x.got-x.want) > x.near:
				t.Errorf("%s: %s %.5g V, the samples' %.5g", s.name, x.id, x.got, x.want)
			default:
				told[s.name+" "+x.id] = true
			}
		}
	}
	for _, is := range []string{"slow sine mean", "slow sine acrms", "slow sine rms", "slow square, a fifth high acrms", "offset and ripple rms"} {
		if !told[is] {
			t.Errorf("%s: no reading", is)
		}
	}
	for _, not := range []string{"flat noise acrms", "noise acrms", "fast sine acrms", "fast square, a fifth high mean", "fast square, a fifth high rms", "offset and ripple acrms"} {
		if told[not] {
			t.Errorf("%s: read off extremes that do not tell it", not)
		}
	}
}

// AC coupling takes the mean away; ground reads nothing; the average of
// captures has their mean, not one capture's noise; a clipped trace is marked.
// TRLC-LINKS: REQ-DSO-012, REQ-DSO-017, REQ-DSO-311
func TestEnvelopeReadingsOfCoupledAveragedAndClippedTraces(t *testing.T) {
	const vpc = .01
	f := envelopeOf(momentTrace(momentSignals[1].at, false))
	f.Traces[0].Moments = sample.Moments{Mean: 108, Var: 36, Read: 7}
	if r := readingsOf(f, vpc, 0, dsp.CoupleAC); r.Vmean != 0 || math.Abs(r.Vrms-.06) > 1e-9 || r.Vrms != r.VrmsAC {
		t.Errorf("AC coupled: mean %g, RMS %g, AC RMS %g", r.Vmean, r.Vrms, r.VrmsAC)
	}
	ground := &Result{}
	if r := ground.OfEnvelope(f, 0, make([]uint8, 2*momentBuckets), vpc, 0, f.SampleS, dsp.CoupleGND); r.Vrms != 0 || r.Vmean != 0 {
		t.Errorf("grounded: mean %g, RMS %g", r.Vmean, r.Vrms)
	}
	r := readingsOf(f, vpc, 0, dsp.CoupleDC).WithClip(true, false)
	for id, want := range map[string]Bound{"mean": AtMost, "acrms": AtLeast} {
		if b, why := r.BoundOf(id); b != want || why != WhyClipped {
			t.Errorf("clipped %s: %v (%q), want %v", id, b, why, want)
		}
	}
	f.Traces[0].Moments.Averaged = true
	r = readingsOf(f, vpc, 0, dsp.CoupleDC)
	if math.Abs(r.Vmean+.2) > 1e-9 || r.MeanUnknown || !r.ACUnknown {
		t.Errorf("averaged: mean %g (unknown %v), AC RMS unknown %v", r.Vmean, r.MeanUnknown, r.ACUnknown)
	}
}

// The moments of extremes are the sums their definition states, whatever the
// length and however far the codes swing.
// TRLC-LINKS: REQ-DSO-017
func TestPairMomentsAreTheirDefinition(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, n := range []int{1, 2, 3, 1023, 1024, 1025, 2048, 5000} {
		for _, swing := range []int{0, 7, 255} {
			env := make([]uint8, 2*n)
			for i := range env {
				env[i] = uint8(r.IntN(swing + 1))
				if swing == 255 && r.IntN(3) == 0 {
					env[i] = uint8(255 * (i & 1))
				}
			}
			mid := func(j int) int {
				j = min(max(j, 0), n-1)
				return int(env[2*j]) + int(env[2*j+1])
			}
			var sum, sumsq, high2, over, over2 int
			for j := range n {
				m, h, step := mid(j)-256, int(env[2*j])-int(env[2*j+1]), mid(j+1)-mid(j-1)
				u := max(4*max(h, -h)-max(step, -step), 0)
				sum, sumsq, high2, over, over2 = sum+m, sumsq+m*m, high2+h*h, over+u, over2+u*u
			}
			of := 1 / float64(n)
			mean, half2 := float64(sum)*of/2, float64(high2)*of/4
			want := sample.Moments{
				Mean: 128 + mean, Var: max(float64(sumsq)*of/4-mean*mean, 0) + half2/3,
				MeanErr: float64(over) * of / 8 / math.Sqrt(3), VarErr: half2/2 + float64(over2)*of/64*2/3,
			}
			if got := pairMoments(env); got != want {
				t.Errorf("%d pairs of 0..%d: %+v, want %+v", n, swing, got, want)
			}
		}
	}
}

// What an envelope's moments cost.
// TRLC-LINKS: REQ-DSO-017
func BenchmarkPairMoments(b *testing.B) {
	env := make([]uint8, 4096)
	for i := range env {
		env[i] = uint8(i * 37)
	}
	for b.Loop() {
		pairMoments(env)
	}
}
