// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"sync"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/hal"
)

// Most of the frame's bars, columns and tables look from one picture to the
// next as they did, and are mostly text, the dearest pixels there are. A strip
// is such a rectangle, kept by the page it is drawn on: its drawing goes onto
// a tape, which notes every fill and glyph with its place and colour instead
// of drawing it, and when the tape is the last picture's to the letter the
// pixels kept from it are copied in.
//
// Nothing can be missed that way: what is compared is not what somebody
// thought the strip depends on, but all that is drawn of it, resolved to
// colours and glyphs, by value and without a hash. The skin, the typeface, a
// clock's text or a setting that does not exist yet is in it when it changes a
// pixel. What a tape cannot stand for (a pixel read that no fill on it gave)
// makes the strip be drawn on the page as if there were none, and pixels are
// kept only of a strip whose tape stays inside it and leaves no part bare.

// stripKind is one of the strips a page keeps.
type stripKind uint8

const (
	stHead  stripKind = iota
	stFoot            // the channels' scales, the knobs' jobs
	stRail            // the workspace keys, or the choices in their place
	stPane            // a workspace's table
	stLeft            // the plot's margins, with the zero badges and the volts
	stRight           //
	stSheet           // a settings sheet or a review, but for its preview
	stripKinds
)

// tapeOp is one thing drawn: glyph g with its top left at (x, y), or without
// one a w×h rectangle; in colour c.
type tapeOp struct {
	g          *design.UIGlyph
	x, y, w, h int16
	c          Color
}

// box is the op's rectangle.
// TRLC-LINKS: REQ-DSO-021
func (o *tapeOp) box() (x0, y0, x1, y1 int) {
	return int(o.x), int(o.y), int(o.x) + int(o.w), int(o.y) + int(o.h)
}

// tape is a canvas that notes what is drawn on it.
type tape struct {
	page *Image565
	r    image.Rectangle // the strip on the page
	ops  []tapeOp        // of the last picture as far as same, else of this one
	n    int             // this picture's ops so far
	same bool            // they are the last picture's so far
	bad  bool            // something was drawn no op stands for
	kept bool            // pix holds what ops draw
	pix  []uint16        // the strip's pixels, r.Dx() a row
	rest int             // pictures to draw without the tape, after a bad one
	hole image.Rectangle // left to be drawn on the page after the strip (leave)
}

// stripRest is how many pictures a strip whose tape was bad is drawn without:
// it would be drawn twice each time.
const stripRest = 100

// stripMost bounds a tape: a strip with more on it is not text, and is drawn.
const stripMost = 2048

// openStrip is the canvas strip k of the frame, rectangle r of sf, is drawn
// on: its tape, which the caller closes; or nil, and it is drawn on sf. It is
// nil on a page drawn for the first time (a screen grab), on any other canvas,
// and for a while after a bad tape.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func openStrip(sf Canvas, k stripKind, r image.Rectangle) *tape {
	m, ok := sf.(*Image565)
	if !ok || m.strips == nil || r.Empty() || !r.In(image.Rect(0, 0, m.w, m.h)) {
		return nil
	}
	t := &m.strips[k]
	if t.rest > 0 {
		t.rest--
		return nil
	}
	if t.r != r {
		t.kept, t.ops = false, t.ops[:0]
	}
	t.page, t.r, t.n, t.same, t.bad, t.hole = m, r, 0, true, false, image.Rectangle{}
	return t
}

// drawStrip draws strip k of the frame with draw, which draws the strip alone
// and may be called twice. The tape is nil when it was drawn on sf.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-168
func drawStrip(sf Canvas, k stripKind, r image.Rectangle, draw func(Canvas)) *tape {
	t := openStrip(sf, k, r)
	if t != nil {
		if draw(t); t.close() {
			return t
		}
	}
	draw(sf)
	return nil
}

// keepStrips makes sf, when it is a page that was drawn on before, keep its
// strips from now on.
// TRLC-LINKS: REQ-DSO-021
func keepStrips(sf Canvas) {
	m, ok := sf.(*Image565)
	switch {
	case !ok || m.strips != nil:
	case !m.drawn:
		m.drawn = true
	default:
		m.strips = new([stripKinds]tape)
	}
}

// add notes o.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) add(o tapeOp) {
	if t.same {
		if t.n < len(t.ops) && t.ops[t.n] == o {
			t.n++
			return
		}
		t.same, t.kept, t.ops = false, false, t.ops[:t.n]
	}
	if len(t.ops) >= stripMost {
		t.bad = true
		return
	}
	t.ops = append(t.ops, o)
	t.n++
}

// close puts the strip on the page; false: it could not, and nothing was
// drawn. A strip that changed is drawn on the page alone, and its pixels are
// kept once a second picture has the same: one that changes with every record
// costs no copy.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) close() bool {
	if t.n < len(t.ops) { // the last picture's went on
		t.same, t.kept, t.ops = false, false, t.ops[:t.n]
	}
	if t.bad {
		t.kept, t.ops, t.rest = false, t.ops[:0], stripRest
		return false
	}
	if !t.kept && (!t.same || !t.keep()) {
		t.play()
		return true
	}
	w, m := t.r.Dx(), t.page
	for y, o := 0, t.r.Min.Y*m.s+t.r.Min.X; y < len(t.pix); y, o = y+w, o+m.s {
		copy(m.pix[o:o+w], t.pix[y:y+w])
	}
	return true
}

