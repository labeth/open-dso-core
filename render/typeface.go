// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"

	"github.com/labeth/open-dso-core/design"
)

// The user picks the typeface the screen's text is in (design.Typefaces).
// The layout does not follow it: every width it reckons with, every cut and
// every column is the first typeface's (uiFace), and another one's text is
// fitted into the room that text had. So nothing moves, and no text is cut
// that was whole.

// own is the typeface shown when it is not the layout's own, else nil: the
// default's text is drawn without a second look. skin guards it.
var own *design.Typeface

// typefaceOf is n when it is a typeface, else the default.
// TRLC-LINKS: REQ-DSO-324
func typefaceOf(n int) int {
	if n < 0 || n >= len(design.Typefaces) {
		return 0
	}
	return n
}

// setTypeface puts the text in typeface n; skin is held for writing.
// TRLC-LINKS: REQ-DSO-324
func setTypeface(n int) {
	skin.face = n
	if own = nil; n > 0 {
		own = &design.Typefaces[n]
	}
}

// drawnFace is face f as it is drawn, uiFace(f) as it is measured.
// TRLC-LINKS: REQ-DSO-324
func drawnFace(f Face) *design.UIFace {
	if own != nil {
		return own.Faces[f]
	}
	return uiFace(f)
}

// ownSlack is how far a text may run past the room the layout gave it, less
// than the gap to what is beside it.
const ownSlack = 2

// ownSpace is the narrowest a space gets, one less where the letters would
// touch otherwise.
const ownSpace = 4

// fit is how one text goes into its room.
type fit struct {
	w     int // its width as drawn
	glyph int // the width of its glyphs but the spaces, at their own advance
	room  int // the room for those
	space int // how much each space gives up
}

// fitOwn fits s in face f of the typeface shown into w columns: the spaces
// give way first, then all glyphs stand a little closer. It depends on the
// text's letters only, not on its figures, which are all as wide: a reading
// stands still while it changes.
// TRLC-LINKS: REQ-DSO-324
func fitOwn(s string, f Face, w int) fit {
	ft := own.Faces[f]
	all, spaces := 0, 0
	for _, r := range s {
		if g := ft.Glyph(r); g != nil {
			all += int(g.Adv)
			if r == ' ' {
				spaces++
			}
		}
	}
	adv := int(ft.Glyph(' ').Adv)
	ft1 := fit{w: all, glyph: all - spaces*adv}
	ft1.room = ft1.glyph
	if over := all - w - ownSlack; over > 0 {
		if spaces > 0 {
			ft1.space = min((over+spaces-1)/spaces, max(0, adv-ownSpace))
		}
		if over -= spaces * ft1.space; over*8 > ft1.glyph && spaces > 0 { // an eighth: letters would touch
			ft1.space++
			over -= spaces
		}
		if over > 0 {
			ft1.room = max(0, ft1.glyph-over)
		}
		ft1.w = spaces*(adv-ft1.space) + ft1.room
	}
	return ft1
}

// uiGlyphSeen, set by tests only, sees where drawOwn puts each glyph of the
// text uiTextSeen saw last.
var uiGlyphSeen func(x, y int, g *design.UIGlyph)

// drawOwn draws s in the typeface shown, fitted as t says, from x.
// TRLC-LINKS: REQ-DSO-324
func drawOwn(sf Canvas, x, y int, s string, c Color, f Face, t fit) {
	ft := own.Faces[f]
	unit := len(s)
	if own.LightUnits && f == fMonoB {
		unit = unitStart(s)
	}
	at := 0 // over the glyphs but the spaces
	for i, r := range s {
		g := ft.Glyph(r)
		if g == nil {
			continue
		}
		if r == ' ' {
			x += int(g.Adv) - t.space
			continue
		}
		gx := x + at
		if t.room < t.glyph {
			gx = x + at*t.room/t.glyph
		}
		at += int(g.Adv)
		if i > unit {
			g = own.Faces[fMono].Glyph(r)
		}
		if uiGlyphSeen != nil {
			uiGlyphSeen(gx+int(g.X), y+int(g.Y), g)
		}
		if g.W > 0 {
			drawUIGlyph(sf, gx+int(g.X), y+int(g.Y), g, c)
		}
	}
}

// unitStart is where the unit of a reading such as "1.50 V" starts, len(s)
// for any other text.
// TRLC-LINKS: REQ-DSO-324
func unitStart(s string) int {
	i := strings.LastIndexByte(s, ' ')
	if i < 1 || s[i-1] < '0' || s[i-1] > '9' {
		return len(s)
	}
	switch strings.TrimLeft(s[i+1:], "nmkMGµ") {
	case "V", "s", "Hz", "S/s", "s/div", "V/div", "%", "bytes":
		return i
	}
	return len(s)
}

// UILabel draws a label or a title, s, as UIText does; a typeface with
// capital labels writes it in capitals. It returns the layout's x after s.
// TRLC-LINKS: REQ-DSO-324
func UILabel(sf Canvas, x, y int, s string, c Color, f Face) int {
	if own == nil || !own.Caps {
		return UIText(sf, x, y, s, c, f)
	}
	if uiTextSeen != nil {
		uiTextSeen(sf, x, y, s, c, f)
	}
	w := UIWidth(s, f)
	t := capitals(s)
	drawOwn(sf, x, y, t, c, f, fitOwn(t, f, w+labelRoom))
	return x + w
}

// labelRoom is what a label in capitals may take of the room after it: a
// value or a caption never starts nearer.
const labelRoom = 6

// capitals is s as a typeface with capital labels writes it. A letter after
// a figure or beside "µ" is a unit and stays as it is.
// TRLC-LINKS: REQ-DSO-324
func capitals(s string) string {
	if own == nil || !own.Caps || strings.ContainsAny(s, "µΔσ") {
		return s
	}
	return strings.ToUpper(s)
}
