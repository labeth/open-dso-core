// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"strings"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// What the lists of packets and of measurements have in common: their grounds,
// their keys, the scroll bar. Every place is touchui's (list.go there), so that
// a finger meets what is drawn.

// A list's edges.
const (
	hdListEdge = 14 // where its texts begin
	hdListBar  = 4  // the scroll bar at its right
	hdRowMark  = 5  // the chosen row's edge, and a faulty packet's
)

// lower draws what a workspace has below the plot: the lane of bytes, the
// list, and the grip between them and the trace.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413, REQ-DSO-414
func (d *HD) lower() {
	l := d.fr.List
	if l.Empty() {
		return
	}
	switch d.v.State.Workspace {
	case touchui.Bus:
		d.lane()
		d.packets()
	case touchui.Measure:
		d.measurements()
	case touchui.Scope, touchui.FFT, touchui.Mask:
		return
	}
	hline(d.sf, l.Min.X, l.Max.X-1, l.Min.Y, d.c(hdHair))
	for i := range d.grips {
		if g := &d.grips[i]; g.ID == touchui.GripDivider {
			fillRect(d.sf, g.At.X-20, g.At.Y-2, 40, 4, d.c(hdDim))
		}
	}
}

// listGround paints a list's header, and the bar that says which part of all
// rows is in sight. The rows stand on the dock's colour, which is there already
// (ground).
// TRLC-LINKS: REQ-DSO-401
func (d *HD) listGround(total, first int) {
	l := d.fr.List
	body := image.Rect(l.Min.X, l.Min.Y+touchui.ListHeadH, l.Max.X-hdListBar, l.Max.Y)
	d.rect(image.Rect(l.Min.X, l.Min.Y, l.Max.X, body.Min.Y), d.c(hdDrawerBg))
	d.rect(image.Rect(body.Max.X, body.Min.Y, l.Max.X, l.Max.Y), d.c(hdDrawerBg))
	fit := body.Dy() / touchui.ListRowH(d.v.State.Workspace, false)
	if total <= fit || body.Dy() < 8 {
		return
	}
	h := max(body.Dy()*fit/total, 16)
	y := body.Min.Y + (body.Dy()-h)*min(max(first, 0), total-fit)/(total-fit)
	fillRect(d.sf, body.Max.X, y, hdListBar, h, d.c(hdDim))
}

// listRow paints a row's ground and gives its place without the scroll bar;
// empty: there is no room to write in it. mark is the colour of its left edge,
// 0 none.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) listRow(n int, chosen bool, mark Color) (r image.Rectangle, ground Color) {
	r, ground = touchui.ListRowBox(&d.fr, d.v, n), d.c(hdDock)
	if r.Empty() {
		return r, ground
	}
	r.Max.X -= hdListBar
	if chosen {
		ground = d.c(hdCtrl)
		d.rect(r, ground)
	}
	hline(d.sf, r.Min.X, r.Max.X-1, r.Max.Y-1, d.c(hdDrawerBg))
	if mark != 0 {
		fillRect(d.sf, r.Min.X, r.Min.Y, hdRowMark, r.Dy(), mark)
	}
	whole := touchui.ListRowH(d.v.State.Workspace, chosen)
	if r.Dy() < whole-5 { // the dock hides more than its margin
		return image.Rectangle{}, ground
	}
	r.Max.Y = r.Min.Y + whole
	return r, ground
}

// keyGround is the ground of a key that stands on a list.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) keyGround() Color { return blend(d.c(hdCtrl), d.c(hdFg), 1) }

// listKey draws a key of a list in r: its words on one line, or on two of which
// the first is lead. One that is set has the cut corner of what is chosen, one
// that cannot be used is grey: a tap on it says why.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413, REQ-DSO-414
func (d *HD) listKey(r image.Rectangle, ct *touchui.Control, ink Color) {
	if r.Empty() {
		return
	}
	switch {
	case ct.Off != "":
		ink = d.c(hdOffInk)
		d.boxed(r, d.c(hdHair))
	case ct.Kind == touchui.Action && ct.On > 0:
		ink = d.c(hdChosenInk)
		d.cutBox(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 8, d.c(hdChosen))
	default:
		d.rect(r, d.keyGround())
		d.boxed(r, d.c(hdEmpty))
	}
	x, y, room := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, r.Dx()-8
	const f = hdSans10
	if w := d.width(f, ct.Label); w <= room {
		d.mid(x, d.middle(f, y), room, f, ink, ct.Label)
		return
	}
	a, b := hdTwoLines(ct.Label)
	d.mid(x, d.middle(f, y-9), room, f, ink, a)
	d.mid(x, d.middle(f, y+9), room, f, ink, b)
}

// hdTwoLines parts a key's words: "Trigger on" stands above what it is set to,
// else the first word above the others.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func hdTwoLines(s string) (a, b string) {
	const on = "Trigger on"
	if rest, ok := strings.CutPrefix(s, on+" "); ok {
		return on, rest
	}
	a, b, _ = strings.Cut(s, " ")
	return a, b
}

// words draws s in room pixels. One that has no room ends after a whole word
// with "…": no number is cut, and no byte.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) words(x, y, room int, f hdFace, c Color, s string) int {
	w := d.width(f, s)
	if w <= room {
		return d.text(x, y, room, f, c, s)
	}
	more := d.width(f, "…")
	w = 0
	end := 0 // of the words that fit
	for i := 0; i < len(s); {
		k := strings.IndexByte(s[i:], ' ')
		if k < 0 {
			break
		}
		if w += d.width(f, s[i:i+k+1]); w+more > room {
			break
		}
		i += k + 1
		end = i
	}
	if end == 0 {
		if more <= room {
			return d.text(x, y, room, f, c, "…")
		}
		return x
	}
	x = d.text(x, y, room, f, c, s[:end])
	return d.text(x, y, more, f, c, "…")
}

// fade lets what is drawn in r step back towards colour to, by a sixteenths.
// TRLC-LINKS: REQ-DSO-413, REQ-DSO-416
func (d *HD) fade(r image.Rectangle, to Color, a uint32) {
	d.tint(r.Intersect(d.fr.Plot), to, a)
}

// tint takes what is drawn in r towards colour to, by a sixteenths.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func (d *HD) tint(r image.Rectangle, to Color, a uint32) {
	if r.Empty() {
		return
	}
	if im, ok := d.sf.(*Image32); ok && r.In(image.Rect(0, 0, im.w, im.h)) {
		under, made := uint32(0), im.native(blend(Color(0), to, a))
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := im.pix[y*im.s+r.Min.X:][:r.Dx()]
			for i, v := range row {
				if v != under {
					under, made = v, im.native(blend(Color(v), to, a))
				}
				row[i] = made
			}
		}
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			d.sf.SetPixel(x, y, blend(d.sf.At(x, y), to, a))
		}
	}
}
