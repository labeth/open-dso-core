// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/decode"
	"github.com/labeth/open-dso-core/dsp"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// scopeHUD is defaultHUD in workspace ws with the channels named shown.
// TRLC-LINKS: REQ-DSO-021
func scopeHUD(ws wsview.WS, shown ...int) HUD {
	h := defaultHUD()
	h.ChanExplicit = true
	for _, ch := range shown {
		h.Ch[ch].Show = true
	}
	for ch := range h.Ch {
		h.Ch[ch].VdivV, h.Ch[ch].Probe = 1, 1
	}
	h.UI.WS = ws
	return h
}

// drawnTexts are the texts of the picture, and the picture.
// TRLC-LINKS: REQ-DSO-021
func drawnTexts(f *sample.Frame, h HUD) ([]string, *Image565) {
	ResetShellHold()
	sf := NewImage565(m800)
	var out []string
	for _, r := range RecordTexts(sf, func() { Render(sf, f, h) }) {
		out = append(out, r.S)
	}
	return out, sf
}

// A reviewed super-resolution stack shows its own spectrum in SPECTRUM, whatever
// the scope captures.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-070
func TestSuperresSpectrumOverALiveFrame(t *testing.T) {
	h := srHUD(8192, 16, 2e-9, func(b int) float64 { return 128 + 80*math.Sin(float64(b)/50) }, nil)
	h.Ch[0].Show, h.NumChans, h.ViewMode = true, 1, 2
	_, alone := drawnTexts(nil, h)
	_, live := drawnTexts(testFrame(2048), h)
	g := shellLayout(m800, testFrame(2048), h)
	for y := g.gy; y < g.gy+g.gh; y++ {
		for x := g.gx; x < g.gx+g.gw; x++ {
			if alone.At(x, y) != live.At(x, y) {
				t.Fatalf("the stack's spectrum is another at %d,%d once a frame is there", x, y)
			}
		}
	}
}

// A trigger level or a zero above or below the screen has no line on it but an
// arrow at the edge.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-321
func TestLevelOffTheScreen(t *testing.T) {
	f := testFrame(2048)
	at := func(level, off float64, inv bool) (line int, badge image.Rectangle) {
		h := scopeHUD(wsview.Scope, 0)
		h.NumChans, h.TrigLvlDiv, h.TrigLvlV, h.Ch[0].OffV, h.Ch[0].Inv = 1, level, level, off, inv
		_, sf := drawnTexts(f, h)
		g := shellLayout(m800, f, h)
		p, ink := shellPlotArea(g), q565(cTrigLevel)
		for y := range p.last() + 1 {
			n := 0
			for x := g.gx + 30; x < g.gx+g.gw-30; x++ {
				if sf.At(x, g.gy+y) == ink {
					n++
				}
			}
			if n > g.gw/8 {
				line++
			}
		}
		m := trigMarks(p, h, g, -1, 0, levelRow(p, h))
		return line, m[1]
	}
	inside, on := at(1, 0, false)
	if inside == 0 {
		t.Error("a level on the screen has no line")
	}
	for _, level := range []float64{6, -6} {
		line, off := at(level, 0, false)
		if line != 0 {
			t.Errorf("a level at %g divisions has %d lines on the screen", level, line)
		}
		if off.Dy() != on.Dy()+offArrowD {
			t.Errorf("a level at %g divisions has a badge %d high, %d with its arrow", level, off.Dy(), on.Dy()+offArrowD)
		}
	}
	p := shellPlotArea(shellLayout(m800, f, scopeHUD(wsview.Scope, 0)))
	if a, b := p.rowOf(sample.Mid8+6*p.cpd), p.rowOf(sample.Mid8-6*p.cpd); a >= 0 || b <= p.last() {
		t.Errorf("6 divisions up and down are rows %d and %d of %d", a, b, p.last())
	}
}

// The spectrum of a channel other than the source and the first has its axis.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-216
func TestSpectrumAxisOfTheOnlyChannel(t *testing.T) {
	f := testFrame(2048)
	copy(f.Traces[1].Codes8, f.Traces[0].Codes8)
	h := scopeHUD(wsview.Scope, 1)
	h.ViewMode, h.FFTSrc = 2, 0
	if lo, hi, ok := fftRange(f, h); !ok || !(hi > lo) {
		t.Errorf("CH2 alone: %g to %g Hz, %v", lo, hi, ok)
	}
}

