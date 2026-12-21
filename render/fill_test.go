// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"testing"

	"github.com/labeth/open-dso-core/hal"
)

// TestFill16 verifies fill16 across all lengths 0..100 and sub-slice
// alignments 0..7 without overwriting guard pixels before or after the range.
// TRLC-LINKS: REQ-DSO-021
func TestFill16(t *testing.T) {
	const guard = 0x5aa5
	const val = 0x0042
	buf := make([]uint16, 128)
	for off := 1; off <= 8; off++ {
		for n := 0; n <= 100; n++ {
			for i := range buf {
				buf[i] = guard
			}
			fill16(&buf[off], n, val)
			for i := range buf {
				want := uint16(guard)
				if i >= off && i < off+n {
					want = val
				}
				if buf[i] != want {
					t.Fatalf("off=%d n=%d idx=%d: got %#04x, want %#04x", off, n, i, buf[i], want)
				}
			}
		}
	}
}

// TestFadeToBlack565Exact verifies that Image565.FadeToBlack matches the
// scalar reference across all 65,536 RGB565 words and misaligned sub-windows.
// TRLC-LINKS: REQ-DSO-021
func TestFadeToBlack565Exact(t *testing.T) {
	ref := func(c uint16) uint16 {
		if c == 0 {
			return 0
		}
		r := ((c >> 11) & 0x1f) * 3 / 4
		g := ((c >> 5) & 0x3f) * 3 / 4
		b := (c & 0x1f) * 3 / 4
		return r<<11 | g<<5 | b
	}
	// Full 65,536-value sweep in contiguous buffer.
	m := NewImage565(m800)
	for v := range 65536 {
		m.pix[v] = uint16(v)
	}
	m.FadeToBlack()
	for v := range 65536 {
		if got, want := m.pix[v], ref(uint16(v)); got != want {
			t.Fatalf("contiguous val=%#04x: got %#04x want %#04x", v, got, want)
		}
	}
	// Misaligned sub-windows with odd x0 and varied widths (including < 4).
	for _, x0 := range []int{0, 1, 2, 3, 5} {
		for _, w := range []int{1, 2, 3, 4, 5, 7, 9, 13, 17} {
			page := NewImage565(&Metrics{W: 32, H: 6})
			orig := make([]uint16, len(page.pix))
			for i := range page.pix {
				// Mix zeros and non-zero words.
				if i%5 != 0 {
					page.pix[i] = uint16((i*257 + 19) & 0xffff)
				}
				orig[i] = page.pix[i]
			}
			win := windowOf(page, x0, 1, winMetrics(page.m, w, 4)).(*Image565)
			win.FadeToBlack()
			for y := range 6 {
				for x := range 32 {
					idx := y*32 + x
					want := orig[idx]
					if x >= x0 && x < x0+w && y >= 1 && y < 5 {
						want = ref(want)
					}
					if page.pix[idx] != want {
						t.Fatalf("win x0=%d w=%d (%d,%d): got %#04x want %#04x", x0, w, x, y, page.pix[idx], want)
					}
				}
			}
		}
	}
}

// TestBlitBright565Exact verifies that Image565.BlitBright matches the scalar
// reference across all 65,536 RGB565 words and misaligned sub-windows.
// TRLC-LINKS: REQ-DSO-021
func TestBlitBright565Exact(t *testing.T) {
	bright := func(c uint16) bool {
		return c != 0 && (c>>11)&0x1f+(c>>6)&0x1f+c&0x1f >= 3
	}
	const bg = 0x1234
	src := NewImage565(m800)
	dst := NewImage565(m800)
	for v := range 65536 {
		src.pix[v] = uint16(v)
		dst.pix[v] = bg
	}
	dst.BlitBright(src)
	for v := range 65536 {
		want := uint16(bg)
		if bright(uint16(v)) {
			want = uint16(v)
		}
		if dst.pix[v] != want {
			t.Fatalf("contiguous val=%#04x: got %#04x want %#04x", v, dst.pix[v], want)
		}
	}
	// Sub-windows with differing alignments between dst and src.
	for _, sx0 := range []int{0, 1, 2, 3} {
		for _, dx0 := range []int{0, 1, 2, 3} {
			for _, w := range []int{1, 2, 3, 4, 5, 7, 11, 16} {
				sp := NewImage565(&Metrics{W: 32, H: 5})
				dp := NewImage565(&Metrics{W: 32, H: 5})
				for i := range sp.pix {
					if i%3 != 0 {
						sp.pix[i] = uint16((i*37 + 1) & 0xffff)
					}
					dp.pix[i] = bg
				}
				wm := winMetrics(dp.m, w, 3)
				sw := windowOf(sp, sx0, 1, wm).(*Image565)
				dw := windowOf(dp, dx0, 1, wm).(*Image565)
				dw.BlitBright(sw)
				for y := range 5 {
					for x := range 32 {
						want := uint16(bg)
						if x >= dx0 && x < dx0+w && y >= 1 && y < 4 {
							sc := sp.pix[y*32+(sx0+x-dx0)]
							if bright(sc) {
								want = sc
							}
						}
						if got := dp.pix[y*32+x]; got != want {
							t.Fatalf("sx0=%d dx0=%d w=%d (%d,%d): got %#04x want %#04x", sx0, dx0, w, x, y, got, want)
						}
					}
				}
			}
		}
	}
}

