// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"
	"sync"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/uimodel"
)

// The instrument frame's text (design-system.md, Typography): Noto Sans and
// Noto Sans Mono rasterised at 11 to 13 px with 4-bit coverage
// (design.UIFaces), blended over what is under each glyph. A glyph's fully
// covered pixels are a store; the edges cost a read and a blend.

// Face is a design face (design.Sans12, …).
type Face = design.Face

// The faces the frame draws with.
const (
	fSans   = design.Sans12
	fSansB  = design.Sans12B
	fChoice = design.Sans13B
	fMono   = design.Mono12
	fMonoB  = design.Mono12B
	fAxis   = design.Sans11
	fNote   = design.Sans30B
)

// uiFace is face f's glyph table the layout measures with; the typeface
// shown may draw another (drawnFace).
// TRLC-LINKS: REQ-DSO-021
func uiFace(f Face) *design.UIFace { return design.UIFaces[f] }

// UIWidth is the width string s takes in face f.
// TRLC-LINKS: REQ-DSO-021
func UIWidth(s string, f Face) int {
	ft := uiFace(f)
	w := 0
	for _, r := range s {
		if g := ft.Glyph(r); g != nil {
			w += int(g.Adv)
		}
	}
	return w
}

// capBox is face f's capital height and its top row in the text cell: text
// centred in a bar centres its capitals, not the cell with its descender.
// TRLC-LINKS: REQ-DSO-021
func capBox(f Face) (top, h int) {
	g := drawnFace(f).Glyph('H')
	return int(g.Y), int(g.H)
}

// textY is the cell top that centres face f's capitals in rows y0..y0+h-1. A
// typeface with taller capitals than the layout's grows upward: its baseline
// goes no lower, where a rule or a line may be.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-324
func textY(f Face, y0, h int) int {
	top, ch := capBox(f)
	y := y0 + (h-ch+1)/2 - top
	if own != nil {
		g := uiFace(f).Glyph('H')
		y = min(y, y0+(h-int(g.H)+1)/2-int(g.Y))
	}
	return y
}

// uiTextSeen, set by tests only, sees every text drawn (the layout sweep's
// overlap and clipping checks).
var uiTextSeen func(sf Canvas, x, y int, s string, c Color, f Face)

// UIText draws s in face f and colour c with its text cell's top-left at
// (x, y), and returns the pen's x after it.
// TRLC-LINKS: REQ-DSO-021
func UIText(sf Canvas, x, y int, s string, c Color, f Face) int {
	if uiTextSeen != nil {
		uiTextSeen(sf, x, y, strings.Clone(s), c, f) // a copy: s itself must not escape, or every caller's buffer is on the heap
	}
	return uiTextAt(sf, x, y, s, c, f, true)
}

