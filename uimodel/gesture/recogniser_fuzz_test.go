// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package gesture

import (
	"image"
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

// judge follows the reports in its own way and holds the recogniser's events
// against the design's rules. It shares no code with the recogniser.
type judge struct {
	tb       testing.TB
	strict   bool // the track has no lost ends, late reports or long silences
	down     map[int]*judged
	blocked  bool
	lifted   time.Time // since when nobody is down after three
	open     Kind      // DragStart, PinchStart, or Cancel for none
	of       Event     // the open gesture's start
	button   string    // the pressed one
	last     time.Time
	changing int // events that may change a setting
}

type judged struct {
	start, at image.Point
	landed    time.Time
	targets   []Target // of the picture when it landed
}

// newJudge is a judge of a new recogniser.
// TRLC-LINKS: REQ-DSO-405
func newJudge(tb testing.TB, strict bool) *judge {
	tb.Helper()
	return &judge{tb: tb, strict: strict, down: map[int]*judged{}, open: Cancel}
}

// report takes a contact before the recogniser's events of it are judged.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (j *judge) report(c Contact, targets []Target) {
	d := j.down[c.ID]
	if d != nil && c.Began { // its end was lost
		delete(j.down, c.ID)
		d = nil
	}
	switch {
	case !c.Down && d != nil:
		delete(j.down, c.ID)
		if j.blocked && len(j.down) == 0 {
			j.blocked, j.lifted = false, c.T
		}
	case c.Down && d == nil:
		j.down[c.ID] = &judged{start: c.At, at: c.At, landed: c.T, targets: targets}
	case c.Down:
		d.at = c.At
	}
}

// inside is how far a place is from the plot's edge, negative outside.
// TRLC-LINKS: REQ-DSO-405
func inside(p image.Point, targets []Target) int {
	for _, t := range targets {
		if t.Area == Plot {
			return min(p.X-t.R.Min.X, p.Y-t.R.Min.Y, t.R.Max.X-1-p.X, t.R.Max.Y-1-p.Y)
		}
	}
	return -1
}

// under says whether a target of an area, and of an id if one is given, is
// under a place.
// TRLC-LINKS: REQ-DSO-405
func under(p image.Point, targets []Target, area Area, id string) bool {
	for _, t := range targets {
		if t.Area == area && (id == "" || t.ID == id) && p.X >= t.R.Min.X && p.X < t.R.Max.X && p.Y >= t.R.Min.Y && p.Y < t.R.Max.Y {
			return true
		}
	}
	return false
}

// mayDrag is the rule for one finger.
// TRLC-LINKS: REQ-DSO-405
func (j *judge) mayDrag(e Event) bool {
	if len(j.down) >= CancelContacts {
		return false
	}
	for _, d := range j.down {
		if d.start != e.Start || d.at != e.At || math.Hypot(float64(d.at.X-d.start.X), float64(d.at.Y-d.start.Y)) < 13 {
			continue
		}
		if under(d.start, d.targets, Grip, e.Target) && !under(d.start, d.targets, Button, "") {
			return true
		}
		if under(d.start, d.targets, SelectedTrace, e.Target) && !under(d.start, d.targets, Button, "") &&
			!under(d.start, d.targets, Grip, "") && inside(d.start, d.targets) >= 10 {
			return true
		}
	}
	return false
}

// mayPinch is D2's four conditions.
// TRLC-LINKS: REQ-DSO-405
func (j *judge) mayPinch(e Event) bool {
	if len(j.down) != 2 {
		return false
	}
	var p []*judged
	for _, d := range j.down {
		p = append(p, d)
	}
	a, b := p[0], p[1]
	if a.landed.Sub(b.landed).Abs() > 150*time.Millisecond {
		return false
	}
	for _, d := range p {
		if inside(d.start, d.targets) < 10 || under(d.start, d.targets, Button, "") {
			return false
		}
		if math.Hypot(float64(d.at.X-d.start.X), float64(d.at.Y-d.start.Y)) < 7 {
			return false
		}
	}
	pan := math.Abs(float64(a.at.X-a.start.X+b.at.X-b.start.X)) / 2
	was := math.Hypot(float64(a.start.X-b.start.X), float64(a.start.Y-b.start.Y))
	is := math.Hypot(float64(a.at.X-b.at.X), float64(a.at.Y-b.at.Y))
	switch e.Two {
	case PanX:
		return pan > 13
	case SpreadX:
		return math.Abs(is-was) > 13
	case SpreadY:
		onTrace := func(d *judged) bool {
			return (under(d.start, d.targets, Trace, e.Target) || under(d.start, d.targets, SelectedTrace, e.Target)) &&
				!under(d.start, d.targets, Grip, "")
		}
		return math.Abs(is-was) > 13 && (onTrace(a) || onTrace(b))
	case NotTwo:
	}
	return false
}

