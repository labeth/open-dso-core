// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package gesture

import (
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"
)

// The test's picture: the touch layout's plot with the selected trace, another
// one, grips and the dock.
var (
	plotR     = image.Rect(19, 50, 1019, 530)
	narrowR   = image.Rect(19, 50, 823, 530)
	selectedY = 300
	otherY    = 420
)

// picture lists its targets; with drawer the plot is narrow and a row of
// buttons stands beside it.
// TRLC-LINKS: REQ-DSO-405
func picture(drawer bool) []Target {
	plot := plotR
	t := []Target{
		{R: image.Rect(0, 530, 232, 600), ID: "dock.1", Area: Button},
		{R: image.Rect(232, 530, 464, 600), ID: "dock.2", Area: Button},
		{R: image.Rect(960, 0, 1024, 50), ID: "undo", Area: Button},
	}
	if drawer {
		plot = narrowR
		t = append(
			t,
			Target{R: image.Rect(828, 120, 878, 181), ID: "less", Area: Button},
			Target{R: image.Rect(970, 120, 1020, 181), ID: "more", Area: Button},
			Target{R: image.Rect(824, 200, 1024, 530), ID: "list", Area: Grip}, // a list that slides
		)
	}
	t = append(
		t,
		Target{R: image.Rect(19, 120, 79, 180), ID: "ground.1", Area: Grip},
		Target{R: image.Rect(500, 150, 560, 210), ID: "cursor.a", Area: Grip},
		Target{R: image.Rect(520, 150, 580, 210), ID: "cursor.b", Area: Grip},
	)
	for x := plot.Min.X; x < plot.Max.X; x += 50 {
		t = append(
			t,
			Target{R: image.Rect(x, otherY-20, min(x+50, plot.Max.X), otherY+20), ID: "trace.2", Area: Trace},
			Target{R: image.Rect(x, selectedY-20, min(x+50, plot.Max.X), selectedY+20), ID: "trace.1", Area: SelectedTrace},
		)
	}
	return append(t, Target{R: plot, ID: "plot", Area: Plot})
}

// rig plays tracks against a recogniser. Its time runs in steps of 10 ms with a
// Tick each, as the controller's does.
type rig struct {
	t       *testing.T
	g       *Fingers
	targets []Target
	now     time.Time
	got     []Event
	at      [maxFingers]image.Point
	on      [maxFingers]bool
}

// play is a fresh rig.
// TRLC-LINKS: REQ-DSO-405
func play(t *testing.T) *rig {
	t.Helper()
	return &rig{t: t, g: New(), targets: picture(false), now: time.Unix(1000, 0)}
}

// send reports one contact now; one that was not down lands with it.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) send(id, x, y int, down bool) {
	r.at[id] = image.Pt(x, y)
	r.got = r.g.Contact(Contact{ID: id, At: r.at[id], Down: down, Began: down && !r.on[id], T: r.now}, r.targets, r.got)
	r.on[id] = down
}

// again lands a finger with a number that is still down: its end was lost.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) again(id, x, y int) {
	r.on[id] = false
	r.down(id, x, y)
}

// down reports a finger at a place.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) down(id, x, y int) { r.send(id, x, y, true) }

// lift takes fingers off one after the other.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) lift(ids ...int) {
	for _, id := range ids {
		r.send(id, r.at[id].X, r.at[id].Y, false)
	}
}

// wait lets ms pass.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) wait(ms int) {
	for ; ms > 0; ms -= 10 {
		r.now = r.now.Add(time.Duration(min(ms, 10)) * time.Millisecond)
		r.got = r.g.Tick(r.now, r.got)
	}
}

// slide moves fingers together by dx, dy each, in steps of 10 ms.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) slide(steps int, by map[int]image.Point) {
	from := r.at
	for s := 1; s <= steps; s++ {
		r.wait(10)
		for id := range maxFingers {
			if d, ok := by[id]; ok {
				p := from[id].Add(image.Pt(d.X*s/steps, d.Y*s/steps))
				r.down(id, p.X, p.Y)
			}
		}
	}
}

// tap is a finger down for 60 ms.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) tap(id, x, y int) {
	r.down(id, x, y)
	r.wait(60)
	r.lift(id)
}

// kinds are the events so far, runs of Drag and Pinch as one, and forgets them.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) kinds() []Kind {
	var k []Kind
	for _, e := range r.got {
		if n := len(k); n > 0 && k[n-1] == e.Kind && (e.Kind == Drag || e.Kind == Pinch) {
			continue
		}
		k = append(k, e.Kind)
	}
	r.got = r.got[:0]
	return k
}

// want compares the events since the last call.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) want(k ...Kind) {
	r.t.Helper()
	if got := r.kinds(); !slices.Equal(got, k) {
		r.t.Errorf("events %v, want %v", got, k)
	}
}

// target checks the target of every event so far.
// TRLC-LINKS: REQ-DSO-405
func (r *rig) target(id string) {
	r.t.Helper()
	if len(r.got) == 0 {
		r.t.Errorf("no event, want some on %q", id)
	}
	for _, e := range r.got {
		if e.Target != id {
			r.t.Errorf("%v on %q, want %q", e.Kind, e.Target, id)
		}
	}
}

// way is a way, short for the tables.
// TRLC-LINKS: REQ-DSO-405
func way(x, y int) image.Point { return image.Pt(x, y) }

