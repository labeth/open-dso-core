// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/measure"
)

// measured is what POST /api/measure answers of codes.
// TRLC-LINKS: REQ-DSO-019
func measured(t *testing.T, query string, codes func(int) float64, n int) (int, *measure.Result) {
	t.Helper()
	var b bytes.Buffer
	for i := range n {
		w := uint16(math.Round(codes(i) * 256))
		b.Write([]byte{byte(w), byte(w >> 8)})
	}
	w := httptest.NewRecorder()
	(&Server{}).hMeasure(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/measure?"+query, &b))
	var out struct{ Meas *measure.Result }
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, out.Meas
}

// A stack reads as its channel shows it: 0 to 3.3 V, inverted, is 0 to -3.3 V;
// under AC it lies about 0; and one that stands at the converter's end is a bound.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-217
func TestAStackReadsAsShown(t *testing.T) {
	const vpc = .04
	square := func(i int) float64 {
		if i%1000 < 500 {
			return 128
		}
		return 128 + 3.3/vpc
	}
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > .001 {
			t.Errorf("%s: %.4f, want %.4f", what, got, want)
		}
	}
	_, r := measured(t, "vpc=0.04&off=0&dt=1e-10&inv=1&lo=1536&hi=64768", square, 10000)
	near("inverted Vmax", r.Vmax, 0)
	near("inverted Vmin", r.Vmin, -3.3)
	near("inverted Vmean", r.Vmean, -1.65)
	_, r = measured(t, "vpc=0.04&off=0&dt=1e-10&cpl=1&lo=1536&hi=64768", square, 10000)
	near("AC Vmax", r.Vmax, 1.65)
	near("AC Vmin", r.Vmin, -1.65)
	cut := func(i int) float64 { return math.Min(253, square(i)*1.25) }
	_, r = measured(t, "vpc=0.04&off=0&dt=1e-10&inv=1&lo=1536&hi=64768", cut, 10000)
	if s, _ := r.Of("min"); s.Mark != "<" || s.Why != measure.WhyClipped {
		t.Errorf("inverted and cut at the high end, Vmin says %+v", s)
	}
	_, r = measured(t, "vpc=0.04&off=0&dt=1e-10&cut=2", square, 10000)
	if s, _ := r.Of("max"); s.Mark != ">" {
		t.Errorf("the page's own judgement: %+v", s)
	}
	for _, q := range []string{"vpc=0.04&off=0", "vpc=NaN&off=0&dt=1", "vpc=-1&off=0&dt=1"} {
		if code, _ := measured(t, q, square, 100); code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, code)
		}
	}
	w := httptest.NewRecorder()
	(&Server{}).hMeasure(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/measure?vpc=1&off=0&dt=1", strings.NewReader(strings.Repeat("x", measureMax+2))))
	if w.Code != http.StatusBadRequest {
		t.Errorf("a record too long: %d", w.Code)
	}
}

// A slow sine stacked thirty-two times as fine moves less a point than the stack's
// noise: its frequency is right to 0.1 % all the same, and so is its duty.
// TRLC-LINKS: REQ-DSO-019
func TestAStacksNoiseIsNoEdge(t *testing.T) {
	const period, n = 32 * 5000 / 4, 1 << 17 // 100 kHz at 500 MS/s, by 32, one word in four
	r := rand.New(rand.NewPCG(1, 2))
	noisy := make([]float64, n)
	for i := range noisy {
		noisy[i] = 128 + 50*math.Sin(2*math.Pi*float64(i)/period) + .1*r.NormFloat64()
	}
	dt := 1e-5 / period
	_, m := measured(t, "vpc=0.04&off=0&dt="+jsonNum(dt)+"&lo=1536&hi=64768", func(i int) float64 { return noisy[i] }, n)
	if !m.HasTiming || math.Abs(m.Freq/1e5-1) > .001 || math.Abs(m.Duty-50) > .1 {
		t.Errorf("%.6g Hz, duty %.3g %%, %v", m.Freq, m.Duty, m.HasTiming)
	}
}

// jsonNum is v as a page writes it.
// TRLC-LINKS: REQ-DSO-019
func jsonNum(v float64) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
