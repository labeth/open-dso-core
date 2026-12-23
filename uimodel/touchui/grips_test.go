// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import (
	"image"
	"math"
	"math/rand/v2"
	"testing"
)

// gripView is a view of state s with everything on it that can be dragged,
// at places that rnd chooses, off the plot too.
// TRLC-LINKS: REQ-DSO-401
func gripView(rnd *rand.Rand, s State) *View {
	at := func(from, to float64) float64 { return from + rnd.Float64()*(to-from) }
	v := &View{State: s, Selected: rnd.IntN(4), Window: [2]float64{.2, .7}}
	f := LayoutOf(s)
	from, to := f.Seen()
	v.Window = [2]float64{.2 + .5*from, .2 + .5*to}
	z := at(.2, .65)
	v.Zoomed = [2]float64{z, z + at(.001, .05)}
	for i := range v.Channels {
		v.Channels[i].Scale.V, v.Channels[i].Ground = 1, at(-5, 5)
	}
	v.Trigger = Trigger{Source: rnd.IntN(4), Level: Value{ID: "trig.level", V: at(-6, 6)}, At: at(-.2, 1.2)}
	if n := rnd.IntN(3); n > 0 {
		for i, id := range []string{"cursor.a", "cursor.b"} {
			m := Mark{ID: id, From: [2]float64{at(0, 1), at(-5, 5)}}
			if n == 2 {
				m.Axis = LevelAxis
			}
			v.Marks = append(v.Marks, m)
			_ = i
		}
		v.Marks = append(v.Marks, Mark{Text: "Rise time"})
	}
	return v
}

// In every state each grip has its full target on the screen, on no key and in
// no drawer, and the cut mark stands clear of all of them, large enough to be
// tapped: neither takes a finger from the other.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-405
func TestGripsAndTheCutMark(t *testing.T) {
	rnd := rand.New(rand.NewPCG(4, 7))
	var room []Grip
	moved := 0
	everyState(func(s State) {
		f, v := LayoutOf(s), gripView(rnd, s)
		room = GripsOf(&f, v, room[:0])
		seen := map[string]bool{}
		for _, g := range room {
			if seen[g.ID] {
				t.Fatalf("%+v: %s twice", s, g.ID)
			}
			seen[g.ID] = true
			if g.R.Dx() < leastTarget || g.R.Dy() < leastTarget || !g.R.In(testScreen) {
				t.Fatalf("%+v: %s has %v", s, g.ID, g.R)
			}
			for _, c := range append(cells(&f), part{"drawer", f.Drawer}, part{"bar", f.Bar}, part{"lane", f.Lane}) {
				if g.R.Overlaps(c.r) {
					t.Fatalf("%+v: %s %v lies over %s %v", s, g.ID, g.R, c.name, c.r)
				}
			}
		}
		// what is there has its grip
		ground := !s.Print && (s.Workspace != FFT || s.Focus)
		for i, on := range s.On {
			if seen[gripGrounds[i]] != (on && ground) {
				t.Fatalf("%+v: channel %d has a grip: %v", s, i+1, seen[gripGrounds[i]])
			}
		}
		if seen[GripLevel] != ground || seen[GripPosition] != ground ||
			seen[GripDivider] != !f.List.Empty() || seen[GripZoomFrom] != (!s.Print && s.Zoom && !f.Overview.Empty()) {
			t.Fatalf("%+v: grips %v", s, seen)
		}
		if s.Print && len(room) != 0 {
			t.Fatalf("a saved picture has grips")
		}
		m := CutMark(&f, room)
		if (f.Divisions == 8) != !m.Empty() {
			t.Fatalf("%+v: the cut mark is %v", s, m)
		}
		if m.Empty() {
			return
		}
		if m != f.Cut {
			moved++
		}
		if m.Size() != f.Cut.Size() || !m.In(f.Plot) || !free(m, room) {
			t.Fatalf("%+v: the cut mark %v among %+v", s, m, room)
		}
	})
	if moved == 0 {
		t.Error("the mark never had to make room")
	}
}

// Of two grounds at one place the selected channel's comes first.
// TRLC-LINKS: REQ-DSO-401
func TestTheSelectedGripIsFirst(t *testing.T) {
	for sel := range 4 {
		v := View{State: State{On: [4]bool{true, true, true, true}}, Selected: sel}
		f := LayoutOf(v.State)
		g := GripsOf(&f, &v, nil)
		seen := map[string]bool{}
		for _, x := range g[:4] {
			seen[x.ID] = true
		}
		if g[0].ID != gripGrounds[sel] || len(seen) != 4 {
			t.Errorf("channel %d selected: %+v", sel+1, g[:4])
		}
	}
}

