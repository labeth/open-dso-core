// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"bytes"
	"image"
	"image/png"
	"sync/atomic"
	"unsafe"

	"github.com/labeth/open-dso-core/hal"
)

// Color is a colour as the renderer names it, 0xAARRGGBB: 8 bits each of
// alpha, red, green and blue. A canvas converts it to its pixel format; an
// RGB565 canvas keeps each channel's top bits.
type Color uint32

// Transparent is no colour: on an ARGB8888 canvas the plane under the UI
// shows through it; elsewhere it is black.
const Transparent Color = 0

// RGB is an opaque colour.
// TRLC-LINKS: REQ-DSO-021
func RGB(r, g, b uint8) Color {
	return 0xff000000 | Color(r)<<16 | Color(g)<<8 | Color(b)
}

// rgb is RGB.
// TRLC-LINKS: REQ-DSO-021
func rgb(r, g, b uint8) Color { return RGB(r, g, b) }

// channels are c's red, green and blue.
// TRLC-LINKS: REQ-DSO-021
func (c Color) channels() (r, g, b uint8) {
	return uint8(c >> 16), uint8(c >> 8), uint8(c) //nolint:gosec // a byte each
}

// c565 is an RGB565 word as a colour, each channel's bits repeated into its
// low bits: packing it again gives the word back.
// TRLC-LINKS: REQ-DSO-021
func c565(p uint16) Color {
	r, g, b := uint8(p>>11), uint8(p>>5)&0x3f, uint8(p)&0x1f //nolint:gosec // 5 and 6 bits
	return RGB(r<<3|r>>2, g<<2|g>>4, b<<3|b>>2)
}

// pack565 is c in RGB565: each channel's top bits.
// TRLC-LINKS: REQ-DSO-021
func pack565(c Color) uint16 {
	return uint16(c>>8)&0xf800 | uint16(c>>5)&0x07e0 | uint16(c>>3)&0x001f //nolint:gosec // masked to 16 bits
}

// Canvas is what the renderer draws on (spec 07 §1.3): the same renderer
// runs pixel-identically against a board's framebuffer and an in-memory
// canvas. Its pixel format decides how a Color is stored.
// TRLC-LINKS: REQ-DSO-021
type Canvas interface {
	Format() hal.PixelFormat
	Metrics() *Metrics          // the screen's layout table; its W and H are the canvas's size
	SetPixel(x, y int, c Color) // out-of-range ignored
	Fill(c Color)
	At(x, y int) Color // out-of-range returns Transparent
}

// Layer is a memory canvas the persistence afterglow draws its traces on:
// it decays a step a frame and is composited over the fresh picture.
type Layer interface {
	Canvas
	FadeToBlack()
	BlitBright(src Canvas) // src's bright pixels onto this canvas
}

// Overlay is a canvas drawn over a hardware waveform renderer's plane: the
// renderer leaves Under transparent and draws no traces there.
type Overlay interface {
	Canvas
	Under() image.Rectangle
}

// underOf is the area canvas sf leaves to a hardware plane (empty for none).
// TRLC-LINKS: REQ-DSO-021
func underOf(sf Canvas) image.Rectangle {
	if o, ok := sf.(Overlay); ok {
		return o.Under()
	}
	return image.Rectangle{}
}

// Image565 is an in-memory RGB565 canvas: a display's back buffer (exactly
// one page) and the test canvas.
// TRLC-LINKS: REQ-DSO-021
type Image565 struct {
	Pix  []byte // RGB565 little-endian, W*H*2 bytes
	pix  []uint16
	m    *Metrics
	w, h int // m's, held here: the fast paths read them per segment
	s    int // the row pitch in pixels: w, or the whole page's in a window (windowOf)
	win  atomic.Pointer[win565Cache]
}

// NewImage565 returns a blank (black) RGB565 page of screen m's size.
// TRLC-LINKS: REQ-DSO-021
func NewImage565(m *Metrics) *Image565 {
	pix := make([]uint16, m.W*m.H)
	return &Image565{Pix: unsafe.Slice((*byte)(unsafe.Pointer(&pix[0])), 2*len(pix)), pix: pix, m: m, w: m.W, h: m.H, s: m.W} //nolint:gosec // the words' own bytes, little-endian as the panel takes them
}

