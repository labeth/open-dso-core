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
	n, full := len(m.Low), d.v.Window[1]-d.v.Window[0]
	at := func(x int) float64 {
		return (w[0] + float64(x)*(w[1]-w[0])/float64(d.fr.Plot.Dx()) - d.v.Window[0]) / full * float64(n)
	}
	from := int(math.Floor(at(x) + 1e-9))
	to := max(int(math.Ceil(at(x+1)-1e-9)), from+1)
	from, to = max(from, 0), min(to, n)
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
	if a, b, ok := d.failedAt(r); ok && d.hardware() { // the plane below it has the trace
		vline(d.sf, a, r.Min.Y, r.Max.Y-1, d.c(hdErr))
		vline(d.sf, b-1, r.Min.Y, r.Max.Y-1, d.c(hdErr))
	} else if ok {
		d.rect(image.Rect(a, r.Min.Y, b, r.Max.Y), blend(d.c(hdPlotBg), d.c(hdErr), 6))
	}
	if !d.hasMask() {
		return
	}
	edge, w := d.c(hdMaskEdge), d.window()
	fill := blend(d.c(hdPlotBg), edge, 5)
	inFail := blend(blend(d.c(hdPlotBg), d.c(hdErr), 6), edge, 5)
	fa, fb, _ := d.failedAt(r)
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
			if at := r.Min.X + x; at >= fa && at < fb {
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

// failure draws what left the mask in the text's colour, over the trace, and
// says so beside it. It is no thing to drag: its box has no angled end.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-411
func (d *HD) failure(r image.Rectangle) {
	a, b, ok := d.failedAt(r)
	if !ok {
		return
	}
	d.leaves(r, a, b)
	const h, gap = 28, 4
	w := d.width(hdSans10B, hdFailedHere) + 18
	box := image.Rect(a-gap-w, 0, a-gap, h)
	if box.Min.X < r.Min.X+hdRungW {
		box = image.Rect(b+gap, 0, b+gap+w, h)
	}
	box = box.Add(image.Pt(0, r.Min.Y+70))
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
