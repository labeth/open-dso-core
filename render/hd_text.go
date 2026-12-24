// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	_ "embed" // the glyphs' coverage
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The touch layout's text. A text is placed by its baseline and is given the
// room it has: it is drawn as it is where it fits, a little closer together
// where it nearly does, and ends in "…" where it does not. It never leaves its
// room, and it never changes its size. A value is not cut: it is rounded
// (appendFit), so that no figure and no unit is missing.

//go:generate python3 gen_hdfont.py

// hdFace is one of the touch layout's faces. The words' are in the typeface of
// the picture; the figures are the same in all typefaces, so that a reading
// has one size and one place.
type hdFace uint8

// The faces. The names give the size of a capital or a digit, in pixels.
const (
	hdSans10  hdFace = iota // labels, units, rulers: the smallest allowed
	hdSans10B               // a channel's badge, a notice's first line
	hdSans12                // statistics, packet meaning
	hdSans12B               // the run state, a title
	hdSans14B               // a heading
	hdWords                 // how many are in the typeface

	hdNum10 = hdWords + iota - 6 // rulers, rate and memory
	hdNum12                      // statistics; V/div in Focus
	hdNum14                      // set values, a second reading
	hdNum16                      // Measure's "Now"
	hdNum18                      // a first reading; bus bytes
	hdNum21                      // a first reading in Focus
	hdFaces
)

// hdGlyph is a rune's glyph: its advance, its box from the pen on the
// baseline, and where its coverage begins in hdFontData.
type hdGlyph struct {
	r         rune
	adv, x, y int8
	w, h      int8
	off       int32
}

// hdFont is a face's glyphs.
type hdFont struct {
	cap    int // a capital's height
	glyphs []hdGlyph
	ascii  [128]uint8 // where a rune below 128 is in glyphs, from 1
}

// hdFontData is every glyph's coverage, 0 to 15 a pixel, row by row.
//
//go:embed hd_font.bin
var hdFontData string

// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401
func init() {
	for i := range hdFigureFaces {
		hdFigureFaces[i].index()
	}
	for i := range hdWordFaces {
		for k := range hdWordFaces[i] {
			hdWordFaces[i][k].index()
		}
	}
}

// index notes where the runes below 128 are.
// TRLC-LINKS: REQ-DSO-401
func (f *hdFont) index() {
	for i := range f.glyphs {
		if r := f.glyphs[i].r; r >= 0 && int(r) < len(f.ascii) {
			f.ascii[r] = uint8(i + 1) // a face has fewer than 128 runes
		}
	}
}

// glyph is r's glyph; a rune the face lacks shows as "?".
// TRLC-LINKS: REQ-DSO-401
func (f *hdFont) glyph(r rune) *hdGlyph {
	if r >= 0 && int(r) < len(f.ascii) {
		if i := f.ascii[r]; i != 0 {
			return &f.glyphs[i-1]
		}
	} else {
		for i := len(f.glyphs) - 1; i >= 0; i-- {
			if f.glyphs[i].r == r {
				return &f.glyphs[i]
			}
		}
	}
	return &f.glyphs[f.ascii['?']-1]
}

// width is how wide s is.
// TRLC-LINKS: REQ-DSO-401
func (f *hdFont) width(s string) int {
	n := 0
	for _, r := range s {
		n += int(f.glyph(r).adv)
	}
	return n
}

// hdPen draws the touch layout's texts and marks on a canvas, in one
// typeface. Every part of the layout draws with one.
type hdPen struct {
	sf    Canvas
	words *[hdWords]hdFont
	// around is the colour of the line around a text and a mark, a pixel wide:
	// the plot's, for what stands on the traces; 0: none.
	around Color
}

// hdPenOn is a pen on sf in typeface face.
// TRLC-LINKS: REQ-DSO-324, REQ-DSO-401
func hdPenOn(sf Canvas, face int) hdPen {
	if face < 0 || face >= len(hdWordFaces) {
		face = 0
	}
	return hdPen{sf: sf, words: &hdWordFaces[face]}
}

// on is p for what stands on the traces: with a line around it in colour c and
// no backing (REQ-DSO-411).
// TRLC-LINKS: REQ-DSO-411
func (p hdPen) on(c Color) hdPen {
	p.around = c
	return p
}

