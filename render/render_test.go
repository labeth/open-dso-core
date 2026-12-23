// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"math"
	"testing"

	"github.com/labeth/open-dso-core/framecalc"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// TRLC-LINKS: REQ-DSO-021
func testFrame(valid int) *sample.Frame {
	f := &sample.Frame{
		WinPoints: valid,
		TriggerAt: float64(valid) / 2,
		SourcePtp: 144,
		Seq:       1,
		SampleS:   800e-9,
		Snapshot:  sample.Settings{TdivS: 500e-6},
		Traces:    []sample.Trace{{Codes8: make([]uint8, valid), Valid: valid}, {Ch: 1, Codes8: make([]uint8, valid), Valid: valid}},
	}
	for i := range f.Codes8(0) {
		if (i/128)%2 == 0 {
			f.Codes8(0)[i] = 200
		} else {
			f.Codes8(0)[i] = 56
		}
		f.Codes8(1)[i] = 128
	}
	return f
}

// TRLC-LINKS: REQ-DSO-021
func defaultHUD() HUD {
	return HUD{
		Ch: [MaxChans]Channel{{VdivV: 1}, {VdivV: 1}}, TdivS: 500e-6, TrigRising: true,
		Running: true, SampleS: 800e-9, NumChans: 2,
	}
}

// TRLC-LINKS: REQ-DSO-021
func countColor(m *Image565, c Color) int {
	n := 0
	for y := range H {
		for x := range W {
			if at565(m, x, y) == pack565(c) {
				n++
			}
		}
	}
	return n
}

// TRLC-LINKS: REQ-DSO-021
func countColorIn(m *Image565, c Color, x0, y0, x1, y1 int) int {
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if at565(m, x, y) == pack565(c) {
				n++
			}
		}
	}
	return n
}

// Persistence: rendering two frames with the trace at different vertical
// positions must leave BOTH on the persist layer — the previous one faded (but
// still non-black) and the current one bright — i.e. an afterglow.
// TRLC-LINKS: REQ-DSO-021
func TestRenderPersistence(t *testing.T) {
	persist := NewImage565(m800)
	sf := NewImage565(m800)
	h := defaultHUD()
	h.Persist = true
	h.Ch[0].Show, h.Ch[1].Show = true, false
	flat := func(v uint8) *sample.Frame {
		f := testFrame(2048)
		for i := range f.Codes8(0) {
			f.Codes8(0)[i] = v
		}
		return f
	}
	rowHasInk := func(m *Image565, y int) bool {
		for x := range W - 160 {
			if at565(m, x, y) != 0 {
				return true
			}
		}
		return false
	}
	drawTraces(sf, fullPlot, flat(210), h, persist) // high trace
	drawTraces(sf, fullPlot, flat(46), h, persist)  // low trace (different position)
	if !rowHasInk(persist, sampleToY(210)) {
		t.Error("persistence lost the previous (faded) trace — no afterglow")
	}
	if !rowHasInk(persist, sampleToY(46)) {
		t.Error("persistence missing the current trace")
	}
	// With persistence OFF, the persist layer is untouched (no fade/draw).
	blank := NewImage565(m800)
	h.Persist = false
	drawTraces(sf, fullPlot, flat(128), h, blank)
	if rowHasInk(blank, sampleToY(128)) {
		t.Error("persistence off should not draw onto the persist layer")
	}
}

