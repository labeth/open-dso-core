// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// TestDrawTextMatchesPixelSurface verifies that the row-major bitmap font
// fast paths (scale 1, scale 2, scale 3, clipped, non-ASCII, sub-windows)
// produce identical pixels to per-pixel drawing.
// TRLC-LINKS: REQ-DSO-021
func TestDrawTextMatchesPixelSurface(t *testing.T) {
	// Include printable ASCII, descenders (g, j, p, q, y), and any non-ASCII glyph.
	var other strings.Builder
	for r := range glyphs {
		if r >= 128 {
			other.WriteRune(r)
		}
	}
	nonASCII := other.String()
	sampleStr := "Time/div 200us gjpqy 0123456789 " + nonASCII
	for _, scale := range []int{1, 2, 3} {
		for _, pos := range [][2]int{{0, 0}, {10, 20}, {-3, 5}, {5, -2}, {785, 470}, {795, 475}} {
			fast := NewImage565(m800)
			ref := NewImage565(m800)
			DrawText(fast, pos[0], pos[1], sampleStr, colTrig, scale)
			DrawText(pixelSurface{ref}, pos[0], pos[1], sampleStr, colTrig, scale)
			if !bytes.Equal(fast.Pix, ref.Pix) {
				t.Fatalf("Image565 scale=%d pos=%v differs from pixelSurface", scale, pos)
			}
			// Also verify on a sub-window (s != w).
			fw := NewImage565(m800)
			rw := NewImage565(m800)
			wm := winMetrics(m800, 120, 60)
			DrawText(windowOf(fw, 37, 23, wm), pos[0]/8, pos[1]/8, "gjpqy AUTO "+nonASCII, colC1, scale)
			DrawText(pixelSurface{window565(t, rw, 37, 23, wm)}, pos[0]/8, pos[1]/8, "gjpqy AUTO "+nonASCII, colC1, scale)
			if !bytes.Equal(fw.Pix, rw.Pix) {
				t.Fatalf("Image565 window scale=%d pos=%v differs from pixelSurface", scale, pos)
			}
			// Verify Image32 matches packed Image565.
			f32 := NewImage32(m800, hal.XRGB8888)
			DrawText(f32, pos[0], pos[1], sampleStr, colTrig, scale)
			for y := range H {
				for x := range W {
					if pack565(f32.At(x, y)) != at565(fast, x, y) {
						t.Fatalf("Image32 scale=%d pos=%v (%d,%d) differs", scale, pos, x, y)
					}
				}
			}
		}
	}
}

// TestDashMatchesPixelSurface verifies vdash and hdash fast paths (including
// negative-start odd/even parity clipping and sub-windows) against pixelSurface.
// TRLC-LINKS: REQ-DSO-021
func TestDashMatchesPixelSurface(t *testing.T) {
	m := &Metrics{W: 32, H: 24}
	wm := winMetrics(m, 17, 13)
	for _, coords := range [][3]int{
		{0, 0, 23},
		{5, 1, 22},
		{7, -4, 15},
		{8, -3, 15},
		{9, -5, -1},
		{10, 5, 5},
		{11, 10, 4},
		{12, 10, 30},
		{-1, 0, 20},
		{32, 0, 20},
	} {
		// vdash on full page and sub-window.
		fast, ref := NewImage565(m), NewImage565(m)
		vdash(fast, coords[0], coords[1], coords[2], colTrig)
		vdash(pixelSurface{ref}, coords[0], coords[1], coords[2], colTrig)
		if !bytes.Equal(fast.Pix, ref.Pix) {
			t.Fatalf("vdash(%v) full page differs", coords)
		}
		fw, rw := NewImage565(m), NewImage565(m)
		vdash(windowOf(fw, 7, 5, wm), coords[0], coords[1], coords[2], colTrig)
		vdash(pixelSurface{window565(t, rw, 7, 5, wm)}, coords[0], coords[1], coords[2], colTrig)
		if !bytes.Equal(fw.Pix, rw.Pix) {
			t.Fatalf("vdash(%v) window differs", coords)
		}
		// hdash on full page and sub-window.
		fast, ref = NewImage565(m), NewImage565(m)
		hdash(fast, coords[1], coords[2], coords[0], colC2)
		hdash(pixelSurface{ref}, coords[1], coords[2], coords[0], colC2)
		if !bytes.Equal(fast.Pix, ref.Pix) {
			t.Fatalf("hdash(%v) full page differs", coords)
		}
		fw, rw = NewImage565(m), NewImage565(m)
		hdash(windowOf(fw, 7, 5, wm), coords[1], coords[2], coords[0], colC2)
		hdash(pixelSurface{window565(t, rw, 7, 5, wm)}, coords[1], coords[2], coords[0], colC2)
		if !bytes.Equal(fw.Pix, rw.Pix) {
			t.Fatalf("hdash(%v) window differs", coords)
		}
		// Image32 check.
		f32 := NewImage32(m, hal.XRGB8888)
		vdash(f32, coords[0], coords[1], coords[2], colTrig)
		hdash(f32, coords[1], coords[2], coords[0], colC2)
		ref565 := NewImage565(m)
		vdash(pixelSurface{ref565}, coords[0], coords[1], coords[2], colTrig)
		hdash(pixelSurface{ref565}, coords[1], coords[2], coords[0], colC2)
		for y := range m.H {
			for x := range m.W {
				if pack565(f32.At(x, y)) != at565(ref565, x, y) {
					t.Fatalf("Image32 dash(%v) (%d,%d) differs", coords, x, y)
				}
			}
		}
	}
}
