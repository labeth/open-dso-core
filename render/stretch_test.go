// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// otherTdiv are the time/divs records were taken at and are shown at.
var otherTdiv = [][2]float64{{200e-6, 500e-6}, {500e-6, 200e-6}, {200e-6, 50e-6}, {1e-3, 100e-6}, {100e-6, 2e-3}, {1e-3, 1e-6}, {200e-6, 200e-6}}

// timeSquare is the code of a 1 kHz square, high in the half period before its
// trigger's falling edge, t seconds after it.
// TRLC-LINKS: REQ-DSO-021
func timeSquare(t float64) uint8 {
	if p := t * 1e3; p-math.Floor(p) >= .5 {
		return 200
	}
	return 60
}

// takenAt is a record of timeSquare of n samples, cols of them a screen at tdiv,
// the trigger at sample edge.
// TRLC-LINKS: REQ-DSO-021
func takenAt(tdiv float64, n, cols int, edge float64) *sample.Frame {
	f := &sample.Frame{
		WinPoints: cols, TriggerAt: edge, SampleS: 10 * tdiv / float64(cols), Content: sample.RawDecimated, Flags: sample.Ordered,
		Snapshot: sample.Settings{TdivS: tdiv, DisplayedS: tdiv}, Status: sample.Status{Triggered: edge >= 0},
		Traces: []sample.Trace{{Codes8: make([]uint8, n), Valid: n}},
	}
	zero := edge
	if zero < 0 {
		zero = float64(n) / 2
	}
	for i := range n {
		f.Traces[0].Codes8[i] = timeSquare((float64(i) + .5 - zero) * f.SampleS)
	}
	return f
}

// A record drawn at another time/div than its own, held by a stop or on the
// screen until the next one, stands where the axis says: each column has the
// signal of its own time, columns outside the record are empty, and the time
// cursors read the signal's period. It was drawn over the whole screen as if
// taken at the time/div of now, two periods of 1 kHz over 5 ms.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-008
func TestARecordOfAnotherTimeDivStandsWhereTheAxisSays(t *testing.T) {
	for _, kind := range []string{"codes", "words", "pairs", "roll", "envelope"} {
		for _, td := range otherTdiv {
			for _, pos := range []float64{.5, .2} {
				for _, screens := range []float64{1, 1.4, 20} {
					name := fmt.Sprintf("%s of %g ms/div at %g ms/div, trigger at %g, %g screens", kind, td[0]*1e3, td[1]*1e3, pos, screens)
					const cols = 5000
					n := int(cols * screens)
					edge := float64(n)/2 + (pos-.5)*cols
					if kind == "envelope" {
						if n = cols; screens > 1 {
							continue
						}
						edge = pos * cols
					}
					f := takenAt(td[0], n, cols, edge)
					switch k := &f.Traces[0]; kind {
					case "words":
						k.Precision = make([]uint16, n)
						for i, c := range k.Codes8 {
							k.Precision[i] = uint16(c) << 8
						}
						f.Flags |= sample.Precision
					case "pairs":
						f.Content = sample.PeakPairs
					case "roll":
						f.Flags |= sample.Roll
						if pos == .5 { // no trigger: the record's middle is the zero
							f.TriggerAt = -1
						}
					case "envelope":
						k.Min8, k.Max8 = k.Codes8, k.Codes8
						f.Flags |= sample.Envelope
					}
					standsAt(t, name, f, td[1], pos, edge)
				}
			}
		}
	}
}

