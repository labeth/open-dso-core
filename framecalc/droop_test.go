// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// A tone in a record decimated by the CIC3 alone reads its level in the
// spectrum, wherever in its band: the trace keeps the filter's droop, the
// spectrum does not.
// TRLC-LINKS: REQ-DSO-037, REQ-DSO-070
func TestASpectrumIsFreeOfTheDecimationsDroop(t *testing.T) {
	const n, rate, amp = 16384, 31.25e6, 80.0
	low := 0.0
	for _, bin := range []int{20, 200, 400, 540} { // up to .132 of the rate
		f := &sample.Frame{SampleS: 1 / rate, TriggerAt: -1}
		f.Cond.DroopHz, f.Cond.BandwidthHz = rate, dsp.CIC3Bandwidth*rate
		hz := float64(bin) * rate / 4096
		q := make([]uint16, n)
		c := make([]uint8, n)
		for i := range q {
			q[i] = uint16((128 + amp*dsp.CIC3Droop(hz, rate)*math.Sin(2*math.Pi*hz*float64(i)/rate)) * 256)
			c[i] = uint8(q[i] >> 8)
		}
		f.Traces = []sample.Trace{{Codes8: c, Precision: q, Valid: n}}
		f.SetLen(n)
		sp, ok := Spectrum(f, 0, f.SampleS)
		if !ok {
			t.Fatal("no spectrum")
		}
		// the transform's points are means of stride samples: their own loss is
		// not the filter's
		mean := 1.0
		if x := math.Pi * hz / rate; sp.Stride > 1 {
			mean = math.Sin(x*float64(sp.Stride)) / (float64(sp.Stride) * math.Sin(x))
		}
		if low == 0 {
			low = sp.Peak / mean
		}
		if math.Abs(sp.Peak/(low*mean)-1) > .005 || sp.SpanHz < hz {
			t.Errorf("%.3g MHz: peak %g over %g Hz, want %g", hz/1e6, sp.Peak, sp.SpanHz, low*mean)
		}
	}
}