// Without the workspace's list a packet whose bytes have no room each shows those
// its block has room for.
// TRLC-LINKS: REQ-DSO-214
func TestPacketsWithoutAListHaveTexts(t *testing.T) {
	var spans []decode.Span
	for i := range 20 {
		spans = append(spans, decode.Span{I0: 100 + 40*i, I1: 138 + 40*i, Kind: "data", Text: "5A", Val: 0x5a})
	}
	sf := NewImage565(m800)
	l := lane{sf: sf, w: 800, top: 100, perCol: 4, spans: spans, encl: make([]bool, len(spans)), sel: -1}
	var got []string
	for _, r := range RecordTexts(sf, l.drawPackets) {
		got = append(got, r.S)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], "5A 5A 5A") {
		t.Errorf("a packet of 20 bytes, 10 px each, reads %q", got)
	}
}

// Two cursors stepped onto the same place are no time and no volts apart.
// TRLC-LINKS: REQ-DSO-212, REQ-DSO-319
func TestCursorsOnOnePlace(t *testing.T) {
	f, h := testFrame(2048), scopeHUD(wsview.Scope, 0)
	h.CurOn, h.NumChans = true, 1
	x := .35
	for range 30 {
		x += .01
	}
	h.CurX, h.CurY = [2]float64{x, .65}, [2]float64{x, .65}
	if x == .65 {
		t.Fatal("the sum has no rest: the test shows nothing")
	}
	if got := string(cursorReadout(nil, f, h, m800)); got != "Δt 0.00 s" {
		t.Errorf("times: %q", got)
	}
	h.CurType = 1
	if got := string(cursorReadout(nil, f, h, m800)); !strings.HasSuffix(got, " 0.00 V") {
		t.Errorf("volts: %q", got)
	}
}

// The navigator shows a channel as it is coupled.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-096, REQ-DSO-310
func TestNavigatorFollowsTheCoupling(t *testing.T) {
	square, flat := testFrame(2048), testFrame(2048)
	for i := range flat.Codes8(0) {
		flat.Codes8(0)[i] = sample.Mid8
		square.Codes8(0)[i] = uint8(160 + 60*(i/256%2)) // off the centre
	}
	h := scopeHUD(wsview.Scope, 0)
	h.NumChans = 1
	draw := func(f *sample.Frame, cpl int) []uint8 {
		f.Seq = 0
		h.Ch[0].Cpl = cpl
		sf := NewImage565(m800)
		drawShellNav(sf, f, h, shellGeo{m: m800, wsW: 640, navT: 100, toolT: 140})
		return sf.Pix
	}
	if !slices.Equal(draw(square, dsp.CoupleGND), draw(flat, dsp.CoupleDC)) {
		t.Error("a grounded channel is no flat strip")
	}
	centred := testFrame(2048)
	for i, c := range square.Codes8(0) {
		centred.Codes8(0)[i] = uint8(int(c) + dsp.DCShift(square.Codes8(0)))
	}
	if !slices.Equal(draw(square, dsp.CoupleAC), draw(centred, dsp.CoupleDC)) {
		t.Error("an AC-coupled channel is not about the centre")
	}
}

// While a record is read the head shows its progress whatever else stands there,
// and the redraw of it alone leaves the head as a whole drawing makes it.
// TRLC-LINKS: REQ-DSO-168
func TestTheLoadingHasRoomInTheHead(t *testing.T) {
	f := testFrame(2048)
	h := scopeHUD(wsview.Scope, 0)
	h.Busy, h.BusyPct = "reading", 42
	for name, set := range map[string]func(*HUD){
		"plain": func(*HUD) {},
		"a frequency and a long trigger": func(h *HUD) {
			h.UI.WS = wsview.Bus
			h.UI.TrigCh, h.UI.TrigFreq = 0, "1.23456 MHz"
			h.TrigType, h.TrigQual = 1, TrigQual{PulseCond: 3, PulseMinNs: 123e3, PulseMaxNs: 456e3}
		},
	} {
		k := h
		set(&k)
		texts, sf := drawnTexts(f, k)
		if !slices.Contains(texts, "42%") {
			t.Errorf("%s: no percentage in %q", name, texts)
		}
		if bar := countColorIn(sf, cFg, 0, shHeadH-4, m800.W-1, shHeadH-3); bar < 20 {
			t.Errorf("%s: a progress bar of %d pixels at 42%%", name, bar)
		}
		k.BusyPct = 60
		redrawShellSlot(sf, k)
		_, whole := drawnTexts(f, k)
		for y := range shHeadH {
			for x := range m800.W {
				if sf.At(x, y) != whole.At(x, y) {
					t.Fatalf("%s: the redrawn loading differs from the whole head at %d,%d", name, x, y)
				}
			}
		}
	}
}

