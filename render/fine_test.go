// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
)

// drawFineTraceRef is the original allocation+vline Q8.8 renderer kept as an
// exact pixel oracle for drawFineTraceID.
// TRLC-LINKS: REQ-DSO-021
func drawFineTraceRef(sf Canvas, p plotArea, q []uint16, held []bool, win int, xc float64, interp bool, col Color, posFrac float64, zoom, cpl int, inv bool) {
	out := append([]uint16(nil), q...)
	switch cpl {
	case dsp.CoupleGND:
		for i := range out {
			out[i] = sample.Mid8 << 8
		}
	case dsp.CoupleAC:
		var sum uint64
		for _, v := range q {
			sum += uint64(v)
		}
		mean := float64(sum) / float64(len(q))
		for i, v := range q {
			out[i] = uint16(math.Max(0, math.Min(0xFFFF, math.Round(float64(v)-mean+sample.Mid8*256))))
		}
	}
	if inv {
		for i, v := range out {
			out[i] = 0xFFFF - v
		}
	}
	n := len(out)
	if n == 0 {
		return
	}
	if len(held) != n {
		held = nil
	}
	z := 1.0
	if zoom > 1 {
		z = float64(zoom)
	}
	win = min(win, n)
	if !(posFrac >= 0 && posFrac <= 1) {
		posFrac = 0.5
	}
	left := xc - float64(win)*posFrac
	row := func(v float64) int { return p.sy(sample.Mid8 + (v-sample.Mid8)*z) }
	gap := func(a, b int) bool { // no capture covered samples a to b
		return held != nil && !slices.Contains(held[a:b+1], false)
	}
	if !interp && float64(win) > 1.5*float64(p.w) {
		prevY := -1
		for x := range p.w {
			a := int(math.Floor(left + float64(x)*float64(win)/float64(p.w)))
			b := int(math.Floor(left+float64(x+1)*float64(win)/float64(p.w))) - 1
			off := a >= n || max(b, a) < 0 // off the record
			a = min(max(a, 0), n-1)
			b = min(max(b, a), n-1)
			if off || gap(a, b) {
				prevY = -1
				continue
			}
			lo, hi := out[a], out[a]
			for _, v := range out[a+1 : b+1] {
				lo, hi = min(lo, v), max(hi, v)
			}
			yTop, yBot := row(qCode(hi)), row(qCode(lo))
			if prevY >= 0 {
				yTop, yBot = min(yTop, prevY), max(yBot, prevY)
			}
			vline(sf, x, yTop, yBot, col)
			prevY = row(qCode(out[b]))
		}
		return
	}
	prevX, prevY := -1, 0
	for x := range p.w {
		pos := left + float64(x)*float64(win)/float64(p.w)
		posC := min(max(pos, 0), float64(n-1))
		i := int(posC)
		if pos <= -1 || pos >= float64(n) || gap(i, i) {
			prevX = -1
			continue
		}
		v := qCode(out[i])
		if interp && i+1 < n {
			v += (qCode(out[i+1]) - v) * (posC - float64(i))
		}
		y := row(v)
		if prevX >= 0 {
			drawLine(sf, prevX, prevY, x, y, col)
		} else {
			sf.SetPixel(x, y, col)
		}
		prevX, prevY = x, y
	}
}

// TestFineTraceMatchesRef checks pixel-for-pixel equality across DC/AC/GND,
// invert, dense/sparse/interp, zoom, held stretches, and pan offsets.
// TRLC-LINKS: REQ-DSO-021
func TestFineTraceMatchesRef(t *testing.T) {
	q := make([]uint16, 20000)
	for i := range q {
		q[i] = uint16((150 + 50*math.Sin(float64(i)*0.07) + 20*math.Cos(float64(i)*0.73)) * 256)
	}
	held := make([]bool, len(q))
	for i := 5000; i < 8000; i++ {
		held[i] = true
	}
	plots := []plotArea{
		fullPlot,
		{top: 20, bot: 400, y0: 14, h: 400, w: 700, m: m800, cpd: defaultCodesPerDiv, span: 8 * defaultCodesPerDiv},
		{top: 0, bot: 363, y0: 0, h: 364, w: 690, m: m800, cpd: 30, span: 240},
	}
	seq := uint64(100)
	for pi, p := range plots {
		for _, cpl := range []int{dsp.CoupleDC, dsp.CoupleAC, dsp.CoupleGND} {
			for _, inv := range []bool{false, true} {
				for _, tc := range []struct {
					name   string
					win    int
					xc     float64
					interp bool
					held   []bool
					zoom   int
				}{
					{"dense", 20000, 10000, false, nil, 1},
					{"dense-zoom2", 20000, 10000, false, nil, 2},
					{"dense-held-pan", 12000, -500, false, held, 1},
					{"sparse", 500, 10000, false, nil, 1},
					{"interp", 500, 10000, true, held, 2},
				} {
					seq++
					got, want := NewImage565(m800), NewImage565(m800)
					drawFineTraceID(got, p, traceID{seq: seq, ch: 1}, q, tc.held, tc.win, tc.xc, tc.interp, colC1, 0.5, lens{z: float64(max(tc.zoom, 1))}, cpl, inv)
					// Second call exercises denseCache16 + meanQ16Cache hit.
					got2 := NewImage565(m800)
					drawFineTraceID(got2, p, traceID{seq: seq, ch: 1}, q, tc.held, tc.win, tc.xc, tc.interp, colC1, 0.5, lens{z: float64(max(tc.zoom, 1))}, cpl, inv)
					drawFineTraceRef(want, p, q, tc.held, tc.win, tc.xc, tc.interp, colC1, 0.5, tc.zoom, cpl, inv)
					if !bytes.Equal(got.Pix, want.Pix) {
						t.Fatalf("plot %d cpl=%d inv=%v %s: first draw differs from ref", pi, cpl, inv, tc.name)
					}
					if !bytes.Equal(got2.Pix, want.Pix) {
						t.Fatalf("plot %d cpl=%d inv=%v %s: cached draw differs from ref", pi, cpl, inv, tc.name)
					}
				}
			}
		}
	}
}

// drawFineTrace is drawFineTraceID for words shown as they are, nothing kept.
// TRLC-LINKS: REQ-DSO-021
func drawFineTrace(sf Canvas, p plotArea, q []uint16, held []bool, win int, xc float64, interp bool, col Color, posFrac float64, zoom int) {
	drawFineTraceID(sf, p, traceID{}, q, held, win, xc, interp, col, posFrac, lens{z: float64(max(zoom, 1))}, dsp.CoupleDC, false)
}
