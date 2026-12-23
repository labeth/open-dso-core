// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"

	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The targets of the touch layout's picture. A channel's dock cell has the id
// of its drawer ("ch1"), the half with its readings that of the readings'
// ("readings.1"); a grip has the id that touchui.GripsOf gives it, a trace
// "trace.1" and so on.
const (
	HDTargetRun     = "run"
	HDTargetTrigger = "trigger"
	HDTargetTime    = "time"
	HDTargetMemory  = "memory" // no target while a notice stands there
	HDTargetNotice  = "notice"
	HDTargetUndo    = "undo"
	HDTargetPicture = "picture"
	HDTargetLeave   = "leave"
	HDTargetExtra   = "extra"
	HDTargetTools   = "tools"
	HDTargetCut     = "cut"         // the mark "2 div hidden"
	HDTargetFirst   = "sys.autoset" // the first run's Auto setup: its row's id
	HDTargetPlot    = "plot"
)

// HDTargetTabs are the tabs' ids, in touchui.Workspace's order.
var HDTargetTabs = [5]string{"tab.scope", "tab.bus", "tab.fft", "tab.measure", "tab.mask"}

var hdTraceTargets = [4]string{"trace.1", "trace.2", "trace.3", "trace.4"}

// hdHeadTargets are the head's keys, by their place in Frame.HeadCells.
var hdHeadTargets = [touchui.HeadCount]string{
	HDTargetTabs[0], HDTargetTabs[1], HDTargetTabs[2], HDTargetTabs[3], HDTargetTabs[4],
	touchui.HeadRun: HDTargetRun, touchui.HeadTrigger: HDTargetTrigger, touchui.HeadTime: HDTargetTime, touchui.HeadMemory: HDTargetMemory,
	touchui.HeadUndo: HDTargetUndo, touchui.HeadPicture: HDTargetPicture, touchui.HeadLeave: HDTargetLeave,
}

// HDTargets is room for the targets of any picture.
const HDTargets = 256

// TargetsHD appends to out what a finger can hit in view v, which RenderHD
// drew last: head, dock, notice and cut mark as buttons, the grips, the
// traces, and at the end the plot, whole. A saved picture has none. The places
// are Frame's, GripsOf's and CutMark's; the traces are where they were drawn,
// or where the hardware draws them. It allocates nothing while out has room.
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
	button := func(id string, r image.Rectangle) {
		if !r.Empty() {
			out = append(out, gesture.Target{R: r, ID: id, Area: gesture.Button})
		}
	}
	stands := image.Rectangle{} // the notice, which covers what is under it
	if v.Notice.ID != "" {
		stands = d.fr.Notice
		button(HDTargetNotice, stands)
	}
	for i, r := range d.fr.HeadCells {
		if !r.Overlaps(stands) {
			button(hdHeadTargets[i], r)
		}
	}
	for ch, r := range d.fr.Cells[:touchui.CellExtra] {
		if r.Overlaps(stands) {
			continue
		}
		if v.State.On[ch] && d.fr.Wide && !v.State.Focus {
			split := r.Min.X + hdDockSplit
			button(hdReadingDrawers[ch], image.Rect(split, r.Min.Y, r.Max.X, r.Max.Y))
			r.Max.X = split
		}
		button(hdChannelDrawers[ch], r)
	}
	button(HDTargetExtra, d.fr.Cells[touchui.CellExtra])
	button(HDTargetTools, d.fr.Cells[touchui.CellTools])
	button(HDTargetCut, touchui.CutMark(&d.fr, d.grips))
	button(HDTargetFirst, d.firstKey())
	for i := range d.grips {
		out = append(out, gesture.Target{R: d.grips[i].R, ID: d.grips[i].ID, Area: gesture.Grip})
	}
	out = d.traceTargets(out)
	return append(out, gesture.Target{R: d.fr.Plot, ID: HDTargetPlot, Area: gesture.Plot})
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
			out = append(out, gesture.Target{R: b.Intersect(r), ID: hdTraceTargets[ch], Area: area})
		}
	}
	return out
}
