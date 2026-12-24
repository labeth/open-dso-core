// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"math"

	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The Mask workspace: the band that the trace has to stay in, under it, and the
// place where it did not.

// hdFailedHere is what stands beside the failure.
const hdFailedHere = "Failed here"

// maskAt is the mask at the plot's column x (from its left), in divisions; ok
// is false where no mask was made.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (d *HD) maskAt(x int, w [2]float64) (lo, hi float64, ok bool) {
	m := &d.v.Mask
	from, to := d.maskCols(x, w)
	for i := from; i < to; i++ {
		if a, b := float64(m.Low[i]), float64(m.High[i]); a <= b {
			if !ok {
				lo, hi, ok = a, b, true
				continue
			}
			lo, hi = min(lo, a), max(hi, b)
		}
	}
	return lo, hi, ok
}

// maskCols are the mask's columns, from and up to, under the plot's column x.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (d *HD) maskCols(x int, w [2]float64) (from, to int) {
	m := &d.v.Mask
	n, full := len(m.Low), d.v.Window[1]-d.v.Window[0]
	at := func(x int) float64 {
		return (w[0] + float64(x)*(w[1]-w[0])/float64(d.fr.Plot.Dx()) - d.v.Window[0]) / full * float64(n)
	}
	from = int(math.Floor(at(x) + 1e-9))
	to = max(int(math.Ceil(at(x+1)-1e-9)), from+1)
	return max(from, 0), min(to, n)
}

// hasMask reports whether there is a band to draw.
// TRLC-LINKS: REQ-DSO-403
func (d *HD) hasMask() bool {
	m := &d.v.Mask
	return d.v.State.Workspace == touchui.Mask && len(m.Low) > 0 && len(m.Low) == len(m.High) && d.v.Window[1] > d.v.Window[0]
}

// maskBand draws the band, below the traces: filled, with a line around it.
// Where the scope's hardware has the traces, below the picture, it is the line
// alone: what is filled would hide them.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-403
func (d *HD) maskBand(r image.Rectangle) {
	fail := d.failRect(r)
	switch {
	case fail.Empty():
	case d.hardware(): // the plane below it has the trace
		vline(d.sf, fail.Min.X, fail.Min.Y, fail.Max.Y-1, d.c(hdErr))
		vline(d.sf, fail.Max.X-1, fail.Min.Y, fail.Max.Y-1, d.c(hdErr))
	default:
		d.rect(fail, blend(d.c(hdPlotBg), d.c(hdErr), 6))
	}
	if !d.hasMask() {
		return
	}
	edge, w := d.c(hdMaskEdge), d.window()
	fill := blend(d.c(hdPlotBg), edge, 5)
	inFail := blend(blend(d.c(hdPlotBg), d.c(hdErr), 6), edge, 5)
	open := d.hardware()
	var last [2]int
	joined := false
	for x := range r.Dx() {
		lo, hi, ok := d.maskAt(x, w)
		if !ok {
			joined = false
			continue
		}
		y0, y1 := d.maskRow(r, hi), d.maskRow(r, lo)
		if !open {
			c := fill
			if at := r.Min.X + x; at >= fail.Min.X && at < fail.Max.X {
				c = inFail
			}
			vline(d.sf, r.Min.X+x, y0, y1, c)
		}
		a, b := last[0], last[1]
		if !joined {
			a, b = y0, y1
		}
		if y0 > r.Min.Y || a > r.Min.Y {
			vline(d.sf, r.Min.X+x, min(a, y0), max(a, y0), edge)
		}
		if y1 < r.Max.Y-1 || b < r.Max.Y-1 {
			vline(d.sf, r.Min.X+x, min(b, y1), max(b, y1), edge)
		}
		last, joined = [2]int{y0, y1}, true
	}
}

// leftEdge draws the band's edge in the colour of an error wherever the record
// on the screen lies beyond it: a test that goes on shows its failures too.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) leftEdge(r image.Rectangle) {
	m := &d.v.Mask
	if !d.hasMask() || len(m.Left) != len(m.Low) {
		return
	}
	c, w := d.c(hdErr), d.window()
	for x := range r.Dx() {
		side := touchui.MaskSide(0)
		from, to := d.maskCols(x, w)
		for i := from; i < to; i++ {
			side |= m.Left[i]
		}
		if side == 0 {
			continue
		}
		lo, hi, ok := d.maskAt(x, w)
		if !ok {
			continue
		}
		if y := d.maskRow(r, hi); side&touchui.MaskAbove != 0 {
			d.rect(image.Rect(r.Min.X+x-1, y-1, r.Min.X+x+2, y+2).Intersect(r), c)
		}
		if y := d.maskRow(r, lo); side&touchui.MaskBelow != 0 {
			d.rect(image.Rect(r.Min.X+x-1, y-1, r.Min.X+x+2, y+2).Intersect(r), c)
		}
	}
}

// maskRow is a level's row, within r.
// TRLC-LINKS: REQ-DSO-401
func (d *HD) maskRow(r image.Rectangle, level float64) int {
	return min(max(d.fr.LevelY(level), r.Min.Y), r.Max.Y-1)
}