// events judges what the recogniser said to the last report or tick at now.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (j *judge) events(out []Event, now time.Time) {
	j.tb.Helper()
	bad := func(e Event, why string) {
		j.tb.Fatalf("%s: %s %+v, open %s of %+v", why, e.Kind.name(), e, j.open.name(), j.of)
	}
	for _, e := range out {
		if j.strict {
			if e.T.Before(j.last) || e.T.After(now) {
				bad(e, "time")
			}
			j.last = e.T
			if e.Kind != Cancel && (j.blocked || now.Sub(j.lifted) < IgnoreAfter && len(j.down) > 0 && e.Kind == Press) {
				bad(e, "after three contacts")
			}
		}
		if e.Two != NotTwo && (!(e.Spread > 0) || math.IsInf(e.Spread, 0)) {
			bad(e, "spread")
		}
		switch e.Kind {
		case Press:
			if j.open != Cancel || j.button != "" {
				bad(e, "press during a gesture")
			}
			if isButton(e.Target) {
				j.button = e.Target
			}
		case Tap, DoubleTap, Hold:
			if j.open != Cancel || isButton(e.Target) && j.button != e.Target {
				bad(e, "tap without a press")
			}
			j.button = ""
		case DragStart, PinchStart:
			if j.open != Cancel || j.button != "" {
				bad(e, "start during a gesture")
			}
			if j.strict && e.Kind == DragStart && !j.mayDrag(e) || j.strict && e.Kind == PinchStart && !j.mayPinch(e) {
				bad(e, "start without its condition")
			}
			j.open, j.of = e.Kind, e
			j.changing++
		case Drag, DragEnd:
			if j.open != DragStart || e.Target != j.of.Target || e.Start != j.of.Start {
				bad(e, "no such drag")
			}
		case Pinch, PinchEnd:
			if j.open != PinchStart || e.Target != j.of.Target || e.Start != j.of.Start || e.Two != j.of.Two {
				bad(e, "no such pair")
			}
		case Cancel:
			if j.open == Cancel && j.button == "" || j.open != Cancel && e.Target != j.of.Target {
				bad(e, "cancel of nothing")
			}
			j.button = ""
		case Swipe: // it changes nothing, and is no part of what does
			if j.open != Cancel || j.button != "" {
				bad(e, "swipe during a gesture")
			}
		}
		if e.Kind == DragEnd || e.Kind == PinchEnd || e.Kind == Cancel {
			j.open = Cancel
		}
	}
	if len(j.down) >= CancelContacts {
		j.blocked = true
		if j.strict && (j.open != Cancel || j.button != "") {
			j.tb.Fatalf("three contacts and still open: %s %q", j.open.name(), j.button)
		}
	}
}

// isButton says whether an id of picture is a button's.
// TRLC-LINKS: REQ-DSO-405
func isButton(id string) bool {
	switch id {
	case "dock.1", "dock.2", "undo", "less", "more":
		return true
	}
	return false
}

