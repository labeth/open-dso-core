// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/labeth/open-dso-core/dsp"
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

// TRLC-LINKS: REQ-DSO-021, REQ-DSO-018
func TestLeftEdgeTraceDecodeAndZoneAlignment(t *testing.T) {
	const n = 1024
	f := &sample.Frame{WinPoints: n, TriggerAt: 0, SampleS: 1e-6, Traces: []sample.Trace{{Codes8: uartWave([]int{0x4f, 0x4b, 0x21}, 16, n), Valid: n}, {Ch: 1, Valid: n}}}
	hud := HUD{DecProto: 2, DecBaud: 62500, Zones: []Zone{{DtLoS: 0, DtHiS: 100e-6, VLo: -1.12, VHi: 1.28}}}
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

// A zone, a mask and the super-res review at the code of a flat trace lie on
// that trace, whatever its step's zoom and its invert.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-014
func TestOverlaysLieOnTheTrace(t *testing.T) {
	const n, code = 1000, 136
	flat, bound, mean := make([]uint8, n), make([]uint8, n), make([]float32, n)
	for i := range flat {
		flat[i], bound[i], mean[i] = code, code, code
	}
	for _, zoom := range []int{1, 5} {
		for _, inv := range []bool{false, true} {
			f := &sample.Frame{WinPoints: n, TriggerAt: n / 2, SampleS: 1e-9, Snapshot: sample.Settings{TdivS: 1e-7}, Traces: []sample.Trace{{Codes8: flat, Valid: n}}}
			hud := HUD{NumChans: 1, TrigPosFrac: .5}
			hud.Ch[0] = Channel{Show: true, Zoom: zoom, Inv: inv, VdivV: 1, Probe: 1}
			rows := func(col Color, draw func(Canvas, HUD)) [2]int {
				sf := NewImage565(m800)
				draw(sf, hud)
				lo, hi, ok := traceRows(sf, col)
				if !ok {
					t.Fatal("nothing drawn")
				}
				return [2]int{lo, hi}
			}
			want := rows(colC1, func(sf Canvas, h HUD) { drawTraces(sf, fullPlot, f, h, nil) })
			for name, got := range map[string][2]int{
				"zone": rows(colOK, func(sf Canvas, h HUD) {
					volts := (code - 128) * float64(zoom) / 25
					h.Zones = []Zone{{DtLoS: -1e-7, DtHiS: 1e-7, VLo: volts, VHi: volts}}
					drawZoneMask(sf, fullPlot, f, h, n, n/2, .5)
				}),
				"mask": rows(colMask, func(sf Canvas, h HUD) {
					h.MaskMode, h.MaskLo, h.MaskHi, h.MaskWin = 1, bound, bound, n
					drawZoneMask(sf, fullPlot, f, h, n, n/2, .5)
				}),
				"review": rows(colSR, func(sf Canvas, h HUD) {
					h.SRFocus, h.SRMean, h.SRk, h.SRWinHi, h.SRN, h.SRTaken[0] = 3, mean, 1, n, n, f.Traces[0]
					drawSuperresTrace(sf, fullPlot, h)
				}),
			} {
				if got != want {
					t.Errorf("zoom %d, inverted %v: the %s on rows %v, the trace on %v", zoom, inv, name, got, want)
				}
			}
		}
	}
}

// An AC-coupled record's volts are about its mean: a zone and a mask on it are
// drawn from there, as the trace is, whatever its mean code is.
// TRLC-LINKS: REQ-DSO-014, REQ-DSO-021
func TestOverlaysOnAnACTrace(t *testing.T) {
	p := plotArea{w: 100, h: 400, bot: 400, cpd: 25, span: 200}
	for _, mean := range []float64{128, 168} {
		hud := HUD{NumChans: 2, MaskTaken: sample.Trace{
			Format: sample.Format8, CodesPerDiv: 25, Probe: 1, Scale: sample.Scale{Zero: mean, PerCode: .04},
		}}
		c := &hud.Ch[0]
		c.VdivV, c.Cpl, c.Probe = 1, dsp.CoupleAC, 1
		rows := hud.maskRows(p)
		if got, want := rows[int(mean)+20], p.sy(148); got != want {
			t.Errorf("mean %g: the mask 0.8 V above it at row %d, the trace at %d", mean, got, want)
		}
		if got := c.code(25, .8); math.Abs(got-148) > 1e-9 {
			t.Errorf("a zone's edge at 0.8 V on code %g", got)
		}
	}
}

// The navigator under the plot shows an inverted channel's record turned over,
// as the trace over it is: its picture is the mirrored record's, whatever the
// record's shape.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-310
func TestNavigatorFollowsTheInvert(t *testing.T) {
	const n = 2048
	f, mirrored := flatFrame(128, 128), flatFrame(128, 128)
	f.Seq, mirrored.Seq = 0, 0 // no cached columns between the two
	for i := range n {         // low most of the time, two pulses up
		v := uint8(110)
		if i%1024 > 900 {
			v = 200
		}
		f.Codes8(0)[i], mirrored.Codes8(0)[i] = v, 255-v
	}
	hud := HUD{NumChans: 1, TdivS: 500e-6, TrigPosFrac: .5, Running: true}
	hud.Ch[0] = Channel{VdivV: 1, Probe: 1, Show: true}
	draw := func(f *sample.Frame, inv bool) *Image565 {
		h, sf := hud, NewImage565(m800)
		h.Ch[0].Inv = inv
		drawShellNav(sf, f, h, shellGeo{m: m800, wsW: 640, navT: 100, toolT: 140})
		return sf
	}
	upright, got, want := draw(f, false), draw(f, true), draw(mirrored, false)
	if bytes.Equal(upright.Pix, got.Pix) {
		t.Error("the navigator shows an inverted channel the right way up")
	}
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Error("the navigator of an inverted channel is not its record turned over")
	}
}

