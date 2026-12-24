package touchui

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/labeth/open-dso-core/design"
)

var testScreen = image.Rect(0, 0, 1024, 600)

// The least size of a touch target, 7 mm.
const leastTarget = 47

// The divider as dragged: never, off either end, at the limits and between.
var testSplits = []int{0, -300, 1, 127, 128, 175, 176, 260, 382, 383, 394, 395, 5000}

// everyState calls f with every state there is: 5 workspaces, drawer, Focus,
// zoom, extra cell, the saved picture, a panned plot, 16 channel patterns, both fits, four boards, both kinds of
// skin and the divider's places. A drawer's page, a notice, a choice, which
// result the extra cell holds, the skin's name and the typeface are no part of
// a State, so no frame can depend on them.
// TRLC-LINKS: REQ-DSO-401
func everyState(f func(s State)) int {
	n := 0
	for ws := Scope; ws <= Mask; ws++ {
		for bits := range 1 << 14 {
			b := func(i int) bool { return bits>>i&1 == 1 }
			s := State{
				Workspace: ws, Drawer: b(0), Focus: b(1), Zoom: b(2), Extra: b(3),
				On: [4]bool{b(4), b(5), b(6), b(7)}, OwnColours: b(8),
				Board: Board{NarrowPlane: b(9), FastTraces: b(10)},
			}
			if b(11) {
				s.Fit = Still
			}
			s.Print, s.Panned = b(12), b(13)
			splits := testSplits
			if s.Print || s.Panned { // no part of a divider's rules
				splits = testSplits[:1]
			}
			for _, r := range splits {
				s.SplitRow = r
				f(s)
				n++
			}
		}
	}
	return n
}

type part struct {
	name string
	r    image.Rectangle
}

// areas are the frame's areas that must lie apart.
// TRLC-LINKS: REQ-DSO-401
func areas(f *Frame) []part {
	return []part{
		{"head", f.Head},
		{"overview", f.Overview},
		{"bar", f.Bar},
		{"plot", f.Plot},
		{"lane", f.Lane},
		{"list", f.List},
		{"drawer", f.Drawer},
		{"dock", f.Dock},
	}
}

// cells are the frame's cells that a finger hits.
// TRLC-LINKS: REQ-DSO-401
func cells(f *Frame) []part {
	var out []part
	for i, n := range []string{"tab Scope", "tab Bus", "tab FFT", "tab Measure", "tab Mask", "run", "trigger", "time", "memory", "Undo", "Picture", "Leave"} {
		out = append(out, part{n, f.HeadCells[i]})
	}
	for i, n := range []string{"CH1", "CH2", "CH3", "CH4", "extra", "Tools"} {
		out = append(out, part{n, f.Cells[i]})
	}
	return out
}

// checkFrame is what holds in every state whatever the state is.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func checkFrame(t *testing.T, s State, f *Frame) {
	t.Helper()
	as, cs := areas(f), cells(f)
	for _, list := range [][]part{as, cs} {
		for i, a := range list {
			if a.r.Empty() {
				if a.r != (image.Rectangle{}) {
					t.Errorf("%+v: %s is empty but not zero: %v", s, a.name, a.r)
				}
				continue
			}
			if !a.r.In(testScreen) {
				t.Errorf("%+v: %s %v leaves the screen", s, a.name, a.r)
			}
			if a.r.Dx() < leastTarget || a.r.Dy() < leastTarget && a.name != "bar" { // FFT's is no target
				t.Errorf("%+v: %s %v is under 47 px", s, a.name, a.r)
			}
			for _, b := range list[i+1:] {
				if a.r.Overlaps(b.r) {
					t.Errorf("%+v: %s %v overlaps %s %v", s, a.name, a.r, b.name, b.r)
				}
			}
		}
	}
	for _, c := range cs { // a cell is in the head or in the dock, nowhere else
		if !c.r.Empty() && !c.r.In(f.Head) && !c.r.In(f.Dock) {
			t.Errorf("%+v: %s %v is neither in the head nor in the dock", s, c.name, c.r)
		}
	}
	if f.Plot.Empty() || f.Head.Empty() {
		t.Errorf("%+v: no plot or no head", s)
	}
	if !f.Drawer.Empty() && (f.Plot.Max.X >= f.Drawer.Min.X || f.Overview.Max.X >= f.Drawer.Min.X ||
		f.Lane.Max.X >= f.Drawer.Min.X || f.List.Max.X >= f.Drawer.Min.X) {
		t.Errorf("%+v: something meets the drawer: %+v", s, *f)
	}
	if f.Cut != (image.Rectangle{}) && !f.Cut.In(f.Plot) { // on the plot on purpose
		t.Errorf("%+v: the cut mark %v is not on the plot %v", s, f.Cut, f.Plot)
	}
}

