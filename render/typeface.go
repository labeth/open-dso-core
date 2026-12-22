// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"strings"
	"unicode"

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

// ownWord is that for a word of three letters or less, too few to stand
// closer ("it)").
const ownWord = 5

// ownSpace is the narrowest a space gets, one less where the letters would
// touch otherwise; ownDot one beside a "·", which parts the words by itself.
const (
	ownSpace = 5
	ownDot   = 2
)

// fit is how one text goes into its room.
type fit struct {
	w      int  // its width as drawn
	glyph  int  // the width of the glyphs that may stand closer, at their own advance
	room   int  // the room for those
	space  int  // how much each space gives up
	dot    int  // and each space beside a "·"
	caps   bool // in capitals
	unseen bool // no text of its own: the tests are not told
}

// ownGlyph is r's glyph in ft, as a capital with caps.
// TRLC-LINKS: REQ-DSO-324
func ownGlyph(ft *design.UIFace, r rune, caps bool) *design.UIGlyph {
	if caps {
		r = unicode.ToUpper(r)
	}
	return ft.Glyph(r)
}

// besideDot reports that the space at s[i] is beside a "·"; last is the rune
// before it.
// TRLC-LINKS: REQ-DSO-324
func besideDot(s string, i int, last rune) bool {
	return last == '·' || strings.HasPrefix(s[i+1:], "·")
}

// atPoint reports that the glyph at s[i] keeps its distance to the next: it
// is a figure's decimal point or the digit before it. Closer, the digits
// would cover the point and 2.5 read as 25.
// TRLC-LINKS: REQ-DSO-324
func atPoint(s string, i int) bool {
	digit := func(i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	if s[i] != '.' {
		i++
	}
	return i < len(s) && s[i] == '.' && digit(i-1) && digit(i+1)
}

// fitOwn fits s, in capitals with caps, in face f of the typeface shown into
// w columns: the spaces beside a "·" give way first, then the other spaces,
// then all glyphs stand a little closer. It depends on the text's letters
// only, not on its figures, which are all as wide: a reading stands still
// while it changes.
// TRLC-LINKS: REQ-DSO-324
func fitOwn(s string, f Face, w int, caps bool) fit {
	ft := own.Faces[f]
	all, spaces, dots, fixed := 0, 0, 0, 0
	last := rune(0)
	for i, r := range s {
		if g := ownGlyph(ft, r, caps); g != nil {
			all += int(g.Adv)
			switch {
			case atPoint(s, i):
				fixed += int(g.Adv)
			case r != ' ':
			case besideDot(s, i, last):
				dots++
			default:
				spaces++
			}
		}
		last = r
	}
	adv := int(ft.Glyph(' ').Adv)
	t := fit{w: all, glyph: all - (spaces+dots)*adv - fixed, caps: caps}
	t.room = t.glyph
	over := all - w - ownSlack
	if len(s) <= 3 && spaces+dots == 0 {
		over = all - w - ownWord
	}
	if over <= 0 {
		return t
	}
	give := func(n, least int) int { // what each of n spaces gives up
		if n == 0 || over <= 0 {
			return 0
		}
		g := min((over+n-1)/n, max(0, adv-least))
		over -= n * g
		return g
	}
	t.dot = give(dots, ownDot)
	t.space = give(spaces, ownSpace)
	if over*8 > t.glyph && spaces > 0 { // an eighth: letters would touch
		t.space++
		over -= spaces
	}
	if over > 0 {
		t.room = max(0, t.glyph-over)
	}
	t.w = (spaces+dots)*adv - spaces*t.space - dots*t.dot + fixed + t.room
	return t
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
	at := 0 // over the glyphs that may stand closer
	last := rune(0)
	for i, r := range s {
		g, before := ownGlyph(ft, r, t.caps), last
		last = r
		if g == nil {
			continue
		}
		if r == ' ' {
			x += int(g.Adv) - t.space
			if besideDot(s, i, before) {
				x += t.space - t.dot
			}
			continue
		}
		gx := x + at
		if t.room < t.glyph {
			gx = x + at*t.room/t.glyph
		}
		if atPoint(s, i) {
			x += int(g.Adv)
		} else {
			at += int(g.Adv)
		}
		if i > unit {
			g = own.Faces[fMono].Glyph(r)
		}
		if uiGlyphSeen != nil && !t.unseen {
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
	if !capitals(s) {
		return UIText(sf, x, y, s, c, f)
	}
	if uiTextSeen != nil {
		uiTextSeen(sf, x, y, strings.Clone(s), c, f) // a copy, as in UIText
	}
	w := UIWidth(s, f)
	drawOwn(sf, x, y, s, c, f, fitOwn(s, f, w+labelRoom, true))
	return x + w
}

// labelRoom is what a label in capitals may take of the room after it: a
// value or a caption never starts nearer.
const labelRoom = 6

// capitals reports that the typeface shown writes the label s in capitals.
// One with a Greek letter keeps its case: "µ" is a unit's, "Δ" and "σ" name
// a figure.
// TRLC-LINKS: REQ-DSO-324
func capitals(s string) bool {
	return own != nil && own.Caps && !strings.ContainsAny(s, "µΔσ")
}
