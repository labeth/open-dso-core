// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"testing"

	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// tightHUD is a two-channel Y-T Scope under the frame.
func tightHUD() HUD {
	h := HUD{NumChans: 2, Running: true, Trigd: true, TdivS: 1e-3, SampleS: 1e-6, ChanExplicit: true}
	for ch := range 2 {
		h.Ch[ch] = Channel{Show: true, VdivV: 1, Probe: 1}
	}
	h.UI.WS = wsview.Scope
	return h
}

// The Y-T plot's margins are as wide as their numbers: wider at 10 V/div
// than at 1 V/div, a badge's width each with no numbers (BUS), and bare beside
// a hidden channel.
// TRLC-LINKS: REQ-DSO-321
func TestAxisMarginsFitTheirNumbers(t *testing.T) {
	h := tightHUD()
	l1, r1 := axisMargins(h, m800)
	h.Ch[1].VdivV = 10
	l2, r2 := axisMargins(h, m800)
	if l1 != l2 || r2 <= r1 || l1 >= shMarL {
		t.Fatalf("margins 1 V/div %d,%d; CH2 at 10 V/div %d,%d", l1, r1, l2, r2)
	}
	h.Ch[1].Show = false
	if _, r := axisMargins(h, m800); r != shMarMin {
		t.Fatalf("hidden CH2: right margin %d", r)
	}
	h.Ch[1].Show = true
	h.UI.WS = wsview.Bus
	if l, r := axisMargins(h, m800); l != shBadgeW+2 || r != shBadgeW+2 {
		t.Fatalf("BUS margins %d,%d", l, r)
	}
}

// q565 is colour c as an RGB565 surface keeps it.
func q565(c Color) Color {
	px := NewImage565(m800)
	px.SetPixel(0, 0, c)
	return px.At(0, 0)
}

// count is how many of the rectangle's pixels have colour c.
func count(sf Canvas, x0, y0, w, h int, c Color) (n int) {
	c = q565(c)
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			if sf.At(x, y) == c {
				n++
			}
		}
	}
	return n
}

// CH1's zero badge is left of the graticule and CH2's right of it; the
// trigger's level badge is inside the plot at its source's side.
// TRLC-LINKS: REQ-DSO-321
func TestBadgesTakeTheirChannelsSide(t *testing.T) {
	h := tightHUD()
	h.TrigLvlDiv = 2
	for src := range 2 {
		h.TrigSrc = src
		sf := NewImage565(m800)
		renderShell(sf, &sample.Frame{}, h, nil)
		g := shellLayout(m800, &sample.Frame{}, h)
		_, r := axisMargins(h, m800)
		top, rows := g.gy, g.gh
		if count(sf, 0, top, g.gx, rows, chanColor(0)) == 0 || count(sf, g.gx+g.gw, top, r, rows, chanColor(0)) != 0 {
			t.Fatalf("source %d: CH1's badge is not left only", src)
		}
		if count(sf, g.gx+g.gw, top, r, rows, chanColor(1)) == 0 || count(sf, 0, top, g.gx, rows, chanColor(1)) != 0 {
			t.Fatalf("source %d: CH2's badge is not right only", src)
		}
		half := g.gw / 2
		left, right := count(sf, g.gx, top+20, half, rows-20, cTrig), count(sf, g.gx+half, top+20, half, rows-20, cTrig)
		if src == 0 && left <= right || src == 1 && right <= left {
			t.Fatalf("source %d: level badge pixels left %d right %d", src, left, right)
		}
	}
}

// A loading's progress moves nothing beside it in the head, and the focus view
// gives the plot every pixel.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-168
func TestHeadKeepsItsColumnsAndFocusFillsTheScreen(t *testing.T) {
	Night()
	h := tightHUD()
	a, b := NewImage565(m800), NewImage565(m800)
	renderShell(a, &sample.Frame{}, h, nil)
	h.Busy, h.BusyPct = "reading", 42
	renderShell(b, &sample.Frame{}, h, nil)
	l, r, inside := int(shellSlotB.Load()), int(shellSlotR.Load()), 0
	for y := range shHeadH {
		for x := range m800.W {
			if a.At(x, y) == b.At(x, y) {
				continue
			}
			if x < l || x > r {
				t.Fatalf("the head moved at (%d,%d) with the loading, which has %d to %d", x, y, l, r)
			}
			inside++
		}
	}
	if inside == 0 {
		t.Error("the loading is not shown")
	}
	h.Busy = ""
	h.UI.Layout.Focus = true
	sf := NewImage565(m800)
	renderShell(sf, &sample.Frame{}, h, nil)
	if n := count(sf, 0, 0, m800.W, m800.H, cHead) + count(sf, 0, 0, m800.W, m800.H, cRailBg); n > 8 { // a few are a letter's edge
		t.Fatalf("focus view: %d pixels of the bars and the rail", n)
	}
	if x := m800.W - 1; sf.At(x, 330) != q565(cGridMaj) { // the graticule's end is the screen's
		t.Fatalf("focus view: column %d is not the graticule's", x)
	}
}
