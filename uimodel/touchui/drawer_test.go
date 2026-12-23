// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import (
	"image"
	"math/rand/v2"
	"testing"
)

// Whatever rows a drawer has, their places follow each other in the drawer,
// none lies over another, each is large enough for a finger, two tiles stand
// side by side; and it allocates nothing.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-402, REQ-DSO-412, REQ-DSO-416
func TestTheDrawersPlaces(t *testing.T) {
	box := LayoutOf(State{Drawer: true}).Drawer
	rnd := rand.New(rand.NewPCG(3, 9))
	out := make([]image.Rectangle, 0, MostControls)
	for range 5000 {
		rows := make([]Control, rnd.IntN(MostControls+4))
		for i := range rows {
			switch rnd.IntN(4) {
			case 0:
				rows[i].Kind = Heading
			case 1:
				rows[i] = Control{Kind: Choice, Options: []string{"Normal", "Average", "ERes", "Peak detect"}}
			default:
				rows[i] = Control{Kind: Switch, Half: rnd.IntN(3) > 0}
			}
		}
		out = ControlRects(box, rows, out[:0])
		for i, r := range out {
			least := leastTarget
			if rows[i].Kind == Heading {
				least = DrawerHeadH
			}
			if !r.In(box) || r.Dx() < leastTarget || r.Dy() < least || r.Min.Y < box.Min.Y+DrawerTitleH {
				t.Fatalf("control %d has %v of %v", i, r, box)
			}
			for k := range i {
				if r.Overlaps(out[k]) {
					t.Fatalf("control %d %v lies over %d %v", i, r, k, out[k])
				}
			}
		}
	}
	tiles := []Control{{Kind: Heading}, {Half: true}, {Half: true}, {Half: true}, {}}
	r := ControlRects(box, tiles, nil)
	if len(r) != 5 || r[1].Min.Y != r[2].Min.Y || r[1].Max.X != r[2].Min.X || r[3].Min.Y != r[1].Max.Y || r[4].Min.Y != r[3].Max.Y || r[4].Dx() != box.Dx() {
		t.Errorf("tiles stand at %v", r)
	}
	if n := testing.AllocsPerRun(20, func() { out = ControlRects(box, tiles, out[:0]) }); n > 0 {
		t.Errorf("%g allocations", n)
	}
}

// Four long names have no room in one row; short ones and three have.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-410
func TestLongNames(t *testing.T) {
	for _, x := range []struct {
		names []string
		long  bool
	}{
		{[]string{"Any", "Shorter", "Longer", "Between"}, true},
		{[]string{"1", "2", "3", "4"}, false},
		{[]string{"CH1", "CH2", "CH3", "CH4"}, false},
		{[]string{"9k6", "19k2", "115k2", "921k6"}, false},
		{[]string{"Normal", "Average", "ERes"}, false},
	} {
		c := Control{Kind: Choice, Options: x.names}
		if LongNames(x.names) != x.long || (c.Height() > 1) != x.long {
			t.Errorf("%v: long %t, %d rows", x.names, LongNames(x.names), c.Height())
		}
	}
}

// The undo list opens with its bar in sight, scrolls to both ends and no
// further, and each step is in one place.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-407
func TestTheUndoListScrolls(t *testing.T) {
	for done := range 30 {
		for undone := range 30 {
			l := UndoList{Done: make([]UndoStep, done), Undone: make([]UndoStep, undone)}
			l.Scroll(0)
			bar := false
			for k := range DrawerRows {
				n, ok := l.At(k)
				bar = bar || ok && n == 0
			}
			if !bar {
				t.Fatalf("%d done, %d undone: the bar is out of sight", done, undone)
			}
			l.Scroll(-1000)
			if n, _ := l.At(0); n != -undone {
				t.Fatalf("%d undone: the top has %d", undone, n)
			}
			seen := map[int]bool{}
			for range 100 {
				for k := range DrawerRows {
					if n, ok := l.At(k); ok {
						seen[n] = true
					}
				}
				rest := max(undone-undoAbove, 0)
				l.Scroll(l.Top - rest + 1)
			}
			if len(seen) != done+undone+1 {
				t.Fatalf("%d done, %d undone: %d places seen", done, undone, len(seen))
			}
			if kept := l.Scroll(1000); l.Scroll(kept) != kept {
				t.Fatalf("%d done, %d undone: %d is not kept", done, undone, kept)
			}
		}
	}
}

// A long notice goes on under its place in the head, never over a drawer; a
// short one does not, and a tap on either is a tap on the notice.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-417
func TestALongNotice(t *testing.T) {
	everyState(func(s State) {
		if s.Print {
			return
		}
		f, v := LayoutOf(s), View{State: s, Notice: Notice{ID: "refusal", Line1: "x"}}
		if r := NoticeRest(&f, &v.Notice); !r.Empty() {
			t.Fatalf("%+v: a short notice has %v", s, r)
		}
		for i := range v.Notice.More {
			v.Notice.More[i] = "x"
			r := NoticeRest(&f, &v.Notice)
			if !r.In(testScreen) || r.Overlaps(f.Drawer) || r.Min.Y != f.Notice.Max.Y || r.Dy() < (i+1)*NoticeLineH {
				t.Fatalf("%+v: %d lines have %v", s, i+1, r)
			}
			hit := ""
			for _, g := range TargetsOf(&f, &v, nil, nil) {
				if image.Pt(r.Min.X+r.Dx()/2, r.Max.Y-2).In(g.R) && hit == "" {
					hit = g.ID
				}
			}
			if hit != TargetNotice {
				t.Fatalf("%+v: a tap on it is one on %q", s, hit)
			}
		}
	})
}
