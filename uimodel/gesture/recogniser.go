// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package gesture

import (
	"image"
	"math"
	"time"
)

// What the contract leaves to the recogniser. All of it is for reports that
// are lost, late or doubled; a clean track meets none of these.
const (
	maxFingers = 10 // the slots of a GT9xx; other numbers are not followed

	// A contact that says nothing for so long is gone, its end lost. A finger
	// at rest is silent too, since the board drops moves under 2 px, so this
	// is far longer than anyone holds a finger that still.
	silentFor = 10 * time.Second

	// A report older than the newest by more than this is no late report: the
	// clock was set back.
	clockSetBack = time.Second
)

// phase is what a finger may still become.
type phase uint8

const (
	up       phase = iota // not on the glass
	spent                 // on the glass, gives nothing until it lifts
	pressed               // alone, nothing decided
	strayed               // alone, moved off without starting anything; may still be one of a pair
	dragging              // its drag is under way
	paired                // one of two that landed together; Fingers.two says whether they started
)

// finger is one contact number.
type finger struct {
	phase  phase
	silent bool // its end is thought lost: not counted until it reports again
	asked  bool // HoldAfter has passed, a Hold was given or refused
	area   Area
	inPlot bool // landed on the plot, clear of the dead edge
	id     string
	start  image.Point
	at     image.Point
	landed time.Time
	seen   time.Time // its latest report, its end included
}

// Fingers is the Recogniser. It keeps no more than ten fingers and the last
// tap, reads no clock and allocates nothing.
//
// Where the contract is silent it does this:
//
//   - A tap is reported at once, so that a trace is selected without waiting
//     for a second one. The second tap within DoubleTapWithin (from the end of
//     the first to the landing of the second) and DoubleTapPx is a DoubleTap in
//     place of its Tap; a third begins again. Only the plot and its traces have
//     double taps, and two different traces are two Taps. Buttons and grips
//     give a Tap each time.
//   - A Press of a Button ends in a Tap, a Hold or a Cancel, always. A Press of
//     anything else may be followed by nothing: do not light it.
//   - A Hold uses up the finger, and no Tap follows. A grip has no Hold, so that
//     a finger may rest on it before it drags. With a second contact down there
//     is no Hold; a Button held that long gives Cancel, because its Tap may be
//     another action than its Hold.
//   - A finger on a trace or the plot within the dead edge gives nothing at all.
//   - A Button is left when the finger is MovedPx outside it, so that trembling
//     on its border does not lose the tap.
//   - A second contact within PairWithin makes a pair even if the first drags
//     already: the drag is cancelled.
//   - Two contacts that land together and are not both clear on the plot give
//     nothing, buttons included.
//   - Fingers that both move the same way pan, those that part or close spread.
//     A track that is neither clearly (one finger drags the other along)
//     starts nothing.
//   - The place in a contact's end is not used: the last one it reported is.
//   - A contact that lands and lifts at one instant is no finger.
//   - A contact silent for ten seconds has lost its end. Its gesture ends with
//     DragEnd or PinchEnd, since the finger left the value there.
//
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406, REQ-DSO-416
type Fingers struct {
	f   [maxFingers]finger
	now time.Time
	two Two // the gesture of the pair, NotTwo until it starts

	first, second int     // the pair, in order of landing
	target        string  // the started pair's
	wide          float64 // the pair's distance when it landed

	blocked bool      // three were down: until all have lifted
	until   time.Time // and no landing counts before this

	tapped  bool // the last thing that happened was a tap that may become two
	tapAt   image.Point
	tapEnd  time.Time
	tapID   string
	tapArea Area
}

var _ Recogniser = (*Fingers)(nil)

// New is a recogniser with no finger down.
// TRLC-LINKS: REQ-DSO-405
func New() *Fingers { return &Fingers{} }

// Contact takes one report of one finger.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406, REQ-DSO-416
func (g *Fingers) Contact(c Contact, targets []Target, out []Event) []Event {
	if c.ID < 0 || c.ID >= maxFingers {
		return g.Tick(c.T, out)
	}
	g.setBack(c.T)
	f := &g.f[c.ID]
	late := c.T.Before(f.seen)
	out = g.Tick(c.T, out)
	if !c.Down {
		if f.phase != up {
			out = g.lift(c.ID, targets, out)
		}
		if !late {
			f.seen = c.T
		}
		return out
	}
	if late { // an older place, or a move after the end
		return out
	}
	switch {
	case c.Began && f.phase != up: // its end was lost
		if out = g.finish(c.ID, out); f.phase == pressed {
			out = g.drop(c.ID, out)
		}
		f.phase, f.silent = up, false
		g.lifted()
		return g.land(c, targets, out)
	case c.Began:
		return g.land(c, targets, out)
	case f.phase == up: // its landing was lost, or it is a move after the end
		if !c.T.After(f.seen) {
			return out
		}
		*f = finger{phase: spent, start: c.At, at: c.At, landed: g.now, seen: c.T}
		return g.three(out)
	}
	f.seen = c.T
	if f.silent {
		f.silent = false
		out = g.three(out)
	}
	return g.move(c.ID, c.At, targets, out)
}

