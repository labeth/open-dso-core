// ENGMODEL-OWNER-UNIT: FU-DSO-DESIGN

package design

import (
	"os"
	"strings"
	"testing"
)

// Every glyph of every face is found by its rune, and a rune no face has is
// not: the lookup skips the ASCII part of the table for the others.
// TRLC-LINKS: REQ-DSO-021
func TestUIFaceFindsEveryGlyph(t *testing.T) {
	for _, f := range allFaces() {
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

// allFaces are the faces of every typeface.
// TRLC-LINKS: REQ-DSO-324
func allFaces() (fs []*UIFace) {
	for i := range Typefaces {
		fs = append(fs, Typefaces[i].Faces[:]...)
	}
	return fs
}

// A typeface can stand in for the first: every face has its text cell and
// its runes, digits all as wide, and no two of the characters a reading is
// made of look alike.
// TRLC-LINKS: REQ-DSO-324
func TestTypefacesAreInterchangeable(t *testing.T) {
	seen := map[string]bool{}
	for i := range Typefaces {
		tf := &Typefaces[i]
		if seen[tf.Name] || TypefaceIndex(tf.Name) != i || tf.Label == "" {
			t.Errorf("typeface %d is %q", i, tf.Name)
		}
		seen[tf.Name] = true
		for n, f := range tf.Faces {
			std := UIFaces[n]
			if f.Name != std.Name || f.Ascent != std.Ascent || f.Descent != std.Descent {
				t.Errorf("%s %s: %+v, want the cell of %+v", tf.Name, f.Name, [2]int{f.Ascent, f.Descent}, [2]int{std.Ascent, std.Descent})
			}
			for k := range std.Glyphs {
				if r := std.Glyphs[k].R; f.Glyph(r) == nil {
					t.Errorf("%s %s has no %q", tf.Name, f.Name, r)
				}
			}
			for r := '1'; r <= '9'; r++ {
				if a, b := f.Glyph(r).Adv, f.Glyph('0').Adv; a != b {
					t.Errorf("%s %s: %q is %d wide, 0 is %d", tf.Name, f.Name, r, a, b)
				}
			}
			for _, g := range f.Glyphs {
				if int(g.Y) < 0 || int(g.Y)+int(g.H) > f.Height() {
					t.Errorf("%s %s: %q leaves the text cell: rows %d to %d of %d", tf.Name, f.Name, g.R, g.Y, int(g.Y)+int(g.H), f.Height())
				}
			}
			if Face(n) == Sans30B { // a note's name and octave only
				continue
			}
			for _, set := range []string{"0123456789", "0OD8B", "1lI|7", "5S6G", "2Z"} {
				for a, r := range set {
					for _, q := range set[:a] {
						// how much of the two glyphs' ink is not shared, laid over each other
						if d := unlike(f.Glyph(r), f.Glyph(q)); d < 0.12 {
							t.Errorf("%s %s: %q and %q differ in %.0f %% of their ink", tf.Name, f.Name, q, r, 100*d)
						}
					}
				}
			}
		}
	}
	for i, name := range SchemeTypefaces {
		if len(SchemeTypefaces) != len(Schemes) || !seen[name] {
			t.Errorf("%s suggests the typeface %q", Schemes[i], name)
		}
	}
	if TypefaceIndex("no such typeface") != 0 {
		t.Error("an unknown typeface is not the default")
	}
}

// unlike is the ink a and b do not share, 0 to 1, laid over each other at
// their left edges.
// TRLC-LINKS: REQ-DSO-324
func unlike(a, b *UIGlyph) float64 {
	at := func(g *UIGlyph, x, y int) int {
		if y -= int(g.Y); x < 0 || y < 0 || x >= int(g.W) || y >= int(g.H) {
			return 0
		}
		return int(g.Coverage()[y*int(g.W)+x])
	}
	diff, all := 0, 0
	for y := range 32 {
		for x := range 16 {
			p, q := at(a, x, y), at(b, x, y)
			diff += max(p-q, q-p)
			all += max(p, q)
		}
	}
	return float64(diff) / float64(max(1, all))
}

// The licences of the fonts whose glyphs are embedded are named with them.
// TRLC-LINKS: REQ-DSO-324
func TestFontLicencesAreNamed(t *testing.T) {
	src, err := os.ReadFile("uifont_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(src), "package design")
	for _, w := range []string{"Noto Sans", "Noto Sans Mono", "Noto Serif", "Comfortaa", "Liberation Mono", "Hack", "SIL Open Font License 1.1", "Bitstream"} {
		if !strings.Contains(head, w) {
			t.Errorf("uifont_gen.go does not name %q", w)
		}
	}
}
