// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package gesture

import (
	"image"
	"time"
)

// The recogniser's thresholds, in pixels and time. They are the touch design's;
// the unit check (U4, U5, U8) may move them.
const (
	StartPx         = 13 // a drag, a pan or a pinch starts after this way
	MovedPx         = 7  // a contact of two has moved: more than one at rest trembles
	DeadEdgePx      = 10 // from the plot's edge; grips are free of it with one finger
	DoubleTapPx     = 40
	CancelContacts  = 3 // so many at once cancel
	PairWithin      = 150 * time.Millisecond
	DoubleTapWithin = 400 * time.Millisecond
	HoldAfter       = 600 * time.Millisecond
	IgnoreAfter     = 300 * time.Millisecond // after a cancel by contacts
)

// Contact is one report of one finger. A contact that goes down with an ID
// that is still down has lost its end: the old one ends as by Cancel.
// TRLC-LINKS: REQ-DSO-405
type Contact struct {
	ID   int
	At   image.Point
	Down bool
	T    time.Time
}

// Area is what a target is, which decides the rules for a finger on it.
// TRLC-LINKS: REQ-DSO-405
type Area uint8

// The areas. A finger is on the first of Button, Grip, SelectedTrace, Trace,
// Plot that has it; of several grips the nearest wins.
const (
	Button        Area = iota // off the plot: acts on release, sliding off cancels
	Grip                      // over the plot: drags, free of the dead edge
	SelectedTrace             // drags
	Trace                     // a tap selects it, a drag does nothing
	Plot                      // the plot itself, one target: its R has the dead edge
)

// Target is a place a finger can hit; the renderer lists them as it draws. A
// trace is several targets with one ID, each a box round a stretch of it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
type Target struct {
	R    image.Rectangle
	ID   string // "ch1", "ground.2", "trace.2", "plot", "less:ch1.vdiv"
	Area Area
}

// Kind is what the fingers did.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
type Kind uint8

// The kinds of event.
const (
	Press Kind = iota // the target lights up, nothing happens
	Tap
	DoubleTap
	Hold
	DragStart
	Drag
	DragEnd
	PinchStart // two fingers; Event.Two says which gesture
	Pinch
	PinchEnd
	Cancel // take back what this gesture did
)

// Two is what two fingers do. It is settled when the gesture starts and stays,
// so that one gesture changes one setting and is one step to undo.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-407
type Two uint8

// The gestures of two fingers. Any other way gives no event.
const (
	NotTwo  Two = iota
	PanX        // both the same way, sideways: the delay
	SpreadX     // apart or together sideways: the time/div
	SpreadY     // apart or together up and down, one of them on a trace: its scale
)

// Event says what the fingers did; what it means is the controller's.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406
type Event struct {
	Kind      Kind
	Target    string // where the first finger went down; for SpreadY the trace
	Two       Two
	At, Start image.Point // of two fingers the point between them
	Spread    float64     // a SpreadX or SpreadY: the distance now over that at the start, 1 unchanged
	T         time.Time
}

// Recogniser turns contacts into events. Clock-free: time comes with the
// contacts and with Tick, which a Hold needs.
//
// One finger. A drag starts on a grip or on the selected trace after StartPx;
// anywhere else on the plot a finger that moves gives nothing.
//
// Two fingers change a setting only when all of this holds:
//
//   - the contacts landed within PairWithin of each other;
//   - both landed on the plot, neither in the dead edge, on a grip or not;
//   - each has moved MovedPx or more from where it landed;
//   - the pan or the spread is more than StartPx.
//
// So two contacts at rest never change anything, and neither do one at rest
// and one that moves. Which gesture it is, is settled then (Two). A pair gives
// no Tap, Hold or Drag, before it starts or after; it ends when one finger
// lifts, and the other gives nothing until it lifts.
//
// A contact that lands later than PairWithin is no part of a pair. While a
// gesture is under way it is ignored until it lifts. While none is, it is
// judged alone and the one that was there gives nothing more until it lifts: a
// cable that lies on the glass does not lock the screen.
//
// CancelContacts contacts, resting ones counted, cancel what is under way (one
// Cancel event) and all are ignored until they have lifted and IgnoreAfter has
// passed.
//
// Every start is followed by its end or by Cancel, whatever the track.
// TRLC-LINKS: REQ-DSO-405, REQ-DSO-406, REQ-DSO-416
type Recogniser interface {
	// Contact takes one report and appends what it means to out. The targets
	// are those of the picture on the screen; they are read, not kept. It
	// allocates nothing while out has room.
	Contact(c Contact, targets []Target, out []Event) []Event
	// Tick tells the time between reports.
	Tick(now time.Time, out []Event) []Event
}
