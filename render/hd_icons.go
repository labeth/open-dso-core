// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"strings"
)

// The touch layout's pictures and marks. A line is two pixels wide. Each mark
// has one shape with one meaning: a cut corner is what is chosen, a box with
// an angled end is what a finger can drag, a knob with a notch is a value that
// a knob turns now.

// hdIconW and hdIconH are an icon's box.
const (
	hdIconW = 22
	hdIconH = 16
)

// hdIcons are line drawings in that box: lines of x, y pairs. The trigger
// types have the names that touchui.Trigger.Icon gives them.
var hdIcons = map[string][][]int8{
	"scope":     {{0, 8, 2, 4, 5, 1, 8, 4, 11, 8, 14, 12, 17, 14, 18, 12, 20, 8}},
	"bus":       {{0, 2, 6, 2, 6, 13, 0, 13, 0, 2}, {10, 2, 20, 2, 20, 13, 10, 13, 10, 2}},
	"fft":       {{1, 14, 1, 1}, {6, 14, 6, 6}, {11, 14, 11, 9}, {16, 14, 16, 4}, {20, 14, 20, 11}},
	"measure":   {{0, 1, 0, 14}, {20, 1, 20, 14}, {4, 7, 16, 7}, {7, 4, 4, 7, 7, 10}, {13, 4, 16, 7, 13, 10}},
	"mask":      {{0, 4, 6, 4, 9, 0, 13, 0, 16, 4, 20, 4}, {0, 14, 6, 14, 9, 10, 13, 10, 16, 14, 20, 14}},
	"zoom":      {{8, 0, 11, 1, 13, 3, 14, 6, 13, 9, 11, 11, 8, 12, 5, 11, 3, 9, 2, 6, 3, 3, 5, 1, 8, 0}, {12, 10, 17, 14}},
	"cursors":   {{5, 0, 5, 14}, {16, 0, 16, 14}, {8, 7, 13, 7}},
	"display":   {{1, 0, 20, 0, 20, 11, 1, 11, 1, 0}, {6, 14, 15, 14}},
	"focus":     {{1, 4, 1, 0, 6, 0}, {15, 0, 20, 0, 20, 4}, {20, 10, 20, 14, 15, 14}, {6, 14, 1, 14, 1, 10}},
	"math":      {{1, 7, 8, 7}, {4, 3, 4, 11}, {13, 3, 20, 11}, {20, 3, 13, 11}},
	"reference": {{0, 5, 5, 5, 8, 0, 13, 0, 16, 5, 20, 5}, {0, 13, 3, 13}, {7, 13, 10, 13}, {14, 13, 17, 13}},
	"xy":        {{2, 0, 2, 13, 20, 13}, {7, 9, 9, 4, 14, 2, 17, 5, 14, 9, 7, 9}},
	"auto":      {{0, 14, 8, 6}, {12, 0, 12, 6}, {9, 3, 15, 3}, {18, 7, 18, 11}, {16, 9, 20, 9}},
	"picture":   {{1, 3, 6, 3, 8, 0, 13, 0, 15, 3, 20, 3, 20, 14, 1, 14, 1, 3}, {8, 8, 10, 6, 12, 8, 10, 10, 8, 8}},
	"setups":    {{1, 3, 8, 3, 10, 5, 20, 5, 20, 14, 1, 14, 1, 3}},
	"lock":      {{4, 6, 17, 6, 17, 14, 4, 14, 4, 6}, {7, 6, 7, 2, 9, 0, 12, 0, 14, 2, 14, 6}},
	"tools":     {{0, 3, 12, 3}, {16, 0, 16, 6}, {19, 3, 20, 3}, {0, 11, 4, 11}, {8, 8, 8, 14}, {12, 11, 20, 11}},
	"system":    {{4, 3, 17, 3, 17, 12, 4, 12, 4, 3}, {7, 0, 7, 2}, {13, 0, 13, 2}, {7, 13, 7, 14}, {13, 13, 13, 14}, {0, 5, 3, 5}, {0, 10, 3, 10}, {19, 5, 20, 5}, {19, 10, 20, 10}},
	"undo":      {{5, 0, 1, 4, 5, 8}, {1, 4, 12, 4, 15, 5, 17, 7, 18, 9, 17, 11, 15, 13, 12, 14, 6, 14}},
	"redo":      {{15, 0, 19, 4, 15, 8}, {19, 4, 8, 4, 5, 5, 3, 7, 2, 9, 3, 11, 5, 13, 8, 14, 14, 14}},
	"leave":     {{0, 5, 6, 5, 6, 0}, {14, 0, 14, 5, 20, 5}, {20, 9, 14, 9, 14, 14}, {6, 14, 6, 9, 0, 9}},
	"delete":    {{6, 1, 20, 1, 20, 13, 6, 13, 0, 7, 6, 1}, {10, 4, 15, 9}, {15, 4, 10, 9}},
	"close":     {{3, 0, 17, 14}, {17, 0, 3, 14}},
	"back":      {{9, 0, 2, 7, 9, 14}, {2, 7, 19, 7}},

	"edge":       {{0, 13, 4, 13, 4, 1, 10, 1}, {10, 1, 14, 1, 14, 13, 20, 13}},
	"edge.rise":  {{3, 14, 10, 14, 10, 2, 17, 2}},
	"edge.fall":  {{3, 2, 10, 2, 10, 14, 17, 14}},
	"edge.both":  {{3, 14, 10, 14, 10, 2, 17, 2}, {3, 2, 10, 2, 10, 14, 17, 14}},
	"pulse":      {{0, 13, 6, 13, 6, 1, 14, 1, 14, 13, 20, 13}, {8, 9, 12, 9}},
	"slope":      {{0, 13, 5, 13, 14, 1, 20, 1}},
	"interval":   {{0, 13, 3, 13, 3, 1, 7, 1, 7, 13, 15, 13, 15, 1, 20, 1}, {6, 6, 12, 6}},
	"dropout":    {{0, 13, 4, 13, 4, 1, 20, 1}, {8, 9, 18, 9}, {15, 6, 18, 9, 15, 12}},
	"runt":       {{0, 13, 3, 13, 3, 1, 7, 1, 7, 13, 11, 13, 11, 7, 15, 7, 15, 13, 20, 13}},
	"window":     {{0, 3, 20, 3}, {0, 11, 20, 11}, {2, 14, 8, 7, 12, 7, 18, 0}},
	"pattern":    {{0, 5, 5, 5, 5, 0, 12, 0, 12, 5, 20, 5}, {0, 9, 8, 9, 8, 14, 15, 14, 15, 9, 20, 9}},
	"qualified":  {{0, 5, 5, 5, 5, 0, 20, 0}, {0, 14, 11, 14, 11, 9, 20, 9}},
	"nth_edge":   {{0, 13, 3, 13, 3, 1, 6, 1, 6, 13, 9, 13, 9, 1, 12, 1, 12, 13, 15, 13, 15, 1, 20, 1}},
	"delay":      {{0, 13, 3, 13, 3, 3, 7, 3}, {13, 13, 16, 13, 16, 3, 20, 3}, {6, 9, 12, 9}, {10, 7, 12, 9, 10, 11}},
	"setup_hold": {{0, 5, 10, 5, 10, 0, 20, 0}, {0, 14, 4, 9, 16, 9, 20, 14}, {0, 9, 4, 14, 16, 14, 20, 9}},
	"video":      {{0, 4, 3, 4, 3, 13, 6, 13, 6, 4, 8, 4, 10, 1, 12, 7, 14, 2, 16, 6, 18, 4, 20, 4}},
}