// The named test cases of the design's slice 4, one finger.
// TRLC-LINKS: REQ-DSO-405
func TestOneFinger(t *testing.T) {
	t.Run("jitter-is-a-tap", func(t *testing.T) {
		for _, p := range []image.Point{{400, 100}, {400, selectedY}, {400, otherY}, {50, 150}} {
			for dx := -12; dx <= 12; dx++ {
				for dy := -12; dy <= 12; dy++ {
					if dx*dx+dy*dy >= StartPx*StartPx {
						continue
					}
					r := play(t)
					r.down(0, p.X, p.Y)
					r.slide(2, map[int]image.Point{0: way(dx, dy)})
					r.lift(0)
					r.want(Press, Tap)
				}
			}
		}
	})
	t.Run("stray-contact-anywhere", func(t *testing.T) {
		for y := plotR.Min.Y; y < plotR.Max.Y; y += 10 {
			for x := plotR.Min.X; x < plotR.Max.X; x += 10 {
				r := play(t)
				if h, _ := hit(way(x, y), r.targets); h.Area == Grip || h.Area == SelectedTrace {
					continue
				}
				r.down(0, x, y)
				for _, d := range []image.Point{{200, 0}, {-200, 100}, {0, -200}} {
					r.slide(4, map[int]image.Point{0: d})
				}
				r.lift(0)
				for _, e := range r.got {
					if e.Kind != Press {
						t.Fatalf("(%d,%d): %+v", x, y, e)
					}
				}
			}
		}
	})
	t.Run("other-trace-does-not-drag", func(t *testing.T) {
		r := play(t)
		r.down(0, 400, otherY)
		r.target("trace.2")
		r.slide(20, map[int]image.Point{0: way(0, -200)})
		r.lift(0)
		r.want(Press)
	})
	drags := map[string]struct {
		at image.Point
		id string
	}{
		"drag-from-grip":        {way(40, 150), "ground.1"},
		"drag-selected-trace":   {way(400, selectedY), "trace.1"},
		"grip-in-the-dead-edge": {way(plotR.Min.X+3, 150), "ground.1"},
	}
	for name, c := range drags {
		t.Run(name, func(t *testing.T) {
			r := play(t)
			r.down(0, c.at.X, c.at.Y)
			r.wait(20)
			r.down(0, c.at.X, c.at.Y+12)
			r.want(Press)
			r.wait(20)
			r.down(0, c.at.X, c.at.Y+13)
			r.wait(20)
			r.down(0, c.at.X, c.at.Y+80)
			r.wait(20)
			r.lift(0)
			r.target(c.id)
			if e := r.got[0]; e.Start != c.at || e.At != c.at.Add(way(0, 13)) || e.Two != NotTwo {
				t.Errorf("start %+v", e)
			}
			if e := r.got[2]; e.Start != c.at || e.At != c.at.Add(way(0, 80)) {
				t.Errorf("end %+v", e)
			}
			r.want(DragStart, Drag, DragEnd)
		})
	}
	t.Run("trace-in-the-dead-edge", func(t *testing.T) {
		for x := range DeadEdgePx {
			for _, at := range []int{plotR.Min.X + x, plotR.Max.X - 1 - x} {
				r := play(t)
				r.down(0, at, selectedY)
				r.slide(10, map[int]image.Point{0: way(0, 100)})
				r.lift(0)
				r.tap(0, at, selectedY)
				r.want()
			}
		}
		r := play(t) // the first place that is clear of it
		r.down(0, plotR.Max.X-1-DeadEdgePx, selectedY)
		r.slide(10, map[int]image.Point{0: way(0, 100)})
		r.want(Press, DragStart, Drag)
	})
	t.Run("nearest-grip-wins", func(t *testing.T) {
		for x := 522; x < 558; x++ {
			r := play(t)
			id := "cursor.a" // its middle is at 530, the other's at 550
			if x > 540 {
				id = "cursor.b"
			}
			if x == 540 {
				continue
			}
			r.down(0, x, 180)
			r.slide(5, map[int]image.Point{0: way(50, 0)})
			r.lift(0)
			r.target(id)
			r.want(Press, DragStart, Drag, DragEnd)
		}
	})
	t.Run("lost-end", func(t *testing.T) {
		r := play(t)
		r.down(0, 400, selectedY)
		r.slide(5, map[int]image.Point{0: way(0, 60)})
		r.want(Press, DragStart, Drag)
		r.wait(500)
		r.again(0, 40, 150)
		r.wait(20)
		r.down(0, 40, 170)
		r.lift(0)
		if r.got[0].Target != "trace.1" || r.got[1].Target != "ground.1" {
			t.Errorf("targets %q, %q", r.got[0].Target, r.got[1].Target)
		}
		r.want(DragEnd, Press, DragStart, DragEnd)
	})
	t.Run("button-slide-off", func(t *testing.T) {
		r := play(t)
		r.down(0, 100, 560)
		r.slide(10, map[int]image.Point{0: way(0, -60)})
		r.slide(10, map[int]image.Point{0: way(0, 60)}) // coming back does not help
		r.lift(0)
		r.target("dock.1")
		r.want(Press, Cancel)
	})
	t.Run("hold", func(t *testing.T) {
		for _, p := range []image.Point{{400, 100}, {400, otherY}, {400, selectedY}, {990, 25}} {
			r := play(t)
			r.down(0, p.X, p.Y)
			r.wait(590)
			r.want(Press)
			r.wait(10)
			r.want(Hold)
			r.wait(2000)
			r.slide(5, map[int]image.Point{0: way(0, 100)})
			r.lift(0)
			r.want()
		}
	})
	t.Run("hold-needs-to-be-alone", func(t *testing.T) {
		r := play(t)
		r.down(1, 700, 480) // a cable
		r.wait(1000)
		r.kinds()
		r.down(0, 400, 100)
		r.wait(1000)
		r.lift(0)
		r.want(Press, Tap)
		r.down(0, 990, 25) // Undo: a Tap would undo a step, where the list was meant
		r.wait(1000)
		r.lift(0)
		r.want(Press, Cancel)
	})
	t.Run("double-tap", func(t *testing.T) {
		r := play(t)
		r.tap(0, 400, 100)
		r.want(Press, Tap)
		r.wait(DoubleTapWithinMs)
		r.tap(0, 440, 100)
		r.want(Press, DoubleTap)
		r.wait(100)
		r.tap(0, 440, 100) // a third begins again
		r.want(Press, Tap)
	})
	t.Run("double-tap-too-far", func(t *testing.T) {
		r := play(t)
		r.tap(0, 400, 100)
		r.wait(100)
		r.tap(0, 441, 100)
		r.want(Press, Tap, Press, Tap)
	})
	t.Run("a-double-tap-is-one", func(t *testing.T) {
		r := play(t)
		r.tap(0, 400, otherY)
		r.target("trace.2")
		r.want(Press, Tap) // at once: the trace is selected without waiting
		r.wait(100)
		r.tap(0, 400, otherY)
		r.want(Press, DoubleTap)
	})
}

