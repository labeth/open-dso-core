package siggen

import (
	"math"
	"sort"
)

// meanPoints is the points of an interval its mean is taken over where the
// waveform has no simple integral.
const meanPoints = 8

// Means fills dst with the signal's means over the intervals dt long one after
// another from t0, as a converter's samples averaged over them read: the signal
// held within lo and hi (the converter's range), its noise that of raw samples
// averaged. A line's or a plain square's edges count as steps, and its means are
// exact however many of them an interval holds.
// TRLC-LINKS: REQ-DSO-298
func (s Signal) Means(dst []float64, t0, dt, raw, lo, hi float64) {
	clip := func(v float64) float64 { return min(max(v, lo), hi) }
	switch {
	case s.steps():
		a := s.Vpp / 2
		low, high := clip(s.Offset-a), clip(s.Offset+a)
		if s.Inv {
			low, high = high, low
		}
		integral := s.line.integrals()
		before := integral(t0)
		for i := range dst {
			after := integral(t0 + float64(i+1)*dt)
			dst[i] = low + (high-low)*(after-before)/dt
			before = after
		}
	case s.Freq <= 0 || s.Kind == "dc" || s.Kind == kindNoise:
		for i := range dst {
			dst[i] = clip(s.Offset)
		}
	default:
		for i := range dst {
			sum := 0.0
			for k := range meanPoints {
				sum += clip(s.v(t0 + (float64(i)+(float64(k)+0.5)/meanPoints)*dt))
			}
			dst[i] = sum / meanPoints
		}
	}
	sd := s.Noise
	if s.Kind == kindNoise {
		sd = math.Hypot(sd, s.Vpp/6)
	}
	if sd > 0 {
		sd /= math.Sqrt(max(raw, 1))
		for i := range dst {
			dst[i] = clip(dst[i] + sd*gauss(s.Seed, t0+float64(i)*dt))
		}
	}
}

// steps reports a signal that is its line's two levels and nothing else.
// TRLC-LINKS: REQ-DSO-298
func (s Signal) steps() bool {
	if s.line == nil || !(s.line.period > 0) || len(s.line.t) == 0 {
		return false
	}
	return s.BitRate > 0 || (s.Kind == kindSquare || s.Kind == kindPulse) && s.Freq > 0 &&
		(s.BurstOn <= 0 || s.BurstOff <= 0) && (s.StretchEvery <= 0 || s.StretchS <= 0) && (s.GlitchEvery <= 0 || s.GlitchW <= 0)
}

// integrals is the integral of the line's level from 0, as a function of time.
// TRLC-LINKS: REQ-DSO-298
func (w *lineWave) integrals() func(t float64) float64 {
	sum := make([]float64, len(w.t)+1)
	for i := range w.t {
		end := w.period
		if i+1 < len(w.t) {
			end = w.t[i+1]
		}
		sum[i+1] = sum[i] + w.lv[i]*(end-w.t[i])
	}
	return func(t float64) float64 {
		n := math.Floor(t / w.period)
		t -= n * w.period
		i := max(sort.Search(len(w.t), func(i int) bool { return w.t[i] > t })-1, 0)
		return n*sum[len(w.t)] + sum[i] + w.lv[i]*(t-w.t[i])
	}
}