// Tick lets time pass: holds come due, silent contacts are given up.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406, REQ-DSO-416
func (g *Fingers) Tick(now time.Time, out []Event) []Event {
	g.setBack(now)
	if now.After(g.now) {
		g.now = now
	}
	for i := range g.f {
		f := &g.f[i]
		if f.phase == pressed && !f.asked && g.now.Sub(f.landed) >= HoldAfter {
			out = g.held(i, out)
		}
		if f.phase != up && !f.silent && g.now.Sub(f.seen) >= silentFor {
			out = g.finish(i, out)
			f.phase, f.silent = spent, true
			g.lifted()
		}
	}
	return out
}

// Reset cancels what is under way and forgets every contact.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-416
func (g *Fingers) Reset(now time.Time, out []Event) []Event {
	g.setBack(now)
	if now.After(g.now) {
		g.now = now
	}
	for i := range g.f {
		out = g.drop(i, out)
		g.f[i].phase, g.f[i].silent = up, false
	}
	g.blocked, g.until, g.tapped = false, time.Time{}, false
	return out
}

// setBack moves every time kept to a clock that was set back, so that touch
// does not stand still until the clock has caught up.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) setBack(now time.Time) {
	by := now.Sub(g.now)
	if by >= -clockSetBack {
		return
	}
	g.now = now
	g.until, g.tapEnd = g.until.Add(by), g.tapEnd.Add(by)
	for i := range g.f {
		f := &g.f[i]
		f.landed, f.seen = f.landed.Add(by), f.seen.Add(by)
	}
}

// land judges a contact that goes down.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (g *Fingers) land(c Contact, targets []Target, out []Event) []Event {
	f := &g.f[c.ID]
	*f = finger{phase: spent, start: c.At, at: c.At, landed: g.now, seen: c.T}
	if out = g.three(out); g.blocked || g.now.Before(g.until) {
		return out
	}
	t, found := hit(c.At, targets)
	f.id, f.area, f.inPlot = t.ID, t.Area, t.Area != Button && inPlot(c.At, targets, DeadEdgePx)

	// At most one other counts now; what is silent is spent.
	for i := range g.f {
		o := &g.f[i]
		if i == c.ID || o.phase == up || o.silent {
			continue
		}
		if g.now.Sub(o.landed) <= PairWithin {
			return g.pair(i, c.ID, out)
		}
		if o.phase == dragging || o.phase == paired {
			return out // under way: the newcomer is ignored
		}
		out = g.drop(i, out)
	}
	if !found || (!f.inPlot && t.Area != Button && t.Area != Grip) {
		return out
	}
	f.phase = pressed
	return append(out, g.one(Press, c.ID))
}

// pair takes two contacts that landed together, a before b.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) pair(a, b int, out []Event) []Event {
	f, s := &g.f[a], &g.f[b]
	able := f.inPlot && s.inPlot && (f.phase == pressed || f.phase == strayed || f.phase == dragging)
	out = g.drop(a, out)
	if able {
		f.phase, s.phase, g.tapped = paired, paired, false
		g.first, g.second, g.two = a, b, NotTwo
		g.wide = distance(f.start, s.start)
	}
	return out
}

// three cancels when too many contacts are down, resting ones counted.
// TRLC-LINKS: REQ-DSO-406
func (g *Fingers) three(out []Event) []Event {
	if g.count() < CancelContacts {
		return out
	}
	for i := range g.f {
		out = g.drop(i, out)
	}
	g.blocked, g.tapped = true, false
	return out
}

// move takes a finger's new place.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) move(i int, at image.Point, targets []Target, out []Event) []Event {
	f := &g.f[i]
	if at == f.at {
		return out
	}
	f.at = at
	switch f.phase {
	case dragging:
		return append(out, g.one(Drag, i))
	case paired:
		if g.two != NotTwo {
			return append(out, g.both(Pinch))
		}
		return g.startTwo(out)
	case pressed:
		switch {
		case f.area == Button:
			if !on(f, targets) {
				out = g.drop(i, out)
			}
		case !apart(at, f.start, StartPx):
		case f.area == Trace || f.area == Plot:
			f.phase, g.tapped = strayed, false
		case !listed(f, targets): // gone while the finger lay on it
			f.phase = spent
		default:
			f.phase, g.tapped = dragging, false
			out = append(out, g.one(DragStart, i))
		}
	case up, spent, strayed:
	}
	return out
}