// What the drawing keeps of a record does not keep the record.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-105
func TestDrawingKeepsNoRecord(t *testing.T) {
	freed := make(chan string, 4)
	func() {
		f := testFrame(1 << 16)
		f.Seq = 9_000_001
		for ch := range f.Traces {
			runtime.AddCleanup(&f.Traces[ch].Codes8[0], func(name string) { freed <- name }, chanName(ch))
		}
		h := scopeHUD(wsview.Scope, 0, 1)
		h.Ch[0].Cpl = dsp.CoupleAC
		h.MathMode, h.MathCh = 1, [2]int{0, 1}
		drawnTexts(f, h)
	}()
	left := map[string]bool{chanName(0): true, chanName(1): true}
	for end := time.Now().Add(30 * time.Second); len(left) > 0 && time.Now().Before(end); {
		runtime.GC()
		select {
		case name := <-freed:
			delete(left, name)
		case <-time.After(20 * time.Millisecond):
		}
	}
	if len(left) > 0 {
		t.Errorf("the records of %v are still held after their last picture", left)
	}
}

// Visual's reading is of one frame that was read whole and right.
// TRLC-LINKS: REQ-DSO-281
func TestVisualReadsOneGoodFrame(t *testing.T) {
	sp := func(kind, text string, v int) decode.Span { return decode.Span{Kind: kind, Text: text, Val: v} }
	bcd := func(name string, v int) decode.Span { return sp("data", name, v/10<<4|v%10) }
	for _, c := range []struct {
		name  string
		read  func([]decode.Span) (string, string, bool)
		spans []decode.Span
		want  string
	}{
		{"IR, the second frame cut", visIRReading, []decode.Span{sp("sof", "LDR", 0), sp("data", "A04", 4), sp("data", "C16", 0x16), sp("sof", "LDR", 0), sp("data", "A07", 7)}, "A 04  C 16"},
		{"IR, a bad complement", visIRReading, []decode.Span{sp("sof", "LDR", 0), sp("data", "A04", 4), sp("data", "C16", 0x16), sp("frame-error", "!", 0)}, ""},
		{"Wiegand, the second card's parity bad", visWiegandReading, []decode.Span{sp("sof", "", 0), sp("rw", "26", 26), sp("data", "F1", 1), sp("data", "C100", 100), sp("sof", "", 0), sp("rw", "26", 26), sp("data", "F2", 2), sp("parity-error", "!C200", 200)}, "card 100"},
		{"DCF77 over the hour", visDCFReading, []decode.Span{sp("sof", "", 0), bcd("MIN59", 59), bcd("HR23", 23), sp("sof", "", 0), bcd("MIN00", 0)}, "23:59"},
	} {
		got, _, ok := c.read(c.spans)
		if ok != (c.want != "") || ok && got != c.want {
			t.Errorf("%s: %q (%v), want %q", c.name, got, ok, c.want)
		}
	}
	lin := []decode.Span{sp("sof", "BRK", 0), sp("parity-error", "!ID02", 0x42), sp("data", "12", 0x12), sp("data", "CKCB", 0xcb)}
	if s := visDrawFrames(NewImage565(m800), visArea{w: 770, h: 380, n: 1000, dt: 1e-5}, lin, true); s != "" {
		t.Errorf("a LIN identifier with a bad parity is listed: %s", s)
	}
}

