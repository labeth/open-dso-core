// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import "image"

// The screen, 1024 x 600, in pixels. The plot's corner and its 1000 x 480 are
// the FPGA's waveform plane and are not ours to move.
const (
	screenW = 1024
	screenH = 600

	headH  = 50
	plotX  = 19
	plotY  = headH
	dockY  = 530
	planeW = 1000

	// Beside a drawer everything ends at column 823. That one column stays
	// free, so that plot and drawer never touch.
	drawerX  = 824
	besideW  = 804
	besideXE = plotX + besideW

	divisions      = 10 // along the time axis
	divisionsStill = 8  // of them in sight beside a drawer that does not squeeze

	cutW, cutH = 118, 48
)

// tabWs are the tabs' widths: "Measure" needs more room than "Bus".
var tabWs = [...]int{64, 60, 60, 72, 64}

// The head's cells, left to right; the memory cell has what is left, 192.
const (
	runW     = 124
	triggerW = 186
	timeW    = 142
	undoW    = 60
)

// Focus has one row above the plot: four channels, trigger over time in one
// cell, run, and three keys of keyW.
const (
	focusChannelW = 162
	focusTriggerW = 130
	focusRunW     = 66
	keyW          = 60
)

// The saved picture's row: four channels, and the trigger, the time and the
// date in what is left.
const printChannelW = 188

// rulerH is the time ruler's height where the plot is too low to have it on
// the traces.
const rulerH = 18

// The dock's cells.
const (
	toolsW  = 96
	wideW   = 232 // two readings
	narrowW = 186 // one reading; four of them leave the extra cell 184
	offW    = 60  // a channel that is off, beside an extra cell
)

// The rows of the workspaces that share the screen between a plot and
// something else. A plot's height includes its time ruler, a list's the 48 px
// header that is also the divider's grip.
const (
	busPlotH     = 160
	laneH        = 48
	measurePlotH = 188
	zoomTopH     = 104
	zoomBarH     = 48
	fftTopH      = 60
	fftBarH      = 24
)

// How far the divider can be dragged. The plot keeps its ruler (18) and the
// height of one division of the full plot (60), which is also a grip's. The
// list keeps its header (48), the chosen row and one more: 58 and 48 for
// packets, 48 and 48 for measurements.
const (
	leastPlotH    = rulerH + 60
	leastPackets  = 48 + 58 + 48
	leastMeasures = 48 + 48 + 48
)

// LayoutOf is where everything stands in state s. It is the only place that
// asks which DrawerFit applies; DrawerFit's comment has the table.
//
//   - HeadCells, Cells and Cut are the places a finger hits as well as the
//     places that are drawn in. Each is at least 47 px both ways.
//   - Plot is what is in sight. Its traces are laid out over ten times DivPx
//     columns from Plot.Min.X, so the plot shows Plot.Dx()/(10*DivPx) of them:
//     all, or 804 of 1000 when Divisions is 8.
//   - A still plot shows the first 804 columns, Panned the last. Panned is
//     drawn by software on every board: no way is known to make the FPGA draw
//     its plane from another place.
//   - Bar is 48 px in Zoom (factor, Off) and 24 in FFT (span; no target).
//   - An old record (State.Old) is drawn by software on every board, in the
//     same places: it stays the same, so that one picture of it is enough.
//   - Zoom changes Scope and Mask only. Bus and Measure need the rows for
//     their list, and FFT has its own overview.
//   - SplitRow is the screen row of the list's upper edge. Only Bus and
//     Measure have a divider.
//   - In Focus the head holds what is left: Cells has the four channels, in
//     the head, and HeadCells trigger, run, Leave, Picture and Undo. The time
//     stands under the trigger in the trigger's cell. Drawer and Dock are
//     empty. Undo stands where it does in every other state, so that a habitual
//     tap never leaves Focus.
//   - Print is Focus without a key: it is a picture and nothing hits it.
//
// TRLC-LINKS: REQ-DSO-323, REQ-DSO-401, REQ-DSO-402, REQ-DSO-410, REQ-DSO-416
func LayoutOf(s State) Frame {
	f := Frame{Head: image.Rect(0, 0, screenW, headH), Divisions: divisions, Traces: BySoftware}
	if s.Print || s.Focus {
		f.focus(s.Print)
		return f
	}
	f.head()
	f.dock(s.Extra, s.On)

	w := planeW
	if s.Drawer {
		w = besideW
		f.Drawer = image.Rect(drawerX, headH, screenW, dockY)
	}
	f.DivPx = float64(w) / divisions
	f.Plot = image.Rect(plotX, plotY, plotX+w, dockY)
	edge := screenW // where a lane or a list ends
	if s.Drawer {
		edge = besideXE
	}
	switch {
	case s.Workspace == Bus:
		y := split(s.SplitRow, plotY+busPlotH+laneH, plotY+leastPlotH+laneH, dockY-leastPackets)
		f.Plot.Max.Y, f.Ruler = y-laneH, rulerH
		f.Lane = image.Rect(0, y-laneH, edge, y)
		f.List = image.Rect(0, y, edge, dockY)
	case s.Workspace == Measure:
		y := split(s.SplitRow, plotY+measurePlotH, plotY+leastPlotH, dockY-leastMeasures)
		f.Plot.Max.Y, f.Ruler = y, rulerH
		f.List = image.Rect(0, y, edge, dockY)
	case s.Workspace == FFT:
		f.overview(fftTopH, fftBarH)
	case s.Zoom:
		f.overview(zoomTopH, zoomBarH)
	default:
		f.fpga(s)
	}
	return f
}

