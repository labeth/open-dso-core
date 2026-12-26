// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"encoding/binary"
	"math"
	"net/http"
	"strconv"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/measure"
	"github.com/labeth/open-dso-core/sample"
)

// measureMax is the most a record to measure may hold, bytes: 128 k words.
const measureMax = 256 << 10

// hMeasure measures a record a page made of the scope's (super-resolution's
// stack), as the scope measures its own: the body is its Q8.8 words, little
// endian; vpc, off and dt are the volts a code, the offset and the seconds a word;
// cpl and inv how the channel is shown; lo and hi the converter's ends as words,
// or cut=1 (low), 2 (high) or 3 when the page has judged that. The reply is
// {"ok","meas"}, meas as a frame has it.
// TRLC-LINKS: REQ-DSO-019, REQ-DSO-162, REQ-DSO-217
func (s *Server) hMeasure(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	num := func(name string) float64 {
		v, err := strconv.ParseFloat(q.Get(name), 64)
		if err != nil || math.IsInf(v, 0) {
			return math.NaN()
		}
		return v
	}
	v := measure.View{VoltsPerCode: num("vpc"), OffV: num("off"), SampleS: num("dt"), Invert: q.Get("inv") == "1"}
	switch q.Get("cpl") {
	case "1":
		v.Coupling = dsp.CoupleAC
	case "2":
		v.Coupling = dsp.CoupleGND
	}
	if !(v.VoltsPerCode > 0) || !(v.SampleS > 0) || math.IsNaN(v.OffV) {
		http.Error(w, "vpc, off and dt are needed", http.StatusBadRequest)
		return
	}
	body, err := ReadBody(http.MaxBytesReader(w, r.Body, measureMax), nil, r.ContentLength, measureMax)
	if err != nil || len(body) < 32 || len(body)%2 != 0 {
		http.Error(w, "the body is 16 to 128 k words", http.StatusBadRequest)
		return
	}
	n := len(body) / 2
	t := sample.Trace{Valid: n, Format: sample.Format8, Codes8: make([]uint8, n), Precision: make([]uint16, n), PrecisionFrac: 8}
	for i := range n {
		word := binary.LittleEndian.Uint16(body[2*i:])
		t.Precision[i], t.Codes8[i] = word, uint8(min(255, (uint32(word)+128)>>8)) //nolint:gosec // at most 255
	}
	if lo, hi := num("lo"), num("hi"); lo >= 0 && hi > lo && hi <= math.MaxUint16 {
		t.Ends = [2]uint16{uint16(lo), uint16(hi)}
	} else {
		t.Ends = [2]uint16{0, math.MaxUint16}
	}
	f := &sample.Frame{SampleS: v.SampleS, Content: sample.RawFullRate, TriggerAt: -1, Traces: []sample.Trace{t}}
	res := v.Shown(f, 0)
	if by := q.Get("cut"); by != "" && v.Coupling != dsp.CoupleGND {
		low, high := by == "1" || by == "3", by == "2" || by == "3"
		if v.Invert {
			low, high = high, low
		}
		res = res.WithClip(low, high)
	}
	WriteJSON(w, map[string]any{"ok": res != nil, "meas": v.Said(res)})
}