// startTwo starts the pair's gesture once D2's conditions hold and the way is
// clear. The two fingers of one report arrive one after the other, so one may
// be a report ahead: that both go the same way is told from each finger's own
// way and not from their distance, which a fast pan changes for a moment.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) startTwo(out []Event) []Event {
	a, b := &g.f[g.first], &g.f[g.second]
	if !apart(a.at, a.start, MovedPx) || !apart(b.at, b.start, MovedPx) {
		return out
	}
	da, db := a.at.Sub(a.start), b.at.Sub(b.start)
	sum, diff := da.Add(db), db.Sub(da) // sum is twice the pan
	x, y := abs(diff.X), abs(diff.Y)
	spread := math.Abs(distance(a.at, b.at) - g.wide)
	pan := math.Hypot(float64(sum.X), float64(sum.Y)) / 2
	target := a.id
	switch {
	case da.X*db.X > 0 && abs(sum.X) > 2*StartPx && abs(sum.X) > abs(sum.Y) && abs(sum.X) >= 2*max(x, y):
		g.two = PanX
	case spread <= StartPx || spread < pan:
		return out
	case x >= y && da.X*db.X <= 0:
		g.two = SpreadX
	case y > x && da.Y*db.Y <= 0:
		t := g.scaled()
		if t == nil {
			return out
		}
		g.two, target = SpreadY, t.id
	default:
		return out
	}
	g.target, g.tapped = target, false
	return append(out, g.both(PinchStart))
}

// scaled is the finger whose trace a spread up and down scales, nil: none. The
// selected trace goes before another, then the first finger's.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) scaled() *finger {
	a, b := &g.f[g.first], &g.f[g.second]
	for _, want := range [...]Area{SelectedTrace, Trace} {
		if a.area == want {
			return a
		}
		if b.area == want {
			return b
		}
	}
	return nil
}

// held decides about a finger that has been down for HoldAfter.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) held(i int, out []Event) []Event {
	f := &g.f[i]
	f.asked = true
	switch {
	case f.area == Grip:
		return out
	case g.count() > 1:
		if f.area == Button {
			out = g.drop(i, out)
		}
		return out
	}
	f.phase, g.tapped = spent, false
	return append(out, g.one(Hold, i))
}

// lift takes a finger off the glass.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (g *Fingers) lift(i int, targets []Target, out []Event) []Event {
	f := &g.f[i]
	switch {
	case f.phase == strayed && f.area == Plot && g.count() == 1 && sideways(f.start, f.at):
		out = append(out, g.one(Swipe, i))
	case f.phase != pressed:
		out = g.finish(i, out)
	case g.now.Equal(f.landed) || !on(f, targets):
		out = g.drop(i, out)
	default:
		out = append(out, g.tap(i))
	}
	f.phase, f.silent = up, false
	g.lifted()
	return out
}

// sideways reports a way across the plot that is meant: well beyond where a drag
// starts, and more across than up or down.
// TRLC-LINKS: REQ-DSO-405
func sideways(from, to image.Point) bool {
	dx, dy := max(to.X-from.X, from.X-to.X), max(to.Y-from.Y, from.Y-to.Y)
	return dx >= 3*StartPx && dx > 2*dy
}

// lifted ends the block of three contacts when the last one has gone.
// TRLC-LINKS: REQ-DSO-406
func (g *Fingers) lifted() {
	if g.blocked && g.count() == 0 {
		g.blocked, g.until = false, g.now.Add(IgnoreAfter)
	}
}

// tap is a finger's Tap, or the DoubleTap that it completes.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) tap(i int) Event {
	f := &g.f[i]
	double := g.tapped && f.area != Button && f.area != Grip &&
		f.landed.Sub(g.tapEnd) <= DoubleTapWithin && distance(f.start, g.tapAt) <= DoubleTapPx &&
		(f.id == g.tapID || f.area == Plot || g.tapArea == Plot)
	if double {
		g.tapped = false
		return g.one(DoubleTap, i)
	}
	g.tapped = f.area != Button && f.area != Grip
	g.tapAt, g.tapEnd, g.tapID, g.tapArea = f.start, g.now, f.id, f.area
	return g.one(Tap, i)
}