// The alternate views (web parity) must each render distinct output: X-Y and
// math draw the purple math colour; FFT draws a spectrum.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070
func TestRenderAltViews(t *testing.T) {
	f := testFrame(2048)
	f.Traces[1].Codes8 = make([]uint8, len(f.Codes8(1)))
	for i := range f.Codes8(1) { // give C2 a ramp so X-Y/math aren't degenerate
		f.Codes8(1)[i] = uint8(i % 200)
	}

	xy := NewImage565(m800)
	h := defaultHUD()
	h.ViewMode = 1
	Render(xy, f, h, true)
	if countColor(xy, colMath) == 0 {
		t.Error("X-Y view drew no math-coloured points")
	}

	fft := NewImage565(m800)
	h = defaultHUD()
	h.ViewMode = 2
	Render(fft, f, h, true)
	// FFT overlays BOTH enabled channels' spectra (both colours present).
	if countColor(fft, colC1) == 0 {
		t.Error("FFT view drew no C1 spectrum")
	}
	if countColor(fft, colC2) == 0 {
		t.Error("FFT view drew no C2 spectrum (should overlay both channels)")
	}
	// No trigger-level dashed line / ground arrows should intrude on the FFT plot
	// BODY (below the top HUD bar, which legitimately shows the trigger state).
	if countColorIn(fft, colTrig, 0, 40, W-140, m800.TraceBot-20) > 20 {
		t.Error("trigger/ground markers drawn over the FFT plot")
	}
	// Sanity: the SAME markers DO appear in the Y-T plot body (so the test isn't
	// just checking an always-empty region).
	yt2 := NewImage565(m800)
	hy := defaultHUD()
	hy.TrigLvlDiv = 0 // centre dashed line
	Render(yt2, f, hy, true)
	if countColorIn(yt2, colTrig, 0, 40, W-140, m800.TraceBot-20) < 40 {
		t.Error("expected trigger markers in the Y-T plot body (test region wrong)")
	}

	math := NewImage565(m800)
	h = defaultHUD()
	h.MathMode = 1 // C1+C2
	Render(math, f, h, true)
	if countColor(math, colMath) == 0 {
		t.Error("math overlay drew no math-coloured trace")
	}
}

// TRLC-LINKS: REQ-DSO-021
func TestRenderEnvelopeBranch(t *testing.T) {
	f := testFrame(4096)
	f.Flags.Set(sample.Envelope, true)
	for ch := range f.Traces {
		f.Traces[ch].Min8, f.Traces[ch].Max8 = make([]uint8, 800), make([]uint8, 800)
	}
	for i := range 800 {
		f.Min8(0)[i], f.Max8(0)[i] = 80, 180
		f.Min8(1)[i], f.Max8(1)[i] = 100, 140
	}
	m := NewImage565(m800)
	Render(m, f, defaultHUD(), true)
	// The envelope fill covers a band: far more C1 pixels than a line trace.
	if n := countColor(m, colC1); n < 50000 {
		t.Fatalf("envelope fill pixels = %d, want a solid band", n)
	}
}

// TRLC-LINKS: REQ-DSO-021
func TestRenderNilFrame(t *testing.T) {
	m := NewImage565(m800)
	Render(m, nil, defaultHUD(), false)
	if at565(m, 400, 240) != pack565(colBG) && at565(m, 400, 240) != pack565(colGrid) && at565(m, 400, 240) != pack565(colAxis) {
		t.Fatal("nil frame should render graticule over background only")
	}
}

// TRLC-LINKS: REQ-DSO-021
func TestFontMetrics(t *testing.T) {
	if TextWidth("ABC", 1) != 18 {
		t.Fatalf("TextWidth(ABC) = %d, want 18", TextWidth("ABC", 1))
	}
	m := NewImage565(m800)
	DrawText(m, 10, 10, "A", colInfo, 1)
	n := 0
	for y := 10; y < 17; y++ {
		for x := 10; x < 15; x++ {
			if at565(m, x, y) == pack565(colInfo) {
				n++
			}
		}
	}
	if n == 0 {
		t.Fatal("glyph A drew nothing")
	}
}

// TRLC-LINKS: REQ-DSO-021
func TestFormatters(t *testing.T) {
	if got := fmtTdiv(500e-6); got != "500us" {
		t.Fatalf("fmtTdiv(500µs) = %q", got)
	}
	if got := fmtTdiv(2); got != "2s" {
		t.Fatalf("fmtTdiv(2s) = %q", got)
	}
	if got := fmtVolt(0.5); got != "500mV" {
		t.Fatalf("fmtVolt(0.5) = %q", got)
	}
	if got := fmtFreq(1000); got != "1kHz" {
		t.Fatalf("fmtFreq(1000) = %q", got)
	}
}