// In every state nothing overlaps, nothing leaves the screen, every target is
// large enough and the drawer lies beside the plot.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func TestLayoutHoldsInEveryState(t *testing.T) {
	n := everyState(func(s State) {
		f := LayoutOf(s)
		checkFrame(t, s, &f)
		if t.Failed() {
			t.FailNow() // one state says enough
		}
	})
	t.Logf("%d states", n)
	if n != 5*4096*(len(testSplits)+3) {
		t.Errorf("%d states", n)
	}
}

// Who draws, how many divisions and how wide: D1's two tables, written out for
// each board and skin.
// TRLC-LINKS: REQ-DSO-402
func TestLayoutFollowsTheSwitch(t *testing.T) {
	type answer struct {
		div    int
		px     float64
		w      int
		traces Drawing
	}
	beside := map[[2]bool]answer{ // NarrowPlane, FastTraces; a skin with the hardware's colours
		{true, true}:   {10, 80.4, 804, ByFPGA},
		{true, false}:  {10, 80.4, 804, ByFPGA},
		{false, true}:  {10, 80.4, 804, BySoftware},
		{false, false}: {8, 100, 804, ByFPGA},
	}
	everyState(func(s State) {
		var want answer
		scope := s.Workspace == Scope || s.Workspace == Mask
		switch {
		case s.Focus || s.Print:
			want = answer{10, 100.5, 1005, BySoftware}
		case scope && !s.Zoom && s.Drawer:
			want = beside[[2]bool{s.Board.NarrowPlane, s.Board.FastTraces}]
			if s.Fit == Still {
				want = beside[[2]bool{false, false}]
			}
		case scope && !s.Zoom:
			want = answer{10, 100, 1000, ByFPGA}
		case s.Drawer:
			want = answer{10, 80.4, 804, BySoftware}
		default:
			want = answer{10, 100, 1000, BySoftware}
		}
		if s.OwnColours || s.Panned && want.div == 8 { // the FPGA cannot draw from another place
			want.traces = BySoftware
		}
		f := LayoutOf(s)
		if got := (answer{f.Divisions, f.DivPx, f.Plot.Dx(), f.Traces}); got != want {
			t.Fatalf("%+v: %+v, want %+v", s, got, want)
		}
		cut := image.Rectangle{}
		if want.div == 8 {
			cut = image.Rect(823-118, 50, 823, 50+48)
			if s.Panned {
				cut = image.Rect(19, 50, 19+118, 50+48)
			}
		}
		if f.Cut != cut {
			t.Fatalf("%+v: the cut mark is at %v, want %v", s, f.Cut, cut)
		}
	})
}

// What the FPGA draws stands where its plane is: from (19,50), 480 rows, over
// 1000 columns or, only on a board that can do it, over 804.
// TRLC-LINKS: REQ-DSO-402
func TestThePlaneStaysWhereTheFPGAHasIt(t *testing.T) {
	everyState(func(s State) {
		f := LayoutOf(s)
		if f.Plot.Min.X != 19 {
			t.Fatalf("%+v: the plot begins at %v", s, f.Plot.Min)
		}
		if f.Traces != ByFPGA {
			return
		}
		if f.Plot.Min.Y != 50 || f.Plot.Dy() != 480 {
			t.Fatalf("%+v: the plane is at %v", s, f.Plot)
		}
		switch w := math.Round(10 * f.DivPx); {
		case w == 1000:
		case w == 804 && s.Board.NarrowPlane:
		default:
			t.Fatalf("%+v: the plane is %v columns wide", s, w)
		}
	})
}