// font is face f.
// TRLC-LINKS: REQ-DSO-324
func (p *hdPen) font(f hdFace) *hdFont {
	if f < hdWords {
		return &p.words[f]
	}
	return &hdFigureFaces[f-hdWords]
}

// width is how wide s is in face f.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) width(f hdFace, s string) int { return p.font(f).width(s) }

// middle is the baseline on which a capital of face f stands about row y.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) middle(f hdFace, y int) int {
	c := p.font(f).cap
	return y - c/2 + c
}

// hdTextRun is a text as it was drawn, for the tests.
type hdTextRun struct {
	S      string
	Face   hdFace
	Room   image.Rectangle // what it was given
	Ink    image.Rectangle // what it covers, without the line around it
	Need   int             // its natural width
	Cut    bool            // "…" stands for its end
	OnPlot bool
	Color  Color
}

// hdTextSeen, set by tests only, sees every text drawn.
var hdTextSeen func(r hdTextRun)

// hdEllipsis stands for the end of a text that has no room.
const hdEllipsis = '…'

// closer is how many pixels a text of n runes and natural width w may be drawn
// closer together: an eighth, and never more than a pixel a rune.
// TRLC-LINKS: REQ-DSO-401
func closer(n, w int) int { return min(max(n-1, 0), w/8) }

// text draws s from column x on baseline y, in room pixels, and returns the
// column after it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (p *hdPen) text(x, y, room int, f hdFace, c Color, s string) int {
	return p.write(x, y, x, room, f, c, s)
}

// right is text ending before column x.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) right(x, y, room int, f hdFace, c Color, s string) {
	p.write(x-min(p.width(f, s), room), y, x-room, room, f, c, s)
}

// mid is text about column x, room pixels wide at the most.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) mid(x, y, room int, f hdFace, c Color, s string) {
	p.write(x-min(p.width(f, s), room)/2, y, x-room/2, room, f, c, s)
}

// write draws s from x on; its room begins at left.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (p *hdPen) write(x, y, left, room int, f hdFace, c Color, s string) int {
	ft := p.font(f)
	w, n := 0, 0
	for _, r := range s {
		w += int(ft.glyph(r).adv)
		n++
	}
	if n == 0 || room <= 0 {
		return x
	}
	have := left + room - x
	keep, over := n, max(w-have, 0) // runes to draw, pixels to save among them
	if over > closer(n, w) {
		keep, over = ft.cut(s, have), 0
	}
	if p.around != 0 {
		p.glyphs(x, y, ft, p.around, s, keep, n, over, true)
	}
	end, ink := p.glyphs(x, y, ft, c, s, keep, n, over, false)
	if hdTextSeen != nil { // a copy: s itself must not escape, or every caller's buffer is on the heap
		hdTextSeen(hdTextRun{
			S: strings.Clone(s), Face: f, Room: image.Rect(left, y-ft.cap, left+room, y+1), Ink: ink, Need: w, Cut: keep < n,
			OnPlot: p.around != 0, Color: c,
		})
	}
	return end
}

// cut is how many runes of s fit into room with "…" after them.
// TRLC-LINKS: REQ-DSO-401
func (f *hdFont) cut(s string, room int) int {
	room -= int(f.glyph(hdEllipsis).adv)
	n := 0
	for _, r := range s {
		room -= int(f.glyph(r).adv)
		if room < 0 {
			break
		}
		n++
	}
	return n
}

// glyphs draws the first keep of the n runes of s and "…" for the rest, over
// pixels closer together; line draws what is around them instead. It returns
// the column after them and the pixels they cover.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (p *hdPen) glyphs(x, y int, f *hdFont, c Color, s string, keep, n, over int, line bool) (end int, ink image.Rectangle) {
	soft := hdSoft{}
	put := func(g *hdGlyph) {
		if g.w > 0 {
			gx, gy := x+int(g.x), y+int(g.y)
			ink = ink.Union(image.Rect(gx, gy, gx+int(g.w), gy+int(g.h)))
			if line {
				hdAround(p.sf, gx, gy, g, c)
			} else {
				soft.glyph(p.sf, gx, gy, g, c, p.around)
			}
		}
		x += int(g.adv)
	}
	i, saved := 0, 0
	for _, r := range s {
		if i >= keep {
			break
		}
		put(f.glyph(r))
		i++
		if n > 1 && over > 0 && i < n {
			k := over * i / (n - 1)
			x -= k - saved
			saved = k
		}
	}
	if keep < n {
		put(f.glyph(hdEllipsis))
	}
	return x, ink
}