// TRLC-LINKS: REQ-DSO-021
func TestRenderZoneMaskOverlay(t *testing.T) {
	f := testFrame(2048)
	hud := defaultHUD()
	// mask envelope matching the frame's window geometry
	lo := make([]uint8, 2048)
	hi := make([]uint8, 2048)
	for i := range lo {
		lo[i], hi[i] = 40, 216
	}
	hud.MaskMode = 1
	hud.MaskLo, hud.MaskHi, hud.MaskWin = lo, hi, 2048
	hud.MaskPass, hud.MaskFail = 12, 3
	hud.ZoneMode = 1
	hud.Zones = []Zone{
		{DtLoS: -200e-6, DtHiS: 200e-6, CodeLo: 60, CodeHi: 90},               // intersect (green)
		{DtLoS: 250e-6, DtHiS: 500e-6, CodeLo: 180, CodeHi: 220, Avoid: true}, // avoid (red)
	}
	m := NewImage565(m800)
	Render(m, f, hud, true)
	if countColor(m, colMask) < W { // two boundary lines + the HUD text
		t.Errorf("mask envelope lines missing: %d colMask px", countColor(m, colMask))
	}
	if countColorIn(m, colOK, 0, m800.TraceTop, W-1, m800.TraceBot) < 50 {
		t.Error("intersect zone rectangle missing")
	}
	if countColorIn(m, colStale, 0, m800.TraceTop+20, W-1, m800.TraceBot) < 50 {
		t.Error("avoid zone rectangle missing")
	}
	// geometry mismatch: mask must NOT render (engine skips those frames too)
	hud.MaskWin = 1024
	hud.Zones = nil
	hud.MaskMsg = ""
	hud.ZoneMode = 0
	hud.MaskMode = 0
	m2 := NewImage565(m800)
	Render(m2, f, hud, true)
	if got := countColor(m2, colMask); got != 0 {
		t.Errorf("mask rendered despite geometry mismatch/off: %d px", got)
	}
}

// TRLC-LINKS: REQ-DSO-021
func TestRenderBodeView(t *testing.T) {
	hud := defaultHUD()
	hud.ViewMode = 3
	// a synthetic swept curve: -6 dB flat, phase ramping
	for i := range 20 {
		f := 1e6 * math.Pow(10, float64(i)/10) // 1 MHz .. ~8 MHz over 2 decades
		hud.BodeFreq = append(hud.BodeFreq, f)
		hud.BodeGain = append(hud.BodeGain, -6)
		hud.BodePhase = append(hud.BodePhase, -float64(i)*15)
	}
	m := NewImage565(m800)
	Render(m, testFrame(2048), hud, true)
	// magnitude trace (colC1) and phase trace (colC2) must both be present
	if countColor(m, colC1) < 40 {
		t.Errorf("Bode magnitude trace missing (%d colC1 px)", countColor(m, colC1))
	}
	if countColor(m, colC2) < 40 {
		t.Errorf("Bode phase trace missing (%d colC2 px)", countColor(m, colC2))
	}
	// empty curve must render the hint, not panic
	hud2 := defaultHUD()
	hud2.ViewMode = 3
	Render(NewImage565(m800), nil, hud2, true)
}

// Decimating for the spectrum averages each block: a tone at the input's
// Nyquist (alternating codes) must not survive as a full-scale alias.
// TRLC-LINKS: REQ-DSO-070
func TestBlockMeansSuppressAlias(t *testing.T) {
	src := make([]uint8, 64)
	for i := range src {
		src[i] = uint8(100 + 50*(i%2))
	}
	for i, v := range framecalc.BlockMeans(src, 32, 2) {
		if v != 125 {
			t.Fatalf("block %d: %v, want 125 (the alternating tone averaged out)", i, v)
		}
	}
}