// play draws the ops on the page.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) play() {
	for i := range t.ops {
		if o := &t.ops[i]; o.g != nil {
			drawUIGlyph(t.page, int(o.x), int(o.y), o.g, o.c)
		} else {
			x0, y0, x1, y1 := o.box()
			fillPx16(t.page.pix, t.page.s, t.page.w, t.page.h, x0, y0, x1, y1, pack565(o.c))
		}
	}
}

// keep draws the ops on pixels of the strip's own; false when the page's are
// not what they draw alone.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) keep() bool {
	if !t.covers() {
		return false
	}
	w, h := t.r.Dx(), t.r.Dy()
	if cap(t.pix) < w*h {
		t.pix = make([]uint16, w*h)
	}
	t.pix = t.pix[:w*h]
	for i := range t.ops {
		o := &t.ops[i]
		x0, y0, x1, y1 := o.box()
		x0, y0, x1, y1 = x0-t.r.Min.X, y0-t.r.Min.Y, x1-t.r.Min.X, y1-t.r.Min.Y
		if o.g != nil {
			glyph565(t.pix, w, y0*w+x0, x1-x0, y1-y0, o.g.Coverage(), o.c)
		} else {
			fillPx16(t.pix, w, w, h, x0, y0, x1, y1, pack565(o.c))
		}
	}
	t.kept = true
	return true
}

// covers reports that the ops lie inside the strip and that its fills leave no
// part of it bare: bands of its whole width, each touching those before it.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) covers() bool {
	top, bottom := 0, 0
	for i := range t.ops {
		o := &t.ops[i]
		x0, y0, x1, y1 := o.box()
		if x0 < t.r.Min.X || x1 > t.r.Max.X || y0 < t.r.Min.Y || y1 > t.r.Max.Y {
			return false
		}
		switch {
		case o.g != nil || x0 > t.r.Min.X || x1 < t.r.Max.X:
		case top == bottom:
			top, bottom = y0, y1
		case y0 <= bottom && y1 >= top:
			top, bottom = min(top, y0), max(bottom, y1)
		}
	}
	return top == t.r.Min.Y && bottom == t.r.Max.Y
}

// fill notes a rectangle, as much of it as the page has.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) fill(x0, y0, x1, y1 int, c Color) {
	x0, x1 = max(x0, 0), min(x1, t.page.w)
	y0, y1 = max(y0, 0), min(y1, t.page.h)
	if x0 < x1 && y0 < y1 {
		t.add(tapeOp{x: int16(x0), y: int16(y0), w: int16(x1 - x0), h: int16(y1 - y0), c: c}) //nolint:gosec // on the page
	}
}

// glyph notes a glyph.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) glyph(x, y int, g *design.UIGlyph, c Color) {
	if x != int(int16(x)) || y != int(int16(y)) { //nolint:gosec // that is what is asked
		return // farther off than any page is wide
	}
	t.add(tapeOp{g: g, x: int16(x), y: int16(y), w: int16(g.W), h: int16(g.H), c: c}) //nolint:gosec // checked above
}

// Format is the page's.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) Format() hal.PixelFormat { return hal.RGB565 }

// Metrics is the page's screen.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) Metrics() *Metrics { return t.page.m }

// SetPixel notes one pixel.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) SetPixel(x, y int, c Color) { t.fill(x, y, x+1, y+1, c) }

// Fill notes the whole page, which no strip is.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) Fill(c Color) { t.fill(0, 0, t.page.w, t.page.h, c) }

// At is the colour the ops so far leave at (x, y), where that is a fill's. A
// glyph's, or what was under the strip, the tape does not know.
// TRLC-LINKS: REQ-DSO-021
func (t *tape) At(x, y int) Color {
	for i := t.n - 1; i >= 0 && !t.bad; i-- {
		o := &t.ops[i]
		if x0, y0, x1, y1 := o.box(); x < x0 || x >= x1 || y < y0 || y >= y1 {
			continue
		}
		if o.g != nil {
			break
		}
		return c565(pack565(o.c))
	}
	t.bad = true
	return Transparent
}

// leave reports that sf is a tape, and has it leave rectangle r, which changes
// with every record: the caller of drawStrip draws it.
// TRLC-LINKS: REQ-DSO-021
func leave(sf Canvas, r image.Rectangle) bool {
	t, ok := sf.(*tape)
	if ok {
		t.hole = r
	}
	return ok
}

// textRun takes the glyphs of one text, placed as they are drawn.
type textRun struct {
	tape
	page Image565
}

// textRuns keeps the runs: a canvas is on the heap.
var textRuns = sync.Pool{New: func() any {
	r := &textRun{}
	r.tape.page = &r.page
	return r
}}

// takeRun is an empty run; the caller gives it back to textRuns.
// TRLC-LINKS: REQ-DSO-021
func takeRun() *textRun {
	r, ok := textRuns.Get().(*textRun)
	if !ok {
		return nil
	}
	r.ops, r.n, r.same, r.bad = r.ops[:0], 0, false, false
	return r
}