// standsAt draws f at tdiv and checks each column, and the cursors.
// TRLC-LINKS: REQ-DSO-021
func standsAt(t *testing.T, name string, f *sample.Frame, tdiv, pos, edge float64) {
	t.Helper()
	hud := HUD{Ch: [MaxChans]Channel{{VdivV: 1, Show: true}}, NumChans: 1, TdivS: tdiv, TrigPosFrac: pos, ChanExplicit: true, Zoom: 1}
	sf := NewImage565(m800)
	drawYT(sf, sf, fullPlot, f, hud)
	ink := func(x int) (high, low, drawn bool) {
		for y := range fullPlot.h {
			if at565(sf, x, y) == pack565(colC1) {
				drawn = true
				high, low = high || y == sampleToY(200), low || y == sampleToY(60)
			}
		}
		return high, low, drawn
	}
	span := shownSpan(f, hud, 10)
	if math.Abs(span/(10*tdiv)-1) > 1e-9 && f.WinPoints > 0 && tdiv > f.Snapshot.TdivS/500 {
		t.Errorf("%s: the axis is %g s long", name, span)
		return
	}
	per := span / float64(fullPlot.w) // seconds a column
	near := math.Max(2*per, 1.5*f.SampleS)
	from, to := -edge*f.SampleS, (float64(f.Len())-edge)*f.SampleS
	for x := range fullPlot.w {
		at := (float64(x) + .5 - pos*float64(fullPlot.w)) * per
		high, low, drawn := ink(x)
		switch d := math.Mod(math.Abs(at), .5e-3); {
		case at < from-near || at > to+near:
			if drawn {
				t.Errorf("%s: column %d, %g ms outside the record, is drawn", name, x, at*1e3)
				return
			}
		case at < from+near || at > to-near || d < near || .5e-3-d < near: // an end or an edge
		case high != (timeSquare(at) == 200) || low == high:
			t.Errorf("%s: column %d, at %g ms, high %v, low %v", name, x, at*1e3, high, low)
			return
		}
	}
	hud.CurX = [2]float64{pos, pos + 1e-3/span} // two edges a period apart
	if r := string(cursorReadout(nil, f, hud, m800)); !strings.Contains(r, "1.00 ms") || !strings.Contains(r, "1.000 kHz") {
		t.Errorf("%s: the cursors a period apart read %q", name, r)
	}
}

// A zone and a mask stand on a stopped record's signal at
// another time/div, as the trace does.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-008
func TestMarksOfARecordStandOnItAtAnotherTimeDiv(t *testing.T) {
	const cols = 5000
	for _, now := range []float64{200e-6, 500e-6, 100e-6} {
		f := takenAt(200e-6, cols, cols, cols/2)
		hud := HUD{Ch: [MaxChans]Channel{{VdivV: 1, Show: true}}, NumChans: 1, TdivS: now, TrigPosFrac: .5, ChanExplicit: true}
		column := func(at float64) int { return int((at/(10*now) + .5) * float64(fullPlot.w)) } // of a time from the trigger
		inked := func(sf *Image565, c Color) (first, last int) {
			first, last = -1, -1
			for x := range fullPlot.w {
				for y := range m800.H {
					if at565(sf, x, y) == pack565(c) {
						if first < 0 {
							first = x
						}
						last = x
						break
					}
				}
			}
			return first, last
		}
		near := func(what string, got, want int) {
			t.Helper()
			if got < want-3 || got > want+3 {
				t.Errorf("at %g us/div %s at column %d, want %d", now*1e6, what, got, want)
			}
		}

		hud.Zones = []Zone{{DtLoS: -200e-6, DtHiS: 300e-6, VLo: -1, VHi: 1}}
		win, xc, pos := traceWindow(f, hud, frameValid(f))
		sf := NewImage565(m800)
		drawZoneMask(sf, fullPlot, f, hud, win, xc, pos)
		a, b := inked(sf, colOK)
		near("the zone begins", a, column(-200e-6))
		near("the zone ends", b, column(300e-6))

		hud.Zones, hud.MaskMode, hud.MaskWin, hud.MaskSampleS, hud.MaskTdivS = nil, 1, cols, f.SampleS, 200e-6
		hud.MaskLo, hud.MaskHi = make([]uint8, cols), make([]uint8, cols)
		for i := range hud.MaskLo { // a step at the trigger
			hud.MaskLo[i], hud.MaskHi[i] = 60, 200
			if i >= cols/2 {
				hud.MaskLo[i], hud.MaskHi[i] = 100, 160
			}
		}
		sf = NewImage565(m800)
		drawZoneMask(sf, fullPlot, f, hud, win, xc, pos)
		a, b = inked(sf, colMask)
		near("the mask begins", a, max(column(-1e-3), 0))
		near("the mask ends", b, min(column(1e-3), fullPlot.w-1))
		for x := range fullPlot.w {
			if at565(sf, x, sampleToY(160)) == pack565(colMask) {
				near("the mask's step", x, column(0))
				break
			}
		}
	}
}