// Format is RGB565.
// TRLC-LINKS: REQ-DSO-021
func (m *Image565) Format() hal.PixelFormat { return hal.RGB565 }

// Metrics is the canvas's screen.
// TRLC-LINKS: REQ-DSO-021
func (m *Image565) Metrics() *Metrics { return m.m }

// SetPixel sets one pixel; one off the page is ignored.
// TRLC-LINKS: REQ-DSO-021
func (m *Image565) SetPixel(x, y int, c Color) {
	if uint(x) >= uint(m.w) || uint(y) >= uint(m.h) {
		return
	}
	m.pix[y*m.s+x] = pack565(c)
}

// px is the page's pixels as RGB565 words (little-endian, native on ARM and
// amd64).
// TRLC-LINKS: REQ-DSO-021
func (m *Image565) px() []uint16 { return m.pix }

// Fill sets every pixel of the page to c.
// TRLC-LINKS: REQ-DSO-021
func (m *Image565) Fill(c Color) {
	p := pack565(c)
	if m.s == m.w {
		if p == 0 {
			clear(m.pix)
			return
		}
		if len(m.pix) > 0 {
			fill16(&m.pix[0], len(m.pix), p)
		}
		return
	}
	fillPx16(m.pix, m.s, m.w, m.h, 0, 0, m.w, m.h, p)
}

// At reads one pixel (Transparent off the page).
// TRLC-LINKS: REQ-DSO-021
func (m *Image565) At(x, y int) Color {
	if uint(x) >= uint(m.w) || uint(y) >= uint(m.h) {
		return Transparent
	}
	return c565(m.pix[y*m.s+x])
}

// FadeToBlack dims every pixel toward black by 1/4 (the persistence decay
// step). Pixels already black are skipped. Traces drawn onto this layer at
// full brightness thus glow and fade over ~8 frames.
// TRLC-LINKS: REQ-DSO-021
func (m *Image565) FadeToBlack() {
	if m.w <= 0 || m.h <= 0 {
		return
	}
	if m.s == m.w {
		fade565Slice(m.pix[:m.w*m.h])
		return
	}
	for y := range m.h {
		fade565Slice(m.pix[y*m.s : y*m.s+m.w])
	}
}

// SWAR masks for exact floor(3*x/4) = (x>>1) + (x>>2) + (x & (x>>1) & 1)
// across packed RGB565 channels without carry between channels or pixels.
const (
	fade565Mask1 = uint64(0x7bef7bef7bef7bef)
	fade565Mask2 = uint64(0x39e739e739e739e7)
	fade565MaskB = uint64(0x0821082108210821)
)

// fade565One dims one non-zero RGB565 pixel toward black by 1/4.
// TRLC-LINKS: REQ-DSO-021
func fade565One(c uint16) uint16 {
	c1 := c >> 1
	return (c1 & 0x7bef) + ((c >> 2) & 0x39e7) + (c & c1 & 0x0821)
}

// fade565Slice dims a contiguous span of RGB565 pixels toward black by 1/4,
// skipping 4 black pixels per 64-bit load and decaying non-zero chunks via
// branchless SWAR without unpacking channels.
// TRLC-LINKS: REQ-DSO-021
func fade565Slice(p []uint16) {
	if len(p) == 0 {
		return
	}
	i := 0
	for i < len(p) && uintptr(unsafe.Pointer(&p[i]))&7 != 0 {
		if c := p[i]; c != 0 {
			p[i] = fade565One(c)
		}
		i++
	}
	if n4 := (len(p) - i) / 4; n4 > 0 {
		p64 := unsafe.Slice((*uint64)(unsafe.Pointer(&p[i])), n4) //nolint:gosec // 8-byte aligned by the prefix loop
		for k, w := range p64 {
			if w == 0 {
				continue
			}
			w1 := w >> 1
			p64[k] = (w1 & fade565Mask1) + ((w >> 2) & fade565Mask2) + (w & w1 & fade565MaskB)
		}
		i += n4 * 4
	}
	for ; i < len(p); i++ {
		if c := p[i]; c != 0 {
			p[i] = fade565One(c)
		}
	}
}