// hdMark is a mark or an icon as it was drawn, for the tests.
type hdMark struct {
	Kind string
	R    image.Rectangle
}

// hdMarkSeen, set by tests only, sees every icon and mark drawn.
var hdMarkSeen func(m hdMark)

// hdSeen tells the tests' hook of a mark.
// TRLC-LINKS: REQ-DSO-401
func hdSeen(kind string, x, y, w, h int) {
	if hdMarkSeen != nil {
		hdMarkSeen(hdMark{strings.Clone(kind), image.Rect(x, y, x+w, y+h)})
	}
}

// icon draws a picture of hdIcons with its box at (x, y). A name with a side,
// ".rise" or ".fall", that has no drawing of its own is the type's, turned
// upside down for the falling one. It reports whether there is such an icon.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (p *hdPen) icon(name string, x, y int, c Color) bool {
	icons := hdMasks().icons
	of, ok := icons[name]
	turned := 0
	if !ok {
		base, side, _ := strings.Cut(name, ".")
		if of, ok = icons[base]; !ok {
			return false
		}
		if side == hdFall {
			turned = 1
		}
	}
	if hdMarkSeen != nil {
		hdSeen("icon."+name, x, y, hdIconW, hdIconH)
	}
	p.mark(x, y, &of[turned], c)
	return true
}

