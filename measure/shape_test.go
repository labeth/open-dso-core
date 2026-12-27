// ENGMODEL-OWNER-UNIT: FU-DSO-MEASURE

package measure

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

const (
	shapeLow, shapeHigh = 48.0, 208.0 // codes
	shapePer            = 1013.7      // samples a period
	shapeV              = .04         // volts a code
	shapeS              = 1e-6        // seconds a sample
)

// shapes are periodic signals of phase p, 0 to 1, from 0 (base) to 1 (top), with
// what they measure: duty in percent, rise and fall in periods, over and preshoot
// in percent (-1: none is defined).
var shapes = []struct {
	name             string
	at               func(p float64) float64
	noise            float64 // codes
	duty, rise, fall float64
	over, pre        float64
}{
	{"triangle", func(p float64) float64 { return ramp(p, .5) }, 0, 50, .4, .4, -1, -1},
	{"noisy triangle", func(p float64) float64 { return ramp(p, .5) }, 1, 50, .4, .4, -1, -1},
	{"ramp", func(p float64) float64 { return ramp(p, .9) }, 0, 50, .72, .08, -1, -1},
	{"falling ramp", func(p float64) float64 { return ramp(p, .1) }, 0, 50, .08, .72, -1, -1},
	{"sine", func(p float64) float64 { return .5 - .5*math.Cos(2*math.Pi*p) }, 0, 50, .2952, .2952, -1, -1},
	{"square", func(p float64) float64 { return trapeze(p, .5) }, 0, 50, .008, .008, 0, 0},
	{"noisy square", func(p float64) float64 { return trapeze(p, .5) }, 1.5, 50, .008, .008, 3, 3},
	{"pulse train", func(p float64) float64 { return trapeze(p, .07) }, 0, 7, .008, .008, 0, 0},
	{"pulse train with overshoot", func(p float64) float64 { return trapeze(p, .2) + ringing(p-.01) - ringing(p-.21) }, 1, 20, .008, .008, 14, 14},
}

// ramp rises over the share rise of the period and falls over the rest.
// TRLC-LINKS: REQ-DSO-017
func ramp(p, rise float64) float64 {
	if p < rise {
		return p / rise
	}
	return (1 - p) / (1 - rise)
}

// trapeze is high for the share duty of the period, its edges a hundredth.
// TRLC-LINKS: REQ-DSO-017
func trapeze(p, duty float64) float64 {
	return min(max(min(p/.01, 1-(p-duty)/.01), 0), 1)
}

// ringing is an overshoot of a seventh that dies out from p on.
// TRLC-LINKS: REQ-DSO-017
func ringing(p float64) float64 {
	if p < 0 {
		return 0
	}
	return .155 * math.Exp(-p/.015) * math.Cos(2*math.Pi*p/.02)
}

// Levels, duty, edges and overshoot are right of signals that settle at two
// levels and of those that do not, in 8-bit codes and in Q8.8.
// TRLC-LINKS: REQ-DSO-017
func TestShapesMeasureAsTheyAre(t *testing.T) {
	const n, amp = 20000, shapeHigh - shapeLow
	for _, s := range shapes {
		r := rand.New(rand.NewPCG(5, 6))
		s8, s16 := make([]uint8, n), make([]uint16, n)
		for i := range n {
			c := shapeLow + amp*s.at(math.Mod(float64(i), shapePer)/shapePer) + s.noise*r.NormFloat64()
			s8[i], s16[i] = uint8(math.Round(c)), uint16(math.Round(c*256))
		}
		for depth, m := range map[string]*Result{"8 bits": Compute(s8, shapeV, 0, shapeS), "Q8.8": ComputeQ8(s16, shapeV, 0, shapeS)} {
			loose := 1 + 4*s.noise // codes: an extreme is noise's own
			for _, x := range []struct {
				what            string
				got, want, near float64
			}{
				{"top", m.Vtop / shapeV, shapeHigh - 128, loose},
				{"base", m.Vbase / shapeV, shapeLow - 128, loose},
				{"amplitude", m.Vampl / shapeV, amp, 2 * loose},
				{"duty", m.Duty, s.duty, 1},
				{"period", m.Period / shapeS, shapePer, 2},
				{"rise", m.RiseS / shapeS / shapePer, s.rise, max(.05*s.rise, .002)},
				{"fall", m.FallS / shapeS / shapePer, s.fall, max(.05*s.fall, .002)},
			} {
				if math.Abs(x.got-x.want) > x.near {
					t.Errorf("%s, %s: %s %.4g, want %.4g", s.name, depth, x.what, x.got, x.want)
				}
			}
			for id, x := range map[string][2]float64{"ovsh": {m.Overshoot, s.over}, "prsh": {m.Preshoot, s.pre}} {
				b, why := m.BoundOf(id)
				if x[1] < 0 {
					if b != NoValue || why != WhyNoLevels {
						t.Errorf("%s, %s: %s %.3g %% (%q), want no reading", s.name, depth, id, x[0], why)
					}
				} else if b != Exact || math.Abs(x[0]-x[1]) > 3 {
					t.Errorf("%s, %s: %s %.3g %% (%q), want %.3g", s.name, depth, id, x[0], why, x[1])
				}
			}
		}
	}
}