// uiTextAt is UIText; seen false draws what is no text (the line round one):
// the tests are not told.
// TRLC-LINKS: REQ-DSO-021
func uiTextAt(sf Canvas, x, y int, s string, c Color, f Face, seen bool) int {
	if own != nil {
		w := UIWidth(s, f)
		t := fitOwn(s, f, w)
		t.unseen = !seen
		drawOwn(sf, x, y, s, c, f, t)
		return x + w
	}
	ft := uiFace(f)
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

// UITextRight draws s ending at xr; it returns where it starts.
// TRLC-LINKS: REQ-DSO-021
func UITextRight(sf Canvas, xr, y int, s string, c Color, f Face) int {
	w := UIWidth(s, f)
	x := xr - w
	if own != nil {
		x = xr - fitOwn(s, f, w).w
	}
	UIText(sf, x, y, s, c, f)
	return xr - w
}

// UITextMid draws s centred on column xm.
// TRLC-LINKS: REQ-DSO-021
func UITextMid(sf Canvas, xm, y int, s string, c Color, f Face) {
	w := UIWidth(s, f)
	if own != nil {
		w = fitOwn(s, f, w).w
	}
	UIText(sf, xm-w/2, y, s, c, f)
}

// fitText is s cut to width w in face f, ending in "…" when cut.
// TRLC-LINKS: REQ-DSO-021
func fitText(s string, w int, f Face) string {
	if UIWidth(s, f) <= w {
		return s
	}
	fitTexts.Lock()
	defer fitTexts.Unlock()
	if t, ok := fitTexts.m[fitKey{s, w, f}]; ok {
		return t
	}
	t := strings.Clone(cutTextUI(s, w, f))
	if len(fitTexts.m) >= shTextsMax {
		clear(fitTexts.m)
	}
	// s may be a buffer's bytes (bstr): the key is a copy
	fitTexts.m[fitKey{strings.Clone(s), w, f}] = t
	return t
}

// fitParts is s, parts between commas with the ones that matter most first,
// without the last ones where width w has no room for them: a part is said
// whole or not at all.
// TRLC-LINKS: REQ-DSO-021
func fitParts(s string, w int, f Face) string {
	for UIWidth(s, f) > w {
		i := strings.LastIndex(s, ", ")
		if i < 0 {
			return fitText(s, w, f)
		}
		s = s[:i]
	}
	return s
}

// fitTexts keeps the cut texts by all that makes them: the same few are cut
// again at every picture.
var fitTexts = struct {
	sync.Mutex
	m map[fitKey]string
}{m: map[fitKey]string{}}

type fitKey struct {
	s string
	w int
	f Face
}

// cutTextUI is s, wider than w in face f, cut to it with "…" after it: a
// value goes whole, never its unit alone.
// TRLC-LINKS: REQ-DSO-021
func cutTextUI(s string, w int, f Face) string {
	ell := UIWidth("…", f)
	ft := uiFace(f)
	x := 0
	for i, r := range s {
		if g := ft.Glyph(r); g != nil {
			if x+int(g.Adv)+ell > w {
				return s[:uimodel.Unbroken(s, i)] + "…"
			}
			x += int(g.Adv)
		}
	}
	return s
}

// uiTextBig is UIText k times as large, for a view's one big reading: the
// coverage is interpolated between a face's pixels and its edge drawn a
// pixel wide, so the strokes stay smooth, not k×k blocks.
// TRLC-LINKS: REQ-DSO-021
func uiTextBig(sf Canvas, x, y int, s string, c Color, f Face, k int) int {
	if k <= 1 {
		return UIText(sf, x, y, s, c, f)
	}
	ft, lay := drawnFace(f), uiFace(f)
	for _, r := range s {
		g, cell := ft.Glyph(r), lay.Glyph(r)
		if g == nil || cell == nil {
			continue
		}
		w, h, cov := int(g.W), int(g.H), g.Coverage()
		at := func(cx, cy int) int {
			if cx < 0 || cy < 0 || cx >= w || cy >= h {
				return 0
			}
			return int(cov[cy*w+cx])
		}
		// Pixel centres in units of 1/2k of a face pixel, from the centre of
		// the glyph's first one; a face pixel's spread goes a half past it.
		gx, gy, d := x+k*int(g.X)+k*int(cell.Adv-g.Adv)/2, y+k*int(g.Y), 2*k
		for py := -k / 2; py < k*h+k/2; py++ {
			v := 2*py + 1 - k
			cy := floorDiv(v, d)
			fy := v - cy*d
			for px := -k / 2; px < k*w+k/2; px++ {
				u := 2*px + 1 - k
				cx := floorDiv(u, d)
				fx := u - cx*d
				a := (at(cx, cy)*(d-fx)+at(cx+1, cy)*fx)*(d-fy) + (at(cx, cy+1)*(d-fx)+at(cx+1, cy+1)*fx)*fy
				// half covered is the edge: k times as steep about it
				a = 8 + (a*k-15*k*d*d/2)/(d*d)
				switch {
				case a <= 0:
				case a >= 15:
					sf.SetPixel(gx+px, gy+py, c)
				default:
					sf.SetPixel(gx+px, gy+py, blend(sf.At(gx+px, gy+py), c, uint32(a)))
				}
			}
		}
		x += k * int(cell.Adv)
	}
	return x
}

// floorDiv is a/b rounded down, b positive.
// TRLC-LINKS: REQ-DSO-021
func floorDiv(a, b int) int {
	if a < 0 {
		return -((b - 1 - a) / b)
	}
	return a / b
}

// drawUIGlyph draws glyph g's coverage with its top-left at (x, y).
// TRLC-LINKS: REQ-DSO-021
func drawUIGlyph(sf Canvas, x, y int, g *design.UIGlyph, c Color) {
	w, h := int(g.W), int(g.H)
	cov := g.Coverage()
	switch m := sf.(type) {
	case *Image565:
		if x >= 0 && y >= 0 && x+w <= m.w && y+h <= m.h {
			glyph565(m.pix, m.s, y*m.s+x, w, h, cov, c)
			return
		}
	case *Image32:
		if x >= 0 && y >= 0 && x+w <= m.w && y+h <= m.h {
			glyph32(m.pix, m.s, y*m.s+x, w, h, cov, c, m.opaque)
			return
		}
	case *tape:
		m.glyph(x, y, g, c)
		return
	}
	for r := range h {
		for k := range w {
			a := cov[r*w+k]
			if a == 0 {
				continue
			}
			if a == 15 {
				sf.SetPixel(x+k, y+r, c)
				continue
			}
			sf.SetPixel(x+k, y+r, blend(sf.At(x+k, y+r), c, uint32(a)))
		}
	}
}

// blend is c over dst at coverage a of 15.
// TRLC-LINKS: REQ-DSO-021
func blend(dst, c Color, a uint32) Color {
	dr, dg, db := dst.channels()
	cr, cg, cb := c.channels()
	mix := func(d, s uint8) uint8 { return uint8((uint32(d)*(15-a) + uint32(s)*a + 7) / 15) } //nolint:gosec // a blend of two bytes is a byte
	return RGB(mix(dr, cr), mix(dg, cg), mix(db, cb))
}

// glyph565 blends a glyph's coverage into RGB565 pixels from offset o, rows
// s apart: in 5- and 6-bit channels, so no colour is unpacked a pixel.
// TRLC-LINKS: REQ-DSO-021
func glyph565(px []uint16, s, o, w, h int, cov string, c Color) {
	p := pack565(c)
	// The three channels spread apart in one word (green high, red, blue
	// low), with room above each for a 4-bit factor: one multiply blends
	// all three.
	src := (uint32(p) | uint32(p)<<16) & mask565
	for i := 0; i < w*h; i += w {
		row, in := px[o:o+w], cov[i:i+w]
		for k := range row {
			if k >= len(in) { // never: it spares the check a pixel
				break
			}
			a := uint32(in[k])
			if a == 0 {
				continue
			}
			if a == 15 {
				row[k] = p
				continue
			}
			d := (uint32(row[k]) | uint32(row[k])<<16) & mask565
			d = (d + (src-d)*(a+a>>3)>>4) & mask565
			row[k] = uint16(d | d>>16) //nolint:gosec // the 16 bits of a 565 colour
		}
		o += s
	}
}

// mask565 picks RGB565's channels out of a pixel spread over 32 bits.
const mask565 = 0x07e0f81f

// glyph32 is glyph565 on 32-bit pixels.
// TRLC-LINKS: REQ-DSO-021
func glyph32(px []uint32, s, o, w, h int, cov string, c Color, opaque uint32) {
	p := uint32(c) | opaque
	cr, cg, cb := p>>16&0xff, p>>8&0xff, p&0xff
	i := 0
	for range h {
		row := px[o : o+w]
		for k := range row {
			a := uint32(cov[i])
			i++
			switch a {
			case 0:
			case 15:
				row[k] = p
			default:
				d := row[k]
				r := ((d>>16&0xff)*(15-a) + cr*a + 7) / 15
				g := ((d>>8&0xff)*(15-a) + cg*a + 7) / 15
				b := ((d&0xff)*(15-a) + cb*a + 7) / 15
				row[k] = 0xff000000 | r<<16 | g<<8 | b
			}
		}
		o += s
	}
}