// BlitBright copies the non-black (bright enough) pixels of src onto m — the
// persistence trace layer composited over the fresh graticule.
// TRLC-LINKS: REQ-DSO-021
func (m *Image565) BlitBright(src Canvas) {
	sm, ok := src.(*Image565)
	if !ok || sm.w != m.w || sm.h != m.h || m.w <= 0 || m.h <= 0 {
		return
	}
	if m.s == m.w && sm.s == sm.w {
		blitBright565(m.pix[:m.w*m.h], sm.pix[:sm.w*sm.h])
		return
	}
	for y := range m.h {
		blitBright565(m.pix[y*m.s:y*m.s+m.w], sm.pix[y*sm.s:y*sm.s+m.w])
	}
}

// blitBright565 copies bright RGB565 pixels from s onto d, skipping runs of
// 4 black pixels per 64-bit load without touching d's cache lines.
// TRLC-LINKS: REQ-DSO-021
func blitBright565(d, s []uint16) {
	if len(s) == 0 {
		return
	}
	_ = d[len(s)-1]
	i := 0
	for i < len(s) && uintptr(unsafe.Pointer(&s[i]))&7 != 0 {
		if c := s[i]; c != 0 && (c>>11)+(c>>6&0x1f)+(c&0x1f) >= 3 {
			d[i] = c
		}
		i++
	}
	if n4 := (len(s) - i) / 4; n4 > 0 {
		s64 := unsafe.Slice((*uint64)(unsafe.Pointer(&s[i])), n4) //nolint:gosec // 8-byte aligned by the prefix loop
		dp := d[i : i+n4*4]
		for k, w := range s64 {
			if w == 0 {
				continue
			}
			dj := dp[k*4 : k*4+4]
			if c := uint16(w); c != 0 && (c>>11)+(c>>6&0x1f)+(c&0x1f) >= 3 {
				dj[0] = c
			}
			if c := uint16(w >> 16); c != 0 && (c>>11)+(c>>6&0x1f)+(c&0x1f) >= 3 {
				dj[1] = c
			}
			if c := uint16(w >> 32); c != 0 && (c>>11)+(c>>6&0x1f)+(c&0x1f) >= 3 {
				dj[2] = c
			}
			if c := uint16(w >> 48); c != 0 && (c>>11)+(c>>6&0x1f)+(c&0x1f) >= 3 {
				dj[3] = c
			}
		}
		i += n4 * 4
	}
	for ; i < len(s); i++ {
		if c := s[i]; c != 0 && (c>>11)+(c>>6&0x1f)+(c&0x1f) >= 3 {
			d[i] = c
		}
	}
}

// Image32 is an in-memory 32-bit canvas, XRGB8888 or ARGB8888: four bytes
// a pixel, little-endian words 0xAARRGGBB (B, G, R, A in memory) as a Linux
// framebuffer holds them. On an ARGB8888 canvas a Transparent pixel shows
// the plane under it (a hardware waveform renderer's); on XRGB8888 every
// pixel is opaque.
// TRLC-LINKS: REQ-DSO-021
type Image32 struct {
	Pix    []byte // W*H*4 bytes
	pix    []uint32
	m      *Metrics
	format hal.PixelFormat
	opaque uint32          // or-ed into every pixel: the alpha byte on XRGB8888
	under  image.Rectangle // a hardware renderer's plane shows here (SetUnder)
	w, h   int             // m's, held here: the fast paths read them per segment
	s      int             // the row pitch in pixels: w, or the whole page's in a window (windowOf)
	win    atomic.Pointer[win32Cache]
}

// NewImage32 returns a blank 32-bit page of screen m's size: black on
// XRGB8888, transparent on ARGB8888.
// TRLC-LINKS: REQ-DSO-021
func NewImage32(m *Metrics, format hal.PixelFormat) *Image32 {
	pix := make([]uint32, m.W*m.H)
	img := &Image32{Pix: unsafe.Slice((*byte)(unsafe.Pointer(&pix[0])), 4*len(pix)), pix: pix, m: m, format: format, w: m.W, h: m.H, s: m.W} //nolint:gosec // the words' own bytes, little-endian as a framebuffer takes them
	if format != hal.ARGB8888 {
		img.format, img.opaque = hal.XRGB8888, 0xff000000
		img.Fill(Transparent)
	}
	return img
}

// Format is XRGB8888 or ARGB8888.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) Format() hal.PixelFormat { return m.format }