// DoubleTapWithinMs is the wait of the last double tap in time.
const DoubleTapWithinMs = int(DoubleTapWithin / time.Millisecond)

// The named test cases of the design's slice 4, two fingers and more.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func TestMoreFingers(t *testing.T) {
	t.Run("two-resting-contacts", func(t *testing.T) {
		tremble := []image.Point{{6, 0}, {0, 6}, {-6, 0}, {0, -6}, {4, 4}, {-4, -4}, {0, 0}, {4, -4}}
		for _, p := range [][2]image.Point{{{300, 100}, {500, 100}}, {{40, 150}, {300, selectedY}}} {
			r := play(t)
			r.down(0, p[0].X, p[0].Y)
			r.wait(20)
			r.down(1, p[1].X, p[1].Y)
			for i := range 60 * 50 {
				r.wait(20)
				a, b := p[0].Add(tremble[i%8]), p[1].Add(tremble[(i*3+4)%8])
				r.down(0, a.X, a.Y)
				r.down(1, b.X, b.Y)
			}
			r.lift(0, 1)
			r.want(Press)
		}
	})
	t.Run("one-rests-one-moves", func(t *testing.T) {
		for _, p := range [][2]image.Point{{{300, 100}, {500, 100}}, {{300, selectedY}, {500, selectedY}}, {{40, 150}, {300, 150}}} {
			for n := range 4 { // either one moves, the other trembles to either side
				mover, tremble := n&1, 6-12*(n>>1)
				r := play(t)
				r.down(0, p[0].X, p[0].Y)
				r.down(1, p[1].X, p[1].Y)
				r.down(1-mover, p[1-mover].X+tremble, p[1-mover].Y)
				r.slide(20, map[int]image.Point{mover: way(300, 0)})
				r.lift(0, 1)
				r.want(Press)
			}
		}
	})
	late := func(ms int) *rig {
		r := play(t)
		r.down(0, 300, 100)
		r.wait(ms)
		r.down(1, 500, 100)
		r.slide(10, map[int]image.Point{0: way(100, 0), 1: way(100, 0)})
		r.lift(0, 1)
		return r
	}
	t.Run("pair-too-late", func(t *testing.T) {
		r := late(151)
		r.t = t
		r.want(Press, Press, Swipe)
	})
	t.Run("pair-just-in-time", func(t *testing.T) {
		for _, ms := range []int{0, 149, 150} {
			r := late(ms)
			r.t = t
			r.want(Press, PinchStart, Pinch, PinchEnd)
		}
	})
	t.Run("pair-from-the-dead-edge", func(t *testing.T) {
		both := map[int]image.Point{0: way(100, 0), 1: way(100, 0)}
		for _, p := range []image.Point{
			{plotR.Min.X + 9, 100},
			{plotR.Min.X + 9, 150}, // on a grip
			{400, plotR.Min.Y + 9},
			{400, plotR.Max.Y - 10},
			{100, 560}, // on a button
			{5, 300},   // on nothing
		} {
			for first := range 2 {
				r := play(t)
				r.down(first, p.X, p.Y)
				r.down(1-first, 500, 100)
				r.kinds()
				r.slide(10, both)
				r.lift(0, 1)
				r.want()
			}
		}
		r := play(t) // one pixel further in
		r.down(0, plotR.Min.X+10, 150)
		r.down(1, 500, 100)
		r.slide(10, both)
		r.want(Press, PinchStart, Pinch)
	})
	t.Run("pair-under-the-threshold", func(t *testing.T) {
		r := play(t)
		r.down(0, 300, 100)
		r.down(1, 500, 100)
		r.wait(20)
		r.down(0, 307, 100)
		r.down(1, 517, 100) // the pan is 12
		r.want(Press)
		r.down(1, 519, 100) // 13: not more than 13
		r.want()
		r.down(1, 521, 100) // 14
		r.want(PinchStart)
		r = play(t)
		r.down(0, 300, 100)
		r.down(1, 500, 100)
		r.down(0, 293, 100)
		r.down(1, 506, 100) // one of the two has moved 6 only
		r.want(Press)
		r.down(0, 280, 100)
		r.want()
		r.down(0, 293, 100)
		r.down(1, 507, 100) // 7 each, 14 apart
		r.want(PinchStart)
		r = play(t)
		r.down(0, 300, 100)
		r.down(1, 500, 100)
		r.down(0, 294, 96)
		r.down(1, 506, 104) // 7.2 each, 12.2 further apart
		r.want(Press)
		r.down(1, 507, 104) // 13.2
		r.want(PinchStart)
	})
	gestures := map[string]struct {
		a, b   image.Point
		da, db image.Point
		two    Two
		id     string
		spread float64
	}{
		"pan-is-the-delay":                 {way(300, 100), way(500, 100), way(40, 3), way(44, -2), PanX, "plot", 1},
		"spread-is-the-timebase":           {way(300, 100), way(500, 100), way(-50, 0), way(50, 0), SpreadX, "plot", 1.5},
		"spread-on-a-trace-is-its-scale":   {way(500, 100), way(500, otherY), way(0, -40), way(0, 40), SpreadY, "trace.2", 1.25},
		"spread-starts-on-its-trace":       {way(500, selectedY), way(500, 100), way(0, 40), way(0, -40), SpreadY, "trace.1", 1.4},
		"the-selected-trace-goes-first":    {way(500, otherY), way(500, selectedY), way(0, 30), way(0, -30), SpreadY, "trace.1", 1.5},
		"a-pan-may-start-on-a-trace":       {way(300, selectedY), way(500, otherY), way(-40, 0), way(-40, 0), PanX, "trace.1", 1},
		"a-pan-may-start-on-a-grip":        {way(40, 150), way(500, 100), way(40, 0), way(40, 0), PanX, "ground.1", 1},
		"closing-sideways-is-the-timebase": {way(300, 100), way(500, 100), way(50, 0), way(-50, 0), SpreadX, "plot", 0.5},
	}
	for name, c := range gestures {
		t.Run(name, func(t *testing.T) {
			r := play(t)
			r.down(0, c.a.X, c.a.Y)
			r.wait(30)
			r.down(1, c.b.X, c.b.Y)
			r.slide(8, map[int]image.Point{0: c.da, 1: c.db})
			e := r.got[len(r.got)-1]
			mid := c.a.Add(c.b).Div(2)
			if e.Target != c.id || e.Start != mid || e.At != c.a.Add(c.da).Add(c.b).Add(c.db).Div(2) {
				t.Errorf("event %+v", e)
			}
			if c.two == PanX && e.Spread != 1 || c.two != PanX && math.Abs(e.Spread-c.spread) > 0.03 {
				t.Errorf("spread %.3f, want %.3f", e.Spread, c.spread)
			}
			for _, d := range []image.Point{{200, 0}, {0, 200}, {-300, -100}, {0, -250}} { // whatever they do next
				r.slide(5, map[int]image.Point{0: d, 1: way(-d.X, d.Y)})
				r.slide(5, map[int]image.Point{0: d, 1: d})
			}
			r.lift(0, 1)
			for _, e := range r.got[1:] {
				if e.Two != c.two || e.Target != c.id {
					t.Fatalf("became %+v", e)
				}
			}
			r.want(Press, PinchStart, Pinch, PinchEnd)
		})
	}
	t.Run("spread-up-off-any-trace", func(t *testing.T) {
		r := play(t)
		r.down(0, 500, 100)
		r.down(1, 500, 240)
		r.slide(20, map[int]image.Point{0: way(2, -40), 1: way(-2, 200)})
		r.lift(0, 1)
		r.want(Press)
	})
	t.Run("pan-up", func(t *testing.T) {
		for _, x := range []int{0, 20} { // straight, and leaning
			r := play(t)
			r.down(0, 300, selectedY)
			r.down(1, 500, otherY)
			r.slide(20, map[int]image.Point{0: way(x, -200), 1: way(x, -200)})
			r.lift(0, 1)
			r.want(Press)
		}
	})
	t.Run("pair-ends-with-one-finger", func(t *testing.T) {
		for lifts := range 2 {
			r := play(t)
			r.down(0, 300, 100)
			r.down(1, 500, 100)
			r.slide(5, map[int]image.Point{0: way(60, 0), 1: way(60, 0)})
			r.lift(lifts)
			r.want(Press, PinchStart, Pinch, PinchEnd)
			r.slide(20, map[int]image.Point{1 - lifts: way(200, 30)})
			r.wait(1000)
			r.lift(1 - lifts)
			r.want()
		}
	})
	t.Run("cable-then-finger", func(t *testing.T) {
		for _, cable := range []image.Point{{700, 480}, {600, selectedY}, {50, 150}, {5, 300}, {300, 560}} {
			r := play(t)
			r.down(0, cable.X, cable.Y)
			r.wait(5000)
			r.kinds()
			r.down(1, 530, 180)
			r.slide(10, map[int]image.Point{1: way(100, 0), 0: way(6, 0)})
			r.lift(1)
			r.want(Press, DragStart, Drag, DragEnd)
			r.slide(20, map[int]image.Point{0: way(0, -200)})
			r.want()
		}
	})
	t.Run("drag-then-stray", func(t *testing.T) {
		r := play(t)
		r.down(0, 530, 180)
		r.slide(20, map[int]image.Point{0: way(50, 0)})
		r.want(Press, DragStart, Drag)
		r.down(1, 300, selectedY)
		r.slide(20, map[int]image.Point{0: way(50, 0), 1: way(0, 100)})
		r.target("cursor.a")
		r.want(Drag)
		r.lift(1)
		r.want()
		r.slide(5, map[int]image.Point{0: way(20, 0)})
		r.lift(0)
		r.want(Drag, DragEnd)
	})
	t.Run("third-contact-cancels", func(t *testing.T) {
		start := map[string]func(r *rig) (third int, cancels []Kind){
			"drag": func(r *rig) (int, []Kind) {
				r.down(0, 530, 180)
				r.slide(20, map[int]image.Point{0: way(50, 0)})
				r.down(1, 300, 100)
				return 2, []Kind{Cancel}
			},
			"pinch": func(r *rig) (int, []Kind) {
				r.down(0, 300, 100)
				r.down(1, 500, 100)
				r.slide(20, map[int]image.Point{0: way(50, 0), 1: way(50, 0)})
				return 2, []Kind{Cancel}
			},
			"rest": func(r *rig) (int, []Kind) {
				r.down(0, 300, 100)
				r.down(1, 500, 100)
				r.wait(1000)
				return 2, nil
			},
		}
		for name, begin := range start {
			t.Run(name, func(t *testing.T) {
				r := play(t)
				third, cancels := begin(r)
				r.kinds()
				r.down(third, 700, selectedY)
				r.want(cancels...)
				r.slide(20, map[int]image.Point{0: way(60, 0), 1: way(60, 0), 2: way(0, 90)})
				r.lift(2)
				r.slide(20, map[int]image.Point{0: way(60, 0), 1: way(60, 0)})
				r.lift(0)
				r.wait(1000) // the time runs from the last one
				r.tap(0, 400, 100)
				r.lift(1)
				r.wait(290)
				r.down(0, 530, 180) // still ignored, and for as long as it stays
				r.wait(300)
				r.slide(20, map[int]image.Point{0: way(60, 0)})
				r.lift(0)
				r.want()
				r.tap(0, 400, 100)
				r.want(Press, Tap)
			})
		}
	})
	t.Run("ignored-for-300-ms", func(t *testing.T) {
		for _, c := range []struct {
			ms   int
			want []Kind
		}{{0, nil}, {299, nil}, {300, []Kind{Press, Tap}}} {
			r := play(t)
			for id := range 3 {
				r.down(id, 300+100*id, 100)
			}
			r.lift(0, 1, 2)
			r.kinds()
			r.wait(c.ms)
			r.tap(0, 400, 100)
			r.want(c.want...)
		}
	})
	t.Run("cable-and-pinch-cancels", func(t *testing.T) {
		r := play(t)
		r.down(0, 700, 480)
		r.wait(3000)
		r.kinds()
		r.down(1, 300, 100)
		r.down(2, 500, 100)
		r.slide(20, map[int]image.Point{1: way(-60, 0), 2: way(60, 0)})
		r.lift(1, 2)
		r.want(Press)
	})
}

