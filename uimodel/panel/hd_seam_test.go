// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/uimodel/gesture"
	"github.com/labeth/open-dso-core/uimodel/history"
	"github.com/labeth/open-dso-core/uimodel/touchui"
)

// The touch layout's parts were built apart. These tests put them together:
// the view of a real controller, the frame of its state, the grips on it, the
// recogniser, the touch colours and the undo list.

// hdPicture is one picture's view, frame and grips.
type hdPicture struct {
	name  string
	v     *touchui.View
	f     touchui.Frame
	grips []touchui.Grip
}

// hdPictures calls f with the pictures of every workspace, plain, zoomed, in
// Focus and saved, without a drawer and with one, still, panned and squeezed,
// with no cursors, with cursors in time and in volts.
// TRLC-LINKS: REQ-DSO-401
func hdPictures(t *testing.T, f func(t *testing.T, p hdPicture)) int {
	t.Helper()
	r := newHDRig(t)
	r.u.Layout = touchui.LayoutOf
	r.put(toneFrame(""))
	for ch := range 2 {
		set(t, r.c, hdVdivIDs[ch], "1 V")
	}
	set(t, r.c, hdOffsetIDs[1], "-2") // CH2's ground stands below CH1's
	n := 0
	for _, cur := range []string{"Off", "Time", "Volts"} {
		set(t, r.c, hdRowCursors, cur)
		for _, zoom := range []string{"Off", "5x"} {
			r.workspace(touchui.Scope)
			set(t, r.c, hdRowZoom, zoom)
			for ws := touchui.Scope; ws <= touchui.Mask; ws++ {
				r.workspace(ws)
				for bits := range 16 {
					r.u.Drawer, r.u.Focus, r.u.Panned = "", bits&2 != 0, bits&4 != 0
					r.u.Board.NarrowPlane = bits&8 != 0
					if bits&1 != 0 {
						r.u.Drawer = hdDrawTime
					}
					p := hdPicture{v: r.fill()}
					p.f = touchui.LayoutOf(p.v.State)
					p.grips = touchui.GripsOf(&p.f, p.v, nil)
					p.name = fmt.Sprintf("workspace %d, cursors %s, zoom %s, %04b", ws, cur, zoom, bits)
					f(t, p)
					n++
				}
			}
		}
	}
	return n
}

// hdTargets are the picture's targets as the renderer will list them: the
// frame's cells and the cut mark, the drawer, the grips and the plot.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func hdTargets(p *hdPicture) []gesture.Target {
	var out []gesture.Target
	button := func(id string, r image.Rectangle) {
		if !r.Empty() {
			out = append(out, gesture.Target{R: r, ID: id, Area: gesture.Button})
		}
	}
	for i, r := range p.f.HeadCells {
		button(fmt.Sprint("head.", i), r)
	}
	for i, r := range p.f.Cells {
		button(fmt.Sprint("dock.", i), r)
	}
	button("cut", touchui.CutMark(&p.f, p.grips))
	button("drawer", p.f.Drawer)
	for _, g := range p.grips {
		out = append(out, gesture.Target{R: g.R, ID: g.ID, Area: gesture.Grip})
	}
	return append(out, gesture.Target{R: p.f.Plot, ID: "plot", Area: gesture.Plot})
}

// Every grip of every picture can be taken by a finger: a landing on its middle
// and 20 px of way start a drag of it, or of one that lies nearer there. The
// trace that is on, the trigger and the cursors have one each, and the cut mark
// can be tapped whatever stands beside it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-405
func TestHDEveryGripCanBeDragged(t *testing.T) {
	now := time.Unix(1000, 0)
	cuts, drags := 0, map[string]int{}
	n := hdPictures(t, func(t *testing.T, p hdPicture) {
		t.Helper()
		targets := hdTargets(&p)
		play := func(at image.Point, by int) []gesture.Event {
			g := gesture.New()
			now = now.Add(time.Second)
			out := g.Contact(gesture.Contact{At: at, Down: true, Began: true, T: now}, targets, nil)
			for i, end := range []bool{false, true} {
				c := gesture.Contact{At: at.Add(image.Pt(0, by)), Down: !end, T: now.Add(time.Duration(20*(i+1)) * time.Millisecond)}
				out = g.Contact(c, targets, out)
			}
			return out
		}
		for _, g := range p.grips {
			mid := g.R.Min.Add(g.R.Max).Div(2)
			out := play(mid, 20)
			if len(out) != 3 || out[1].Kind != gesture.DragStart || out[2].Kind != gesture.DragEnd {
				t.Fatalf("%s: a drag of %s at %v gave %+v", p.name, g.ID, mid, out)
			}
			got := out[1].Target
			i := slices.IndexFunc(p.grips, func(x touchui.Grip) bool { return x.ID == got })
			if i < 0 || got != g.ID && !mid.In(p.grips[i].R) {
				t.Fatalf("%s: a drag of %s took %s", p.name, g.ID, got)
			}
			drags[got]++
		}
		if m := touchui.CutMark(&p.f, p.grips); !m.Empty() {
			cuts++
			if out := play(m.Min.Add(m.Max).Div(2), 0); len(out) != 2 || out[1].Kind != gesture.Tap || out[1].Target != "cut" {
				t.Fatalf("%s: a tap on the cut mark gave %+v", p.name, out)
			}
		}
		for i := range p.v.Marks {
			if id := p.v.Marks[i].ID; id != "" && !slices.ContainsFunc(p.grips, func(g touchui.Grip) bool { return g.ID == id }) {
				t.Fatalf("%s: the mark %s has no grip", p.name, id)
			}
		}
	})
	for _, id := range []string{
		"ground.1", "ground.2", touchui.GripLevel, touchui.GripPosition, "cursor.a", "cursor.b",
		touchui.GripZoomFrom, touchui.GripZoomTo, touchui.GripZoomWindow, touchui.GripDivider,
	} {
		if drags[id] == 0 {
			t.Errorf("nothing dragged %s", id)
		}
	}
	if cuts == 0 || n != 3*2*5*16 {
		t.Errorf("%d pictures, %d with the cut mark", n, cuts)
	}
}