// SetUnder makes an ARGB8888 canvas an overlay over a hardware waveform
// renderer whose plane shows through area r (hal Renderer.Area): the
// renderer leaves r transparent and draws no traces
// (ADR-HAL-UI-OVER-HW-RENDERER). An empty r, or another format, draws the
// whole picture.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) SetUnder(r image.Rectangle) {
	if m.format == hal.ARGB8888 {
		if m.under != r {
			m.under = r
			m.win.Store(nil)
		}
	}
}

// Under is the area SetUnder gave.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) Under() image.Rectangle { return m.under }

// Metrics is the canvas's screen.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) Metrics() *Metrics { return m.m }

// native is c as the canvas stores it.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) native(c Color) uint32 { return uint32(c) | m.opaque }

// SetPixel sets one pixel; one off the page is ignored.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) SetPixel(x, y int, c Color) {
	if uint(x) >= uint(m.w) || uint(y) >= uint(m.h) {
		return
	}
	m.pix[y*m.s+x] = m.native(c)
}

// Fill sets every pixel of the page to c.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) Fill(c Color) {
	if p := m.native(c); p == 0 && m.s == m.w {
		clear(m.pix)
	} else {
		fillPx(m.pix, m.s, m.w, m.h, 0, 0, m.w, m.h, p)
	}
}

// At reads one pixel (Transparent off the page).
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) At(x, y int) Color {
	if uint(x) >= uint(m.w) || uint(y) >= uint(m.h) {
		return Transparent
	}
	return Color(m.pix[y*m.s+x])
}

// FadeToBlack dims every pixel toward black by 1/4, as Image565's does.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) FadeToBlack() {
	if m.w <= 0 || m.h <= 0 {
		return
	}
	if m.s == m.w {
		fade32Slice(m.pix[:m.w*m.h])
		return
	}
	for y := range m.h {
		fade32Slice(m.pix[y*m.s : y*m.s+m.w])
	}
}

// fade32One dims one 32-bit pixel's RGB channels toward black by 1/4 while
// preserving its alpha byte.
// TRLC-LINKS: REQ-DSO-021
func fade32One(c uint32) uint32 {
	rgb := c & 0x00ffffff
	r1 := (rgb >> 1) & 0x007f7f7f
	r2 := (rgb >> 2) & 0x003f3f3f
	rb := rgb & (rgb >> 1) & 0x00010101
	return (c & 0xff000000) | (r1 + r2 + rb)
}

// fade32Slice dims a contiguous span of 32-bit pixels toward black by 1/4,
// skipping 2 black pixels per 64-bit load and preserving alpha bytes.
// TRLC-LINKS: REQ-DSO-021
func fade32Slice(p []uint32) {
	if len(p) == 0 {
		return
	}
	i := 0
	if uintptr(unsafe.Pointer(&p[0]))&7 != 0 {
		if c := p[0]; c&0xffffff != 0 {
			p[0] = fade32One(c)
		}
		i = 1
	}
	if n2 := (len(p) - i) / 2; n2 > 0 {
		p64 := unsafe.Slice((*uint64)(unsafe.Pointer(&p[i])), n2) //nolint:gosec // 8-byte aligned by the prefix check
		for k, w := range p64 {
			rgb := w & 0x00ffffff00ffffff
			if rgb == 0 {
				continue
			}
			r1 := (rgb >> 1) & 0x007f7f7f007f7f7f
			r2 := (rgb >> 2) & 0x003f3f3f003f3f3f
			rb := rgb & (rgb >> 1) & 0x0001010100010101
			p64[k] = (w & 0xff000000ff000000) | (r1 + r2 + rb)
		}
		i += n2 * 2
	}
	if i < len(p) {
		if c := p[i]; c&0xffffff != 0 {
			p[i] = fade32One(c)
		}
	}
}

// BlitBright copies src's bright enough pixels onto m, as Image565's does.
// TRLC-LINKS: REQ-DSO-021
func (m *Image32) BlitBright(src Canvas) {
	s, ok := src.(*Image32)
	if !ok || s.w != m.w || s.h != m.h || m.w <= 0 || m.h <= 0 {
		return
	}
	if m.s == m.w && s.s == s.w {
		blitBright32(m.pix[:m.w*m.h], s.pix[:s.w*s.h], m.opaque)
		return
	}
	for y := range m.h {
		blitBright32(m.pix[y*m.s:y*m.s+m.w], s.pix[y*s.s:y*s.s+m.w], m.opaque)
	}
}