// The places on the plot are those of the design's pictures: a ground at 0.375
// of the height, the trigger in the middle, a panned plot that ends where the
// ten divisions do.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-404
func TestPlacesOnThePlot(t *testing.T) {
	for _, c := range []struct {
		s State
		y int
	}{{State{}, 230}, {State{Workspace: Measure}, 114}, {State{Zoom: true}, 318}, {State{Focus: true}, 256}} {
		f := LayoutOf(c.s)
		if y := f.LevelY(1); y != c.y {
			t.Errorf("%+v: row %d, want %d", c.s, y, c.y)
		}
	}
	s := State{Drawer: true}
	for _, c := range []struct {
		panned   bool
		from, to float64
		x        int
	}{{false, 0, .804, 519}, {true, .196, 1, 519 - 196}} {
		s.Panned = c.panned
		f := LayoutOf(s)
		from, to := f.Seen()
		if math.Abs(from-c.from) > 1e-9 || math.Abs(to-c.to) > 1e-9 {
			t.Errorf("panned %v: %v to %v", c.panned, from, to)
		}
		if x := f.TimeX(.5, [2]float64{from, to}); x != c.x {
			t.Errorf("panned %v: the middle is at %d, want %d", c.panned, x, c.x)
		}
	}
	f := LayoutOf(State{})
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		_, _ = f.LevelY(bad), f.TimeX(bad, [2]float64{0, 1})
	}
	if x := f.TimeX(.5, [2]float64{}); x != f.Plot.Min.X {
		t.Errorf("no window: %d", x)
	}
	if from, to := new(Frame).Seen(); from != 0 || to != 1 {
		t.Errorf("no frame: %v, %v", from, to)
	}
}

// The trigger's level has a grip only where it has a row.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-403
func TestTheLevelsGrip(t *testing.T) {
	v := View{Trigger: Trigger{Level: Value{ID: "trig.level", V: 2}}}
	f := LayoutOf(v.State)
	v.Channels[0] = Channel{Scale: Value{V: 2}, Ground: -1}
	if y, ok := v.levelRow(&f); !ok || y != f.LevelY(0) {
		t.Errorf("%d %v", y, ok)
	}
	v.Channels[0].Invert = true
	if y, _ := v.levelRow(&f); y != f.LevelY(-2) {
		t.Errorf("inverted: %d", y)
	}
	for _, c := range []func(){
		func() { v.Trigger.Level.Why = "set by the bus" },
		func() { v.Trigger.Level.Why, v.Trigger.Source = "", 4 },
		func() { v.Trigger.Source, v.Channels[0].Scale.V = 0, math.NaN() },
	} {
		if c(); true {
			if _, ok := v.levelRow(&f); ok {
				t.Errorf("a level without a row: %+v", v.Trigger)
			}
		}
	}
}

// A drawer has room for its rows, each large enough for a finger.
// TRLC-LINKS: REQ-DSO-401
func TestADrawerHoldsItsRows(t *testing.T) {
	if h := LayoutOf(State{Drawer: true}).Drawer.Dy(); DrawerTitleH+DrawerRows*DrawerRowH > h || DrawerRowH < leastTarget || DrawerTitleH < leastTarget {
		t.Errorf("%d rows of %d under %d in %d", DrawerRows, DrawerRowH, DrawerTitleH, h)
	}
	for n, want := range map[int]int{0: 1, 4: 1, 5: 3, 6: 3, 12: 6} {
		if c := (Control{Kind: Choice, Options: make([]string, n)}); c.Height() != want {
			t.Errorf("%d options take %d rows", n, c.Height())
		}
	}
	if c := (Control{Kind: Action, Options: make([]string, 9)}); c.Height() != 1 {
		t.Error("buttons stand in one row")
	}
}

// Grips and the cut mark allocate nothing.
// TRLC-LINKS: REQ-DSO-416
func TestGripsAllocateNothing(t *testing.T) {
	v := gripView(rand.New(rand.NewPCG(1, 1)), State{Drawer: true, On: [4]bool{true, true, true, true}})
	f, room := LayoutOf(v.State), make([]Grip, 0, 16)
	var m image.Rectangle
	if n := testing.AllocsPerRun(100, func() { room = GripsOf(&f, v, room[:0]); m = CutMark(&f, room) }); n != 0 || m.Empty() {
		t.Errorf("%v allocations, mark %v", n, m)
	}
}