// A skin decides who draws and nothing else, in every skin there is. The
// typeface cannot move anything either: a State has no place for it, and
// LayoutOf can read nothing else, which
// TestTheContractsImportNoOtherPackage holds.
// TRLC-LINKS: REQ-DSO-323
func TestASkinMovesNothing(t *testing.T) {
	everyState(func(s State) {
		own := s
		own.OwnColours = !s.OwnColours
		a, b := LayoutOf(s), LayoutOf(own)
		b.Traces = a.Traces
		if a != b {
			t.Fatalf("%+v: the skin moves something:\n%+v\n%+v", s, a, b)
		}
	})
	if len(design.Skins) == 0 {
		t.Fatal("no skins")
	}
	for i := range design.Skins {
		for ws := Scope; ws <= Mask; ws++ {
			for _, drawer := range []bool{false, true} {
				s := State{Workspace: ws, Drawer: drawer}
				a := LayoutOf(s)
				s.OwnColours = design.Skins[i].OwnTraces()
				b := LayoutOf(s)
				b.Traces = a.Traces
				if a != b {
					t.Errorf("skin %d, %+v: something moved", i, s)
				}
			}
		}
	}
}

// The head's cells stand at the same place in every state but Focus and the
// saved picture, and fill the head without a gap.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func TestHeadCellsAreFixed(t *testing.T) {
	edges := []int{0, 64, 124, 184, 256, 320, 444, 630, 772, 964, 1024}
	everyState(func(s State) {
		if s.Focus || s.Print {
			return
		}
		f := LayoutOf(s)
		for i, r := range f.HeadCells {
			want := image.Rectangle{}
			if i < HeadPicture {
				want = image.Rect(edges[i], 0, edges[i+1], 50)
			}
			if r != want {
				t.Fatalf("%+v: head cell %d is %v, want %v", s, i, r, want)
			}
		}
	})
}

// Undo stands at one place in every state, and nowhere does anything else
// stand there: a tap out of habit never does another thing. A notice stands
// over no key.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func TestUndoHasItsPlaceAlone(t *testing.T) {
	corner := image.Rect(964, 0, 1024, 50)
	everyState(func(s State) {
		f := LayoutOf(s)
		if s.Print {
			if f.HeadCells[HeadUndo] != (image.Rectangle{}) || f.Notice != (image.Rectangle{}) {
				t.Fatalf("%+v: the saved picture has a key or a notice", s)
			}
			return
		}
		if f.HeadCells[HeadUndo] != corner {
			t.Fatalf("%+v: Undo is at %v", s, f.HeadCells[HeadUndo])
		}
		for i, c := range cells(&f) {
			if i != HeadUndo && c.r.Overlaps(corner) {
				t.Fatalf("%+v: %s stands where Undo does", s, c.name)
			}
		}
		room := f.Head
		if s.Focus { // its row is full
			room = f.Plot
		}
		if f.Notice.Dx() < 190 || !f.Notice.In(room) {
			t.Fatalf("%+v: the notice is at %v", s, f.Notice)
		}
		for _, i := range []int{HeadRun, HeadUndo, HeadPicture, HeadLeave} {
			if f.Notice.Overlaps(f.HeadCells[i]) {
				t.Fatalf("%+v: the notice lies over key %d", s, i)
			}
		}
	})
}

// Without an extra cell the channels have four fixed slots, on or off. With
// one, the widths follow from which cells there are; the dock is always full.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func TestDockCells(t *testing.T) {
	everyState(func(s State) {
		if s.Focus || s.Print {
			return
		}
		f := LayoutOf(s)
		on := 0
		for _, o := range s.On {
			if o {
				on++
			}
		}
		if want := !s.Extra || on < 4; f.Wide != want {
			t.Fatalf("%+v: wide is %v", s, f.Wide)
		}
		x := 0
		for i, o := range s.On {
			w := 232
			if s.Extra {
				switch {
				case !o:
					w = 60
				case on == 4:
					w = 186
				}
			}
			if want := image.Rect(x, 530, x+w, 600); f.Cells[i] != want {
				t.Fatalf("%+v: CH%d is %v, want %v", s, i+1, f.Cells[i], want)
			}
			x += w
		}
		if s.Extra {
			want := map[int]int{0: 688, 1: 516, 2: 344, 3: 172, 4: 184}[on]
			if r := f.Cells[CellExtra]; r != image.Rect(x, 530, x+want, 600) {
				t.Fatalf("%+v: the extra cell is %v, want %d wide from %d", s, r, want, x)
			}
			x += want
		} else if f.Cells[CellExtra] != (image.Rectangle{}) {
			t.Fatalf("%+v: an extra cell nobody asked for", s)
		}
		if want := image.Rect(928, 530, 1024, 600); x != 928 || f.Cells[CellTools] != want {
			t.Fatalf("%+v: Tools is %v and the cells before it end at %d", s, f.Cells[CellTools], x)
		}
	})
}

