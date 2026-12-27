package simboard

import (
	"fmt"
	"math"

	"github.com/labeth/open-dso-core/hal"
)

// Decimation is how a scope's fabric reduces the converters' samples to a
// record at a timebase its memory does not hold them at.
type Decimation struct {
	// Filter is what a record word is of the samples it stands for: "cic3",
	// three averages over them one on another, or "box", their average.
	Filter string `json:"filter"`
	// Words is the words of a channel the memory holds decimated, and half the
	// samples it holds at the converters' rate.
	Words int `json:"words"`
	// SamplesPerS is the converters' rate the decimations count from.
	SamplesPerS float64 `json:"rate"`
}

// The fabric decimates by 2^minDecimLog to 2^maxDecimLog.
const minDecimLog, maxDecimLog = 4, 20

// check refuses a decimation the board does not know.
// TRLC-LINKS: REQ-DSO-1001
func (d *Decimation) check() error {
	switch {
	case d == nil:
		return nil
	case d.Filter != "cic3" && d.Filter != "box":
		return fmt.Errorf("simboard: decimation filter %q: want cic3 or box", d.Filter)
	case d.Words <= 0 || !(d.SamplesPerS > 0):
		return fmt.Errorf("simboard: decimation of %d words at %g samples/s", d.Words, d.SamplesPerS)
	}
	return nil
}

// log2 is the decimation the fabric records request r at, 0 for the
// converters' own samples: the least at which the memory holds the screen, or
// (reader) the least that gives a reader of r.ScreenSamples no more than that.
// TRLC-LINKS: REQ-DSO-1001
func (d *Decimation) log2(r hal.Request, divs int) (log int, reader bool) {
	raw := r.TimePerDivS * float64(divs) * d.SamplesPerS // the screen's samples
	most := func(n float64) int {
		l := minDecimLog
		for l < maxDecimLog && math.Ldexp(raw, -l) > n {
			l++
		}
		return l
	}
	if raw > 2*float64(d.Words) {
		log = most(float64(d.Words))
	}
	if n := float64(r.ScreenSamples); n > 0 && (log == 0 && raw/2 > n || log > 0 && math.Ldexp(raw, -log) > n) {
		return most(n), true
	}
	return log, false
}

// averageS is the seconds of signal a word of a record of plan p averages, 0
// where the words are samples of it.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) averageS(p hal.Plan) float64 {
	d := b.cfg.Decimation
	if d == nil || p.AcqDecim <= 1 || p.Mode != hal.Normal {
		return 0
	}
	log, _ := d.log2(p.Request, b.profile.Display.DivsH)
	if log == 0 {
		return 0
	}
	return math.Ldexp(1/d.SamplesPerS, log)
}

// cells is the parts of a word's time its filter is worked out in.
const cells = 8

// averaged fills vs with view v's words dt apart from t0, each the fabric's
// filter over width seconds about its instant.
// TRLC-LINKS: REQ-DSO-1001
func (b *Board) averaged(vs []float64, v view, t0, dt, width float64, cd coder) {
	if len(vs) == 0 {
		return
	}
	lo, hi := cd.volts(cd.min), cd.volts(cd.max)
	raw := width * b.cfg.Decimation.SamplesPerS / cells
	stages := 1
	if b.cfg.Decimation.Filter == "cic3" {
		stages = 3
	}
	weights := filterWeights(stages)
	n := len(weights)
	part := width / cells
	around := make([]float64, n)
	word := func(t float64) float64 {
		sum := 0.0
		for k, x := range around {
			sum += weights[k] * x
		}
		return sum
	}
	// words a whole part or more apart on one grid share their parts
	if step := dt / part; step >= 1 && math.Abs(step-math.Round(step)) < 1e-6 {
		s := int(math.Round(step))
		all := make([]float64, (len(vs)-1)*s+n)
		v.means(all, t0-float64(n)/2*part, part, raw, lo, hi)
		for i := range vs {
			copy(around, all[i*s:])
			vs[i] = word(0)
		}
		return
	}
	for i := range vs {
		t := t0 + float64(i)*dt
		v.means(around, t-float64(n)/2*part, part, raw, lo, hi)
		vs[i] = word(t)
	}
}

// filterWeights is the response of stages averages over cells parts, one on
// another, a part apart.
// TRLC-LINKS: REQ-DSO-1001
func filterWeights(stages int) []float64 {
	w := []float64{1}
	for range stages {
		next := make([]float64, len(w)+cells-1)
		for i, x := range w {
			for k := range cells {
				next[i+k] += x / cells
			}
		}
		w = next
	}
	return w
}

// volts is stored word w as the tip volts it stands for.
// TRLC-LINKS: REQ-DSO-1001
func (c coder) volts(w float64) float64 { return (w-c.zero)*c.perCode - c.offsetV }

// means is Signal.Means of the channel as the screen shows it, within lo and hi.
// TRLC-LINKS: REQ-DSO-1001
func (v view) means(dst []float64, t0, dt, raw, lo, hi float64) {
	if v.ground {
		clear(dst)
		return
	}
	if _, ok := v.rep.volts(v.n, t0); ok { // a captured record's samples, as they are
		for i := range dst {
			dst[i] = min(max(v.volts(t0+(float64(i)+0.5)*dt), lo), hi)
		}
		return
	}
	if v.scale < 0 {
		lo, hi = -hi, -lo
	}
	v.sig.Means(dst, t0, dt, raw, lo+v.dc, hi+v.dc)
	for i := range dst {
		dst[i] = (dst[i] - v.dc) * v.scale
	}
}
