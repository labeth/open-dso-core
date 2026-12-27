// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"math"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// antiphase is a frame of two sines in antiphase, of per values a period, or a
// live picture's extremes of ones far faster.
// TRLC-LINKS: REQ-DSO-021
func antiphase(per float64, pairs bool) *sample.Frame {
	const n = 4096
	a, b := make([]uint8, n), make([]uint8, n)
	for i := range a {
		s := 80 * math.Sin(2*math.Pi*float64(i)/per)
		if pairs {
			s = 80 - 160*float64(1-i%2)
		}
		a[i] = uint8(math.Round(128 + s))
		b[i] = uint8(math.Round(128 - s))
		if pairs {
			b[i] = a[i] // both bands go from the bottom to the top
		}
	}
	f := &sample.Frame{SampleS: 1e-6, WinPoints: n, TriggerAt: n / 2, Traces: []sample.Trace{{Codes8: a, Valid: n}, {Ch: 1, Codes8: b, Valid: n}}}
	if pairs {
		f.Content, f.Flags = sample.PeakPairs, sample.Ordered
	}
	return f
}

// Of a live picture's extremes that do not follow the signals neither a math
// trace nor an X-Y figure is drawn, but the reason: C1 - C2 of two sines in
// antiphase was a line at 0 V, and their X-Y the other diagonal.
// TRLC-LINKS: REQ-DSO-021
func TestNoFigureOfExtremes(t *testing.T) {
	for name, draw := range map[string]func(sf Canvas, f *sample.Frame, h HUD){
		"math": func(sf Canvas, f *sample.Frame, h HUD) { drawMath(sf, fullPlot, f, h, 4096, float64(m800.W)/2, .5) },
		"X-Y":  func(sf Canvas, f *sample.Frame, h HUD) { drawXY(sf, fullPlot, f, h) },
	} {
		h := defaultHUD()
		h.MathMode = 2
		for _, x := range []struct{ pairs, running bool }{{true, true}, {true, false}, {false, true}} {
			pairs, says := x.pairs, map[bool]string{true: noSamples, false: "press Run for samples"}[x.running]
			h.Running = x.running
			got, why := NewImage565(m800), NewImage565(m800)
			draw(got, antiphase(400, pairs), h)
			if name == "math" {
				DrawText(why, 300, 12, "M: "+says, colMath, 1)
			} else {
				DrawText(why, 8, fullPlot.y0+fullPlot.h/2, "X-Y: "+says, colMath, 1)
			}
			if said := bytes.Equal(got.Pix, why.Pix); said != pairs {
				t.Errorf("%s, extremes %v, running %v: the reason alone is drawn: %v", name, pairs, x.running, said)
			}
		}
	}
}

// X-Y's ten divisions across are the grid's: a code a division right of the
// middle is drawn on the next grid line.
// TRLC-LINKS: REQ-DSO-021
func TestXYLiesOnTheGrid(t *testing.T) {
	for div := -4; div <= 4; div++ {
		c := uint8(128 + 25*div)
		f := &sample.Frame{WinPoints: 16, Traces: []sample.Trace{{Codes8: bytes.Repeat([]uint8{c}, 16), Valid: 16}, {Ch: 1, Codes8: bytes.Repeat([]uint8{90, 166}, 8), Valid: 16}}}
		im := NewImage565(m800)
		drawXY(im, fullPlot, f, defaultHUD())
		y := fullPlot.sy(128)
		at := -1
		for x := range m800.W {
			if i := 2 * (y*m800.W + x); im.Pix[i] != 0 || im.Pix[i+1] != 0 {
				at = x
				break
			}
		}
		if want := (5 + div) * m800.W / 10; at < want-1 || at > want+1 {
			t.Errorf("%+d divisions: at column %d, the grid line is at %d", div, at, want)
		}
	}
}