// The divider moves only the plot's foot, the lane and the list; it stops
// where one division and two rows are left, follows the finger in between, and
// other workspaces ignore it.
// TRLC-LINKS: REQ-DSO-401
func TestTheDividerHasLimits(t *testing.T) {
	for _, c := range []struct {
		ws                              Workspace
		least, def, most, lane, listMin int
	}{
		{Bus, 176, 258, 376, 48, 48 + 58 + 48},
		{Measure, 128, 238, 386, 0, 48 + 48 + 48},
	} {
		for row := -10; row <= 700; row++ {
			f := LayoutOf(State{Workspace: c.ws, SplitRow: row})
			want := min(max(row, c.least), c.most)
			if row == 0 {
				want = c.def
			}
			if f.List.Min.Y != want || f.List.Max.Y != 530 || f.Lane.Dy() != c.lane ||
				f.Plot.Max.Y != want-c.lane || c.lane > 0 && f.Lane.Max.Y != want {
				t.Fatalf("workspace %d, divider at %d: %+v", c.ws, row, f)
			}
			if f.Plot.Dy() < 18+60 || f.List.Dy() < c.listMin {
				t.Fatalf("workspace %d, divider at %d: plot %v, list %v", c.ws, row, f.Plot, f.List)
			}
		}
	}
	for _, s := range []State{{}, {Zoom: true}, {Workspace: FFT}, {Workspace: Mask, Drawer: true}, {Workspace: Bus, Focus: true}} {
		a := LayoutOf(s)
		s.SplitRow = 200
		if b := LayoutOf(s); a != b {
			t.Errorf("%+v: the divider moves something where there is none", s)
		}
	}
}

// The strip's window is the part of the record that the plot shows (T1). The
// strip draws View.Window, so the frame has to say how much of the ten
// divisions the plot shows: all when it says ten, and 804 of 1000 when it says
// eight. Checked to one column of the strip, for windows all over the record.
// TRLC-LINKS: REQ-DSO-402
func TestThePlotShowsWhatTheFrameSays(t *testing.T) {
	everyState(func(s State) {
		f := LayoutOf(s)
		share := float64(f.Plot.Dx()) / (10 * f.DivPx)
		want := 1.0
		if f.Divisions == 8 {
			want = 0.804
		}
		if math.Abs(share-want) > 1e-9 || share*10 < float64(f.Divisions)-1e-9 || share*10 >= float64(f.Divisions)+1 {
			t.Fatalf("%+v: %d divisions, but %.4f of ten in sight", s, f.Divisions, share)
		}
		if !f.Overview.Empty() && (f.Overview.Min.X != f.Plot.Min.X || f.Overview.Max.X != f.Plot.Max.X) {
			t.Fatalf("%+v: overview %v and plot %v differ in columns", s, f.Overview, f.Plot)
		}
		strip := float64(f.HeadCells[HeadMemory].Dx())
		for _, ten := range [][2]float64{{0, 1}, {0.3, 0.7}, {0.9, 1}, {0.45, 0.4501}} {
			// the last record place whose column is still on the plot
			last := ten[0] + (ten[1]-ten[0])*float64(f.Plot.Dx()-1)/(10*f.DivPx)
			end := ten[0] + (ten[1]-ten[0])*share
			if d := (end - last) * strip; d < 0 || d > 1 {
				t.Fatalf("%+v: the strip's window ends %.2f columns after the plot", s, d)
			}
		}
	})
}