// TestFadeAndBlit32Exact verifies Image32.FadeToBlack and Image32.BlitBright
// on both XRGB8888 and ARGB8888 including misaligned sub-windows.
// TRLC-LINKS: REQ-DSO-021
func TestFadeAndBlit32Exact(t *testing.T) {
	refFade := func(c uint32) uint32 {
		if c&0xffffff == 0 {
			return c
		}
		r, g, b := (c>>16&0xff)*3/4, (c>>8&0xff)*3/4, (c&0xff)*3/4
		return c&0xff000000 | r<<16 | g<<8 | b
	}
	bright32 := func(c uint32) bool {
		return c&0xffffff != 0 && (c>>19&0x1f)+(c>>11&0x1f)+(c>>3&0x1f) >= 3
	}
	for _, format := range []hal.PixelFormat{hal.XRGB8888, hal.ARGB8888} {
		for _, x0 := range []int{0, 1, 2, 3} {
			for _, w := range []int{1, 2, 3, 4, 7, 11} {
				sp := NewImage32(&Metrics{W: 20, H: 4}, format)
				dp := NewImage32(&Metrics{W: 20, H: 4}, format)
				orig := make([]uint32, len(sp.pix))
				for i := range sp.pix {
					a := uint32((i*17)&0xff) << 24
					if i%4 == 0 {
						sp.pix[i] = a
					} else {
						sp.pix[i] = a | uint32((i*53)&0xff)<<16 | uint32((i*19+3)&0xff)<<8 | uint32((i*7+2)&0xff)
					}
					orig[i] = sp.pix[i]
					dp.pix[i] = 0x55112233
				}
				wm := winMetrics(sp.m, w, 2)
				sw := windowOf(sp, x0, 1, wm).(*Image32)
				dw := windowOf(dp, x0, 1, wm).(*Image32)
				dw.BlitBright(sw)
				for y := range 4 {
					for x := range 20 {
						want := uint32(0x55112233)
						if x >= x0 && x < x0+w && y >= 1 && y < 3 {
							sc := orig[y*20+x]
							if bright32(sc) {
								want = sc | dp.opaque
							}
						}
						if got := dp.pix[y*20+x]; got != want {
							t.Fatalf("fmt=%v blit x0=%d w=%d (%d,%d): got %#08x want %#08x", format, x0, w, x, y, got, want)
						}
					}
				}
				sw.FadeToBlack()
				for y := range 4 {
					for x := range 20 {
						want := orig[y*20+x]
						if x >= x0 && x < x0+w && y >= 1 && y < 3 {
							want = refFade(want)
						}
						if got := sp.pix[y*20+x]; got != want {
							t.Fatalf("fmt=%v fade x0=%d w=%d (%d,%d): got %#08x want %#08x", format, x0, w, x, y, got, want)
						}
					}
				}
			}
		}
	}
}

// TestWindowCacheAndSetUnder verifies zero-allocation windowOf/winMetrics
// caching across alternating sub-windows and SetUnder invalidation on Image32.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-211
func TestWindowCacheAndSetUnder(t *testing.T) {
	sf := NewImage565(m800)
	wm1 := winMetrics(m800, 700, 300)
	wm2 := winMetrics(m800, 770, 120)
	// Warm up both windows.
	w1 := windowOf(sf, 20, 40, wm1)
	w2 := windowOf(sf, 0, 340, wm2)
	if windowOf(sf, 20, 40, wm1) != w1 || windowOf(sf, 0, 340, wm2) != w2 {
		t.Fatal("windowOf did not reuse cached *Image565 windows")
	}
	if allocs := testing.AllocsPerRun(50, func() {
		_ = windowOf(sf, 20, 40, winMetrics(m800, 700, 300))
		_ = windowOf(sf, 0, 340, winMetrics(m800, 770, 120))
	}); allocs != 0 {
		t.Fatalf("steady-state windowOf+winMetrics allocated %.1f times/op, want 0", allocs)
	}
	// Image32 SetUnder must invalidate/update the window's Under rectangle.
	sf32 := NewImage32(m800, hal.ARGB8888)
	sf32.SetUnder(image.Rect(30, 50, 400, 300))
	subA := windowOf(sf32, 20, 40, wm1).(*Image32)
	if want := image.Rect(10, 10, 380, 260); subA.Under() != want {
		t.Fatalf("subA.Under() = %v, want %v", subA.Under(), want)
	}
	sf32.SetUnder(image.Rect(50, 60, 200, 200))
	subB := windowOf(sf32, 20, 40, wm1).(*Image32)
	if want := image.Rect(30, 20, 180, 160); subB.Under() != want {
		t.Fatalf("after SetUnder, subB.Under() = %v, want %v", subB.Under(), want)
	}
}