// track plays bytes as a stream of contacts and judges it: the first byte says
// whether the stream may be broken, then four bytes are a report.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406, REQ-DSO-416
func track(tb testing.TB, data []byte) (changing int) {
	tb.Helper()
	if len(data) == 0 {
		return 0
	}
	strict := data[0]&1 == 0
	pictures := [2][]Target{picture(false), picture(true)}
	pic := pictures[int(data[0]>>1)&1]
	g, j := New(), newJudge(tb, strict)
	room := make([]Event, 0, 32)
	now := time.Unix(1000, 0)
	var at [maxFingers]image.Point
	send := func(c Contact) {
		j.report(c, pic)
		out := g.Contact(c, pic, room[:0])
		if cap(out) != cap(room) {
			tb.Fatalf("%d events for one report", len(out))
		}
		j.events(out, now)
	}
	// Places worth landing on: grips, traces, edges, buttons.
	spots := []image.Point{{40, 150}, {22, 150}, {530, 180}, {400, selectedY}, {600, otherY}, {300, 100}, {500, 100}, {21, 300}, {100, 560}, {990, 25}, {850, 150}, {900, 400}}
	for b := data[1:]; len(b) >= 4; b = b[4:] {
		op, id := b[0]&15, int(b[0]>>4)
		dx, dy := int(int8(b[1]))/2, int(int8(b[2]))/2
		if strict || op < 12 {
			id %= [...]int{1, 2, 2, 2, 3, 4, 5, maxFingers}[int(data[0]>>2)%8] // few fingers mostly
		}
		now = now.Add(time.Duration(b[3]>>2) * time.Millisecond)
		_, held := j.down[min(id, maxFingers-1)]
		switch {
		case op == 0:
			pic = pictures[int(b[1])&1]
		case op == 1:
			now = now.Add(time.Duration(b[1]) * 4 * time.Millisecond)
			j.events(g.Tick(now, room[:0]), now)
		case op == 2 && held:
			send(Contact{ID: id, At: at[id], T: now})
		case op == 12 && !strict: // anywhere, late, any number
			send(Contact{ID: id, At: image.Pt(dx*20, dy*20), Down: b[3]&3 != 0, Began: b[3]&4 != 0, T: now.Add(-time.Duration(b[3]) * 3 * time.Millisecond)})
		case op == 13 && !strict: // an end is lost, a finger is silent
			now = now.Add(time.Duration(b[1]) * 100 * time.Millisecond)
			if j.down[id] != nil {
				delete(j.down, id)
			}
		case op == 14 && !strict: // the clock is set back
			now = now.Add(-time.Duration(b[1]) * 100 * time.Millisecond)
		case !held:
			at[id%maxFingers] = spots[int(b[1])%len(spots)].Add(image.Pt(int(b[2])%16-8, int(b[2]>>4)))
			send(Contact{ID: id, At: at[id%maxFingers], Down: true, Began: true, T: now})
		default:
			at[id%maxFingers] = at[id%maxFingers].Add(image.Pt(dx, dy))
			send(Contact{ID: id, At: at[id%maxFingers], Down: true, T: now})
		}
	}
	// All lift: at rest, and as good as new.
	for id := range maxFingers {
		send(Contact{ID: id, At: at[id], T: now})
	}
	if j.open != Cancel || j.button != "" || g.count() != 0 {
		tb.Fatalf("not at rest: %s open, button %q, %d down", j.open.name(), j.button, g.count())
	}
	now = now.Add(20 * time.Second)
	j.lifted = time.Time{}
	n := j.changing
	for i, y := range []int{150, 170, 190} {
		now = now.Add(20 * time.Millisecond)
		send(Contact{At: image.Pt(40, y), Down: true, Began: i == 0, T: now})
	}
	send(Contact{At: image.Pt(40, 190), T: now})
	if j.changing != n+1 || j.open != Cancel {
		tb.Fatalf("a drag afterwards gave %d starts", j.changing-n)
	}
	return n
}

// Any track keeps the design's rules, ends at rest and leaves the recogniser as
// good as new.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406, REQ-DSO-416
func FuzzFingers(f *testing.F) {
	f.Add([]byte{0, 3, 0, 0, 10, 3, 30, 0, 10, 3, 30, 0, 10, 2, 0, 0, 10})               // a drag
	f.Add([]byte{0, 3, 5, 0, 10, 19, 6, 0, 10, 3, 60, 0, 10, 19, 60, 0, 10, 2, 0, 0, 9}) // a pan
	f.Add([]byte{0, 3, 5, 0, 1, 19, 6, 0, 1, 35, 3, 0, 1, 3, 60, 0, 10})                 // a palm
	f.Add([]byte{1, 3, 3, 0, 10, 3, 0, 40, 10, 13, 9, 0, 0, 12, 9, 9, 201, 14, 9, 0, 0})
	f.Fuzz(func(t *testing.T, data []byte) { track(t, data[:min(len(data), 4000)]) })
}

// The same over a fixed set of random tracks, so that every test run covers
// them, and a look that they do start gestures.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func TestRandomTracks(t *testing.T) {
	rnd := rand.New(rand.NewPCG(4, 4))
	starts := 0
	for range 8000 {
		data := make([]byte, 1+4*rnd.IntN(120))
		for i := range data {
			data[i] = byte(rnd.IntN(256))
			if i%4 == 0 && rnd.IntN(3) > 0 {
				data[i] >>= 2 // short times
			}
		}
		starts += track(t, data)
	}
	if starts < 3000 {
		t.Errorf("only %d gestures in 8000 tracks", starts)
	}
	t.Logf("%d gestures", starts)
}