// drop takes from a finger what it was doing, with a Cancel if that is owed.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (g *Fingers) drop(i int, out []Event) []Event {
	f := &g.f[i]
	switch {
	case f.phase == up:
		return out
	case f.phase == paired:
		return g.endPair(Cancel, out)
	case f.phase == dragging, f.phase == pressed && f.area == Button:
		out = append(out, g.one(Cancel, i))
	}
	f.phase = spent
	return out
}

// finish ends what a finger was doing and keeps what it did.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) finish(i int, out []Event) []Event {
	f := &g.f[i]
	switch f.phase {
	case paired:
		return g.endPair(PinchEnd, out)
	case dragging:
		out = append(out, g.one(DragEnd, i))
		f.phase = spent
	case up, spent, pressed, strayed:
	}
	return out
}

// endPair ends the pair; both fingers give nothing until they lift.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
func (g *Fingers) endPair(k Kind, out []Event) []Event {
	if g.two != NotTwo {
		out = append(out, g.both(k))
	}
	g.two = NotTwo
	g.f[g.first].phase, g.f[g.second].phase = spent, spent
	return out
}

// count is how many contacts are on the glass.
// TRLC-LINKS: REQ-DSO-406
func (g *Fingers) count() int {
	n := 0
	for i := range g.f {
		if g.f[i].phase != up && !g.f[i].silent {
			n++
		}
	}
	return n
}

// one is an event of one finger.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) one(k Kind, i int) Event {
	f := &g.f[i]
	return Event{Kind: k, Target: f.id, At: f.at, Start: f.start, T: g.now}
}

// both is an event of the pair.
// TRLC-LINKS: REQ-DSO-405
func (g *Fingers) both(k Kind) Event {
	a, b := &g.f[g.first], &g.f[g.second]
	e := Event{
		Kind: k, Target: g.target, Two: g.two, Spread: 1, T: g.now,
		At: a.at.Add(b.at).Div(2), Start: a.start.Add(b.start).Div(2),
	}
	if g.two != PanX { // never 0, whatever a board reports
		e.Spread = max(distance(a.at, b.at), 1) / max(g.wide, 1)
	}
	return e
}

// hit is the target under a finger: the first area that has it, and of several
// targets of that area the one whose middle is nearest.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-416
func hit(p image.Point, targets []Target) (Target, bool) {
	best, way := -1, 0
	for i := range targets {
		t := &targets[i]
		if !p.In(t.R) {
			continue
		}
		d := t.R.Min.Add(t.R.Max).Sub(p.Mul(2)) // twice the way to the middle
		w := d.X*d.X + d.Y*d.Y
		if best < 0 || t.Area < targets[best].Area || t.Area == targets[best].Area && w < way {
			best, way = i, w
		}
	}
	if best < 0 {
		return Target{}, false
	}
	return targets[best], true
}

// inPlot says whether a place is on the plot and at least edge from its edge.
// TRLC-LINKS: REQ-DSO-405
func inPlot(p image.Point, targets []Target, edge int) bool {
	for i := range targets {
		if targets[i].Area == Plot && p.In(targets[i].R.Inset(edge)) {
			return true
		}
	}
	return false
}

// on says whether a finger is still where a tap of its target counts. The
// picture may have changed under it: a button has to be there still, a trace
// may have moved but the plot has to be there, or a drawer has opened over it.
// TRLC-LINKS: REQ-DSO-405
func on(f *finger, targets []Target) bool {
	switch f.area {
	case Grip:
		return listed(f, targets)
	case SelectedTrace, Trace, Plot:
		return inPlot(f.at, targets, 0)
	case Button:
	}
	for i := range targets {
		t := &targets[i]
		if t.Area == Button && t.ID == f.id && f.at.In(t.R.Inset(1-MovedPx)) {
			return true
		}
	}
	return false
}

// listed says whether what a finger landed on is still there.
// TRLC-LINKS: REQ-DSO-405
func listed(f *finger, targets []Target) bool {
	for i := range targets {
		if targets[i].ID == f.id && targets[i].Area == f.area {
			return true
		}
	}
	return false
}

// apart says whether two places are px or more apart, in a straight line.
// TRLC-LINKS: REQ-DSO-405
func apart(p, q image.Point, px int) bool {
	d := p.Sub(q)
	return d.X*d.X+d.Y*d.Y >= px*px
}

// distance is how far two places are apart.
// TRLC-LINKS: REQ-DSO-405
func distance(p, q image.Point) float64 {
	d := p.Sub(q)
	return math.Hypot(float64(d.X), float64(d.Y))
}

// abs is |v|.
// TRLC-LINKS: REQ-DSO-405
func abs(v int) int { return max(v, -v) }