// A track is judged by the finger that makes it, not by the order in which the
// two fingers' reports come: in a fast pan one is a whole step ahead.
// TRLC-LINKS: REQ-DSO-405
func TestAFastPanIsNoSpread(t *testing.T) {
	for _, step := range []int{10, 14, 20, 40, 70, 120} {
		for _, dir := range []int{-1, 1} {
			for order := range 2 {
				r := play(t)
				a, b := 500-dir*200, 600-dir*200
				r.down(0, a, 100)
				r.down(1, b, 100)
				for i := 1; i <= 3; i++ {
					r.wait(10)
					x := dir * (8 + step*(i-1))
					for n := range 2 {
						if n == order {
							r.down(0, a+x, 100)
						} else {
							r.down(1, b+x, 100)
						}
					}
				}
				r.lift(0, 1)
				for _, e := range r.got[1:] {
					if e.Two != PanX {
						t.Fatalf("step %d: %+v", step*dir, e)
					}
				}
				if len(r.got) < 3 {
					t.Errorf("step %d: no pan", step*dir)
				}
			}
		}
	}
}

// Fingers that turn about each other, and one that drags the other along, are
// no gesture.
// TRLC-LINKS: REQ-DSO-405
func TestAnUnclearPairStartsNothing(t *testing.T) {
	r := play(t)
	r.down(0, 300, selectedY)
	r.down(1, 500, selectedY)
	for a := 0.0; a < 1.5; a += 0.05 {
		r.wait(10)
		dx, dy := int(100*math.Cos(a)), int(100*math.Sin(a))
		r.down(0, 400-dx, selectedY-dy)
		r.down(1, 400+dx, selectedY+dy)
	}
	r.lift(0, 1)
	r.want(Press)
	r = play(t)
	r.down(0, 300, 100)
	r.down(1, 500, 100)
	r.slide(20, map[int]image.Point{0: way(10, 0), 1: way(200, 0)})
	r.lift(0, 1)
	r.want(Press)
}

