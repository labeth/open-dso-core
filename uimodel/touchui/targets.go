// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import (
	"image"
	"strconv"

	"github.com/labeth/open-dso-core/uimodel/gesture"
)

// What a finger can hit, by id. The renderer lists the targets, the controller
// acts on them, and both have the ids from here. A key that opens a drawer has
// the drawer's id where it has one ("ch1", "readings.1", "tools"); a grip has
// its own (GripsOf).
const (
	TargetRun     = "run"
	TargetTrigger = "trigger"
	TargetTime    = "time"
	TargetMemory  = "memory" // none while a notice stands there
	TargetUndo    = "undo"
	TargetPicture = "picture"
	TargetLeave   = "leave"
	TargetNotice  = "notice"
	TargetExtra   = "extra"
	TargetTools   = "tools"
	TargetCut     = "cut"         // the mark "2 div hidden"
	TargetFirst   = "sys.autoset" // the first run's Auto setup: its row's id
	TargetPlot    = "plot"
	TargetList    = "list"     // the packets or measurements, a Grip
	TargetErrors  = "errors"   // "Errors only" in the packets' header
	TargetLane    = "lane"     // the packets' bytes under the trace
	TargetClose   = "close"    // the cross or the arrow of a drawer
	TargetLess    = "bar.less" // Zoom's bar
	TargetMore    = "bar.more"
	TargetOff     = "bar.off"
)

// The targets of the frame's cells, by their place in HeadCells and Cells, and
// what a channel has of its own.
var (
	TargetsHead = [HeadCount]string{
		"tab.scope", "tab.bus", "tab.fft", "tab.measure", "tab.mask",
		HeadRun: TargetRun, HeadTrigger: TargetTrigger, HeadTime: TargetTime, HeadMemory: TargetMemory,
		HeadUndo: TargetUndo, HeadPicture: TargetPicture, HeadLeave: TargetLeave,
	}
	TargetsDock     = [CellCount]string{"ch1", "ch2", "ch3", "ch4", CellExtra: TargetExtra, CellTools: TargetTools}
	TargetsReadings = [4]string{"readings.1", "readings.2", "readings.3", "readings.4"}
	TargetsTrace    = [4]string{"trace.1", "trace.2", "trace.3", "trace.4"}
	TargetsGround   = gripGrounds
)

// The most buttons a control can have, and the most steps on a side of the Undo
// list's bar.
const (
	MostPicks = 2 * (DrawerRows - 1)
	MostSteps = 100
)

// The targets of an open drawer; N is the control's place in Drawer.Rows, from
// 1. And the numbered ones of a list's keys (ListActions) and of the Undo
// drawer, whose first step stands beside the bar; those are Grips, since the
// list is dragged.
var (
	TargetsLess   = numbered[[MostControls]string]("less:")  // a Stepper's keys
	TargetsMore   = numbered[[MostControls]string]("more:")  //
	TargetsValue  = numbered[[MostControls]string]("value:") // its underlined value, a Grip
	TargetsRow    = numbered[[MostControls]string]("row:")   // a row that is one button: Switch, Action, Remove, Link
	TargetsPage   = numbered[[MostControls]string]("page:")  // the page row, a Grip
	TargetsPick   = picks()                                  // "pick:N.M": button M of a Choice, or of an Action with options
	TargetsAct    = numbered[[DrawerRows]string]("act.")
	TargetsDone   = numbered[[MostSteps]string]("done.")
	TargetsUndone = numbered[[MostSteps]string]("undone.")
)

// numbered are the ids that begin with before, from 1.
// TRLC-LINKS: REQ-DSO-401
func numbered[A [DrawerRows]string | [MostControls]string | [MostSteps]string](before string) (a A) {
	for i := range len(a) {
		a[i] = before + strconv.Itoa(i+1)
	}
	return a
}

