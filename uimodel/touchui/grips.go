// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import (
	"image"
	"math"
)

// The ids of the grips that are not a mark's own (Mark.ID).
const (
	GripLevel      = "trig.level"
	GripPosition   = "trig.pos"
	GripDivider    = "divider"
	GripZoomFrom   = "zoom.from"
	GripZoomTo     = "zoom.to"
	GripZoomWindow = "zoom.window"
)

// gripGrounds are the channels' ground marks.
var gripGrounds = [4]string{"ground.1", "ground.2", "ground.3", "ground.4"}

// gripPx is a grip's target, both ways: 9 mm, for what moves under a finger.
const gripPx = 60

// cutRows is how many places the cut mark has one below the other.
const cutRows = 7

// Grip is a thing on the screen that a finger can drag.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
type Grip struct {
	ID string
	At image.Point     // what it marks: the ground's row, the trigger's column
	R  image.Rectangle // its target
}

// Seen is the part of the ten time divisions that the plot shows, from and to:
// 0 and 1, but beside a drawer that does not squeeze. View.Window is this part
// of the window that the time/div sets.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-404
func (f *Frame) Seen() (from, to float64) {
	if f.DivPx <= 0 {
		return 0, 1
	}
	from = f.From / divisions
	return from, from + float64(f.Plot.Dx())/(divisions*f.DivPx)
}

// LevelY is the row of a level, in divisions above the centre line.
// TRLC-LINKS: REQ-DSO-401
func (f *Frame) LevelY(div float64) int {
	h := float64(f.Plot.Dy() - f.Ruler)
	return f.Plot.Min.Y + int(h/2-clampTo(div, 1000)*h/divisionsV+.5)
}

// TimeX is the column of a place in the record; window is View.Window, or
// View.Zoomed for the plot of a zoom.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-404
func (f *Frame) TimeX(part float64, window [2]float64) int {
	return column(f.Plot, part, window)
}

// column is where in r a place of the record is when r shows window.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-404
func column(r image.Rectangle, part float64, window [2]float64) int {
	w := window[1] - window[0]
	if !(w > 0) {
		return r.Min.X
	}
	return r.Min.X + int(clampTo((part-window[0])/w, 1000)*float64(r.Dx())+.5)
}

// divisionsV is the plot's height in divisions.
const divisionsV = 8

// clampTo keeps v within most of 0, and makes 0 of no number.
// TRLC-LINKS: REQ-DSO-401
func clampTo(v, most float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, -most), most)
}

