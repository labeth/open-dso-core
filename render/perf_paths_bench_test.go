// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// The paths a live frame takes that the other benchmarks leave out: the
// ground's fill (not black), the frame's text, and the traces coupled,
// inverted, of precision words and of math, each on a new frame every time
// (live) or on the same one (held).

// TRLC-LINKS: REQ-DSO-021
func BenchmarkFillGround(b *testing.B) {
	sf := NewImage565(m800)
	for b.Loop() {
		sf.Fill(colBG)
	}
}

// TRLC-LINKS: REQ-DSO-021
func BenchmarkFillPane(b *testing.B) {
	sf := NewImage565(m800)
	for b.Loop() {
		fillRect(sf, 13, 40, 690, 300, colBG)
	}
}

// TRLC-LINKS: REQ-DSO-021
func BenchmarkUIText(b *testing.B) {
	sf := NewImage565(m800)
	sf.Fill(colBG)
	for b.Loop() {
		UIText(sf, 10, 20, "CH1 500mV/div · 200µs/div ×10 −1.25 V", colTrig, fSans)
	}
}

// TRLC-LINKS: REQ-DSO-021
func BenchmarkDrawEnvelopeOnly(b *testing.B) {
	sf := NewImage565(m800)
	mn, mx := make([]uint8, 750), make([]uint8, 750)
	for i := range mn {
		mn[i], mx[i] = uint8(60+i%9), uint8(180+i%7)
	}
	for b.Loop() {
		drawEnvelope(sf, fullPlot, mn, mx, len(mn), colC1, lens{z: 1})
	}
}

// TRLC-LINKS: REQ-DSO-021
func BenchmarkRenderTraces(b *testing.B) {
	const n = 20000
	mk := func(fine bool) *sample.Frame {
		f := &sample.Frame{Seq: 1 << 40, WinPoints: n, TriggerAt: n / 2, SampleS: 1e-9}
		for ch := range 2 {
			tr := sample.Trace{Ch: ch, Codes8: make([]uint8, n), Valid: n}
			for i := range n {
				v := 128 + 60*math.Sin(float64(i)*0.013*float64(1+ch))
				tr.Codes8[i] = uint8(v)
				if fine {
					tr.Precision = append(tr.Precision, uint16(v*256))
				}
			}
			f.Traces = append(f.Traces, tr)
		}
		return f
	}
	for _, c := range []struct {
		name      string
		fine      bool
		live      bool
		cpl, math int
		win       int
	}{
		{"DC/live", false, true, 0, 0, n},
		{"DC/held", false, false, 0, 0, n},
		{"AC/live", false, true, 1, 0, n},
		{"AC/held", false, false, 1, 0, n},
		{"fineDC/live", true, true, 0, 0, n},
		{"fineDC/held", true, false, 0, 0, n},
		{"fineAC/live", true, true, 1, 0, n},
		{"math/live", false, true, 0, 1, n},
		{"math/held", false, false, 0, 1, n},
		{"mathZoomed/live", false, true, 0, 1, n / 10},
		{"sparse/live", false, true, 0, 0, 700},
	} {
		b.Run(c.name, func(b *testing.B) {
			f, sf := mk(c.fine), NewImage565(m800)
			h := defaultHUD()
			h.NumChans, h.Zoom, h.TrigPosFrac, h.MathMode = 2, 1, 0.5, c.math
			h.Ch[0].Cpl, h.Ch[1].Inv = c.cpl, c.cpl != 0
			f.WinPoints = c.win
			p := fullPlot
			p.fine = c.fine
			b.ReportAllocs()
			for b.Loop() {
				if c.live {
					f.Seq++
				}
				drawTraces(sf, p, f, h, nil)
			}
		})
	}
}

// An afterglow layer as it is: two traces and their fading tails, the rest
// black.
// TRLC-LINKS: REQ-DSO-021
func BenchmarkAfterglow(b *testing.B) {
	layer, sf := NewImage565(m800), NewImage565(m800)
	for b.Loop() {
		for x := range W {
			vline(layer, x, 120+x%40, 130+x%40, colC1)
			vline(layer, x, 300+x%25, 306+x%25, colC2)
		}
		layer.FadeToBlack()
		sf.BlitBright(layer)
	}
}