// hdSoft is what each coverage makes of the pixel under a word's edges. Nearly
// all of them lie on one colour: it is worked out once for the word.
type hdSoft struct {
	full, under, made uint32 // made has a bit for each coverage that is worked out; bit 0: full is
	of                [16]uint32
}

// glyph draws a glyph with its box at (x, y). Its soft edge goes over what is
// there, or over the colour around it where the plane under the picture shows.
// One hdSoft is for one colour.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (t *hdSoft) glyph(sf Canvas, x, y int, g *hdGlyph, c, around Color) {
	w, h := int(g.w), int(g.h)
	t.cover(sf, x, y, w, h, hdFontData[g.off:int(g.off)+w*h], c, around)
}

// cover draws colour c with the coverages cov, w x h of them from (x, y) on.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (t *hdSoft) cover(sf Canvas, x, y, w, h int, cov string, c, around Color) {
	if im, ok := sf.(*Image32); ok && x >= 0 && y >= 0 && x+w <= im.w && y+h <= im.h {
		if t.made&1 == 0 {
			t.full, t.made = im.native(c), 1
		}
		full := t.full
		for j := range h {
			row := im.pix[(y+j)*im.s+x:][:w]
			for i, a := range []byte(cov[j*w : (j+1)*w]) {
				switch {
				case a == 0:
				case a >= 15:
					row[i] = full
				default:
					v := row[i]
					if v != t.under {
						t.under, t.made = v, 1
					}
					if t.made>>a&1 == 0 {
						t.of[a&15], t.made = im.native(hdOver(Color(v), c, around, a)), t.made|1<<a
					}
					row[i] = t.of[a&15]
				}
			}
		}
		return
	}
	for i := range w * h {
		if a := cov[i]; a > 0 {
			sf.SetPixel(x+i%w, y+i/w, hdOver(sf.At(x+i%w, y+i/w), c, around, a))
		}
	}
}

// hdOver is colour c with coverage a over dst; where dst is the plane under
// the picture the colour around c stands in for it.
// TRLC-LINKS: REQ-DSO-411
func hdOver(dst, c, around Color, a byte) Color {
	if dst == Transparent {
		if around == 0 {
			return c
		}
		dst = around
	}
	return blend(dst, c, uint32(a))
}

// hdAround draws the pixels next to a glyph's strokes.
// TRLC-LINKS: REQ-DSO-411
func hdAround(sf Canvas, x, y int, g *hdGlyph, c Color) {
	w, h := int(g.w), int(g.h)
	cov := hdFontData[g.off : int(g.off)+w*h]
	var above, here uint64 // rows of the strokes, a pixel wider each way
	for j := range h + 2 {
		var below uint64
		if j < h {
			for i := range w {
				if cov[j*w+i] > 7 {
					below |= 7 << i
				}
			}
		}
		m := above | here | below
		for i := 0; m != 0; i, m = i+1, m>>1 {
			if m&1 != 0 {
				sf.SetPixel(x-1+i, y-1+j, c)
			}
		}
		above, here = here, below
	}
}

// ---- values ----

// hdUnitGap is between a value's figures and its unit.
const hdUnitGap = 3

// hdNoValue stands for a value that cannot be given.
const hdNoValue = "–"

// hdValueLook is how a value is written: the faces and colours of its figures
// and of its unit.
type hdValueLook struct {
	num, unit hdFace
	ink, dim  Color
}

// hdSplit parts a made value, "1.00 V", into figures and unit.
// TRLC-LINKS: REQ-DSO-403
func hdSplit(v string) (num, unit string) {
	num, unit, _ = strings.Cut(v, " ")
	return num, unit
}

// valueWidth is how wide a made value is.
// TRLC-LINKS: REQ-DSO-410
func (p *hdPen) valueWidth(l *hdValueLook, v string) int {
	num, unit := hdSplit(v)
	w := p.width(l.num, num)
	if unit != "" {
		w += hdUnitGap + p.width(l.unit, unit)
	}
	return w
}