// A quick pinch may start a drag before the second finger lands. The drag is
// taken back and the two are a pair.
// TRLC-LINKS: REQ-DSO-405
func TestASecondFingerInTimeEndsTheDrag(t *testing.T) {
	for y, drag := range map[int]bool{selectedY: true, 100: false} {
		r := play(t)
		r.down(0, 300, y)
		r.slide(5, map[int]image.Point{0: way(-20, 0)})
		r.down(1, 500, y)
		r.slide(5, map[int]image.Point{0: way(-20, 0), 1: way(40, 0)})
		r.lift(0, 1)
		if drag {
			r.want(Press, DragStart, Drag, Cancel, PinchStart, Pinch, PinchEnd)
		} else {
			r.want(Press, PinchStart, Pinch, PinchEnd)
		}
	}
	r := play(t) // the second one at the edge: a hand
	r.down(0, 300, selectedY)
	r.slide(5, map[int]image.Point{0: way(-20, 0)})
	r.down(1, plotR.Max.X-3, 200)
	r.slide(5, map[int]image.Point{0: way(-20, 0)})
	r.want(Press, DragStart, Drag, Cancel)
}

// Trembling up to the 6.5 px of the unit check is a tap or a rest, for as long
// as it lasts, wherever the finger lies.
// TRLC-LINKS: REQ-DSO-405
func TestTremblingIsNoDrag(t *testing.T) {
	rnd := rand.New(rand.NewPCG(4, 1))
	for _, p := range []image.Point{{40, 150}, {400, selectedY}, {400, otherY}, {400, 100}} {
		r := play(t)
		r.down(1, 800, 100) // so that no Hold ends it
		r.wait(200)
		r.kinds()
		r.down(0, p.X, p.Y)
		for range 3000 {
			r.wait(20)
			a, d := rnd.Float64()*2*math.Pi, rnd.Float64()*6.5
			r.down(0, p.X+int(d*math.Cos(a)), p.Y+int(d*math.Sin(a)))
		}
		r.lift(0)
		r.want(Press, Tap)
	}
}

// A grip may be held as long as one likes before it moves.
// TRLC-LINKS: REQ-DSO-405
func TestAGripWaitsForItsDrag(t *testing.T) {
	r := play(t)
	r.down(0, 40, 150)
	r.wait(5000)
	r.want(Press)
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.lift(0)
	r.want(DragStart, Drag, DragEnd)
}

// A contact that lands and lifts in one report is no finger: no button acts, no
// trace is selected.
// TRLC-LINKS: REQ-DSO-405
func TestAContactWithinOneReport(t *testing.T) {
	r := play(t)
	r.down(0, 100, 560)
	r.lift(0)
	r.want(Press, Cancel)
	r.down(0, 400, otherY)
	r.lift(0)
	r.want(Press)
	r.wait(50)
	r.tap(0, 400, otherY)
	r.want(Press, Tap)
}