// The sheet's signal preview shows the signal as the plot does, turned over,
// magnified and coupled, so that the trigger's level lies on it: here the level
// stands at the volts of a flat line.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212
func TestPreviewShowsTheDisplayedSignal(t *testing.T) {
	const h = 201 // a row a code
	for _, zoom := range []int{1, 5} {
		for _, inv := range []bool{false, true} {
			for _, env := range []bool{false, true} {
				const code = 138
				f := flatFrame(code, 128)
				if env {
					f.Flags |= sample.Envelope
					f.Traces[0].Min8, f.Traces[0].Max8 = make([]uint8, 100), make([]uint8, 100)
					for i := range f.Traces[0].Min8 {
						f.Traces[0].Min8[i], f.Traces[0].Max8[i] = code, code+4
					}
				}
				hud := HUD{NumChans: 1, TdivS: 500e-6, TrigPosFrac: .5, TrigLvlDiv: float64(code-128) * float64(zoom) / 25}
				hud.Ch[0] = Channel{VdivV: 1, Probe: 1, Show: true, Zoom: zoom, Inv: inv}
				sf := NewImage565(m800)
				drawPreviewView(sf, f, hud, nil, image.Rect(100, 100, 400, 100+h))
				lo, hi, ok := traceRows(sf, colC1)
				level, okT := -1, false
				for y := 100; y < 100+h; y++ {
					if at565(sf, 380, y) == pack565(cTrigLevel) {
						level, okT = y, true
					}
				}
				if !ok || !okT || level < lo-zoom || level > hi+zoom { // a code: 255-code, magnified, as the trace
					t.Errorf("zoom %d, inverted %v, envelope %v: the level at row %d, the signal on %d to %d", zoom, inv, env, level, lo, hi)
				}
			}
		}
	}
}

