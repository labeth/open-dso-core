// ENGMODEL-OWNER-UNIT: FU-DSO-DESIGN

package design

import "slices"

//go:generate sh -c "python3 gen_uifont.py && gofmt -w uifont_gen.go"

// Face names one of the instrument screen's anti-aliased faces
// (uifont_gen.go): the 800 × 480 layout's text (design-system.md,
// Typography). The 5×7 Glyphs stay for the older layouts.
type Face uint8

// The faces, in UIFaces' order.
const (
	Sans12  Face = iota // body text, labels
	Sans12B             // workspace names, tab and row values, state
	Sans13B             // the rail's and a sheet's F-key choices
	Mono12              // readouts: tabular digits
	Mono12B             // emphasised readouts (values in tables and rows)
	Sans11              // graticule axis numbers
	Sans30B             // SOUND's note name: letters A to G, digits and signs only
	nFaces
)

// Typeface is a set of the faces, one the user can have the screen's text
// in. Every set has the first one's runes, text cells and baselines, digits
// all as wide, and no font the firmware may not carry (gen_uifont.py).
type Typeface struct {
	Name, Label string // as the settings keep it; for people
	Faces       [nFaces]*UIFace
	Caps        bool // labels and titles in capitals
	LightUnits  bool // a reading's unit lighter than its number
}

// UIFaces are the faces the layout is measured in.
var UIFaces = &Typefaces[0].Faces

// TypefaceIndex is the typeface of that name in Typefaces, the default (0)
// for a name that is none's.
// TRLC-LINKS: REQ-DSO-324
func TypefaceIndex(name string) int {
	return max(0, slices.IndexFunc(Typefaces[:], func(t Typeface) bool { return t.Name == name }))
}

// UIGlyph is one glyph of a face: its advance, and its coverage W×H pixels
// at (X, Y) from the pen's position at the top of the text cell, read from
// uiFontData at Off (one 0..15 coverage a pixel, row by row).
type UIGlyph struct {
	R    rune
	Adv  int8
	X, Y int8
	W, H uint8
	Off  uint32
}

// UIFace is a face rasterised at one pixel size: Ascent rows above the
// baseline and Descent below make the text cell.
type UIFace struct {
	Name            string
	Size            int
	Ascent, Descent int
	Glyphs          []UIGlyph
	ascii           [128]int16 // index into Glyphs + 1; 0: none
	nonASCII        int        // first non-ASCII entry in Glyphs
}

// Coverage is glyph g's coverage, W×H values 0..15 row by row.
// TRLC-LINKS: REQ-DSO-021
func (g *UIGlyph) Coverage() string { return uiFontData[g.Off : g.Off+uint32(g.W)*uint32(g.H)] }

// Glyph is rune r's glyph in the face, nil when the face lacks it.
// TRLC-LINKS: REQ-DSO-021
func (f *UIFace) Glyph(r rune) *UIGlyph {
	if r >= 0 && r < 128 {
		if i := f.ascii[r]; i > 0 {
			return &f.Glyphs[i-1]
		}
		return nil
	}
	for i := f.nonASCII; i < len(f.Glyphs); i++ {
		if f.Glyphs[i].R == r {
			return &f.Glyphs[i]
		}
	}
	return nil
}

// Height is the text cell's height.
// TRLC-LINKS: REQ-DSO-021
func (f *UIFace) Height() int { return f.Ascent + f.Descent }

// init indexes each face's glyphs by ASCII rune for Glyph.
// TRLC-LINKS: REQ-DSO-021
func init() {
	for t := range Typefaces {
		for _, f := range Typefaces[t].Faces {
			f.nonASCII = len(f.Glyphs)
			for i, g := range f.Glyphs {
				if g.R >= 0 && g.R < 128 {
					f.ascii[g.R] = int16(i + 1)
				} else if i < f.nonASCII {
					f.nonASCII = i
				}
			}
		}
	}
}