// The drawer's cross stands at the drawer's left end, 52 x 48. It never
// touches Undo and is more than a finger away from it.
// TRLC-LINKS: REQ-DSO-401
func TestCloseIsFarFromUndo(t *testing.T) {
	everyState(func(s State) {
		f := LayoutOf(s)
		if f.Drawer.Empty() {
			if s.Drawer && !s.Focus && !s.Print {
				t.Fatalf("%+v: no drawer", s)
			}
			return
		}
		if f.Drawer != image.Rect(824, 50, 1024, 530) {
			t.Fatalf("%+v: the drawer is at %v", s, f.Drawer)
		}
		if gap := f.HeadCells[HeadUndo].Min.X - (f.Drawer.Min.X + 52); gap < 60 {
			t.Fatalf("%+v: %d px from Close to Undo", s, gap)
		}
	})
}

// Focus ends every other wish: nothing else in the state changes its frame. Its
// row is the one of picture 31 with Undo at the right end.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func TestFocusEndsEveryOtherWish(t *testing.T) {
	want := Frame{
		Head: image.Rect(0, 0, 1024, 50), Plot: image.Rect(19, 50, 1024, 600),
		Divisions: 10, DivPx: 100.5, Traces: BySoftware,
	}
	for i := range 4 {
		want.Cells[i] = image.Rect(162*i, 0, 162*(i+1), 50)
	}
	want.HeadCells[HeadTrigger] = image.Rect(648, 0, 778, 50)
	want.HeadCells[HeadRun] = image.Rect(778, 0, 844, 50)
	want.HeadCells[HeadLeave] = image.Rect(844, 0, 904, 50)
	want.HeadCells[HeadPicture] = image.Rect(904, 0, 964, 50)
	want.HeadCells[HeadUndo] = image.Rect(964, 0, 1024, 50)
	want.Notice = image.Rect(662, 58, 956, 108)
	picture := Frame{Head: want.Head, Plot: want.Plot, Divisions: 10, DivPx: 100.5, Traces: BySoftware}
	for i := range 4 {
		picture.Cells[i] = image.Rect(188*i, 0, 188*(i+1), 50)
	}
	picture.HeadCells[HeadTrigger] = image.Rect(752, 0, 1024, 50)
	everyState(func(s State) {
		switch f := LayoutOf(s); {
		case s.Print && f != picture:
			t.Fatalf("%+v: %+v, want %+v", s, f, picture)
		case s.Focus && !s.Print && f != want:
			t.Fatalf("%+v: %+v, want %+v", s, f, want)
		}
	})
}

// Zoom divides the plot of Scope and Mask and changes no other workspace.
// TRLC-LINKS: REQ-DSO-401
func TestZoomIsForScopeAndMask(t *testing.T) {
	everyState(func(s State) {
		if s.Focus || s.Print || !s.Zoom {
			return
		}
		off := s
		off.Zoom = false
		same := LayoutOf(s) == LayoutOf(off)
		if want := s.Workspace != Scope && s.Workspace != Mask; same != want {
			t.Fatalf("%+v: zoom changes nothing: %v", s, same)
		}
	})
}

// REQ-DSO-416 for the layout: not one allocation, in any state.
// TRLC-LINKS: REQ-DSO-416
func TestLayoutAllocatesNothing(t *testing.T) {
	var states []State
	everyState(func(s State) {
		if s.SplitRow == 0 || s.SplitRow == 260 {
			states = append(states, s)
		}
	})
	sum := 0
	if n := testing.AllocsPerRun(3, func() {
		for _, s := range states {
			f := LayoutOf(s)
			sum += f.Plot.Dx()
		}
	}); n != 0 || sum == 0 {
		t.Errorf("%v allocations over %d states", n, len(states))
	}
}

// Whatever numbers a State holds, a frame holds together.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func FuzzLayoutOf(f *testing.F) {
	f.Add(uint8(1), uint16(0), 0, uint8(0))
	f.Add(uint8(200), uint16(0xffff), math.MinInt, uint8(9))
	f.Add(uint8(3), uint16(1), math.MaxInt, uint8(1))
	f.Fuzz(func(t *testing.T, ws uint8, bits uint16, row int, fit uint8) {
		b := func(i int) bool { return bits>>i&1 == 1 }
		s := State{
			Workspace: Workspace(ws), Drawer: b(0), Focus: b(1), Zoom: b(2), Extra: b(3),
			On: [4]bool{b(4), b(5), b(6), b(7)}, OwnColours: b(8), SplitRow: row, Fit: DrawerFit(fit),
			Board: Board{NarrowPlane: b(9), FastTraces: b(10)},
		}
		fr := LayoutOf(s)
		checkFrame(t, s, &fr)
		if ws > uint8(Mask) { // an unknown workspace is Scope
			s.Workspace = Scope
			if fr != LayoutOf(s) {
				t.Errorf("workspace %d differs from Scope", ws)
			}
		}
	})
}

