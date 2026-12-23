// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"fmt"
	"testing"

	"github.com/labeth/open-dso-core/design"
)

// TestPaletteMatchesTokens holds the LCD colours to the design system's
// palette (open-dso/docs/ux/design-system.md, Design Tokens), so a token's
// value cannot drift from the design unnoticed.
// TRLC-LINKS: REQ-DSO-021
func TestPaletteMatchesTokens(t *testing.T) {
	Night()
	for name, c := range map[string]struct {
		got     Color
		r, g, b uint8
	}{
		"axis": {colAxis, 0x40, 0x52, 0x64}, "screen": {colBG, 0x06, 0x0b, 0x11}, "lcd-box": {colBoxBg, 0x10, 0x19, 0x21},
		"c1": {colC1, 0xf5, 0xd9, 0x0a}, "c2": {colC2, 0xf0, 0x6c, 0xc4}, "cursor": {colCursor, 0xde, 0xf7, 0xfa},
		"dim": {colDim, 0xa1, 0xb3, 0xc5}, "grid": {colGrid, 0x22, 0x32, 0x40}, "text": {colInfo, 0xe4, 0xed, 0xf6},
		"math": {colMath, 185, 140, 255}, "lcd-menu": {colMenuBg, 0x17, 0x21, 0x2b}, "run": {colOK, 0x68, 0xdf, 0xac},
		"sr": {colSR, 53, 200, 232}, "stop": {colStale, 0xff, 0xad, 0xa5}, "trigger": {colTrig, 0xff, 0xb5, 0x52},
		"warn": {colWarn, 245, 162, 76}, "accent": {cAccent, 0x64, 0xd6, 0xc1}, "ref": {cRef, 0xa8, 0xa0, 0xfe},
		"fft-cursor": {cFFTCursor, 0x71, 0xeb, 0xd0},
	} {
		if want := rgb(c.r, c.g, c.b); c.got != want {
			t.Errorf("%s = %#08x, want %#08x", name, c.got, want)
		}
	}
}

// TestPalette565Separation: the dark surfaces and the graticule stay
// distinct after RGB565 truncation (design-system.md names the five), and
// key text and marks keep their contrast on the plot after conversion
// (4.5:1 text, 3:1 graphical marks).
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-309
func TestPalette565Separation(t *testing.T) {
	surfaces := []Color{rgb(0x06, 0x0b, 0x11), rgb(0x09, 0x0f, 0x15), rgb(0x10, 0x18, 0x20), rgb(0x17, 0x21, 0x2b), rgb(0x22, 0x32, 0x40)}
	seen := map[uint16]int{}
	for i, c := range surfaces {
		p := pack565(c)
		if j, dup := seen[p]; dup {
			t.Errorf("surfaces %d and %d are one RGB565 colour %#04x", j, i, p)
		}
		seen[p] = i
	}
	for name, c := range map[string]struct {
		fg, bg Color
		min    float64
	}{
		"fg on head": {cFg, cHead, 4.5}, "dim on head": {cDim, cHead, 4.5}, "accent-ink on accent": {cAccentInk, cAccent, 4.5},
		"pick-fg on pick": {cPickFg, cPickBg, 4.5}, "info on info-bg": {cInfoFg, cInfoBg, 4.5}, "tool on sub": {cToolFg, cSub, 4.5},
		"CH1 on plot": {cAxisC1, cPlot, 4.5}, "CH2 on plot": {cAxisC2, cPlot, 4.5}, "ruler on plot": {cRuler, cPlot, 4.5},
		"badge ink on trigger": {cBadgeInk, cTrig, 4.5}, "trace C1": {chanColor(0), cPlot, 3}, "trace C2": {chanColor(1), cPlot, 3},
		"grid on plot": {cGridMaj, cPlot, 1.2}, "running": {cRun, cHead, 4.5}, "stopped": {cStopped, cHead, 4.5},
	} {
		if r := contrast(c.fg, c.bg); r < c.min {
			t.Errorf("%s: contrast %.2f below %.1f after RGB565", name, r, c.min)
		}
	}
}

// The decode lane can be told from the plot and read in every skin: each
// block's edge from the plot, what is written on it from the block, the
// selected packet's block from the others.
// TRLC-LINKS: REQ-DSO-214, REQ-DSO-322
func TestDecodeBlocksCanBeRead(t *testing.T) {
	skin.Lock()
	defer skin.Unlock()
	defer setSkin(0)
	for n := range design.Skins {
		setSkin(n)
		atLeast := func(what string, a, b Color, want float64) {
			if got := contrast(a, b); got < want {
				t.Errorf("%s: %s: %.2f:1, want %.1f:1", design.Skins[n].Name, what, got, want)
			}
		}
		for i := range 4 {
			ink, sel := cPillFg, cPillSelFg
			if i > 0 {
				ink, sel = pillInks[i-1], pillSelInks[i-1]
			}
			atLeast(fmt.Sprintf("ink %d on a block", i), ink, cPill, 4.5)
			atLeast(fmt.Sprintf("ink %d on a selected block", i), sel, cPillSel, 4.5)
		}
		atLeast("a block's edge on the plot", cPillEdge, cPlot, 3)
		atLeast("a selected block's edge on the plot", cPillSelEdge, cPlot, 4.5)
		atLeast("a selected block beside the others", cPillSel, cPill, 1.5)
		atLeast("a faulty block's edge on the plot", cDangerFg, cPlot, 4.5)
	}
}

// What is not in use now can still be read: a dimmed row and a dimmed key's
// choice stand on each ground they are on at 4.5:1 in every skin, and so does
// every tab's name.
// TRLC-LINKS: REQ-DSO-334, REQ-DSO-322
func TestDimmedTextCanBeRead(t *testing.T) {
	skin.Lock()
	defer skin.Unlock()
	defer setSkin(0)
	for n := range design.Skins {
		setSkin(n)
		for _, c := range []struct {
			what   string
			fg, bg Color
		}{
			{"a dimmed row", cDisabledFg, cPlot},
			{"a dimmed row in a pane", cDisabledFg, cPaneBg},
			{"a dimmed key", cDisabledFg, cRailBg},
			{"a tab's name", cTabFg, cHead},
		} {
			if got := contrast(c.fg, c.bg); got < 4.5 {
				t.Errorf("%s: %s: %.2f:1", design.Skins[n].Name, c.what, got)
			}
		}
	}
}
