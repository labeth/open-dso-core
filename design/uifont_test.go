// ENGMODEL-OWNER-UNIT: FU-DSO-DESIGN

package design

import "testing"

// Every glyph of every face is found by its rune, and a rune no face has is
// not: the lookup skips the ASCII part of the table for the others.
// TRLC-LINKS: REQ-DSO-021
func TestUIFaceFindsEveryGlyph(t *testing.T) {
	for _, f := range UIFaces {
		for i := range f.Glyphs {
			if g := f.Glyph(f.Glyphs[i].R); g != &f.Glyphs[i] {
				t.Errorf("face %s: glyph %q is not the table's", f.Name, f.Glyphs[i].R)
			}
		}
		for _, r := range []rune{-1, 1, 0x4e00} {
			if f.Glyph(r) != nil {
				t.Errorf("face %s has a glyph for %U", f.Name, r)
			}
		}
	}
}
