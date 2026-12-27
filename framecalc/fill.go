// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

// How a record is brought to a transform's length, and what that costs a tone:
// a longer record is averaged down (blockMeans), one between two powers of two
// is resampled onto the upper one (resample). peaks.js does the same
// (TestSpectrumJSParity).

import (
	"math"
	"sync"
)

const (
	// fillTaps and fillPhases are the resampling filter's length in record
	// samples and its steps between two of them. A tone is passed whole to
	// 0.44 of the record's rate and its images are 55 dB down; straight lines
	// between the samples took 1.2 dB off a tone at 0.2 of it and left images
	// 15 dB down.
	fillTaps, fillPhases = 32, 512
	// from fillEdge of the rate up the filter falls, to a half at 0.5: the
	// bins there are divided by it, at fillSteps points measured.
	fillEdge, fillSteps = 0.42, 32
)

// fill is the resampling filter: a row of taps a phase, and its response from
// fillEdge to half the rate.
type fill struct {
	taps [fillPhases * fillTaps]float64
	resp [fillSteps + 1]float64
}

// fillTable is the filter, made at its first use: a sinc under a Kaiser window,
// each phase of unit gain at DC.
var fillTable = sync.OnceValue(func() *fill {
	const half, beta = fillTaps / 2, 5.65
	t := &fill{}
	for p := range fillPhases {
		row := t.taps[p*fillTaps : (p+1)*fillTaps]
		sum := 0.0
		for j := range row {
			x := float64(j-half+1) - float64(p)/fillPhases
			h := 1.0
			if x != 0 {
				h = math.Sin(math.Pi*x) / (math.Pi * x)
			}
			u := x / half
			h *= besselI0(beta * math.Sqrt(math.Max(0, 1-u*u)))
			row[j] = h
			sum += h
		}
		for j := range row {
			row[j] /= sum
		}
	}
	const every = 32 // phases: enough of them for the response
	for i := range t.resp {
		w, sum := 2*math.Pi*(fillEdge+(0.5-fillEdge)*float64(i)/fillSteps), 0.0
		for p := 0; p < fillPhases; p += every {
			for j := range fillTaps {
				sum += t.taps[p*fillTaps+j] * math.Cos(w*(float64(j-half+1)-float64(p)/fillPhases))
			}
		}
		t.resp[i] = sum / (fillPhases / every)
	}
	return t
})

// besselI0 is the modified Bessel function of order 0, for arguments to 6.
// TRLC-LINKS: REQ-DSO-070
func besselI0(x float64) float64 {
	sum, term := 1.0, 1.0
	for k := 1.0; k < 25; k++ {
		term *= (x / (2 * k)) * (x / (2 * k))
		sum += term
	}
	return sum
}

// response is the filter's gain at x of the record's rate (0 to 0.5).
// TRLC-LINKS: REQ-DSO-070
func (t *fill) response(x float64) float64 {
	s := (x - fillEdge) / (0.5 - fillEdge) * fillSteps
	if s <= 0 {
		return 1
	}
	i := min(int(s), fillSteps-1)
	fr := math.Min(s-float64(i), 1)
	return t.resp[i]*(1-fr) + t.resp[i+1]*fr
}

// Resample is src on n samples spanning it, first to last, as a band-limited
// signal runs between its samples.
// TRLC-LINKS: REQ-DSO-070
func Resample(src []uint8, n int) []float64 {
	out := make([]float64, n)
	resample(out, src)
	return out
}

// resample is Resample into out, every sample of it written. Past its ends the
// record is taken to hold its last value.
// TRLC-LINKS: REQ-DSO-070
func resample(out []float64, src []uint8) {
	n := len(out)
	if len(src) == 0 || n == 0 {
		clear(out)
		return
	}
	k := 0.0
	if n > 1 {
		k = float64(len(src)-1) / float64(n-1)
	}
	t, last := fillTable(), len(src)-1
	for i := range out {
		x := float64(i) * k
		j := int(x)
		p := int((x-float64(j))*fillPhases + 0.5)
		if p == fillPhases {
			j, p = j+1, 0
		}
		row, sum := t.taps[p*fillTaps:(p+1)*fillTaps], 0.0
		if from := j - fillTaps/2 + 1; from >= 0 && from+fillTaps <= len(src) {
			for q, v := range src[from : from+fillTaps] {
				sum += row[q] * float64(v)
			}
		} else {
			for q, h := range row {
				sum += h * float64(src[min(max(from+q, 0), last)])
			}
		}
		out[i] = sum
	}
}

// lossKey is one way of bringing a record to n points: means of mean values
// each, or, of valid samples, resampled.
type lossKey struct{ n, mean, valid int }

// lossCache keeps the last loss table: a scope's spectra are of one length.
var lossCache struct {
	sync.Mutex
	key lossKey
	tab []float64
}

// loss is what bringing the record to the transform's length leaves of a tone
// at each bin, nil where that is all of it.
// TRLC-LINKS: REQ-DSO-070
func (k lossKey) loss() []float64 {
	if k.mean < 2 && k.valid == 0 {
		return nil
	}
	lossCache.Lock()
	defer lossCache.Unlock()
	if lossCache.tab != nil && lossCache.key == k {
		return lossCache.tab
	}
	tab := make([]float64, k.n/2)
	for b := range tab {
		x := float64(b) / float64(k.n)
		switch {
		case b == 0:
			tab[b] = 1
		case k.valid > 0:
			tab[b] = fillTable().response(math.Min(0.5, x*float64(k.n-1)/float64(k.valid-1)))
		default:
			tab[b] = math.Sin(math.Pi*x) / (float64(k.mean) * math.Sin(math.Pi*x/float64(k.mean)))
		}
	}
	lossCache.key, lossCache.tab = k, tab
	return tab
}
