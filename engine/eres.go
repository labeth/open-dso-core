// ENGMODEL-OWNER-UNIT: FU-DSO-ENGINE

package engine

import (
	"fmt"
	"math"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// EnsurePrecision gives each trace of frame f that has none Q8.8 samples
// made from its 8-bit codes, in bufs[i]'s storage when it is given (the
// frame slot's buffers kept between frames).
// TRLC-LINKS: REQ-DSO-012
func EnsurePrecision(f *sample.Frame, bufs ...[]uint16) {
	n := f.Len()
	for i := range f.Traces {
		t := &f.Traces[i]
		if len(t.Precision) == n || t.Absent() {
			continue
		}
		var q []uint16
		if i < len(bufs) {
			q = bufs[i]
		}
		t.Precision = QBuffer(q, n)
		c, p := t.Codes8[:n], t.Precision
		for k := range n {
			p[k] = uint16(c[k]) << 8
		}
	}
}

// Eres filters frame f in place with the enhanced-resolution mode's
// length-point boxcar on its Q8.8 samples (made from its codes when it has
// none, in bufs' storage), rounds its codes from them and notes the filter,
// its guard, noise gain and bandwidth in the frame's conditioning.
// TRLC-LINKS: REQ-DSO-012
func Eres(f *sample.Frame, length int, bufs ...[]uint16) {
	EnsurePrecision(f, bufs...)
	n := f.Len()
	for i := range f.Traces {
		if t := &f.Traces[i]; !t.Absent() {
			EresQ8(t.Precision, length)
			dsp.RoundQ8(t.Codes8[:n], t.Precision[:n])
		}
	}
	f.Cond.Filter += fmt.Sprintf("; ERES %d-point boxcar", length)
	f.Cond.Guard += length / 2
	f.Cond.NoiseGain = math.Sqrt(float64(length))
	f.Cond.BandwidthHz = boxcarBand(f, length)
}

// boxcarBand is the bandwidth left of frame f behind a boxcar of length points,
// one filter after the other.
// TRLC-LINKS: REQ-DSO-012
func boxcarBand(f *sample.Frame, length int) float64 {
	bw := .443 / (float64(length) * f.SampleS)
	if was := f.Cond.BandwidthHz; was > 0 {
		bw = 1 / math.Hypot(1/bw, 1/was)
	}
	return bw
}