// picks are the ids of the controls' buttons.
// TRLC-LINKS: REQ-DSO-401
func picks() (a [MostControls][MostPicks]string) {
	for i := range a {
		for k := range a[i] {
			a[i][k] = "pick:" + strconv.Itoa(i+1) + "." + strconv.Itoa(k+1)
		}
	}
	return a
}

// DockSplit is where a wide dock cell is divided between the channel's settings
// and its readings, from its left.
const DockSplit = 112

// TargetsOf appends to out what can be hit in picture v with frame f and grips
// (GripsOf's): all but the traces, which only the drawing knows. The plot, whole,
// is the last. A saved picture has none. It allocates nothing while out has
// room.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-405, REQ-DSO-416, REQ-DSO-417
func TargetsOf(f *Frame, v *View, grips []Grip, out []gesture.Target) []gesture.Target {
	if v.State.Print {
		return out
	}
	stands := image.Rectangle{} // the notice, which covers what is under it
	if v.Notice.ID != "" {
		stands = f.Notice
		out = placed(out, TargetNotice, stands, gesture.Button)
		out = placed(out, TargetNotice, NoticeRest(f, &v.Notice), gesture.Button)
	}
	for i, r := range f.HeadCells {
		if !r.Overlaps(stands) {
			out = placed(out, TargetsHead[i], r, gesture.Button)
		}
	}
	for i, r := range f.Cells {
		if r.Overlaps(stands) {
			continue
		}
		if i < CellExtra && v.State.On[i] && f.Wide && !v.State.Focus {
			split := r.Min.X + DockSplit
			out = placed(out, TargetsReadings[i], image.Rect(split, r.Min.Y, r.Max.X, r.Max.Y), gesture.Button)
			r.Max.X = split
		}
		out = placed(out, TargetsDock[i], r, gesture.Button)
	}
	out = placed(out, TargetCut, CutMark(f, grips), gesture.Button)
	if v.FirstRun {
		out = placed(out, TargetFirst, FirstKey(f), gesture.Button)
	}
	for i := range grips {
		out = placed(out, grips[i].ID, grips[i].R, gesture.Grip)
	}
	if v.State.Zoom && !f.Bar.Empty() {
		less, _, more, off := BarKeys(f)
		out = placed(out, TargetLess, less, gesture.Button)
		out = placed(out, TargetMore, more, gesture.Button)
		out = placed(out, TargetOff, off, gesture.Button)
	}
	out = listTargets(f, v, out)
	if v.State.Drawer && !f.Drawer.Empty() {
		out = drawerTargets(f.Drawer, v, out)
	}
	return append(out, gesture.Target{R: f.Plot, ID: TargetPlot, Area: gesture.Plot})
}

// placed adds a target that is somewhere.
// TRLC-LINKS: REQ-DSO-401
func placed(out []gesture.Target, id string, r image.Rectangle, a gesture.Area) []gesture.Target {
	if r.Empty() {
		return out
	}
	return append(out, gesture.Target{R: r, ID: id, Area: a})
}

// FirstKey is where the first run's Auto setup stands, in the empty plot.
// TRLC-LINKS: REQ-DSO-401
func FirstKey(f *Frame) image.Rectangle {
	const w, h, down = 200, 56, 134
	x, y := (f.Plot.Min.X+f.Plot.Max.X)/2, f.Plot.Min.Y+down
	return image.Rect(x-w/2, y, x+w/2, y+h)
}

// BarKeys are the places in Zoom's bar, from its right end: minus, the factor
// (which is no target), plus, Off.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-404
func BarKeys(f *Frame) (less, factor, more, off image.Rectangle) {
	at := func(from, to int) image.Rectangle {
		return image.Rect(f.Bar.Max.X-from, f.Bar.Min.Y, f.Bar.Max.X-to, f.Bar.Max.Y)
	}
	return at(305, 245), at(245, 153), at(153, 93), at(83, 11)
}

// UndoRect is place k of the Undo drawer r.
// TRLC-LINKS: REQ-DSO-401
func UndoRect(r image.Rectangle, k int) image.Rectangle {
	top := r.Min.Y + DrawerTitleH + k*DrawerRowH
	return image.Rect(r.Min.X, top, r.Max.X, top+DrawerRowH)
}