// blitBright32 copies bright 32-bit pixels from s onto d, skipping pairs of
// black pixels per 64-bit load without writing to d.
// TRLC-LINKS: REQ-DSO-021
func blitBright32(d, s []uint32, opaque uint32) {
	if len(s) == 0 {
		return
	}
	_ = d[len(s)-1]
	i := 0
	if uintptr(unsafe.Pointer(&s[0]))&7 != 0 {
		if c := s[0]; c&0xffffff != 0 && (c>>19&0x1f)+(c>>11&0x1f)+(c>>3&0x1f) >= 3 {
			d[0] = c | opaque
		}
		i = 1
	}
	if n2 := (len(s) - i) / 2; n2 > 0 {
		s64 := unsafe.Slice((*uint64)(unsafe.Pointer(&s[i])), n2) //nolint:gosec // 8-byte aligned by the prefix check
		dp := d[i : i+n2*2]
		for k, w := range s64 {
			if w&0x00ffffff00ffffff == 0 {
				continue
			}
			dj := dp[k*2 : k*2+2]
			if c := uint32(w); c&0xffffff != 0 && (c>>19&0x1f)+(c>>11&0x1f)+(c>>3&0x1f) >= 3 {
				dj[0] = c | opaque
			}
			if c := uint32(w >> 32); c&0xffffff != 0 && (c>>19&0x1f)+(c>>11&0x1f)+(c>>3&0x1f) >= 3 {
				dj[1] = c | opaque
			}
		}
		i += n2 * 2
	}
	if i < len(s) {
		if c := s[i]; c&0xffffff != 0 && (c>>19&0x1f)+(c>>11&0x1f)+(c>>3&0x1f) >= 3 {
			d[i] = c | opaque
		}
	}
}

// EncodePNG renders a canvas to a PNG — the device-screen view for the web
// /api/screen.png endpoint. Pixels are expanded straight into the image and
// compressed at BestSpeed: the default level cost ~10x the time for a
// screen grab the browser decodes to the same pixels. An ARGB8888 canvas
// keeps its alpha.
// TRLC-LINKS: REQ-DSO-021
func EncodePNG(sf Canvas) []byte {
	sm := sf.Metrics()
	img := image.NewNRGBA(image.Rect(0, 0, sm.W, sm.H))
	d := img.Pix
	switch m := sf.(type) {
	case *Image565:
		for i, c := range m.pix[:m.w*m.h] {
			if m.s != m.w {
				c = m.pix[i/m.w*m.s+i%m.w]
			}
			o := i * 4
			d[o] = uint8((c>>11)&0x1f) << 3
			d[o+1] = uint8((c>>5)&0x3f) << 2
			d[o+2] = uint8(c&0x1f) << 3
			d[o+3] = 255
		}
	case *Image32:
		for i, c := range m.pix[:m.w*m.h] {
			if m.s != m.w {
				c = m.pix[i/m.w*m.s+i%m.w]
			}
			o := i * 4
			d[o], d[o+1], d[o+2], d[o+3] = uint8(c>>16), uint8(c>>8), uint8(c), uint8(c>>24) //nolint:gosec // a byte each
		}
	default:
		for y := range sm.H {
			for x := range sm.W {
				r, g, b := sf.At(x, y).channels()
				o := (y*sm.W + x) * 4
				d[o], d[o+1], d[o+2], d[o+3] = r, g, b, 255
			}
		}
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil // not reached: a fixed-size image into a memory buffer
	}
	return buf.Bytes()
}

// StatusSlotRows are the rows the status slot spans (RedrawStatusSlot).
const StatusSlotRows = 11

// pixel is a memory canvas's pixel word.
type pixel interface{ ~uint16 | ~uint32 }

