// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package gesture

import (
	"image"
	"time"
)

// Contact is one report of one finger.
// TRLC-LINKS: REQ-DSO-329
type Contact struct {
	ID   int
	At   image.Point
	Down bool
	T    time.Time
}

// Target is a place a finger can hit; the renderer lists them as it draws.
// TRLC-LINKS: REQ-DSO-325, REQ-DSO-329
type Target struct {
	R    image.Rectangle
	ID   string // "ch1", "ground.2", "less:ch1.scale"
	Grip bool   // lies over the plot: nearest wins, free of the edge rule
}

// Kind is what the fingers did.
// TRLC-LINKS: REQ-DSO-329, REQ-DSO-330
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
	PinchStart
	Pinch
	PinchEnd
	Cancel // take back what this gesture did
)

// Event says what the fingers did; what it means is the controller's.
// TRLC-LINKS: REQ-DSO-329, REQ-DSO-330
type Event struct {
	Kind             Kind
	Target           string // where the first finger went down
	At, Start        image.Point
	SpreadX, SpreadY float64 // a pinch: now over start, 1 unchanged
	T                time.Time
}

// Recogniser turns contacts into events. Clock-free: time comes with the
// contacts and with Tick, which a Hold needs.
// TRLC-LINKS: REQ-DSO-329, REQ-DSO-330, REQ-DSO-340
type Recogniser interface {
	Contact(c Contact, targets []Target, out []Event) []Event // appends, never allocates
	Tick(now time.Time, out []Event) []Event
}
