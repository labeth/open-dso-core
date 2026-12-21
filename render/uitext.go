// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "github.com/labeth/open-dso-core/design"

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
)

// uiFace is face f's glyph table.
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
	g := uiFace(f).Glyph('H')
	return int(g.Y), int(g.H)
}

// textY is the cell top that centres face f's capitals in rows y0..y0+h-1.
// TRLC-LINKS: REQ-DSO-021
func textY(f Face, y0, h int) int {
	top, ch := capBox(f)
	return y0 + (h-ch+1)/2 - top
}

// UIText draws s in face f and colour c with its text cell's top-left at
// (x, y), and returns the pen's x after it.
// TRLC-LINKS: REQ-DSO-021
func UIText(sf Canvas, x, y int, s string, c Color, f Face) int {
	ft := uiFace(f)
	switch m := sf.(type) {
	case *Image565:
		return uiText565(sf, m, x, y, s, c, ft)
	case *Image32:
		return uiText32(sf, m, x, y, s, c, ft)
	}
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

// uiText565 draws s onto an RGB565 canvas, hoisting pack565 and caching the
// 15 edge blends for the current flat background pixel in a stack LUT across
// the whole string.
// TRLC-LINKS: REQ-DSO-021
func uiText565(sf Canvas, m *Image565, x, y int, s string, c Color, ft *design.UIFace) int {
	p := pack565(c)
	src := (uint32(p) | uint32(p)<<16) & mask565
	px, stride, mw, mh := m.pix, m.s, m.w, m.h
	var lut [16]uint16
	var mask, lastD uint16
	for _, r := range s {
		g := ft.Glyph(r)
		if g == nil {
			continue
		}
		w, h := int(g.W), int(g.H)
		if w > 0 && h > 0 {
			gx, gy := x+int(g.X), y+int(g.Y)
			if gx >= 0 && gy >= 0 && gx+w <= mw && gy+h <= mh {
				cov := g.Coverage()
				o, ci := gy*stride+gx, 0
				for range h {
					row := px[o : o+w]
					crow := cov[ci : ci+w]
					_ = row[len(crow)-1]
					for k := range len(crow) {
						a := crow[k]
						if a == 0 {
							continue
						}
						if a == 15 {
							row[k] = p
							continue
						}
						d := row[k]
						if d != lastD {
							lastD, mask = d, 0
						}
						bit := uint16(1) << a
						if mask&bit == 0 {
							du := (uint32(d) | uint32(d)<<16) & mask565
							au := uint32(a)
							du = (du + (src-du)*(au+au>>3)>>4) & mask565
							lut[a] = uint16(du | du>>16) //nolint:gosec // the 16 bits of a 565 colour
							mask |= bit
						}
						row[k] = lut[a]
					}
					ci += w
					o += stride
				}
			} else {
				drawUIGlyph(sf, gx, gy, g, c)
			}
		}
		x += int(g.Adv)
	}
	return x
}

// uiText32 is uiText565 for 32-bit canvases, replacing /15 with the exact
// multiply-shift (*4370>>16) and caching edge blends per background pixel.
// TRLC-LINKS: REQ-DSO-021
func uiText32(sf Canvas, m *Image32, x, y int, s string, c Color, ft *design.UIFace) int {
	p := uint32(c) | m.opaque
	cr, cg, cb := p>>16&0xff, p>>8&0xff, p&0xff
	px, stride, mw, mh := m.pix, m.s, m.w, m.h
	var lut [16]uint32
	var mask uint16
	var lastD uint32
	for _, r := range s {
		g := ft.Glyph(r)
		if g == nil {
			continue
		}
		w, h := int(g.W), int(g.H)
		if w > 0 && h > 0 {
			gx, gy := x+int(g.X), y+int(g.Y)
			if gx >= 0 && gy >= 0 && gx+w <= mw && gy+h <= mh {
				cov := g.Coverage()
				o, ci := gy*stride+gx, 0
				for range h {
					row := px[o : o+w]
					crow := cov[ci : ci+w]
					_ = row[len(crow)-1]
					for k := range len(crow) {
						a := crow[k]
						if a == 0 {
							continue
						}
						if a == 15 {
							row[k] = p
							continue
						}
						d := row[k]
						if d != lastD {
							lastD, mask = d, 0
						}
						bit := uint16(1) << a
						if mask&bit == 0 {
							au := uint32(a)
							ia := 15 - au
							rr := ((d>>16&0xff)*ia + cr*au + 7) * 4370 >> 16
							gg := ((d>>8&0xff)*ia + cg*au + 7) * 4370 >> 16
							bb := ((d&0xff)*ia + cb*au + 7) * 4370 >> 16
							lut[a] = 0xff000000 | rr<<16 | gg<<8 | bb
							mask |= bit
						}
						row[k] = lut[a]
					}
					ci += w
					o += stride
				}
			} else {
				drawUIGlyph(sf, gx, gy, g, c)
			}
		}
		x += int(g.Adv)
	}
	return x
}

// UITextRight draws s ending at xr; it returns where it starts.
// TRLC-LINKS: REQ-DSO-021
func UITextRight(sf Canvas, xr, y int, s string, c Color, f Face) int {
	x := xr - UIWidth(s, f)
	UIText(sf, x, y, s, c, f)
	return x
}

// UITextMid draws s centred on column xm.
// TRLC-LINKS: REQ-DSO-021
func UITextMid(sf Canvas, xm, y int, s string, c Color, f Face) {
	UIText(sf, xm-UIWidth(s, f)/2, y, s, c, f)
}

// fitText is s cut to width w in face f, ending in "…" when cut.
// TRLC-LINKS: REQ-DSO-021
func fitText(s string, w int, f Face) string {
	if UIWidth(s, f) <= w {
		return s
	}
	ell := UIWidth("…", f)
	ft := uiFace(f)
	x := 0
	for i, r := range s {
		if g := ft.Glyph(r); g != nil {
			if x+int(g.Adv)+ell > w {
				return s[:i] + "…"
			}
			x += int(g.Adv)
		}
	}
	return s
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
	ia := 15 - a
	mix := func(d, s uint8) uint8 { return uint8((uint32(d)*ia + uint32(s)*a + 7) * 4370 >> 16) } //nolint:gosec // exact /15 for 0..3832
	return RGB(mix(dr, cr), mix(dg, cg), mix(db, cb))
}

// glyph565 blends a glyph's coverage into RGB565 pixels from offset o, rows
// s apart: in 5- and 6-bit channels, so no colour is unpacked a pixel.
// TRLC-LINKS: REQ-DSO-021
func glyph565(px []uint16, s, o, w, h int, cov string, c Color) {
	if w <= 0 || h <= 0 {
		return
	}
	p := pack565(c)
	// The three channels spread apart in one word (green high, red, blue
	// low), with room above each for a 4-bit factor: one multiply blends
	// all three.
	src := (uint32(p) | uint32(p)<<16) & mask565
	ci := 0
	for range h {
		row := px[o : o+w]
		crow := cov[ci : ci+w]
		_ = row[len(crow)-1]
		for k := range len(crow) {
			a := uint32(crow[k])
			switch a {
			case 0:
			case 15:
				row[k] = p
			default:
				d := (uint32(row[k]) | uint32(row[k])<<16) & mask565
				d = (d + (src-d)*(a+a>>3)>>4) & mask565
				row[k] = uint16(d | d>>16) //nolint:gosec // the 16 bits of a 565 colour
			}
		}
		ci += w
		o += s
	}
}

// mask565 picks RGB565's channels out of a pixel spread over 32 bits.
const mask565 = 0x07e0f81f

// glyph32 is glyph565 on 32-bit pixels.
// TRLC-LINKS: REQ-DSO-021
func glyph32(px []uint32, s, o, w, h int, cov string, c Color, opaque uint32) {
	if w <= 0 || h <= 0 {
		return
	}
	p := uint32(c) | opaque
	cr, cg, cb := p>>16&0xff, p>>8&0xff, p&0xff
	ci := 0
	for range h {
		row := px[o : o+w]
		crow := cov[ci : ci+w]
		_ = row[len(crow)-1]
		for k := range len(crow) {
			a := uint32(crow[k])
			switch a {
			case 0:
			case 15:
				row[k] = p
			default:
				d := row[k]
				ia := 15 - a
				r := ((d>>16&0xff)*ia + cr*a + 7) * 4370 >> 16
				g := ((d>>8&0xff)*ia + cg*a + 7) * 4370 >> 16
				b := ((d&0xff)*ia + cb*a + 7) * 4370 >> 16
				row[k] = 0xff000000 | r<<16 | g<<8 | b
			}
		}
		ci += w
		o += s
	}
}
