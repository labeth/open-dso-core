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

// The most buttons a control can have, and the most steps that the Undo drawer
// shows on a side of its bar, which is a row too.
const (
	MostPicks = 2 * (DrawerRows - 1)
	MostSteps = DrawerRows - 1
)

// The targets of an open drawer; N is the control's place in Drawer.Rows, from
// 1. And the numbered ones of a list's header (Measure.Actions, Bus.Actions)
// and of the Undo drawer, whose first step stands beside the bar.
var (
	TargetsLess   = numbered[[DrawerRows]string]("less:")  // a Stepper's keys
	TargetsMore   = numbered[[DrawerRows]string]("more:")  //
	TargetsValue  = numbered[[DrawerRows]string]("value:") // its underlined value, a Grip
	TargetsRow    = numbered[[DrawerRows]string]("row:")   // a row that is one button: Switch, Action, Remove, Link
	TargetsPage   = numbered[[DrawerRows]string]("page:")  // the page row, a Grip
	TargetsPick   = picks()                                // "pick:N.M": button M of a Choice, or of an Action with options
	TargetsAct    = numbered[[DrawerRows]string]("act.")
	TargetsDone   = numbered[[DrawerRows]string]("done.")
	TargetsUndone = numbered[[DrawerRows]string]("undone.")
)

// numbered are the ids that begin with before, from 1.
// TRLC-LINKS: REQ-DSO-401
func numbered[A ~[DrawerRows]string](before string) (a A) {
	for i := range DrawerRows {
		a[i] = before + strconv.Itoa(i+1)
	}
	return a
}

// picks are the ids of the controls' buttons.
// TRLC-LINKS: REQ-DSO-401
func picks() (a [DrawerRows][MostPicks]string) {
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

// The rows of a list: its header, and below it rows of one height, but for the
// chosen one, which is taller.
const (
	ListHeadH = 48

	packetH     = 42
	packetTall  = 58
	measureH    = 40
	measureTall = 48
	listKeyW    = 140 // a key in the header
)

// listTargets appends a list's header and the list.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func listTargets(f *Frame, v *View, out []gesture.Target) []gesture.Target {
	l := f.List
	if l.Empty() {
		return out
	}
	head := image.Rect(l.Min.X, l.Min.Y, l.Max.X, l.Min.Y+ListHeadH)
	if v.State.Workspace == Bus {
		out = placed(out, TargetErrors, image.Rect(head.Min.X, head.Min.Y, head.Min.X+listKeyW, head.Max.Y), gesture.Button)
	}
	for i := range min(len(v.Measure.Actions), 2) {
		x := head.Max.X - listKeyW*(2-i)
		out = placed(out, TargetsAct[i], image.Rect(x, head.Min.Y, x+listKeyW, head.Max.Y), gesture.Button)
	}
	return placed(out, TargetList, image.Rect(l.Min.X, head.Max.Y, l.Max.X, l.Max.Y), gesture.Grip)
}

// ListRowH is the height of a list's row.
// TRLC-LINKS: REQ-DSO-401
func ListRowH(w Workspace, chosen bool) int {
	switch {
	case w == Measure && chosen:
		return measureTall
	case w == Measure:
		return measureH
	case chosen:
		return packetTall
	}
	return packetH
}

// ListRow is the row of the packets' or measurements' list at a place, from 1,
// 0 none. The chosen row stands as near the middle as the list's ends let it, so
// that the rows need no scrolling of their own.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func ListRow(f *Frame, v *View, at image.Point) int {
	w := v.State.Workspace
	n, chosen := len(v.Bus.Rows), v.Bus.Chosen
	if w == Measure {
		n, chosen = len(v.Measure.Rows), v.Measure.Chosen
	}
	y := at.Y - f.List.Min.Y - ListHeadH
	if !at.In(f.List) || y < 0 || n == 0 {
		return 0
	}
	fit := 1 + max(0, f.List.Dy()-ListHeadH-ListRowH(w, true))/ListRowH(w, false)
	i := min(max(max(chosen, 1)-1-fit/2, 0), max(0, n-fit))
	for ; i < n; i++ {
		h := ListRowH(w, i+1 == chosen)
		if y < h {
			return i + 1
		}
		y -= h
	}
	return 0
}

// drawerTargets appends the open drawer's controls, each row of the full width.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func drawerTargets(r image.Rectangle, v *View, out []gesture.Target) []gesture.Target {
	out = placed(out, TargetClose, image.Rect(r.Min.X, r.Min.Y, r.Min.X+DrawerRowH, r.Min.Y+DrawerTitleH), gesture.Button)
	at := func(y int) image.Rectangle {
		top := r.Min.Y + DrawerTitleH + y*DrawerRowH
		return image.Rect(r.Min.X, top, r.Max.X, top+DrawerRowH)
	}
	if v.Drawer.ID == TargetUndo {
		up := min(len(v.Undo.Undone), MostSteps/2)
		for i := range up {
			out = placed(out, TargetsUndone[i], at(up-1-i), gesture.Button)
		}
		for i := range min(len(v.Undo.Done), MostSteps-up) {
			out = placed(out, TargetsDone[i], at(up+1+i), gesture.Button)
		}
		return out
	}
	if v.Drawer.ID == DrawerFFT && v.State.Workspace == FFT && v.Drawer.Page <= 1 && len(v.FFT.Peaks) > 0 {
		head := at(0)
		out = placed(out, TargetList, image.Rect(head.Min.X, head.Min.Y+PeakHeadH, head.Max.X, head.Min.Y+PeakHeadH+PeakRowH*min(PeakRows, len(v.FFT.Peaks))), gesture.Grip)
	}
	y := 0
	for i := range min(len(v.Drawer.Rows), DrawerRows) {
		out = controlTargets(at(y), &v.Drawer.Rows[i], i, out)
		y += v.Drawer.Rows[i].Height()
	}
	return out
}

// controlTargets appends the buttons of control ct, row i of its drawer, whose
// first place is b.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func controlTargets(b image.Rectangle, ct *Control, i int, out []gesture.Target) []gesture.Target {
	switch ct.Kind {
	case Stepper:
		out = placed(out, TargetsLess[i], image.Rect(b.Min.X, b.Min.Y, b.Min.X+DrawerRowH, b.Max.Y), gesture.Button)
		out = placed(out, TargetsValue[i], image.Rect(b.Min.X+DrawerRowH, b.Min.Y, b.Max.X-DrawerRowH, b.Max.Y), gesture.Grip)
		return placed(out, TargetsMore[i], image.Rect(b.Max.X-DrawerRowH, b.Min.Y, b.Max.X, b.Max.Y), gesture.Button)
	case More:
		return placed(out, TargetsPage[i], b, gesture.Grip)
	case Choice, Action, Remove:
		n := min(len(ct.Options), MostPicks)
		if n == 0 {
			return placed(out, TargetsRow[i], b, gesture.Button)
		}
		cols := n
		if ct.Height() > 1 {
			cols = 2
		}
		w := b.Dx() / cols
		for k := range n {
			x, y := b.Min.X+k%cols*w, b.Min.Y+k/cols*DrawerRowH
			out = placed(out, TargetsPick[i][k], image.Rect(x, y, x+w, y+DrawerRowH), gesture.Button)
		}
		return out
	case Switch, Link:
		return placed(out, TargetsRow[i], b, gesture.Button)
	case Gauge, Text: // nothing to touch
	}
	return out
}
