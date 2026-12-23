// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import (
	"image"

	"github.com/labeth/open-dso-core/uimodel/gesture"
)

// Where things stand in the list of packets or measurements. The renderer
// draws here and a finger hits here, so that neither can be moved alone.

// The rows of a list: its header, and below it rows of one height, but for the
// chosen one, which is taller.
const (
	ListHeadH = 48

	packetH     = 42
	packetTall  = 58
	measureH    = 40
	measureTall = 48
)

// The keys in a list, from its right edge.
const (
	listEdge   = 14  // free at the right
	errorsW    = 104 // "Errors only"
	rowKeyW    = 116 // a key of the chosen packet
	rowKeyGap  = 4
	removeW    = 98
	addW       = 70
	resetW     = 100
	fullListW  = 1000 // a list this wide has no drawer beside it
	detectX    = 40
	detectDown = 133
	detectW    = 184
	detectH    = 56
)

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

// listed is how many rows v's list has, and the chosen one's place, from 1.
// TRLC-LINKS: REQ-DSO-401
func (v *View) listed() (n, chosen int) {
	if v.State.Workspace == Measure {
		return len(v.Measure.Rows), v.Measure.Chosen
	}
	return len(v.Bus.Rows), v.Bus.Chosen
}

// listAt is where the rows begin: the chosen row, 1 when none is chosen, and
// its upper edge. A packet has one place, so that its keys never move from
// under a finger: rows are missing above the first one and below the last. The
// measurements stay together: their chosen row is as near the middle as the
// list's ends let it. Either way the rows need no scrolling of their own.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403, REQ-DSO-413
func listAt(f *Frame, v *View) (row, y int) {
	w := v.State.Workspace
	n, chosen := v.listed()
	fit := 1 + max(0, f.List.Dy()-ListHeadH-ListRowH(w, true))/ListRowH(w, false)
	row, above := max(chosen, 1), fit/2
	if w == Measure {
		above = row - 1 - min(max(row-1-fit/2, 0), max(0, n-fit))
	}
	return row, f.List.Min.Y + ListHeadH + above*ListRowH(w, false)
}

// ListFirst is the first row in sight, from 1, 0 none.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func ListFirst(f *Frame, v *View) int {
	if n, _ := v.listed(); n == 0 || f.List.Empty() {
		return 0
	}
	row, y := listAt(f, v)
	return max(1, row-(y-f.List.Min.Y-ListHeadH)/ListRowH(v.State.Workspace, false))
}

// ListRowBox is the place of row n, from 1, cut at the list's foot; empty: the
// row is not in sight.
// TRLC-LINKS: REQ-DSO-401
func ListRowBox(f *Frame, v *View, n int) image.Rectangle {
	w := v.State.Workspace
	total, chosen := v.listed()
	if f.List.Empty() || n < 1 || n > total {
		return image.Rectangle{}
	}
	row, y := listAt(f, v)
	y += (n - row) * ListRowH(w, false)
	if chosen > 0 && n > row {
		y += ListRowH(w, true) - ListRowH(w, false)
	}
	if y < f.List.Min.Y+ListHeadH {
		return image.Rectangle{}
	}
	return image.Rect(f.List.Min.X, y, f.List.Max.X, y+ListRowH(w, n == chosen)).Intersect(f.List)
}

// ListRow is the row of the packets' or measurements' list at a place, from 1,
// 0 none.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func ListRow(f *Frame, v *View, at image.Point) int {
	n, _ := v.listed()
	first := ListFirst(f, v)
	if first == 0 || !at.In(f.List) {
		return 0
	}
	for i := first; i <= n; i++ {
		switch b := ListRowBox(f, v, i); {
		case b.Empty():
			return 0
		case at.In(b):
			return i
		}
	}
	return 0
}

// ErrorsKey is the switch "Errors only" in the packets' header. There is none
// without packets.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413
func ErrorsKey(f *Frame, v *View) image.Rectangle {
	l := f.List
	if l.Empty() || v.State.Workspace != Bus || v.Bus.Total == 0 {
		return image.Rectangle{}
	}
	return image.Rect(l.Max.X-listEdge-errorsW, l.Min.Y, l.Max.X-listEdge, l.Min.Y+ListHeadH)
}

// ListActions are the keys of the list on the screen: Bus.Actions or
// Measure.Actions.
// TRLC-LINKS: REQ-DSO-401
func ListActions(v *View) []Control {
	switch v.State.Workspace {
	case Bus:
		return v.Bus.Actions
	case Measure:
		return v.Measure.Actions
	case Scope, FFT, Mask:
	}
	return nil
}

// ListKey is the place of key i of ListActions, from 0; empty: it has none now.
//
//   - Bus: the chosen packet's keys stand in its row, the last always at the
//     right; beside a drawer there is room for the last two. Without a packet
//     the one key, Auto-detect, stands below the words.
//   - Measure: the first, Remove, stands in the chosen row, the others,
//     "Reset statistics" and Add, in the header. Beside a drawer there is room
//     for the figures only.
//
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-413, REQ-DSO-414
func ListKey(f *Frame, v *View, i int) image.Rectangle {
	l, n := f.List, len(ListActions(v))
	if l.Empty() || i < 0 || i >= n {
		return image.Rectangle{}
	}
	right := l.Max.X - listEdge
	rows, chosen := v.listed()
	row := ListRowBox(f, v, chosen)
	if v.State.Workspace == Measure {
		if l.Dx() < fullListW {
			return image.Rectangle{}
		}
		head := func(x, w int) image.Rectangle { return image.Rect(x, l.Min.Y, x+w, l.Min.Y+ListHeadH) }
		switch i {
		case 0:
			return image.Rect(right-removeW, row.Min.Y, right, row.Max.Y)
		case 1:
			return head(right-addW-rowKeyGap-resetW, resetW)
		case 2:
			return head(right-addW, addW)
		}
		return image.Rectangle{}
	}
	if rows == 0 {
		y := min(l.Min.Y+detectDown, l.Max.Y-detectH-4)
		return image.Rect(l.Min.X+detectX, y, l.Min.X+detectX+detectW, y+detectH)
	}
	most := 3
	if l.Dx() < fullListW {
		most = 2
	}
	k := n - 1 - i // from the right
	if k >= most || row.Empty() {
		return image.Rectangle{}
	}
	x := right - k*(rowKeyW+rowKeyGap)
	return image.Rect(x-rowKeyW, row.Min.Y+4, x, row.Max.Y-4)
}

// listTargets appends a list's keys, the list and the lane of bytes above it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-413, REQ-DSO-414
func listTargets(f *Frame, v *View, out []gesture.Target) []gesture.Target {
	l := f.List
	if l.Empty() {
		return out
	}
	out = placed(out, TargetErrors, ErrorsKey(f, v), gesture.Button)
	for i := range min(len(ListActions(v)), len(TargetsAct)) {
		out = placed(out, TargetsAct[i], ListKey(f, v, i), gesture.Button)
	}
	if v.State.Workspace == Bus && len(v.Bus.Rows) > 0 {
		out = placed(out, TargetLane, f.Lane, gesture.Button)
	}
	return placed(out, TargetList, image.Rect(l.Min.X, l.Min.Y+ListHeadH, l.Max.X, l.Max.Y), gesture.Grip)
}