// value draws a made value from column x on baseline y. The unit follows its
// figures at one distance and never stands apart from them. It returns the
// column after it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (p *hdPen) value(x, y, room int, l *hdValueLook, v string) int {
	num, unit := hdSplit(v)
	if unit == "" {
		return p.text(x, y, room, l.num, l.ink, num)
	}
	u := p.width(l.unit, unit)
	at := p.text(x, y, room-u-hdUnitGap, l.num, l.ink, num) + hdUnitGap
	return p.text(at, y, u, l.unit, l.dim, unit)
}

// valueRight is value ending before column x.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (p *hdPen) valueRight(x, y, room int, l *hdValueLook, v string) {
	w := min(p.valueWidth(l, v), room)
	p.value(x-w, y, w, l, v)
}

// appendFit appends v's text, with as many of its figures as it has, but
// digits at the most, and fewer where room asks for it: a small place rounds.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func (p *hdPen) appendFit(b []byte, w *touchui.View, v *touchui.Value, digits, room int, l *hdValueLook) []byte {
	at := len(b)
	for n := min(digits, max(v.Digits, 1)); ; n-- {
		b = appendHDReading(b[:at], w, v, n)
		if n <= 1 || p.valueWidth(l, bstr(b[at:])) <= room {
			return b
		}
	}
}

// hdPrefixes are the prefixes of an engineering unit, from 10^-12 on; hdOne is
// the place of none.
var hdPrefixes = [...]string{"p", "n", "µ", "m", "", "k", "M", "G"}

const hdOne = 4

// hdPlain reports whether a unit takes no prefix: a count, a ratio, a level.
// TRLC-LINKS: REQ-DSO-403
func hdPlain(unit string) bool {
	switch unit {
	case "", "%", "°", "×", "dB", "dBV", "div", "codes":
		return true
	}
	return false
}

// hdMaxDigits is how many figures a value has at the most.
const hdMaxDigits = 9

// hdMade is a number taken apart: x rounded to figures, the first of them
// worth 10^exp. zero: nothing is left of it.
type hdMade struct {
	figures [hdMaxDigits]byte
	n, exp  int
	zero    bool
}

// hdMake rounds x, which is not negative, to n figures.
// TRLC-LINKS: REQ-DSO-403
func hdMake(x float64, n int) (m hdMade) {
	m.n = min(max(n, 1), hdMaxDigits)
	var room [32]byte
	t := strconv.AppendFloat(room[:0], x, 'e', m.n-1, 64) // "1.234e+05"
	i := 0
	for k := 0; i < len(t) && t[i] != 'e'; i++ {
		if t[i] != '.' && k < m.n {
			m.figures[k] = t[i]
			k++
		}
	}
	m.zero = x == 0
	for _, c := range t[min(i+2, len(t)):] {
		m.exp = 10*m.exp + int(c-'0')
	}
	if i+1 < len(t) && t[i+1] == '-' {
		m.exp = -m.exp
	}
	return m
}

// append writes m in units of 10^unit: its whole figures, zeros for those it
// has no more, and the rest behind the point, dec places at the most.
// TRLC-LINKS: REQ-DSO-403
func (m *hdMade) append(b []byte, unit, dec int) []byte {
	whole := m.exp - unit + 1 // figures before the point
	at := func(i int) byte {
		if i >= 0 && i < m.n {
			return m.figures[i]
		}
		return '0'
	}
	if whole <= 0 {
		b = append(b, '0')
	}
	for i := range max(whole, 0) {
		b = append(b, at(i))
	}
	if dec = min(dec, m.n-whole); dec > 0 {
		b = append(b, '.')
		for i := range dec {
			b = append(b, at(whole+i))
		}
	}
	return b
}