// shot is one of the design's pictures: its state, and the places read from
// the design's text.
type shot struct {
	name                  string
	s                     State
	overview, plot, lane  image.Rectangle
	list, extra, lastOnCh image.Rectangle
}

// shots are all of the design's pictures at the size of the screen. The
// pictures show a board that can squeeze.
// TRLC-LINKS: REQ-DSO-401
func shots() []shot {
	all := [4]bool{true, true, true, true}
	one, two := [4]bool{true}, [4]bool{true, true}
	sq := Board{NarrowPlane: true}
	r := image.Rect
	none := image.Rectangle{}
	full, beside := r(19, 50, 1019, 530), r(19, 50, 823, 530)
	ch4, ch4n, ex4 := r(696, 530, 928, 600), r(558, 530, 744, 600), r(744, 530, 928, 600)
	ch2, exBus := r(232, 530, 464, 600), r(584, 530, 928, 600)

	var out []shot
	add := func(s shot, names ...string) {
		s.s.Board = sq
		for _, n := range names {
			s.name = n
			out = append(out, s)
		}
	}
	add(shot{s: State{On: all}, plot: full, lastOnCh: ch4}, "01_scope", "02_drag", "34_busy", "39_saved")
	add(shot{s: State{On: all, Drawer: true}, plot: beside, lastOnCh: ch4},
		"03_channel", "04_keypad", "05_readings", "06_undo", "07_trigger", "08_trigger_type", "09_pulse", "10_pulse2",
		"11_time", "12_delay", "13_acquire", "14_tools", "35_error", "36_channel2", "38_setups",
		"skin_day_channel", "skin_day_error", "skin_contrast_channel", "skin_contrast_error", "skin_birch_serif_channel",
		"skin_copper_channel", "skin_mono_channel", "skin_serif_channel")
	add(shot{s: State{On: all, Drawer: true, Extra: true}, plot: beside, extra: ex4, lastOnCh: ch4n},
		"15_math", "16_reference", "29_cursors", "42_cursors_rest", "skin_day_cursors")
	add(shot{s: State{On: all, Extra: true}, plot: full, extra: ex4, lastOnCh: ch4n}, "30_cursors_closed")
	add(shot{
		s: State{Workspace: Bus, On: two, Extra: true}, plot: r(19, 50, 1019, 210), lane: r(0, 210, 1024, 258),
		list: r(0, 258, 1024, 530), extra: exBus, lastOnCh: ch2,
	},
		"17_bus", "18_bus_error", "41_errors_only", "skin_day_bus", "skin_contrast_bus", "skin_birch_serif_bus",
		"skin_copper_bus", "skin_mono_bus", "skin_serif_bus")
	busBeside := shot{
		s: State{Workspace: Bus, On: two, Drawer: true, Extra: true}, plot: r(19, 50, 823, 210),
		lane: r(0, 210, 823, 258), list: r(0, 258, 823, 530), extra: exBus, lastOnCh: ch2,
	}
	add(busBeside, "19_bus_i2c")
	busBeside.s.Extra, busBeside.extra = false, none
	add(busBeside, "20_bus_spi", "21_bus_uart", "22_bus_none")
	add(shot{s: State{Workspace: Measure, On: all}, plot: r(19, 50, 1019, 238), list: r(0, 238, 1024, 530), lastOnCh: ch4},
		"23_measure", "skin_birch_serif_measure", "skin_copper_measure", "skin_mono_measure", "skin_serif_measure")
	add(shot{
		s: State{Workspace: Measure, On: all, Drawer: true}, plot: r(19, 50, 823, 238), list: r(0, 238, 823, 530),
		lastOnCh: ch4,
	}, "37_measure_add")
	add(shot{
		s: State{Workspace: FFT, On: one, Drawer: true, Extra: true}, overview: r(19, 50, 823, 110),
		plot: r(19, 134, 823, 530), extra: r(412, 530, 928, 600), lastOnCh: r(0, 530, 232, 600),
	},
		"24_fft", "skin_day_fft", "skin_contrast_fft")
	add(shot{
		s: State{Workspace: Mask, On: [4]bool{false, true}, Drawer: true, Extra: true}, plot: beside,
		extra: r(412, 530, 928, 600), lastOnCh: r(60, 530, 292, 600),
	},
		"25_mask_none", "26_mask_run", "27_mask_fail", "40_mask_build")
	add(shot{s: State{On: all, Zoom: true}, overview: r(19, 50, 1019, 154), plot: r(19, 202, 1019, 530), lastOnCh: ch4}, "28_zoom")
	add(shot{s: State{On: all, Focus: true}, plot: r(19, 50, 1024, 600), lastOnCh: r(486, 0, 648, 50)}, "31_focus")
	add(shot{s: State{On: all, Print: true}, plot: r(19, 50, 1024, 600), lastOnCh: r(564, 0, 752, 50)}, "32_print")
	add(shot{s: State{On: one}, plot: full, lastOnCh: r(0, 530, 232, 600)}, "33_first")
	add(shot{s: State{On: all, Drawer: true, Fit: Still}, plot: beside, lastOnCh: ch4}, "fallback_still")
	return out
}