// drawerTargets appends the open drawer's controls.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func drawerTargets(r image.Rectangle, v *View, out []gesture.Target) []gesture.Target {
	out = placed(out, TargetClose, image.Rect(r.Min.X, r.Min.Y, r.Min.X+DrawerRowH, r.Min.Y+DrawerTitleH), gesture.Button)
	if v.Drawer.ID == TargetUndo {
		for k := range DrawerRows {
			switch n, ok := v.Undo.At(k); {
			case ok && n > 0 && n <= MostSteps:
				out = placed(out, TargetsDone[n-1], UndoRect(r, k), gesture.Grip)
			case ok && n < 0 && -n <= MostSteps:
				out = placed(out, TargetsUndone[-n-1], UndoRect(r, k), gesture.Grip)
			}
		}
		return out
	}
	if v.Drawer.ID == DrawerFFT && v.State.Workspace == FFT && v.Drawer.Page <= 1 && len(v.FFT.Peaks) > 0 {
		top := r.Min.Y + DrawerTitleH + PeakHeadH
		out = placed(out, TargetList, image.Rect(r.Min.X, top, r.Max.X, top+PeakRowH*min(PeakRows, len(v.FFT.Peaks))), gesture.Grip)
	}
	var room [MostControls]image.Rectangle
	for i, b := range ControlRects(r, v.Drawer.Rows, room[:0]) {
		out = controlTargets(b, &v.Drawer, i, out)
	}
	return out
}

// controlTargets appends the buttons of control i of drawer d, whose place is b.
// The buttons of a list that has a drawer of its own are Grips: a finger that
// goes up or down on them turns the page.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func controlTargets(b image.Rectangle, d *Drawer, i int, out []gesture.Target) []gesture.Target {
	ct := &d.Rows[i]
	if n := ct.Buttons(); n > 0 && ct.Off != "" { // buttons that cannot be used are one: it says why
		all := image.Rectangle{}
		for k := range n {
			_, touch := ButtonAt(b, ct, k)
			all = all.Union(touch)
		}
		return placed(out, TargetsRow[i], all, gesture.Button)
	}
	switch ct.Kind {
	case Stepper:
		out = placed(out, TargetsLess[i], image.Rect(b.Min.X, b.Min.Y, b.Min.X+DrawerRowH, b.Max.Y), gesture.Button)
		out = placed(out, TargetsValue[i], image.Rect(b.Min.X+DrawerRowH, b.Min.Y, b.Max.X-DrawerRowH, b.Max.Y), gesture.Grip)
		return placed(out, TargetsMore[i], image.Rect(b.Max.X-DrawerRowH, b.Min.Y, b.Max.X, b.Max.Y), gesture.Button)
	case More:
		back, on := PageKeys(b, d.Pages)
		out = placed(out, TargetsLess[i], back, gesture.Button)
		return placed(out, TargetsPage[i], on, gesture.Grip)
	case Choice, Action, Remove:
		n := ct.Buttons()
		if n == 0 {
			_, touch := KeyAt(b, ct)
			return placed(out, TargetsRow[i], touch, gesture.Button)
		}
		area := gesture.Button
		if ct.Kind == Choice && ct.Label == "" && d.Pages > 1 {
			area = gesture.Grip
		}
		for k := range n {
			_, touch := ButtonAt(b, ct, k)
			out = placed(out, TargetsPick[i][k], touch, area)
		}
		return out
	case Switch:
		_, touch := KeyAt(b, ct)
		return placed(out, TargetsRow[i], touch, gesture.Button)
	case Link:
		if ct.Half {
			_, touch := KeyAt(b, ct)
			return placed(out, TargetsRow[i], touch, gesture.Button)
		}
		// it has no box: the whole row is one
		return placed(out, TargetsRow[i], b, gesture.Button)
	case Gauge, Text, Heading: // nothing to touch
	}
	return out
}