// A contact whose end never comes is given up after ten seconds of silence.
// What it did stays, and it no longer blocks holds, pairs or the screen.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func TestALostEndTimesOut(t *testing.T) {
	t.Run("drag", func(t *testing.T) {
		r := play(t)
		r.down(0, 40, 150)
		r.slide(5, map[int]image.Point{0: way(0, 40)})
		r.kinds()
		r.wait(9990)
		r.want()
		r.wait(10)
		r.want(DragEnd)
		r.down(1, 990, 25)
		r.wait(700)
		r.lift(1)
		r.want(Press, Hold)
		r.slide(5, map[int]image.Point{0: way(0, 40)}) // it was there after all
		r.lift(0)
		r.want()
	})
	t.Run("pinch", func(t *testing.T) {
		r := play(t)
		r.down(0, 300, 100)
		r.down(1, 500, 100)
		r.slide(5, map[int]image.Point{0: way(60, 0), 1: way(60, 0)})
		r.kinds()
		r.wait(10000)
		r.want(PinchEnd)
		r.down(2, 300, 100)
		r.down(3, 500, 100)
		r.slide(5, map[int]image.Point{2: way(60, 0), 3: way(60, 0)})
		r.want(Press, PinchStart, Pinch)
		r.down(0, 400, 100) // back: that makes three
		r.want(Cancel)
	})
	t.Run("three", func(t *testing.T) {
		r := play(t)
		for id := range 3 {
			r.down(id, 300+100*id, 100)
		}
		r.lift(1, 2)
		r.kinds()
		r.wait(9000)
		r.tap(1, 400, 200)
		r.want()
		r.wait(1300)
		r.tap(1, 400, 200)
		r.want(Press, Tap)
	})
}

// A contact number is used again by another finger, after its end or without
// one: the landing says so. A finger that swipes and loses reports stays one
// finger, however far it is away then.
// TRLC-LINKS: REQ-DSO-405
func TestSlotReuse(t *testing.T) {
	r := play(t)
	r.tap(0, 400, selectedY)
	r.down(0, 40, 150)
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.lift(0)
	r.want(Press, Tap, Press, DragStart, Drag, DragEnd)

	r.down(0, 400, selectedY) // fast, but without a gap
	r.wait(10)
	r.down(0, 400, selectedY-200)
	r.wait(40)
	r.down(0, 400, selectedY-50)
	r.lift(0)
	r.want(Press, DragStart, Drag, DragEnd)

	r.down(0, 400, selectedY) // a gap, and far
	r.wait(400)
	r.down(0, 400, selectedY-240)
	r.lift(0)
	r.want(Press, DragStart, DragEnd)

	r.down(0, 400, selectedY) // nothing was under way: it is as if it had lifted
	r.wait(400)
	r.again(0, 40, 150)
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.lift(0)
	r.want(Press, Press, DragStart, Drag, DragEnd)

	r.down(0, 990, 25) // a button whose end is lost does not act
	r.again(0, 990, 25)
	r.wait(60)
	r.lift(0)
	r.want(Press, Cancel, Press, Tap)

	r.down(0, 300, 100) // one of two is another finger now
	r.down(1, 500, 100)
	r.slide(5, map[int]image.Point{0: way(60, 0), 1: way(60, 0)})
	r.wait(200)
	r.kinds()
	r.again(1, 40, 150)
	r.slide(5, map[int]image.Point{0: way(60, 0), 1: way(0, 40)})
	r.lift(0, 1)
	r.want(PinchEnd, Press, DragStart, Drag, DragEnd)
}

// A contact whose landing was lost gives nothing until it lifts, on a grip
// too, but it counts.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func TestALostLanding(t *testing.T) {
	r := play(t)
	r.on[0] = true
	r.down(0, 40, 150)
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.want()
	r.wait(200)
	r.down(1, 990, 25)
	r.wait(700)
	r.want(Press, Cancel) // no hold with a second contact
	r.down(2, 400, 100)
	r.lift(0, 1, 2)
	r.wait(310)
	r.tap(0, 990, 25)
	r.want(Press, Tap)
}

// Touch is locked during a gesture: what it did is taken back, and a finger
// that stays gives nothing until it lands again.
// TRLC-LINKS: REQ-DSO-405
func TestReset(t *testing.T) {
	r := play(t)
	reset := func() { r.got = r.g.Reset(r.now, r.got) }
	reset()
	r.want()
	r.down(0, 40, 150)
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	reset()
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.lift(0)
	r.want(Press, DragStart, Drag, Cancel)
	r.down(0, 300, 100)
	r.down(1, 500, 100)
	r.slide(5, map[int]image.Point{0: way(60, 0), 1: way(60, 0)})
	reset()
	r.want(Press, PinchStart, Pinch, Cancel)
	r.on = [maxFingers]bool{}
	for id := range 3 {
		r.down(id, 300+100*id, 100)
	}
	reset()
	r.kinds()
	r.on = [maxFingers]bool{}
	r.tap(5, 990, 25) // three were down: their block is forgotten too
	r.want(Press, Tap)
}

// Late and doubled reports: an older place is not taken, an end always is, and
// a move after the end is no new finger.
// TRLC-LINKS: REQ-DSO-405
func TestReportsOutOfOrder(t *testing.T) {
	r := play(t)
	at := func(ms int) time.Time { return r.now.Add(time.Duration(ms) * time.Millisecond) }
	on := false
	send := func(ms, y int, down bool) {
		r.got = r.g.Contact(Contact{At: way(40, y), Down: down, Began: down && !on, T: at(ms)}, r.targets, r.got)
		on = down
	}
	move := func(ms, y int) {
		r.got = r.g.Contact(Contact{At: way(40, y), Down: true, T: at(ms)}, r.targets, r.got)
	}
	send(0, 150, true)
	send(100, 170, true)
	send(90, 300, true) // late
	send(100, 170, true)
	send(100, 175, true) // the same instant, further on
	r.want(Press, DragStart, Drag)
	send(95, 400, false) // a late end is an end, at the last place
	if e := r.got[0]; e.At != way(40, 175) {
		t.Errorf("ended at %v", e.At)
	}
	r.want(DragEnd)
	move(80, 170)
	move(98, 300)
	move(100, 300)
	r.want()
	send(120, 150, true)
	send(200, 150, false)
	r.want(Press, Tap)
	send(210, 0, false) // an end of nothing
	r.want()
}

