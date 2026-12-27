// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labeth/open-dso-core/webserver/wire"
)

// bodeSweep is a scope with a sweep of these gains, a decade a point.
type bodeSweep []float64

// TRLC-LINKS: REQ-DSO-162
func (b bodeSweep) BodePoints() []wire.BodePoint {
	pts := make([]wire.BodePoint, len(b))
	for i, g := range b {
		pts[i] = wire.BodePoint{FreqHz: math.Pow(10, float64(i+1)), GainDB: g}
	}
	return pts
}

// bodeScope serves one sweep.
type bodeScope struct {
	Scope
	pts bodeSweep
}

// TRLC-LINKS: REQ-DSO-162
func (b bodeScope) Bode() (Bode, bool) { return b.pts, true }

// The page is given the peak and the -3 dB points of the screen's rule: a high
// pass has its lower one, which counting from the first point never found.
// TRLC-LINKS: REQ-DSO-162, REQ-DSO-216
func TestBodeEdgesForThePage(t *testing.T) {
	for name, x := range map[string]struct {
		pts             bodeSweep
		peak, low, high float64
	}{
		"high pass": {bodeSweep{-40, -20, -4, -1, 0}, 4, 2, -1},
		"band pass": {bodeSweep{-20, -2, 0, -2, -9}, 2, 0, 4},
		"low pass":  {bodeSweep{0, -.5, -3.5, -20}, 0, -1, 2},
	} {
		w := httptest.NewRecorder()
		(&Server{sc: bodeScope{pts: x.pts}}).hBode(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/bode", nil))
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out["peak"] != x.peak || out["low_3db"] != x.low || out["high_3db"] != x.high {
			t.Errorf("%s: peak %v, low %v, high %v", name, out["peak"], out["low_3db"], out["high_3db"])
		}
	}
}