// Every printable ASCII character has a glyph: the decoded-stream text column
// shows any byte from 0x20 to 0x7E.
// TRLC-LINKS: REQ-DSO-018
func TestFontCoversPrintableASCII(t *testing.T) {
	for r := rune(0x20); r < 0x7f; r++ {
		if _, ok := glyphs[r]; !ok {
			t.Errorf("no glyph for %q", r)
		}
	}
}

// Bode gridlines sit on round steps (not quarters of [-180,45] labelled -11.2
// and -124).
// TRLC-LINKS: REQ-DSO-021
func TestBodeGridStep(t *testing.T) {
	if s := gridStep(-180, 45, []float64{15, 30, 45, 90, 180}); s != 45 {
		t.Fatalf("phase step %g", s)
	}
	if s := gridStep(-10, 20, []float64{1, 2, 5, 10, 20, 50}); s != 10 {
		t.Fatalf("gain step %g", s)
	}
	if s := gridStep(-1e300, 1e300, []float64{1, 2, 5}); !(s > 0) {
		t.Fatalf("huge range step %g", s)
	}
}

// Both channels switched off on the panel draw no trace and no readout (CH1
// then CH2 off must not bring both traces and readouts back). Unset flags
// (ChanExplicit false) still mean "show both".
// TRLC-LINKS: REQ-DSO-021
func TestRenderBothChannelsHidden(t *testing.T) {
	h := defaultHUD()
	h.ShowMeas = true
	m := NewImage565(m800)
	Render(m, testFrame(2048), h, true)
	g := shellLayout(m800, testFrame(2048), h)
	if countColorIn(m, colC1, g.gx, g.gy, g.gx+g.gw, g.gy+g.gh) < 500 || countColorIn(m, colC2, g.gx, g.gy, g.gx+g.gw, g.gy+g.gh) < 500 {
		t.Fatal("unset channel flags must draw both channels")
	}
	h.ChanExplicit = true
	m = NewImage565(m800)
	Render(m, testFrame(2048), h, true)
	for _, c := range []Color{colC1, colC2} {
		if n := countColorIn(m, c, g.gx, g.gy, g.gx+g.gw, g.gy+g.gh); n != 0 {
			t.Fatalf("hidden channels drew %d px of %#04x", n, c)
		}
	}
}

// The empty Bode plot names the reference and DUT channels chosen.
// TRLC-LINKS: REQ-DSO-021
func TestBodeHintNamesTheChannels(t *testing.T) {
	hud := defaultHUD()
	hud.ViewMode, hud.BodeRef, hud.BodeDut = 3, 1, 0
	m := NewImage565(m800)
	p := plotOf(m800, hud.UI.Layout)
	drawBode(m, p, hud)
	want := NewImage565(m800)
	msg := "BODE / FRA - sweep the source frequency (ref C2, DUT C1)"
	DrawText(want, (p.w-TextWidth(msg, 1))/2, p.y0+p.h/2, msg, colDim, 1)
	for y := p.y0 + p.h/2; y < p.y0+p.h/2+8; y++ {
		for x := range p.w {
			if at565(m, x, y) != at565(want, x, y) {
				t.Fatalf("the hint differs from %q at (%d,%d)", msg, x, y)
			}
		}
	}
}