// The view's window is the part of the time/div's window that the frame's plot
// shows (T1), in every picture.
// TRLC-LINKS: REQ-DSO-404
func TestHDTheWindowIsThePlots(t *testing.T) {
	cut := 0
	hdPictures(t, func(t *testing.T, p hdPicture) {
		t.Helper()
		from, to := p.f.Seen()
		if from == 0 && to > 1-1e-9 {
			return
		}
		cut++
		if share := p.v.Window[1] - p.v.Window[0]; math.Abs(share/(to-from)-hdWhole(t)) > 1e-9 {
			t.Fatalf("%s: the window %v is no %.3f of ten divisions", p.name, p.v.Window, to-from)
		}
	})
	if cut == 0 {
		t.Error("no still picture")
	}
}

// hdWhole is the whole window's part of toneFrame's record.
// TRLC-LINKS: REQ-DSO-404
func hdWhole(t *testing.T) float64 {
	t.Helper()
	r := newHDRig(t)
	v := r.put(toneFrame(""))
	return v.Window[1] - v.Window[0]
}

// Every page of every drawer fits the rows that the layout's drawer has, and
// every colour that a view names is a colour of the touch layout in every
// skin.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-409
func TestHDDrawersAndColoursFit(t *testing.T) {
	named := map[string]bool{}
	drawerH := touchui.LayoutOf(touchui.State{Drawer: true}).Drawer.Dy()
	for _, x := range reachContexts() {
		r := &hdRig{viewRig: rigFor(t, x)}
		r.u.Layout = touchui.LayoutOf
		for ws := touchui.Scope; ws <= touchui.Mask; ws++ {
			r.workspace(ws)
			r.u.Drawer = ""
			hdColours(r.fill(), named)
		}
		for id, def := range hdDrawerDefs {
			for page := 1; page <= max(len(def.pages), 1); page++ {
				d := r.open(id, page)
				rows := 0
				for i := range d.Rows {
					rows += d.Rows[i].Height()
				}
				if rows > touchui.DrawerRows || touchui.DrawerTitleH+rows*touchui.DrawerRowH > drawerH {
					t.Errorf("%s: page %d of %s has %d rows", x.name, page, id, rows)
				}
				hdColours(&r.v, named)
			}
		}
	}
	hdPictures(t, func(t *testing.T, p hdPicture) {
		t.Helper()
		hdColours(p.v, named)
	})
	for _, id := range []string{"math", "ref", "ref-b", "fft-cursor"} { // of results the rig does not have
		named[id] = true
	}
	delete(named, "")
	for name := range named {
		for i := range design.Skins {
			if _, ok := design.TouchColour(i, name); !ok {
				t.Errorf("%s has no colour %q", design.Skins[i].Name, name)
			}
		}
	}
	for _, want := range []string{"bus", "trigger", "chosen", "cursor", "c1"} {
		if !named[want] {
			t.Errorf("no view named %q: %v", want, named)
		}
	}
}

// hdColours notes the colours that v names.
// TRLC-LINKS: REQ-DSO-409
func hdColours(v *touchui.View, named map[string]bool) {
	named[v.Drawer.Colour], named[v.Extra.Colour] = true, true
	for i := range v.Lines {
		named[v.Lines[i].Colour] = true
	}
	for i := range v.Marks {
		named[v.Marks[i].Colour] = true
	}
	for i := range v.Measure.Rows {
		named[v.Measure.Rows[i].Colour] = true
	}
}

// The undo list shows the history's own steps, in its order, both sides of the
// bar, after steps, turns, undo and redo.
// TRLC-LINKS: REQ-DSO-407
func TestHDUndoListOfTheHistory(t *testing.T) {
	r := newHDRig(t)
	h := history.New()
	r.u.History = h
	at := time.Unix(1000, 0)
	check := func(done, undone int) {
		t.Helper()
		v := r.fill()
		d, u := h.Steps()
		if len(d) != done || len(u) != undone {
			t.Fatalf("%d and %d steps, want %d and %d", len(d), len(u), done, undone)
		}
		for _, side := range []struct {
			steps []history.Step
			shown []touchui.UndoStep
		}{{d, v.Undo.Done}, {u, v.Undo.Undone}} {
			if !slices.EqualFunc(side.steps, side.shown, func(s history.Step, x touchui.UndoStep) bool {
				return x == touchui.UndoStep{Name: s.Name, From: s.From, To: s.To}
			}) {
				t.Fatalf("shown %+v of %+v", side.shown, side.steps)
			}
		}
	}
	check(0, 0)
	h.Add(history.Step{Name: "CH2 position", From: "−3.00", To: "−6.00 V", At: at})
	for i := range 3 {
		h.Add(history.Step{Name: "Time/div", From: strconv.Itoa(i), To: strconv.Itoa(i + 1), At: at.Add(time.Duration(i) * 100 * time.Millisecond), Turn: true})
	}
	h.Add(history.Step{Name: "Mode", From: "Auto", To: "Normal", At: at.Add(time.Second)})
	check(3, 0)
	if s := r.v.Undo.Done[1]; s != (touchui.UndoStep{Name: "Time/div", From: "0", To: "3"}) {
		t.Errorf("three turns are %+v", s)
	}
	h.Undo()
	check(2, 1)
	h.BackTo(1)
	check(0, 3)
	h.Redo()
	check(1, 2)
}
