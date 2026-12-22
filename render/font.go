// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import "github.com/labeth/open-dso-core/design"

// glyphs is the shared display font (design.Glyphs).
var glyphs = design.Glyphs

// TextWidth is len(runes) × 6 × scale.
// TRLC-LINKS: REQ-DSO-021
func TextWidth(s string, scale int) int {
	n := 0
	for range s {
		n++
	}
	return n * 6 * scale
}

// DrawText renders each set bit as a scale×scale block; advance 6·scale.
// Bit 7 is a descender row: g, j, p, q and y drop below the baseline, so g
// does not read as 9 ("Sp9m", "phase de9").
// TRLC-LINKS: REQ-DSO-021
func DrawText(sf Canvas, x, y int, s string, c Color, scale int) {
	switch m := sf.(type) {
	case *Image565:
		textPx(sf, m.pix, m.s, m.w, m.h, x, y, s, pack565(c), c, scale)
	case *Image32:
		textPx(sf, m.pix, m.s, m.w, m.h, x, y, s, m.native(c), c, scale)
	default:
		textPx[uint16](sf, nil, 0, 0, 0, x, y, s, 0, c, scale)
	}
}

// textPx is DrawText on a w×h page of pixels px, n being c in its format;
// glyphs off the page, or every glyph without pixels, go through sf.
// TRLC-LINKS: REQ-DSO-021
func textPx[P pixel](sf Canvas, px []P, stride, w, h, x, y int, s string, n P, c Color, scale int) {
	mem := px != nil
	for _, r := range s {
		var g *[8]uint8
		var nonASCII [8]uint8
		if uint32(r) < 128 { //nolint:gosec // G115: a string's rune is never negative; unsigned, one comparison bounds the index
			if asciiHave[r] {
				g = &asciiRows[r]
			}
		} else if v, ok := nonASCIIRows[r]; ok {
			nonASCII = v
			g = &nonASCII
		}
		switch {
		case g == nil:
		case mem && scale == 1 && x >= 0 && y >= 0 && x+5 <= w && y+8 <= h:
			// Most of the HUD: one pixel a set bit, sequential along each row.
			glyphPx(px, stride, y*stride+x, g, n)
		case mem && scale == 2 && x >= 0 && y >= 0 && x+10 <= w && y+16 <= h:
			// Scale-2 headings and readouts: 2×2 blocks along each row.
			glyphPx2(px, stride, y*stride+x, g, n)
		case mem && scale > 0 && x >= 0 && y >= 0 && x+5*scale <= w && y+8*scale <= h:
			// The glyph's box is on the screen: its pixels written
			// directly, as SetPixel would write them.
			glyphPix(px, stride, x, y, g, scale, n)
		default:
			glyphAt(sf, x, y, g, scale, c)
		}
		x += 6 * scale
	}
}

// glyphPx writes a row-major glyph at scale 1 into a page whose rows lie w
// pixels apart from offset o (its top-left pixel): sequential stores with one
// bounds check per non-empty row.
// TRLC-LINKS: REQ-DSO-021
func glyphPx[P pixel](px []P, w, o int, g *[8]uint8, c P) {
	for _, bits := range g {
		if bits == 0 {
			o += w
			continue
		}
		row := px[o : o+5]
		_ = row[4]
		if bits&1 != 0 {
			row[0] = c
		}
		if bits&2 != 0 {
			row[1] = c
		}
		if bits&4 != 0 {
			row[2] = c
		}
		if bits&8 != 0 {
			row[3] = c
		}
		if bits&16 != 0 {
			row[4] = c
		}
		o += w
	}
}

// glyphPx2 writes a row-major glyph at scale 2 into a page whose rows lie w
// pixels apart from offset o as 2×2 blocks without inner dx/dy loops.
// TRLC-LINKS: REQ-DSO-021
func glyphPx2[P pixel](px []P, w, o int, g *[8]uint8, c P) {
	step := 2 * w
	for _, bits := range g {
		if bits == 0 {
			o += step
			continue
		}
		r0 := px[o : o+10]
		r1 := px[o+w : o+w+10]
		_ = r0[9]
		_ = r1[9]
		if bits&1 != 0 {
			r0[0], r0[1], r1[0], r1[1] = c, c, c, c
		}
		if bits&2 != 0 {
			r0[2], r0[3], r1[2], r1[3] = c, c, c, c
		}
		if bits&4 != 0 {
			r0[4], r0[5], r1[4], r1[5] = c, c, c, c
		}
		if bits&8 != 0 {
			r0[6], r0[7], r1[6], r1[7] = c, c, c, c
		}
		if bits&16 != 0 {
			r0[8], r0[9], r1[8], r1[9] = c, c, c, c
		}
		o += step
	}
}

// glyphPix writes a scaled row-major glyph whose box is on a page whose rows
// lie w pixels apart straight into its pixels, as SetPixel would write them.
// TRLC-LINKS: REQ-DSO-021
func glyphPix[P pixel](px []P, w, x, y int, g *[8]uint8, scale int, c P) {
	o := y*w + x
	step := scale * w
	rowW := 5 * scale
	for _, bits := range g {
		if bits != 0 {
			for dy := range scale {
				row := px[o+dy*w : o+dy*w+rowW]
				for col := range 5 {
					if bits&(1<<uint(col)) == 0 {
						continue
					}
					dst := row[col*scale : (col+1)*scale]
					for dx := range dst {
						dst[dx] = c
					}
				}
			}
		}
		o += step
	}
}

// glyphAt draws a row-major glyph pixel by pixel through the surface, clipped
// by it.
// TRLC-LINKS: REQ-DSO-021
func glyphAt(sf Canvas, x, y int, g *[8]uint8, scale int, c Color) {
	for row, bits := range g { // row 7: descenders (g j p q y)
		if bits == 0 {
			continue
		}
		for col := range 5 {
			if bits&(1<<uint(col)) == 0 {
				continue
			}
			for dy := range scale {
				for dx := range scale {
					sf.SetPixel(x+col*scale+dx, y+row*scale+dy, c)
				}
			}
		}
	}
}

// transposeGlyph converts a column-major 5×8 glyph (col 0..4, bit 0..7 = row)
// into row-major form (row 0..7, bit 0..4 = col).
// TRLC-LINKS: REQ-DSO-021
func transposeGlyph(g [5]byte) (rows [8]uint8) {
	for col := range 5 {
		bits := g[col]
		for row := range 8 {
			if bits&(1<<uint(row)) != 0 {
				rows[row] |= 1 << uint(col)
			}
		}
	}
	return rows
}

// asciiRows, asciiHave and nonASCIIRows hold the glyph table transposed into
// row-major form at init: ASCII is looked up directly without a map.
var asciiRows, asciiHave, nonASCIIRows = func() (rows [128][8]uint8, have [128]bool, nonASCII map[rune][8]uint8) {
	nonASCII = make(map[rune][8]uint8)
	for r, v := range glyphs {
		tr := transposeGlyph(v)
		if r >= 0 && r < 128 {
			rows[r], have[r] = tr, true
		} else {
			nonASCII[r] = tr
		}
	}
	return rows, have, nonASCII
}()

// DrawTextRight right-aligns: draws ending at xr.
// TRLC-LINKS: REQ-DSO-021
func DrawTextRight(sf Canvas, xr, y int, s string, c Color, scale int) {
	DrawText(sf, xr-TextWidth(s, scale), y, s, c, scale)
}