// fillPx16 fills rows [y0,y1) of columns [x0,x1) of an RGB565 page using
// write-only fill16 (avoiding the row-to-row read+write traffic of copy).
// TRLC-LINKS: REQ-DSO-021
func fillPx16(px []uint16, s, w, h, x0, y0, x1, y1 int, c uint16) {
	x0, x1 = max(x0, 0), min(x1, w)
	y0, y1 = max(y0, 0), min(y1, h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	rw := x1 - x0
	if rw == s {
		if c == 0 {
			clear(px[y0*s : y1*s])
			return
		}
		fill16(&px[y0*s], (y1-y0)*s, c)
		return
	}
	if c == 0 {
		for y := y0; y < y1; y++ {
			clear(px[y*s+x0 : y*s+x1])
		}
		return
	}
	if rw >= 16 {
		for y := y0; y < y1; y++ {
			fill16(&px[y*s+x0], rw, c)
		}
		return
	}
	for y := y0; y < y1; y++ {
		row := px[y*s+x0 : y*s+x1]
		for i := range row {
			row[i] = c
		}
	}
}

// fillPx fills rows [y0,y1) of columns [x0,x1) of a w×h page of pixels px
// whose rows lie s pixels apart, clipped: the sheets, panes and the F-key
// column fill most of the screen, which pixel by pixel cost most of a frame.
// TRLC-LINKS: REQ-DSO-021
func fillPx[P pixel](px []P, s, w, h, x0, y0, x1, y1 int, c P) {
	x0, x1 = max(x0, 0), min(x1, w)
	y0, y1 = max(y0, 0), min(y1, h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	if x1-x0 == s && c == 0 {
		clear(px[y0*s : y1*s])
		return
	}
	row := px[y0*s+x0 : y0*s+x1]
	for i := range row {
		row[i] = c
	}
	for y := y0 + 1; y < y1; y++ {
		copy(px[y*s+x0:y*s+x1], row)
	}
}

// vlinePx draws column x from y0 to y1 inclusive of a page whose rows lie
// w pixels apart, already clipped to it: x in [0,w), 0 <= y0, y1 < h. Walking a slice of
// exactly the column's extent lets the compiler drop the per-pixel bounds
// check.
// TRLC-LINKS: REQ-DSO-021
func vlinePx[P pixel](px []P, w, x, y0, y1 int, c P) {
	if y0 > y1 {
		return
	}
	col := px[y0*w+x : y1*w+x+1]
	for o := 0; o < len(col); o += w {
		col[o] = c
	}
}

// fillSpan fills rows [y0,y1) of columns [x0,x1), clipped, straight into a
// memory canvas's pixels, and reports whether sf was one.
// TRLC-LINKS: REQ-DSO-021
func fillSpan(sf Canvas, x0, y0, x1, y1 int, c Color) bool {
	switch m := sf.(type) {
	case *Image565:
		fillPx16(m.pix, m.s, m.w, m.h, x0, y0, x1, y1, pack565(c))
		return true
	case *Image32:
		fillPx(m.pix, m.s, m.w, m.h, x0, y0, x1, y1, m.native(c))
		return true
	}
	return false
}

// vline draws column x from y0 to y1 inclusive: straight into a memory
// canvas's pixels (a dense trace fills most of the screen height every
// frame), else pixel by pixel.
// TRLC-LINKS: REQ-DSO-021
func vline(sf Canvas, x, y0, y1 int, c Color) {
	switch m := sf.(type) {
	case *Image565:
		vlineClip(m.pix, m.s, m.w, m.h, x, y0, y1, pack565(c))
	case *Image32:
		vlineClip(m.pix, m.s, m.w, m.h, x, y0, y1, m.native(c))
	default:
		for y := y0; y <= y1; y++ {
			sf.SetPixel(x, y, c)
		}
	}
}

// vlineClip is vlinePx clipped to a w×h page whose rows lie s apart.
// TRLC-LINKS: REQ-DSO-021
func vlineClip[P pixel](px []P, s, w, h, x, y0, y1 int, c P) {
	if x < 0 || x >= w {
		return
	}
	y0, y1 = max(y0, 0), min(y1, h-1)
	if y0 > y1 {
		return
	}
	vlinePx(px, s, x, y0, y1, c)
}

// atPrecision is c as a canvas of format f holds it, its low bits clear: the
// shades and dimmed colours are worked out from what the pixels can show.
// TRLC-LINKS: REQ-DSO-021
func atPrecision(f hal.PixelFormat, c Color) Color {
	if f == hal.RGB565 {
		return c &^ 0x070307
	}
	return c
}