// All reports of a track at one instant: whatever is dragged, it ends.
// TRLC-LINKS: REQ-DSO-405
func TestEqualTimes(t *testing.T) {
	r := play(t)
	r.down(0, 40, 150)
	r.down(0, 40, 170)
	r.down(0, 40, 190)
	r.lift(0)
	r.want(Press, DragStart, Drag, DragEnd)
}

// A clock that is set back does not stop touch, and times go on from there.
// TRLC-LINKS: REQ-DSO-405
func TestAClockSetBack(t *testing.T) {
	r := play(t)
	r.tap(0, 400, 200)
	r.down(0, 40, 150)
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.kinds()
	r.now = r.now.Add(-time.Hour)
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.lift(0)
	r.want(Drag, DragEnd)
	for id := range 3 {
		r.down(id, 300+100*id, 100)
	}
	r.lift(0, 1, 2)
	r.now = r.now.Add(-time.Hour)
	r.wait(310)
	r.kinds()
	r.down(0, 990, 25)
	r.wait(600)
	r.want(Press, Hold)
}

// A cable that brushes over the plot in any direction, at any speed, from
// anywhere but a grip or the selected trace changes nothing, even where it
// crosses them, and even if reports of it are missing.
// TRLC-LINKS: REQ-DSO-405
func TestACableBrush(t *testing.T) {
	for _, gap := range []int{10, 20, 60, 200} {
		for _, steps := range []int{2, 3, 5, 9, 40} {
			for _, c := range [][2]image.Point{
				{{19, 180}, {1018, 180}}, // from the edge over the grips
				{{300, 60}, {300, 520}},  // over both traces
				{{5, 100}, {1018, 400}},  // from beside the plot
				{{300, 595}, {60, 100}},  // from the dock
				{{1000, 500}, {40, 150}}, // ends on a grip
				{{700, 420}, {700, 200}}, // along another trace, over the selected
				{{990, 25}, {540, 180}},  // from Undo
				{{200, 529}, {700, 300}}, // from below
			} {
				r := play(t)
				d := c[1].Sub(c[0])
				for s := range steps {
					r.down(0, c[0].X+d.X*s/(steps-1), c[0].Y+d.Y*s/(steps-1))
					r.wait(gap)
				}
				r.down(0, r.at[0].X+20, r.at[0].Y+20)
				r.lift(0)
				for _, e := range r.got {
					if e.Kind != Press && e.Kind != Cancel && e.Kind != Hold && e.Kind != Swipe { // a slow one is a Hold; like a Swipe it changes no setting
						t.Fatalf("%v in %d steps of %d ms: %+v", c, steps, gap, e)
					}
				}
			}
		}
	}
}

// A palm: many contacts in one report, or one after the other within a moment,
// on the plot, the dock or both, trembling, sliding and lifting in any order.
// TRLC-LINKS: REQ-DSO-406
func TestAPalm(t *testing.T) {
	rnd := rand.New(rand.NewPCG(4, 2))
	for n := 3; n <= maxFingers; n++ {
		for _, each := range []int{0, 7, 30} {
			for range 20 {
				r := play(t)
				by := map[int]image.Point{}
				x, y := 60+rnd.IntN(700), 100+rnd.IntN(400)
				for id := range n {
					r.down(id, x+rnd.IntN(200), y+rnd.IntN(90))
					by[id] = way(rnd.IntN(80)-40, rnd.IntN(80)-40)
					r.wait(each)
				}
				open := 0
				for _, e := range r.got {
					switch {
					case e.Kind == Press && slices.ContainsFunc(r.targets, func(t Target) bool { return t.ID == e.Target && t.Area == Button }):
						open++
					case e.Kind == Cancel:
						open--
					case e.Kind != Press:
						t.Fatalf("%d contacts: %+v", n, e)
					}
				}
				if open != 0 {
					t.Fatalf("%d contacts leave %d buttons pressed", n, open)
				}
				r.kinds()
				r.slide(10, by)
				for _, id := range rnd.Perm(n) {
					r.lift(id)
					r.wait(10)
				}
				r.want()
				r.wait(300)
				r.tap(0, 100, 560)
				r.want(Press, Tap)
			}
		}
	}
}

// A drawer opens while fingers are down. What is under way goes on and ends,
// nothing in the drawer is hit by a finger that landed before it, and a plot
// that has gone from under a finger gives no tap.
// TRLC-LINKS: REQ-DSO-405
func TestADrawerOpensUnderFingers(t *testing.T) {
	r := play(t)
	r.down(0, 850, selectedY) // drags where the drawer will be
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.targets = picture(true)
	r.slide(5, map[int]image.Point{0: way(0, 40)})
	r.lift(0)
	r.target("trace.1")
	r.want(Press, DragStart, Drag, DragEnd)

	r.targets = picture(false)
	r.down(0, 300, 100)
	r.down(1, 850, 150)
	r.slide(5, map[int]image.Point{0: way(50, 0), 1: way(50, 0)})
	r.targets = picture(true)
	r.slide(5, map[int]image.Point{0: way(50, 0), 1: way(50, 0)})
	r.lift(1, 0)
	r.want(Press, PinchStart, Pinch, PinchEnd)

	for _, y := range []int{150, 300, 100} { // under "less", the list, nothing
		r.targets = picture(false)
		r.down(0, 850, y)
		r.wait(50)
		r.targets = picture(true)
		r.lift(0)
		r.want(Press)
	}

	r.down(0, 850, 150) // and it closes under a pressed button
	r.wait(50)
	r.targets = picture(false)
	r.lift(0)
	r.want(Press, Cancel)

	r.down(0, 400, selectedY) // the trace is not selected any more
	r.targets = slices.DeleteFunc(picture(false), func(t Target) bool { return t.Area == SelectedTrace })
	r.slide(5, map[int]image.Point{0: way(0, 100)})
	r.lift(0)
	r.want(Press)
}