// appendHDValue appends v as every place of the touch layout writes it, with
// digits significant figures: "5.344 V", "−382 mV", "100.0 kHz", "– Hz". The
// figures are rounded before the prefix is chosen, so that 999.96 Hz is 1.000
// kHz. Zero has no sign.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-410
func appendHDValue(b []byte, v *touchui.Value, digits int) []byte {
	x := v.V
	if v.Why != "" || math.IsNaN(x) || math.IsInf(x, 0) {
		return appendHDUnit(append(b, hdNoValue...), hdOne, v.Unit)
	}
	m := hdMake(math.Abs(x), digits)
	if hdPlain(v.Unit) {
		return appendHDPlain(b, x, &m, v.Unit)
	}
	if m.zero {
		return appendHDZero(b, m.n, hdOne, v.Unit)
	}
	if x < 0 {
		b = append(b, "−"...)
	}
	step := 3
	if strings.HasSuffix(v.Unit, "²") { // the prefix is squared with its unit
		step = 6
	}
	k := min(max(floorDiv(m.exp, step)+hdOne, 0), len(hdPrefixes)-1)
	b = m.append(b, step*(k-hdOne), hdMaxDigits)
	return appendHDUnit(b, k, v.Unit)
}

// HDValueText is v as the touch layout's picture writes it, for a page beside it.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-418
func HDValueText(v *touchui.Value) string {
	digits := v.Digits
	if digits == 0 {
		digits = 3
	}
	return string(appendHDValue(nil, v, digits))
}

// appendHDZero appends zero with digits figures and prefix k: "0.00 V".
// TRLC-LINKS: REQ-DSO-403
func appendHDZero(b []byte, digits, k int, unit string) []byte {
	b = append(b, '0')
	if digits > 1 && unit != "s" { // no delay is nothing more than "0 s"
		b = append(b, '.')
		for range digits - 1 {
			b = append(b, '0')
		}
	}
	return appendHDUnit(b, k, unit)
}

// appendHDUnit appends a unit with prefix k, a space before it.
// TRLC-LINKS: REQ-DSO-403
func appendHDUnit(b []byte, k int, unit string) []byte {
	if unit == "" {
		return b
	}
	b = append(b, ' ')
	return append(append(b, hdPrefixes[k]...), unit...)
}

// appendHDPlain is appendHDValue for a unit without prefixes: a count is
// whole, a ratio has no more decimals than figures, and one that rounds to
// zero has no sign.
// TRLC-LINKS: REQ-DSO-403
func appendHDPlain(b []byte, x float64, m *hdMade, unit string) []byte {
	dec := m.n - 1
	switch {
	case x == math.Trunc(x) && (unit == "" || unit == "×" || unit == "codes"):
		*m, dec = hdMake(math.Abs(x), hdMaxDigits), 0
	case m.exp < -dec: // less than the last place told
		m.zero = true
	}
	if n := dec + m.exp + 1; n < m.n && !m.zero { // fewer decimals than figures: round to them
		*m = hdMake(math.Abs(x), n)
	}
	if x < 0 && !m.zero {
		b = append(b, "−"...)
	}
	if m.zero {
		b = append(b, '0')
	} else {
		b = m.append(b, 0, dec)
	}
	if unit == "°" || unit == "×" { // written close to its number
		return append(b, unit...)
	}
	return appendHDUnit(b, hdOne, unit)
}

// hdLeast is the part of a channel's volts a division below which a reading
// is nothing but the converter's rest: it reads 0.
const hdLeast = 1.0 / 1000

// appendHDReading is appendHDValue for a reading of a view: volts below what
// the channel's scale can tell are 0 in the scale's own unit, "0.000 mV", and
// not some microvolts that change with every record. Dock, table and drawer
// write a reading with this.
// TRLC-LINKS: REQ-DSO-403
func appendHDReading(b []byte, w *touchui.View, v *touchui.Value, digits int) []byte {
	if ch, ok := hdChannelOf(v.ID); ok && v.Unit == "V" && v.Why == "" {
		if s := w.Channels[ch].Scale.V; math.Abs(v.V) < s*hdLeast {
			m := hdMake(s, 3)
			k := min(max(floorDiv(m.exp, 3)+hdOne, 0), len(hdPrefixes)-1)
			return appendHDZero(b, min(digits, hdMaxDigits), k, v.Unit)
		}
	}
	return appendHDValue(b, v, digits)
}

// hdChannelOf is the channel of the reading with that id, "meas.1.pkpk".
// TRLC-LINKS: REQ-DSO-403
func hdChannelOf(id string) (ch int, ok bool) {
	const p = "meas."
	if len(id) < len(p)+2 || id[:len(p)] != p || id[len(p)+1] != '.' {
		return 0, false
	}
	ch = int(id[len(p)]) - '1'
	return ch, ch >= 0 && ch < 4
}