// Noise about one level is not taken for a signal between its extremes: it has
// no timing.
// TRLC-LINKS: REQ-DSO-017
func TestNoiseAboutOneLevelHasNoTiming(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	s := make([]uint8, 20000)
	for i := range s {
		s[i] = uint8(math.Round(128.4 + 1.5*r.NormFloat64()))
	}
	if m := Compute(s, shapeV, 0, shapeS); m.HasTiming || m.Vpp < 9*shapeV {
		t.Errorf("noise of %.3g codes p-p: %.4g Hz", m.Vpp/shapeV, m.Freq)
	}
}

// A live envelope and the windows read about its edges give a slow triangle's
// levels, duty and edges, and no overshoot; a window that holds a part of the edge
// alone says nothing of it.
// TRLC-LINKS: REQ-DSO-017, REQ-DSO-021
func TestAnEnvelopesTriangle(t *testing.T) {
	const per = momentRecord / 4
	rec := momentTrace(func(i int, _ *rand.Rand) float64 { return 160*ramp(float64(i%per)/per, .5) - 80 }, false)
	f := envelopeOf(rec)
	at := per + per/4 // a rising side's middle
	win := *part(rec, at-1024, at+1024)
	f.Details = []sample.Detail{{Role: sample.Edge, Read: 1, Frame: &sample.Frame{Content: sample.RawFullRate, SampleS: 1e-9, Traces: []sample.Trace{win}}}}
	m := readingsOf(f, shapeV, 0, 0)
	for _, x := range []struct {
		what            string
		got, want, near float64
	}{
		{"amplitude", m.Vampl / shapeV, 160, 1},
		{"duty", m.Duty, 50, 1},
		{"period", m.Period, per * 1e-9, 2e-6},
		{"rise", m.RiseS, .4 * per * 1e-9, 2e-6},
		{"fall", m.FallS, .4 * per * 1e-9, 2e-6},
	} {
		if math.Abs(x.got-x.want) > x.near {
			t.Errorf("%s %.5g, want %.5g", x.what, x.got, x.want)
		}
	}
	if b, why := m.BoundOf("ovsh"); b != NoValue || why != WhyNoLevels {
		t.Errorf("overshoot %.3g %% (%v %q), want no reading", m.Overshoot, b, why)
	}
}

// A slow signal with a ripple on it, no whole period on the screen: the windows
// about its edges hold whole periods of the ripple, whose frequency is not the
// signal's. A window that holds the whole swing gives its own.
// TRLC-LINKS: REQ-DSO-021
func TestARippleIsNotTheFrequency(t *testing.T) {
	window := func(ampl float64) EdgeWindow {
		sig := make([]uint8, 1000)
		for i := range sig {
			sig[i] = uint8(math.Round(128 + ampl*math.Sin(2*math.Pi*float64(i)/100)))
		}
		return EdgeWindow{Sig: sig, SampleS: 1e-9, Shape: true}
	}
	r := &Result{Vpp: 200, Vampl: 200, Vmax: 100, Vmin: -100}
	if got := r.WithEdgeDetail(1, 0, window(8)); got.HasTiming || got.Freq != 0 {
		t.Errorf("the ripple's %g Hz is shown", got.Freq)
	}
	if got := r.WithEdgeDetail(1, 0, window(100)); !got.HasTiming || math.Abs(got.Freq/1e7-1) > .01 {
		t.Errorf("the signal's own reads %g Hz, %v", got.Freq, got.HasTiming)
	}
}