// stroke is a line two pixels wide, from (x0, y0) to (x1, y1); it covers a
// pixel right of and below them.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) stroke(x0, y0, x1, y1 int, c Color) {
	if x0 == x1 || y0 == y1 {
		fillRect(p.sf, min(x0, x1), min(y0, y1), max(x0, x1)-min(x0, x1)+2, max(y0, y1)-min(y0, y1)+2, c)
		return
	}
	n := max(x1-x0, x0-x1, y1-y0, y0-y1)
	for i := range n + 1 {
		fillRect(p.sf, x0+floorDiv(2*(x1-x0)*i+n, 2*n), y0+floorDiv(2*(y1-y0)*i+n, 2*n), 2, 2, c)
	}
}

// hdDir is where a mark points.
type hdDir uint8

// The directions.
const (
	hdUp hdDir = iota
	hdRight
	hdDown
	hdLeft
)

// triangle is a filled triangle about (x, y), r pixels to each side.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) triangle(x, y, r int, d hdDir, c Color) {
	for i := -r; i <= r; i++ {
		n := r - max(i, -i)
		switch d {
		case hdRight:
			hline(p.sf, x-r/2, x-r/2+n, y+i, c)
			p.soften(x-r/2+n+1, y+i, c)
		case hdLeft:
			hline(p.sf, x+r/2-n, x+r/2, y+i, c)
			p.soften(x+r/2-n-1, y+i, c)
		case hdUp:
			vline(p.sf, x+i, y+r/2-n, y+r/2, c)
			p.soften(x+i, y+r/2-n-1, c)
		case hdDown:
			vline(p.sf, x+i, y-r/2, y-r/2+n, c)
			p.soften(x+i, y-r/2+n+1, c)
		case hdNoWay:
		}
	}
}

// soften colours the pixel beside a slope by half: it is half covered.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) soften(x, y int, c Color) {
	if under := p.sf.At(x, y); under != Transparent {
		p.sf.SetPixel(x, y, blend(under, c, 6))
	}
}

// chevron is an arrow without a shaft about (x, y): a page or a list opens
// there.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) chevron(x, y, r int, d hdDir, c Color) {
	p.mark(x, y, &hdMasks().chevrons[min(r, hdChevrons-1)][d&3], c)
}

// cutBox is a filled box with its upper right corner cut by k pixels: what is
// chosen, and nothing else.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) cutBox(x, y, w, h, k int, c Color) {
	for i := range min(k, h) {
		hline(p.sf, x, x+w-1-(k-i), y+i, c)
		p.soften(x+w-(k-i), y+i, c)
	}
	if h > k {
		fillRect(p.sf, x, y+k, w, h-k, c)
	}
}

// hdChipW is a chip's width and height.
const hdChipW = 20

// chip is a badge: a channel's number, T, R1, on its colour. It says what a
// thing is and never its state. It returns the column after it.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) chip(x, y int, s string, fill, ink Color) int {
	w := max(hdChipW, p.width(hdSans10B, s)+8)
	hdSeen("chip", x, y-hdChipW/2, w, hdChipW)
	fillRect(p.sf, x, y-hdChipW/2, w, hdChipW, fill)
	p.mid(x+w/2, p.middle(hdSans10B, y), w-4, hdSans10B, ink, s)
	return x + w
}