// Each picture of the design has the places that the design's text gives it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402
func TestLayoutOfTheDesignsPictures(t *testing.T) {
	for _, p := range shots() {
		f := LayoutOf(p.s)
		last := image.Rectangle{}
		for i, on := range p.s.On {
			if on {
				last = f.Cells[i]
			}
		}
		got := shot{p.name, p.s, f.Overview, f.Plot, f.Lane, f.List, f.Cells[CellExtra], last}
		if got != p {
			t.Errorf("%s:\n%+v, want\n%+v", p.name, got, p)
		}
	}
}

// TestLayoutOverThePictures draws each frame as outlines over the design's
// picture, for the eye. It needs the pictures, which are not in this
// repository: TOUCHUI_SHOTS is their directory, TOUCHUI_OVERLAYS where the
// result goes.
// TRLC-LINKS: REQ-DSO-401
func TestLayoutOverThePictures(t *testing.T) {
	from, to := os.Getenv("TOUCHUI_SHOTS"), os.Getenv("TOUCHUI_OVERLAYS")
	if from == "" || to == "" {
		t.Skip("TOUCHUI_SHOTS and TOUCHUI_OVERLAYS are not set")
	}
	for _, p := range shots() {
		r, err := os.Open(filepath.Join(from, p.name+".png"))
		if err != nil {
			t.Error(err)
			continue
		}
		src, err := png.Decode(r)
		_ = r.Close()
		if err != nil {
			t.Errorf("%s: %v", p.name, err)
			continue
		}
		if src.Bounds() != testScreen {
			t.Errorf("%s is %v", p.name, src.Bounds())
			continue
		}
		dst := image.NewRGBA(testScreen)
		draw.Draw(dst, testScreen, src, image.Point{}, draw.Src)
		f := LayoutOf(p.s)
		for _, a := range areas(&f) {
			outline(dst, a.r, color.RGBA{255, 0, 0, 255})
		}
		for _, c := range cells(&f) {
			outline(dst, c.r, color.RGBA{0, 255, 0, 255})
		}
		outline(dst, f.Cut, color.RGBA{255, 160, 0, 255})
		w, err := os.Create(filepath.Join(to, p.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(w, dst); err != nil {
			t.Error(err)
		}
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}
}

// outline draws the first and last rows and columns of r.
// TRLC-LINKS: REQ-DSO-401
func outline(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	for x := r.Min.X; x < r.Max.X; x++ {
		dst.SetRGBA(x, r.Min.Y, c)
		dst.SetRGBA(x, r.Max.Y-1, c)
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		dst.SetRGBA(r.Min.X, y, c)
		dst.SetRGBA(r.Max.X-1, y, c)
	}
}