// GripsOf appends to out what can be dragged in v, whose frame is f: the
// grounds of the channels that are on, the trigger's level and place, the marks
// with an ID, the zoom's window and the divider. Renderer and hit test both
// take it from here. It allocates nothing while out has room.
//
//   - A grip that lies off the plot stands at its edge; At then is where it
//     stands, so that a finger always finds it.
//   - Of two grips at one place the first in the list wins, the selected
//     channel's before the others'. Of grips that overlap the nearest wins,
//     which is the recogniser's part.
//   - The FFT's plot has no grounds and no trigger, in Focus neither. Its
//     markers are taken at the level they mark (specGrip).
//   - Maths and references have a tag at their zero (Line.Badge), below the
//     channels'. A tap opens their drawer; they have no position to drag.
//
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405, REQ-DSO-416
func GripsOf(f *Frame, v *View, out []Grip) []Grip {
	s := &v.State
	if s.Print || f.Plot.Empty() {
		return out
	}
	p := f.Plot
	win := v.Window
	if s.Zoom && !f.Overview.Empty() {
		win = v.Zoomed
	}
	low := p.Max.Y - rulerH // flags stand above the ruler, wherever it is
	if s.Workspace != FFT {
		for i := range v.Channels {
			ch := i // the selected first, the others in order
			switch sel := min(max(v.Selected, 0), len(v.Channels)-1); {
			case i == 0:
				ch = sel
			case i <= sel:
				ch = i - 1
			}
			if s.On[ch] {
				out = append(out, gripAt(gripGrounds[ch], image.Pt(0, f.LevelY(v.Channels[ch].Ground)), image.Rect(0, p.Min.Y, gripPx, p.Max.Y)))
			}
		}
		for i := range v.Lines {
			if l := &v.Lines[i]; l.Badge != "" {
				out = append(out, gripAt(l.ID, image.Pt(0, f.LevelY(l.Ground)), image.Rect(0, p.Min.Y, gripPx, p.Max.Y)))
			}
		}
		if y, ok := v.levelRow(f); ok {
			out = append(out, gripAt(GripLevel, image.Pt(p.Max.X, y), image.Rect(p.Max.X-gripPx, p.Min.Y, p.Max.X, p.Max.Y)))
		}
		out = append(out, gripAt(GripPosition, image.Pt(f.TimeX(v.Trigger.At, win), p.Min.Y), image.Rect(p.Min.X, p.Min.Y, p.Max.X, p.Min.Y+gripPx)))
	}
	for i := range v.Marks {
		m := &v.Marks[i]
		if m.ID == "" {
			continue
		}
		if s.Workspace == FFT {
			out = append(out, specGrip(f, m))
			continue
		}
		if m.Axis == LevelAxis { // left of the trigger's level
			out = append(out, gripAt(m.ID, image.Pt(p.Max.X-gripPx, f.LevelY(m.From[1])), image.Rect(p.Max.X-2*gripPx, p.Min.Y, p.Max.X-gripPx, p.Max.Y)))
			continue
		}
		out = append(out, gripAt(m.ID, image.Pt(f.TimeX(m.From[0], win), low), image.Rect(p.Min.X, low-gripPx, p.Max.X, low)))
	}
	if s.Zoom && !f.Overview.Empty() {
		o := f.Overview
		from, to := column(o, v.Zoomed[0], v.Window), column(o, v.Zoomed[1], v.Window)
		mid := (o.Min.Y + o.Max.Y) / 2
		out = append(out,
			gripAt(GripZoomFrom, image.Pt(from-gripPx/2, mid), o),
			gripAt(GripZoomTo, image.Pt(to+gripPx/2, mid), o))
		w := gripAt(GripZoomWindow, image.Pt((from+to)/2, mid), o)
		w.R = w.R.Union(image.Rect(from, o.Min.Y, to, o.Max.Y).Intersect(o))
		out = append(out, w)
	}
	if !f.List.Empty() { // the pill in the middle of the list's header
		x := (f.List.Min.X + f.List.Max.X) / 2
		out = append(out, Grip{GripDivider, image.Pt(x, f.List.Min.Y), image.Rect(x-100, f.List.Min.Y, x+100, f.List.Min.Y+48)})
	}
	return out
}

// levelRow is the row of the trigger's level; false when it has none.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func (v *View) levelRow(f *Frame) (int, bool) {
	l := &v.Trigger.Level
	if l.ID == "" || l.Why != "" || v.Trigger.Source < 0 || v.Trigger.Source >= len(v.Channels) {
		return 0, false
	}
	ch := &v.Channels[v.Trigger.Source]
	if !(ch.Scale.V > 0) {
		return 0, false
	}
	d := l.V / ch.Scale.V
	if ch.Invert {
		d = -d
	}
	return f.LevelY(ch.Ground + d), true
}

// gripAt is a grip of gripPx about at, moved into room.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func gripAt(id string, at image.Point, room image.Rectangle) Grip {
	at.X = min(max(at.X, room.Min.X), room.Max.X)
	at.Y = min(max(at.Y, room.Min.Y), room.Max.Y)
	x := max(min(at.X-gripPx/2, room.Max.X-gripPx), room.Min.X)
	y := max(min(at.Y-gripPx/2, room.Max.Y-gripPx), room.Min.Y)
	return Grip{id, at, image.Rect(x, y, x+gripPx, y+gripPx)}
}

// CutMark is where the mark "2 div hidden" stands among the grips of the
// picture: at Frame.Cut, or at the next place down the plot's edge, or beside
// that column, that no grip needs. The mark makes room and never the grip: what
// a finger may be holding is not taken from it, and both can always be hit.
// It is empty when nothing is hidden.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-405
func CutMark(f *Frame, grips []Grip) image.Rectangle {
	if f.Cut.Empty() {
		return image.Rectangle{}
	}
	in := 2 * gripPx // towards the plot's middle, clear of what stands at the edge
	if f.Cut.Max.X == f.Plot.Max.X {
		in = -in
	}
	step := (f.Plot.Dy() - f.Cut.Dy()) / cutRows
	for _, x := range [2]int{0, in} {
		for row := range cutRows {
			r := f.Cut.Add(image.Pt(x, row*step))
			if free(r, grips) {
				return r
			}
		}
	}
	return f.Cut
}

// free reports whether no grip lies under r.
// TRLC-LINKS: REQ-DSO-402, REQ-DSO-405
func free(r image.Rectangle, grips []Grip) bool {
	for i := range grips {
		if grips[i].R.Overlaps(r) {
			return false
		}
	}
	return true
}
