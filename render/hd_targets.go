// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"

	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// HDTargets is room for the targets of any picture.
const HDTargets = 256

// TargetsHD appends to out what a finger can hit in view v, which RenderHD
// drew last: the traces where they were drawn, or where the hardware draws them,
// and all that touchui.TargetsOf has; the plot, whole, is the last. A saved
// picture has none. It allocates nothing while out has room.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-416, REQ-DSO-417
func (d *HD) TargetsHD(v *touchui.View, out []gesture.Target) []gesture.Target {
	if v.State.Print {
		return out
	}
	d.v, d.fr = v, touchui.LayoutOf(v.State)
	defer func() { d.v = nil }()
	if d.grips == nil {
		d.grips = make([]touchui.Grip, 0, hdGrips)
	}
	d.grips = touchui.GripsOf(&d.fr, v, d.grips[:0])
	return touchui.TargetsOf(&d.fr, v, d.grips, d.traceTargets(out))
}

// How a trace is cut into boxes: how wide one is, and how high at the least,
// so that a finger hits a thin line.
const (
	hdTraceBoxW = 50
	hdTraceBoxH = 48
)

// traceTargets appends the traces' boxes, the one on top first.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (d *HD) traceTargets(out []gesture.Target) []gesture.Target {
	if !d.looked {
		return out
	}
	r := d.field()
	at, _ := hdRecordIn(r, d.window())
	for i := d.drawn - 1; i >= 0; i-- {
		l, ch := &d.tracer.lanes[i], d.order[i]
		if l.y1 < l.y0 || len(l.top) < at.Dx() {
			continue
		}
		area := gesture.Trace
		if ch == d.v.Selected {
			area = gesture.SelectedTrace
		}
		for x := 0; x < at.Dx(); x += hdTraceBoxW {
			end := min(x+hdTraceBoxW, at.Dx())
			y0, y1 := l.top[x], l.bot[x]
			for k := x + 1; k < end; k++ {
				y0, y1 = min(y0, l.top[k]), max(y1, l.bot[k])
			}
			b := image.Rect(at.Min.X+x, r.Min.Y+int(y0), at.Min.X+end, r.Min.Y+int(y1)+1)
			if o := hdTraceBoxH - b.Dy(); o > 0 {
				b.Min.Y -= o / 2
				b.Max.Y = b.Min.Y + hdTraceBoxH
			}
			if b.Min.Y < r.Min.Y {
				b = b.Add(image.Pt(0, r.Min.Y-b.Min.Y))
			}
			if b.Max.Y > r.Max.Y {
				b = b.Add(image.Pt(0, r.Max.Y-b.Max.Y))
			}
			out = append(out, gesture.Target{R: b.Intersect(r), ID: touchui.TargetsTrace[ch], Area: area})
		}
	}
	return out
}