// split is the row of the divider: def when it was never dragged, else row
// within its limits.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func split(row, def, least, most int) int {
	if row == 0 {
		return def
	}
	return min(max(row, least), most)
}

// overview takes the plot's upper rows for an overview and the bar below it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-416
func (f *Frame) overview(h, bar int) {
	f.Overview = f.Plot
	f.Overview.Max.Y = plotY + h
	f.Bar = image.Rect(0, plotY+h, f.Plot.Max.X, plotY+h+bar)
	f.Plot.Min.Y, f.Ruler = f.Bar.Max.Y, rulerH
}

// fpga settles the states whose traces the FPGA can draw, Scope and Mask at
// full height: who draws, and whether an open drawer squeezes the plot.
// TRLC-LINKS: REQ-DSO-323, REQ-DSO-402, REQ-DSO-416
func (f *Frame) fpga(s State) {
	still := s.Drawer && (s.Fit == Still || !s.Board.NarrowPlane && !s.Board.FastTraces)
	if still {
		f.Divisions = divisionsStill
		f.DivPx = float64(planeW) / divisions
		f.Cut = image.Rect(f.Plot.Max.X-cutW, plotY, f.Plot.Max.X, plotY+cutH)
		if s.Panned {
			f.From = divisions - float64(f.Plot.Dx())/f.DivPx
			f.Cut = image.Rect(plotX, plotY, plotX+cutW, plotY+cutH)
			return
		}
	}
	if !s.OwnColours && !s.Old && (!s.Drawer || still || s.Board.NarrowPlane) {
		f.Traces = ByFPGA
	}
}

// head places the head's cells. They never move.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410, REQ-DSO-416
func (f *Frame) head() {
	x := 0
	for i := range HeadPicture {
		w := 0
		if i < len(tabWs) {
			w = tabWs[i]
		}
		switch i {
		case HeadRun:
			w = runW
		case HeadTrigger:
			w = triggerW
		case HeadTime:
			w = timeW
		case HeadMemory:
			w = screenW - undoW - x
		case HeadUndo:
			w = undoW
		}
		f.HeadCells[i] = image.Rect(x, 0, x+w, headH)
		x += w
	}
	f.Notice = f.HeadCells[HeadMemory]
}

// dock places the dock's cells. Without an extra cell each channel has a slot
// that never moves. With one, a channel that is off shrinks, and the cells
// that are on are wide unless all four are; the extra cell has what is left,
// at least 172. Which cells there are decides, never a value.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410, REQ-DSO-416
func (f *Frame) dock(extra bool, on [4]bool) {
	f.Dock = image.Rect(0, dockY, screenW, screenH)
	f.Wide = !extra || on != [4]bool{true, true, true, true}
	x := 0
	for i := range on {
		w := wideW
		switch {
		case extra && !on[i]:
			w = offW
		case !f.Wide:
			w = narrowW
		}
		f.Cells[i] = image.Rect(x, dockY, x+w, screenH)
		x += w
	}
	if extra {
		f.Cells[CellExtra] = image.Rect(x, dockY, screenW-toolsW, screenH)
	}
	f.Cells[CellTools] = image.Rect(screenW-toolsW, dockY, screenW, screenH)
}

// focus places Focus or the saved picture: the plot to the screen's right and
// lower edge, and one row above it. That row is full: Focus's notice stands on
// the plot, right of where the trigger's tag hangs and left of its level.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410, REQ-DSO-416
func (f *Frame) focus(picture bool) {
	f.Plot = image.Rect(plotX, plotY, screenW, screenH)
	f.DivPx = float64(screenW-plotX) / divisions
	x := 0
	next := func(w int) image.Rectangle {
		x += w
		return image.Rect(x-w, 0, x, headH)
	}
	w := focusChannelW
	if picture {
		w = printChannelW
	}
	for i := range CellExtra {
		f.Cells[i] = next(w)
	}
	if picture {
		f.HeadCells[HeadTrigger] = next(screenW - x)
		return
	}
	f.HeadCells[HeadTrigger] = next(focusTriggerW)
	f.HeadCells[HeadRun] = next(focusRunW)
	f.HeadCells[HeadLeave] = next(keyW)
	f.HeadCells[HeadPicture] = next(keyW)
	f.HeadCells[HeadUndo] = next(keyW)
	const noticeW, free = 294, gripPx + 8 // of the level's grip
	f.Notice = image.Rect(screenW-free-noticeW, plotY+8, screenW-free, plotY+8+headH)
}
