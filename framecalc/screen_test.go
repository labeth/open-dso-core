// ENGMODEL-OWNER-UNIT: FU-DSO-FRAMECALC

package framecalc

import (
	"math"
	"testing"
)

// The screen's samples are ten divisions of the time/div of now about what
// stands at the trigger position, whatever the record was taken at.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-404
func TestScreenWindow(t *testing.T) {
	rec := Screen{Valid: 20000, Cols: 1000, Edge: 9000, Pos: .2, Tdiv: 200e-6, Now: 200e-6}
	with := func(f func(*Screen)) Screen { s := rec; f(&s); return s }
	for _, x := range []struct {
		name       string
		s          Screen
		left, span float64
	}{
		{"its own time/div", rec, 8800, 1000},
		{"slower", with(func(s *Screen) { s.Now = 500e-6 }), 8500, 2500},
		{"faster", with(func(s *Screen) { s.Now = 50e-6 }), 8950, 250},
		{"zoomed and panned", with(func(s *Screen) { s.Zoom, s.Off = 10, .1 }), 10950, 100},
		{"zoomed at a slower one", with(func(s *Screen) { s.Zoom, s.Now = 10, 400e-6 }), 8900, 200},
		{"no trigger", with(func(s *Screen) { s.Edge = -1 }), 9500, 1000},
		{"no trigger, slower: about the same sample", with(func(s *Screen) { s.Edge, s.Now = -1, 400e-6 }), 9300, 2000},
		{"no time/div told", with(func(s *Screen) { s.Tdiv, s.Now = 0, 1 }), 8800, 1000},
		{"a record shorter than its screen", with(func(s *Screen) { s.Valid, s.Cols, s.Edge = 500, 1000, 200 }), 0, 1000},
		{"all of it", with(func(s *Screen) { s.Cols, s.Edge = 0, 4000 }), 0, 20000},
	} {
		at, span, pos := x.s.Window()
		if left := at - span*pos; math.Abs(left-x.left) > 1e-6 || math.Abs(span-x.span) > 1e-6 {
			t.Errorf("%s: %g samples from %g, want %g from %g", x.name, span, left, x.span, x.left)
		}
	}
}