// gripBars are the three short bars of what a finger can drag about (x, y),
// lying for what goes up and down.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (p *hdPen) gripBars(x, y int, upDown bool, c Color) {
	for i := -1; i <= 1; i++ {
		if upDown {
			hline(p.sf, x-4, x+4, y+3*i, c)
		} else {
			vline(p.sf, x+3*i, y-4, y+4, c)
		}
	}
}

// tag is the shape of everything a finger can drag: a box l long and w wide
// whose one end is angled to the thing it moves, its tip at (x, y).
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-411
func (p *hdPen) tag(x, y int, d hdDir, l, w int, c Color) {
	r := hdTagBox(x, y, d, l, w)
	hdSeen("tag", r.Min.X, r.Min.Y, r.Dx(), r.Dy())
	if p.around != 0 {
		p.tagShape(x, y, d, l, w, 1, p.around)
	}
	p.tagShape(x, y, d, l, w, 0, c)
}

// hdTagBox is the box of a tag.
// TRLC-LINKS: REQ-DSO-401
func hdTagBox(x, y int, d hdDir, l, w int) image.Rectangle {
	switch d {
	case hdRight:
		return image.Rect(x-l+1, y-w/2, x+1, y+w/2+1)
	case hdLeft:
		return image.Rect(x, y-w/2, x+l, y+w/2+1)
	case hdDown:
		return image.Rect(x-w/2, y-l+1, x+w/2+1, y+1)
	case hdUp, hdNoWay:
	}
	return image.Rect(x-w/2, y, x+w/2+1, y+l)
}

// tagShape is a tag's fill, out pixels larger all around.
// TRLC-LINKS: REQ-DSO-401
func (p *hdPen) tagShape(x, y int, d hdDir, l, w, out int, c Color) {
	const angled = 7 // how long the angled end is
	for i := -w/2 - out; i <= w/2+out; i++ {
		k := max(0, max(i, -i)-w/2+angled) - out
		switch d {
		case hdRight:
			hline(p.sf, x-l+1-out, x-k, y+i, c)
		case hdLeft:
			hline(p.sf, x+k, x+l-1+out, y+i, c)
		case hdUp:
			vline(p.sf, x+i, y+k, y+l-1+out, c)
		case hdDown:
			vline(p.sf, x+i, y-l+1-out, y-k, c)
		case hdNoWay:
		}
	}
}

// hdTurn is what a knob's mark says of the way the picture goes.
type hdTurn uint8

// The marks of the three kinds of knob (touchui.Knob, less one).
const (
	hdTurnV hdTurn = iota // arrows up and down
	hdTurnH               // arrows left and right
	hdTurnA               // Adjust: none
)

// How large a knob's mark is: the knob's radius, and to the tip of its arrows.
const (
	hdKnobR     = 6
	hdKnobReach = 11
)

// knob marks a value that a knob turns now: a knob with its notch about
// (x, y), its arrows the way it goes. ground shows through the notch.
// TRLC-LINKS: REQ-DSO-408
func (p *hdPen) knob(x, y int, t hdTurn, c, ground Color) {
	rx, ry := hdKnobR, hdKnobR
	switch t {
	case hdTurnV:
		ry = hdKnobReach
	case hdTurnH:
		rx = hdKnobReach
	case hdTurnA:
	}
	hdSeen("knob", x-rx, y-ry, 2*rx+1, 2*ry+1)
	m := hdMasks()
	if p.around != 0 {
		p.mark(x, y, &m.ring, p.around)
	}
	p.mark(x, y, &m.disc, c)
	flat := *p // the notch is cut into the disc
	flat.around = 0
	flat.mark(x, y, &m.notch, ground)
	switch t {
	case hdTurnV:
		p.triangle(x, y-9, 2, hdUp, c)
		p.triangle(x, y+9, 2, hdDown, c)
	case hdTurnH:
		p.triangle(x-9, y, 2, hdLeft, c)
		p.triangle(x+9, y, 2, hdRight, c)
	case hdTurnA:
	}
}