// A button acts on release anywhere inside it, trembling over its border or
// not, and is left 7 px outside.
// TRLC-LINKS: REQ-DSO-405
func TestAButtonsBorder(t *testing.T) {
	for off, want := range map[int]Kind{0: Tap, 6: Tap, 7: Cancel, 30: Cancel} {
		r := play(t)
		r.down(0, 463, 560)
		r.wait(20)
		r.down(0, 463+off, 560)
		r.wait(20)
		r.lift(0)
		r.target("dock.2")
		r.want(Press, want)
	}
}

// Quick taps on a button are so many Taps, on a list's row or a grip too, and
// taps on two traces select one after the other.
// TRLC-LINKS: REQ-DSO-405
func TestQuickTapsAreNotDouble(t *testing.T) {
	r := play(t)
	for _, p := range [][2]image.Point{
		{{100, 560}, {100, 560}},
		{{40, 150}, {40, 150}},
		{{400, otherY}, {400, 100}},
		{{400, 100}, {100, 560}},
	} {
		r.tap(0, p[0].X, p[0].Y)
		r.wait(50)
		r.tap(0, p[1].X, p[1].Y)
		r.want(Press, Tap, Press, Tap)
		r.wait(500)
	}
	r.targets = []Target{
		{R: image.Rect(100, 100, 900, 120), ID: "trace.1", Area: Trace},
		{R: image.Rect(100, 120, 900, 140), ID: "trace.2", Area: Trace},
		{R: plotR, ID: "plot", Area: Plot},
	}
	r.tap(0, 400, 115)
	r.tap(0, 400, 125)
	r.want(Press, Tap, Press, Tap)
	r.wait(500)
	r.tap(0, 400, 145) // the plot, then a trace that is close: meant as one place
	r.tap(0, 400, 135)
	r.want(Press, Tap, Press, DoubleTap)
	r.wait(500)
	r.tap(0, 400, 200)
	r.wait(401)
	r.tap(0, 400, 200) // too late
	r.want(Press, Tap, Press, Tap)
	r.wait(500)
	r.tap(0, 400, 200) // a swipe between them
	r.down(0, 400, 200)
	r.slide(3, map[int]image.Point{0: way(60, 0)})
	r.lift(0)
	r.tap(0, 400, 200)
	r.want(Press, Tap, Press, Swipe, Press, Tap)
}

// Numbers that are no slot, no targets at all and places off every target do
// nothing and break nothing.
// TRLC-LINKS: REQ-DSO-405
func TestOddContacts(t *testing.T) {
	r := play(t)
	for _, id := range []int{-1, maxFingers, math.MaxInt, math.MinInt} {
		r.got = r.g.Contact(Contact{ID: id, At: way(40, 150), Down: true, Began: true, T: r.now}, r.targets, r.got)
	}
	r.targets = nil
	r.down(0, 40, 150)
	r.slide(5, map[int]image.Point{0: way(100, 0)})
	r.lift(0)
	r.want()
	r.targets = picture(false)
	r.down(0, 300, 100) // two at one place: the spread is finite
	r.down(1, 300, 100)
	r.slide(5, map[int]image.Point{0: way(-40, 0), 1: way(40, 0)})
	for _, e := range r.got[1:] {
		if e.Spread != math.Trunc(e.Spread) || e.Spread < 1 || e.Spread > 80 {
			t.Errorf("spread %v", e.Spread)
		}
	}
	r.slide(5, map[int]image.Point{0: way(40, 0), 1: way(-40, 0)})
	if e := r.got[len(r.got)-1]; e.Spread != 1 {
		t.Errorf("at one place again: %v", e.Spread)
	}
}

// The recogniser allocates nothing while out has room.
// TRLC-LINKS: REQ-DSO-416
func TestNoAllocation(t *testing.T) {
	targets, g, out := picture(true), New(), make([]Event, 0, 64)
	rnd := rand.New(rand.NewPCG(4, 3))
	now := time.Unix(1000, 0)
	seen := map[Kind]int{}
	report := func() {
		now = now.Add(time.Duration(rnd.IntN(60)) * time.Millisecond)
		id := rnd.IntN(2)
		if g.f[2].phase != up || rnd.IntN(300) == 0 { // a third now and then
			id = rnd.IntN(3)
		}
		f := &g.f[id]
		p := f.at.Add(way(rnd.IntN(41)-20, rnd.IntN(41)-20))
		if f.phase == up && rnd.IntN(2) == 0 {
			p = way(rnd.IntN(1024), rnd.IntN(600))
		}
		down := rnd.IntN(8) != 0
		out = g.Contact(Contact{ID: id, At: p, Down: down, Began: down && f.phase == up, T: now}, targets, out[:0])
		out = g.Tick(now, out)
		for _, e := range out {
			seen[e.Kind]++
		}
	}
	for range 50000 {
		report()
	}
	n := testing.AllocsPerRun(5, func() {
		for range 5000 {
			report()
		}
	})
	if n != 0 {
		t.Errorf("%v allocations in 5000 reports", n)
	}
	for k := Press; k <= Cancel; k++ {
		if seen[k] == 0 {
			t.Errorf("the tracks never gave %s", k.name())
		}
	}
}

// name of a kind, for the messages of a failed test.
// TRLC-LINKS: REQ-DSO-405
func (k Kind) name() string {
	names := [...]string{"Press", "Tap", "DoubleTap", "Hold", "DragStart", "Drag", "DragEnd", "PinchStart", "Pinch", "PinchEnd", "Cancel", "Swipe"}
	if int(k) < len(names) {
		return names[k]
	}
	return strconv.Itoa(int(k))
}
