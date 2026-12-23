// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"testing"

	"github.com/labeth/open-dso-core/sample"
)

// traceRows scans the mid-screen window (clear of the top-bar channel labels,
// the left-edge ground markers and the right-edge trigger handle) and returns
// the min/max row holding a pixel of the given trace colour.
// TRLC-LINKS: REQ-DSO-021
func traceRows(sf *Image565, col Color) (minY, maxY int, found bool) {
	minY, maxY = H, -1
	for y := 16; y <= 450; y++ {
		for x := 40; x <= 760; x++ {
			if at565(sf, x, y) == pack565(col) {
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	return minY, maxY, maxY >= 0
}

// TRLC-LINKS: REQ-DSO-021
func flatFrame(v1, v2 uint8) *sample.Frame {
	const n = 2048
	f := &sample.Frame{
		WinPoints: n,
		Seq:       1,
		TriggerAt: -1,
		SampleS:   800e-9,
		SourcePtp: 0,
		Snapshot:  sample.Settings{TdivS: 500e-6, DisplayedS: 500e-6},
		Traces:    []sample.Trace{{Codes8: make([]uint8, n), Valid: n}, {Ch: 1, Codes8: make([]uint8, n), Valid: n}},
	}
	for i := range n {
		f.Codes8(0)[i], f.Codes8(1)[i] = v1, v2
	}
	return f
}

// TestRenderINVSFlipsTrace pins the LCD half of the display-level INVS
// contract: with HUD.Inv set, the rendered Y-T trace is mirrored about the
// display centre — y(v) becomes y(255−v) — for BOTH channels, independently,
// while nothing else about the render is inverted.
// TRLC-LINKS: REQ-DSO-021
func TestRenderINVSFlipsTrace(t *testing.T) {
	f := flatFrame(168, 88) // C1 above centre, C2 below — asymmetric on purpose
	hud := HUD{
		Ch: [MaxChans]Channel{{VdivV: 1, Show: true}, {VdivV: 1, Show: true}}, TdivS: 500e-6, TrigPosFrac: 0.5,
		NumChans: 2, Running: true,
	}

	render := func(h HUD) *Image565 {
		sf := NewImage565(m800)
		drawTraces(sf, fullPlot, f, h, nil)
		return sf
	}

	// Baseline: each flat trace sits on its sampleToY row.
	sf := render(hud)
	for _, c := range []struct {
		col  Color
		code uint8
	}{{colC1, 168}, {colC2, 88}} {
		lo, hi, ok := traceRows(sf, c.col)
		if !ok || lo != hi || lo != sampleToY(float64(c.code)) {
			t.Fatalf("baseline code %d: rows [%d,%d] ok=%v, want the single row %d",
				c.code, lo, hi, ok, sampleToY(float64(c.code)))
		}
	}

	// Inv1 only: C1 mirrors to 255−168, C2 stays put.
	hud.Ch[0].Inv = true
	sf = render(hud)
	if lo, hi, ok := traceRows(sf, colC1); !ok || lo != hi || lo != sampleToY(255-168) {
		t.Fatalf("Inv1 C1: rows [%d,%d] ok=%v, want %d", lo, hi, ok, sampleToY(255-168))
	}
	if lo, _, ok := traceRows(sf, colC2); !ok || lo != sampleToY(88) {
		t.Fatalf("Inv1 must not move C1's neighbour: C2 row %d, want %d", lo, sampleToY(88))
	}

	// Both inverted: C2 mirrors too.
	hud.Ch[1].Inv = true
	sf = render(hud)
	if lo, hi, ok := traceRows(sf, colC2); !ok || lo != hi || lo != sampleToY(255-88) {
		t.Fatalf("Inv2 C2: rows [%d,%d] ok=%v, want %d", lo, hi, ok, sampleToY(255-88))
	}
}

// TestRenderINVSFlipsEnvelope pins the envelope (peak-detect/roll) path: the
// inverted band's rows are the mirror of the upright band's codes.
// TRLC-LINKS: REQ-DSO-021
func TestRenderINVSFlipsEnvelope(t *testing.T) {
	const n = 400
	f := &sample.Frame{
		Seq:      1,
		Flags:    sample.Envelope,
		Snapshot: sample.Settings{TdivS: 0.1, DisplayedS: 0.1},
		Traces:   []sample.Trace{{Codes8: make([]uint8, 8), Valid: 8, Min8: make([]uint8, n)[:n], Max8: make([]uint8, n)[:n]}, {Ch: 1, Codes8: make([]uint8, 8), Valid: 8, Min8: make([]uint8, n)[:n], Max8: make([]uint8, n)[:n]}},
	}
	for i := range n {
		f.Min8(0)[i], f.Max8(0)[i] = 100, 150
		f.Min8(1)[i], f.Max8(1)[i] = 60, 70
	}
	hud := HUD{
		Ch: [MaxChans]Channel{{VdivV: 1, Show: true}, {VdivV: 1, Show: true}}, TdivS: 0.1, TrigPosFrac: 0.5,
		NumChans: 2, Running: true,
	}
	sf := NewImage565(m800)
	drawTraces(sf, fullPlot, f, hud, nil)
	lo, hi, ok := traceRows(sf, colC1)
	if !ok || lo != sampleToY(150) || hi != sampleToY(100) {
		t.Fatalf("baseline env band [%d,%d] ok=%v, want [%d,%d]",
			lo, hi, ok, sampleToY(150), sampleToY(100))
	}

	hud.Ch[0].Inv = true
	sf = NewImage565(m800)
	drawTraces(sf, fullPlot, f, hud, nil)
	lo, hi, ok = traceRows(sf, colC1)
	if !ok || lo != sampleToY(255-100) || hi != sampleToY(255-150) {
		t.Fatalf("inverted env band [%d,%d] ok=%v, want [%d,%d]",
			lo, hi, ok, sampleToY(255-100), sampleToY(255-150))
	}
	// The un-inverted neighbour is untouched.
	if lo, hi, ok = traceRows(sf, colC2); !ok || lo != sampleToY(70) || hi != sampleToY(60) {
		t.Fatalf("Inv1 must not move C2's env band: [%d,%d] ok=%v", lo, hi, ok)
	}
}

// TRLC-LINKS: REQ-DSO-021
func TestTriggerPositionMarkerEndpoints(t *testing.T) {
	for _, tc := range []struct {
		pos float64
		x   int
	}{{0, 0}, {.5, W / 2}, {1, W - 1}} {
		sf := NewImage565(m800)
		drawMarkers(sf, fullPlot, nil, HUD{TrigPosFrac: tc.pos})
		if at565(sf, tc.x, 9) != pack565(colTrig) {
			t.Errorf("position %g: missing pointer tip at %d", tc.pos, tc.x)
		}
	}
}

// TRLC-LINKS: REQ-DSO-021, REQ-DSO-018
func TestLeftEdgeTraceDecodeAndZoneAlignment(t *testing.T) {
	const n = 1024
	f := &sample.Frame{WinPoints: n, TriggerAt: 0, SampleS: 1e-6, Traces: []sample.Trace{{Codes8: uartWave([]int{0x4f, 0x4b, 0x21}, 16, n), Valid: n}, {Ch: 1, Valid: n}}}
	hud := HUD{DecProto: 2, DecBaud: 62500, Zones: []Zone{{DtLoS: 0, DtHiS: 100e-6, CodeLo: 100, CodeHi: 160}}}
	for _, tc := range []struct {
		name string
		draw func(Canvas, float64, float64)
	}{
		{"trace", func(sf Canvas, xc, pf float64) { drawTrace(sf, f.Codes8(0), n, xc, false, colC1, pf) }},
		{"decode", func(sf Canvas, xc, pf float64) { drawDecode(sf, fullPlot, f, hud, n, xc, pf) }},
		{"zone", func(sf Canvas, xc, pf float64) { drawZoneMask(sf, fullPlot, f, hud, n, xc, pf) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := NewImage565(m800), NewImage565(m800)
			tc.draw(a, 0, 0)
			tc.draw(b, n/2, .5)
			if !bytes.Equal(a.Pix, b.Pix) {
				t.Fatal("left-edge view differs from the same sample window at center position")
			}
		})
	}
}

// A mask built from full-rate records draws over the live envelope of the same
// timebase through trigger-relative time, where the engine tests it, as on
// frames of its own sampling.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-014
func TestMaskOverlayThroughTime(t *testing.T) {
	lo, hi := make([]uint8, 1000), make([]uint8, 1000)
	for j := range lo {
		lo[j], hi[j] = 20, 40
		if j >= 500 {
			lo[j], hi[j] = 200, 220
		}
	}
	hud := HUD{MaskMode: 1, MaskLo: lo, MaskHi: hi, MaskWin: 1000, MaskTdivS: 100e-9, MaskSampleS: 1e-9, TrigPosFrac: .5}
	draw := func(n int, sampleS float64) *Image565 {
		f := &sample.Frame{WinPoints: n, TriggerAt: float64(n) / 2, SampleS: sampleS, Snapshot: sample.Settings{TdivS: 100e-9}, Traces: []sample.Trace{{Codes8: make([]uint8, n), Valid: n}, {Ch: 1, Valid: n}}}
		sf := NewImage565(m800)
		drawZoneMask(sf, fullPlot, f, hud, n, float64(n)/2, .5)
		return sf
	}
	own, env := draw(1000, 1e-9), draw(100, 10e-9)
	p := fullPlot
	for _, c := range []struct {
		x    int
		code float64
	}{{p.w / 4, 20}, {p.w / 4, 40}, {3 * p.w / 4, 200}, {3 * p.w / 4, 220}} {
		if at565(own, c.x, p.sy(c.code)) != pack565(colMask) || at565(env, c.x, p.sy(c.code)) != pack565(colMask) {
			t.Errorf("mask line at x %d, code %g: own sampling %v, envelope %v", c.x, c.code,
				at565(own, c.x, p.sy(c.code)) == pack565(colMask), at565(env, c.x, p.sy(c.code)) == pack565(colMask))
		}
	}
	// the trigger moved from the middle to a quarter: the step stands at it
	hud.TrigPosFrac, hud.MaskShift = .25, .25
	f := &sample.Frame{WinPoints: 1000, TriggerAt: 250, SampleS: 1e-9, Snapshot: sample.Settings{TdivS: 100e-9}, Traces: []sample.Trace{{Codes8: make([]uint8, 1000), Valid: 1000}, {Ch: 1, Valid: 1000}}}
	moved := NewImage565(m800)
	drawZoneMask(moved, fullPlot, f, hud, 1000, 250, .25)
	for _, c := range []struct {
		x    int
		code float64
	}{{p.w/4 - 6, 20}, {p.w/4 + 6, 200}, {p.w / 2, 220}} {
		if at565(moved, c.x, p.sy(c.code)) != pack565(colMask) {
			t.Errorf("trigger at a quarter: no mask line at x %d, code %g", c.x, c.code)
		}
	}
}
