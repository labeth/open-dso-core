// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// TestDiv15Exact verifies (v*4370)>>16 == v/15 over the full 8-bit blend range.
// TRLC-LINKS: REQ-DSO-021
func TestDiv15Exact(t *testing.T) {
	for v := range uint32(3840) {
		if got, want := (v*4370)>>16, v/15; got != want {
			t.Fatalf("v=%d: got %d, want %d", v, got, want)
		}
	}
}

// TestUITextMatchesGlyphReference verifies the hoisted LUT UIText fast paths
// on RGB565 and XRGB8888 match per-glyph drawUIGlyph bit-for-bit across flat
// and patterned backgrounds, clipped edges, all faces, and non-ASCII runes.
// TRLC-LINKS: REQ-DSO-021
func TestUITextMatchesGlyphReference(t *testing.T) {
	samples := []string{
		"CH1 500mV · 200µs ×10 −1.25V — ΔT 12.3° ±0.5V² … →←↑↓",
		"0123456789 ABCDEFGHIJKLMNOPQRSTUVWXYZ abcdefghijklmnopqrstuvwxyz",
	}
	faces := []Face{fSans, fSansB, fChoice, fMono, fMonoB, fAxis}
	for _, f := range faces {
		ft := uiFace(f)
		// Every glyph in the face must be found by Glyph(r).
		for i := range ft.Glyphs {
			r := ft.Glyphs[i].R
			if g := ft.Glyph(r); g == nil || g.R != r {
				t.Fatalf("face %s: Glyph(%q) = %v", ft.Name, r, g)
			}
		}
		a565, b565 := NewImage565(m800), NewImage565(m800)
		a32, b32 := NewImage32(m800, hal.XRGB8888), NewImage32(m800, hal.XRGB8888)
		a565.Fill(colBG)
		b565.Fill(colBG)
		a32.Fill(colBG)
		b32.Fill(colBG)
		// Striped band to exercise frequent background-pixel LUT misses.
		for y := 60; y < 90; y++ {
			for x := range W {
				c := colMenuBg
				if (x+y)%3 == 0 {
					c = colGrid
				} else if (x+y)%3 == 1 {
					c = colBoxBg
				}
				a565.SetPixel(x, y, c)
				b565.SetPixel(x, y, c)
				a32.SetPixel(x, y, c)
				b32.SetPixel(x, y, c)
			}
		}
		drawRef := func(sf Canvas, x, y int, s string, c Color) int {
			for _, r := range s {
				g := ft.Glyph(r)
				if g == nil {
					continue
				}
				if g.W > 0 {
					drawUIGlyph(sf, x+int(g.X), y+int(g.Y), g, c)
				}
				x += int(g.Adv)
			}
			return x
		}
		for i, s := range samples {
			for _, pos := range [][2]int{{10, 20 + i*20}, {10, 65 + i*14}, {-4, 120}, {W - 20, 140}} {
				col := []Color{colInfo, colTrig, colC1, colDim}[i%4]
				if got, want := UIText(a565, pos[0], pos[1], s, col, f), drawRef(b565, pos[0], pos[1], s, col); got != want {
					t.Fatalf("face %s pos %v: pen x %d != %d", ft.Name, pos, got, want)
				}
				UIText(a32, pos[0], pos[1], s, col, f)
				drawRef(b32, pos[0], pos[1], s, col)
			}
		}
		if !bytes.Equal(a565.Pix, b565.Pix) {
			t.Fatalf("face %s: RGB565 UIText differs from drawUIGlyph", ft.Name)
		}
		if !bytes.Equal(a32.Pix, b32.Pix) {
			t.Fatalf("face %s: XRGB8888 UIText differs from drawUIGlyph", ft.Name)
		}
	}
}