// A column that holds whole periods of a stack shows its full height.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-138
func TestSuperresColumnOfAWholePeriod(t *testing.T) {
	const period, k = 20, 16
	h := srHUD(period*k, k, 2e-9, func(b int) float64 { return 128 + 80*math.Sin(2*math.Pi*float64(b)/(period*k)) }, nil)
	h.SRPeriod, h.Ch[0].Show, h.NumChans = period, true, 1
	for _, per := range []int{period, 3*period + 7} {
		h.SRWinHi = per * fullPlot.w
		sf := NewImage565(m800)
		drawSuperresTrace(sf, fullPlot, h)
		top, bot := m800.H, 0
		for y := range m800.H {
			if at565(sf, 400, y) == pack565(colSR) {
				top, bot = min(top, y), max(bot, y)
			}
		}
		if bot-top < fullPlot.h/2 {
			t.Errorf("%d samples a column: a sine of 160 codes is %d rows high", per, bot-top)
		}
	}
}

// The mask stands where it was made on a record of another depth, zoomed.
// TRLC-LINKS: REQ-DSO-021
func TestMaskOnAZoomedDeeperRecord(t *testing.T) {
	const mw = 1024
	h := defaultHUD()
	h.MaskMode, h.MaskWin, h.MaskTdivS, h.MaskSampleS, h.TrigPosFrac = 1, mw, 500e-6, 1600e-9, .5
	for i := range mw {
		v := uint8(60)
		if i > mw/2 { // a step at the trigger, and one a quarter of the screen on
			v = 100
		}
		if i > 3*mw/4 {
			v = 140
		}
		h.MaskLo, h.MaskHi = append(h.MaskLo, v), append(h.MaskHi, v+60)
	}
	f := testFrame(2 * mw)
	f.SampleS = 800e-9
	rowAt := func(zoom, x int) int {
		sf := NewImage565(m800)
		h.Zoom = zoom
		win := 2 * mw / zoom
		drawZoneMask(sf, fullPlot, f, h, win, mw, .5)
		for y := range m800.H {
			if at565(sf, x, y) == pack565(colMask) {
				return y
			}
		}
		return -1
	}
	// the plot zoomed twice: what was a quarter from the middle is at its edge
	for _, d := range []int{-150, 60, 150} {
		if a, b := rowAt(1, fullPlot.w/2+d), rowAt(2, fullPlot.w/2+2*d); a != b || a < 0 {
			t.Errorf("%d columns from the trigger the mask is at row %d, zoomed at %d", d, a, b)
		}
	}
}

// Every long pause of the captures is marked in the waterfall, also after others.
// TRLC-LINKS: REQ-DSO-068
func TestEveryPauseIsMarked(t *testing.T) {
	sg := NewSpectrogram()
	at, marks := time.Unix(1000, 0), 0
	step := func(d time.Duration) bool {
		at = at.Add(d)
		sg.scroll(1)
		sg.rows++
		sg.stamp(1, at)
		return sg.gap[sg.imgRow(0)]
	}
	for range 5 {
		step(100 * time.Millisecond)
	}
	for _, pause := range []time.Duration{2 * time.Minute, 5 * time.Second, 2 * time.Minute, 3 * time.Second, time.Minute} {
		for range 3 {
			step(100 * time.Millisecond)
		}
		if step(pause) {
			marks++
		}
	}
	if marks != 5 {
		t.Errorf("%d of 5 pauses marked", marks)
	}
	n := 0
	for range 40 { // a pace of its own, not forty pauses
		if step(5 * time.Second) {
			n++
		}
	}
	if n > 15 {
		t.Errorf("a slower pace is marked %d times", n)
	}
}

// PS/2's line counts the capture's keys, not the rows there is room for.
// TRLC-LINKS: REQ-DSO-281
func TestPS2CountsTheKeysOfTheCapture(t *testing.T) {
	var spans []decode.Span
	for i := range 50 {
		spans = append(spans, decode.Span{I0: 20 * i, I1: 20*i + 10, Kind: "data", Val: 0x1c})
	}
	if got := visDrawPS2(NewImage565(m800), visArea{w: 770, h: 200, n: 1000, dt: 1e-5}, spans); !strings.Contains(got, "50 key events") {
		t.Errorf("50 keys: %q", got)
	}
}

// shellPlotArea is the plot of layout g.
// TRLC-LINKS: REQ-DSO-021
func shellPlotArea(g shellGeo) plotArea {
	p := fullPlotOf(winMetrics(g.m, g.gw, g.gh))
	p.setCodesPerDiv(defaultCodesPerDiv)
	return p
}