// hdFailW is the least width of the column that marks a failure.
const hdFailW = 22

// failedAt are the columns about the part of the record that left the mask,
// wide enough to be seen; false when none is in sight.
// TRLC-LINKS: REQ-DSO-403, REQ-DSO-404
func (d *HD) failedAt(r image.Rectangle) (a, b int, ok bool) {
	m, w := &d.v.Mask, d.window()
	if d.v.State.Workspace != touchui.Mask || !(m.FailedAt[1] > m.FailedAt[0]) || m.FailedAt[1] < w[0] || m.FailedAt[0] > w[1] {
		return 0, 0, false
	}
	a, b = d.fr.TimeX(m.FailedAt[0], w), d.fr.TimeX(m.FailedAt[1], w)
	if more := hdFailW - (b - a); more > 0 {
		a -= more / 2
		b = a + hdFailW
	}
	a, b = max(a, r.Min.X), min(b, r.Max.X)
	return a, b, a < b
}

// failRect is what is tinted for the failure that stopped the test: its
// columns, and of these the rows about the tested channel's band, for the other
// channels did not fail. Nothing is tinted where that would fill much of the
// plot: the band's edge says it then.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (d *HD) failRect(r image.Rectangle) image.Rectangle {
	a, b, ok := d.failedAt(r)
	if !ok || b-a > r.Dx()/4 {
		return image.Rectangle{}
	}
	top, bot := d.failRows(r, a, b)
	return image.Rect(a, top, b, bot)
}

// failRows are the rows about the band in the columns a to b, half a division
// more either way; all of the plot's without a band.
// TRLC-LINKS: REQ-DSO-403
func (d *HD) failRows(r image.Rectangle, a, b int) (top, bot int) {
	if !d.hasMask() {
		return r.Min.Y, r.Max.Y
	}
	w := d.window()
	top, bot = r.Max.Y, r.Min.Y
	for x := a; x < b; x++ {
		if lo, hi, ok := d.maskAt(x-r.Min.X, w); ok {
			top, bot = min(top, d.maskRow(r, hi+.5)), max(bot, d.maskRow(r, lo-.5)+1)
		}
	}
	if top >= bot {
		return r.Min.Y, r.Max.Y
	}
	return top, bot
}

// failure draws what left the mask in the text's colour, over the trace, and
// says so beside it. It is no thing to drag: its box has no angled end.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-411
func (d *HD) failure(r image.Rectangle) {
	a, b, ok := d.failedAt(r)
	if !ok {
		return
	}
	d.leaves(r, a, b)
	const h, gap, low = 28, 4, 70
	w := d.width(hdSans10B, hdFailedHere) + 18
	box := image.Rect(a-gap-w, 0, a-gap, h)
	if box.Min.X < r.Min.X+hdRungW {
		box = image.Rect(b+gap, 0, b+gap+w, h)
	}
	box = box.Add(image.Pt(0, r.Min.Y+low))
	if box.Max.X > r.Max.X-gap { // no room beside it: within, above the band
		top, _ := d.failRows(r, a, b)
		at := min(max(a+gap, r.Min.X+hdRungW), r.Max.X-gap-w)
		box = image.Rect(at, 0, at+w, h).Add(image.Pt(0, max(top-gap, r.Min.Y+gap)))
	}
	d.rect(box.Inset(-1), d.c(hdPlotBg))
	d.rect(box, d.c(hdDangerBg))
	d.boxed(box, d.c(hdDangerFg))
	d.mid((box.Min.X+box.Max.X)/2, d.middle(hdSans10B, (box.Min.Y+box.Max.Y)/2), w-8, hdSans10B, d.c(hdDangerFg), hdFailedHere)
	hdSeen("failed", box.Min.X, box.Min.Y, box.Dx(), box.Dy())
}

// leaves draws the columns a to b of the mask's channel where they are outside
// the band.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-403
func (d *HD) leaves(r image.Rectangle, a, b int) {
	if !d.hasMask() || !d.looked || d.hardware() {
		return
	}
	at := -1
	for i := range d.drawn {
		if d.order[i] == d.v.Mask.Channel {
			at = i
		}
	}
	w, ink := d.window(), d.c(hdFg)
	if at < 0 || len(d.tracer.lanes[at].top) < b-r.Min.X || w[1]-w[0] > 1+1e-9 {
		return
	}
	l := &d.tracer.lanes[at]
	for x := a; x < b; x++ {
		lo, hi, ok := d.maskAt(x-r.Min.X, w)
		if !ok {
			continue
		}
		top, bot := r.Min.Y+int(l.top[x-r.Min.X]), r.Min.Y+int(l.bot[x-r.Min.X])
		if y := d.maskRow(r, hi); top < y {
			fillRect(d.sf, x, top, 2, min(bot+1, y)-top, ink)
		}
		if y := d.maskRow(r, lo); bot > y {
			from := max(top, y+1)
			fillRect(d.sf, x, from, 2, bot+1-from, ink)
		}
	}
}