// A reference is drawn at the volts at the tip it was stored with: after a
// x10 probe change it shows a tenth as tall, where the web draws it too.
// TRLC-LINKS: REQ-DSO-138
func TestRefDrawnThroughItsProbe(t *testing.T) {
	hud := defaultHUD()
	hud.NumChans, hud.Ch[0].Probe = 1, 10
	ref := make([]uint8, 800)
	for i := range ref {
		ref[i] = 228 // 4 V at the tip through the x1 probe it was stored with
	}
	hud.Ref[0][0], hud.RefShow[0], hud.RefVdiv[0][0], hud.RefProbe[0][0] = ref, true, 1, 1
	m := NewImage565(m800)
	drawRefs(m, fullPlot, hud)
	row := func(code float64) int {
		n := 0
		for x := range W {
			if at565(m, x, fullPlot.sy(code)) == pack565(colInfo) {
				n++
			}
		}
		return n
	}
	if row(138) < W/2 || row(228) > 0 {
		t.Fatalf("REF A at 4 V through a x10 probe at 1 V/div: %d px at 0.4 div, %d at 4 div", row(138), row(228))
	}
}

// A packet with a fault of its own is drawn in red with the fault named, and
// its address in the ADDR column, as the web's packet list shows them.
// TRLC-LINKS: REQ-DSO-214
func TestBusPaneFaultAndAddress(t *testing.T) {
	p := plotOf(m800, wsview.Layout{PlotTop: 136})
	draw := func(ln wsview.BusLine) *Image565 {
		m := NewImage565(m800)
		drawBusPane(m, p, &wsview.BusPane{Lines: []wsview.BusLine{ln}})
		return m
	}
	count := func(m *Image565, x0, x1 int, c Color) int {
		n := 0
		for y := listY; y < listY+8; y++ {
			for x := x0; x < x1; x++ {
				if at565(m, x, y) == pack565(c) {
					n++
				}
			}
		}
		return n
	}
	ok := draw(wsview.BusLine{Num: 1, Hex: []string{"55", "AA"}, Err: []bool{false, false}, Str: "U.", Bytes: 2, Addr: "123 W"})
	bad := draw(wsview.BusLine{Num: 1, Hex: []string{"55", "AA"}, Err: []bool{false, false}, Str: "U.", Bytes: 2, Addr: "123 W", Fault: "CRC"})
	if count(ok, hexIn, strX, colStale) != 0 || count(bad, hexIn, strX, colStale) == 0 {
		t.Fatalf("hex in red: clean %d px, faulted %d px", count(ok, hexIn, strX, colStale), count(bad, hexIn, strX, colStale))
	}
	if count(bad, matchX, matchX+18, colStale) == 0 || count(ok, addrX, matchX, colInfo) == 0 {
		t.Fatal("the fault is not named, or the address not shown")
	}
}

// The trigger readout names a trigger that is no plain edge: the owner's
// serial trigger on AA read "T C1 ^ 1.37V" as any edge does.
// TRLC-LINKS: REQ-DSO-021
func TestTriggerReadoutNamesTheType(t *testing.T) {
	h := defaultHUD()
	if got := trigTag(h); got != "" {
		t.Fatalf("an edge trigger tagged %q", got)
	}
	for _, c := range []struct {
		set  func(*HUD)
		want string
	}{
		{func(h *HUD) { h.SerialArmed, h.SerialMatch = true, "AA" }, "SER AA"},
		{func(h *HUD) { h.SerialArmed, h.SerialMatch = true, "48 69 20 55 AA" }, "SER 48 69 20 5.."},
		{func(h *HUD) { h.TrigType, h.TrigQual.PulseCond, h.TrigQual.PulseMaxNs = 1, 2, 4000 }, "PULSE >4us C1"},
		{func(h *HUD) {
			h.TrigType, h.TrigQual.SlopeCond, h.TrigQual.SlopeMinNs, h.TrigQual.SlopeMaxNs = 2, 3, 10, 60
		}, "SLOPE 10ns-60ns C1"},
		{func(h *HUD) { h.TrigType, h.TrigQual.VideoLine, h.TrigSrc = 3, 20, 1 }, "VIDEO L20 C2"},
		{func(h *HUD) { h.ZoneTrig = true }, "ZONE C1"},
	} {
		h := defaultHUD()
		c.set(&h)
		if got := trigTag(h); got != c.want {
			t.Errorf("tag %q, want %q", got, c.want)
		}
	}
}