// An AC-coupled record is previewed about the centre, as it is drawn.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212
func TestPreviewOfAnACTrace(t *testing.T) {
	hud := HUD{NumChans: 1, TdivS: 500e-6, TrigPosFrac: .5, TrigLvlDiv: 9}
	hud.Ch[0] = Channel{VdivV: 1, Probe: 1, Show: true, Cpl: dsp.CoupleAC}
	sf := NewImage565(m800)
	drawPreviewView(sf, flatFrame(178, 128), hud, nil, image.Rect(100, 100, 400, 301))
	if lo, hi, ok := traceRows(sf, colC1); !ok || lo < 199 || hi > 201 {
		t.Errorf("a level AC record is previewed on rows %d to %d, not about the centre row 200", lo, hi)
	}
}

// X-Y, its preview and the super-resolved X-Y draw an inverted channel turned
// over, as its trace is and as the page's X-Y does: the picture of the mirrored
// records.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-212
func TestXYFollowsTheInvert(t *testing.T) {
	for _, inv := range [][2]bool{{true, false}, {false, true}, {true, true}} {
		f, mirrored := flatFrame(0, 0), flatFrame(0, 0)
		f.Seq, mirrored.Seq = 0, 0
		var mean, turned [2][]float32
		for ch := range 2 {
			a, b := f.Codes8(ch), mirrored.Codes8(ch)
			mean[ch], turned[ch] = make([]float32, len(a)), make([]float32, len(a))
			for i := range a {
				a[i] = uint8(70 + 60*ch + i*(3-ch)/80)
				if b[i] = a[i]; inv[ch] {
					b[i] = 255 - a[i]
				}
				mean[ch][i], turned[ch][i] = float32(a[i]), float32(b[i])
			}
		}
		hud := HUD{NumChans: 2, TdivS: 500e-6, TrigPosFrac: .5, SRk: 1, SRN: 2048}
		hud.SRTaken = [2]sample.Trace{f.Traces[0], f.Traces[1]}
		hud.XYCh = [2]int{0, 1}
		for ch := range 2 {
			hud.Ch[ch] = Channel{VdivV: 1, Probe: 1, Show: true}
		}
		for name, draw := range map[string]func(Canvas, *sample.Frame, HUD, [2][]float32){
			"X-Y":     func(sf Canvas, f *sample.Frame, h HUD, _ [2][]float32) { drawXY(sf, fullPlot, f, h) },
			"preview": func(sf Canvas, f *sample.Frame, h HUD, _ [2][]float32) { drawThumbXY(sf, f, h, 100, 100, 300, 200) },
			"super-resolved": func(sf Canvas, _ *sample.Frame, h HUD, m [2][]float32) {
				h.SRMean, h.SRMean2 = m[0], m[1]
				drawSuperresXY(sf, fullPlot, h)
			},
		} {
			got, want := NewImage565(m800), NewImage565(m800)
			h := hud
			h.Ch[0].Inv, h.Ch[1].Inv = inv[0], inv[1]
			draw(got, f, h, mean)
			draw(want, mirrored, hud, turned)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("%s with %v inverted is not the picture of the traces shown", name, inv)
			}
		}
	}
}

// Math is of the volts shown: with CH1 inverted the sum is CH2 - CH1 of the
// record, also on a stopped record whose channel is turned over.
// TRLC-LINKS: REQ-DSO-021
func TestMathFollowsTheInvert(t *testing.T) {
	f := deepFrame(9000, 77, 1, false)
	draw := func(mode int, inv bool) *Image565 {
		h, sf := defaultHUD(), NewImage565(m800)
		h.MathMode, h.Ch[0].Inv = mode, inv
		drawMathTrace(sf, fullPlot, f, h, 0, 1, f.Codes8(0), f.Codes8(1), len(f.Codes8(0)), 4500, .5)
		return sf
	}
	want, upright, got := draw(3, false), draw(1, false), draw(1, true)
	if bytes.Equal(got.Pix, upright.Pix) {
		t.Error("the sum is the same with CH1 inverted")
	}
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Error("CH1 + CH2 with CH1 inverted is not CH2 - CH1")
	}
}
